package game

import (
	"encoding/json"
	"math/rand"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"music-trivia/internal/cards"
	"music-trivia/internal/playlist"
)

func boolPtr(b bool) *bool {
	return &b
}

func makeCardTestHub(trackCount int, playerNames []string) *Hub {
	tracks := make([]playlist.Track, 0, trackCount)
	for i := 0; i < trackCount; i++ {
		tracks = append(tracks, playlist.Track{
			ITunesID:          int64(1000 + i),
			Title:             "Song " + string(rune('A'+i)),
			Artist:            "Artist " + string(rune('A'+i)),
			Year:              2000 + i,
			AudioFile:         "audio/123.m4a",
			ArtFile:           "art/123.jpg",
			TitleDistractors:  []string{"Wrong One", "Wrong Two", "Wrong Three"},
			ArtistDistractors: []string{"Other A", "Other B", "Other C"},
		})
	}
	pl := &playlist.Playlist{
		ID:        "cards-pack",
		Title:     "Cards Test Pack",
		Tracks:    tracks,
		URLPrefix: "/playlists/cards-pack/",
	}
	hub := NewHub(map[string]*playlist.Playlist{"cards-pack": pl}, []string{"cards-pack"})
	hub.rng = rand.New(rand.NewSource(42))
	hub.cardsEnabled = true
	hub.mode = ModeTitle
	hub.queue = hub.buildRoundItemsLocked(pl, ModeTitle, false, 0)

	for i, name := range playerNames {
		pid := "p" + string(rune('1'+i))
		p := &Player{
			ID:              pid,
			Name:            name,
			Connected:       true,
			RoundChoice:     -1,
			RoundMultiplier: 1.0,
			RollResolved:    true,
		}
		hub.players[pid] = p
		hub.playerOrder = append(hub.playerOrder, pid)
	}
	return hub
}

func TestCardRollBottom50AndFinalRoundSkip(t *testing.T) {
	// 4 players: bottom 2 by round score get rolls.
	hub := makeCardTestHub(2, []string{"Alice", "Bob", "Carol", "Dave"})
	hub.mu.Lock()
	hub.startRoundLocked()
	hub.players["p1"].RoundAnswered = true
	hub.players["p1"].RoundCorrect = true
	hub.players["p1"].RoundPoints = 900
	hub.players["p1"].RoundElapsedSec = 1.5

	hub.players["p2"].RoundAnswered = true
	hub.players["p2"].RoundCorrect = true
	hub.players["p2"].RoundPoints = 700
	hub.players["p2"].RoundElapsedSec = 4.5

	hub.players["p3"].RoundAnswered = true
	hub.players["p3"].RoundCorrect = false
	hub.players["p3"].RoundPoints = 0
	hub.players["p3"].RoundElapsedSec = 2.0

	// p4 did not answer at all (ranked behind p3 who answered wrong).
	hub.players["p4"].RoundAnswered = false
	hub.players["p4"].RoundPoints = 0

	hub.endRoundLocked()

	if !hub.isCardBreakActiveLocked() {
		t.Fatalf("expected card break active after round 1 of 2")
	}
	if hub.players["p1"].PendingRoll != nil || hub.players["p2"].PendingRoll != nil {
		t.Fatalf("top 50%% should not receive rolls")
	}
	if hub.players["p3"].PendingRoll == nil || hub.players["p4"].PendingRoll == nil {
		t.Fatalf("bottom 50%% (p3, p4) should receive rolls")
	}
	if hub.players["p3"].RollResolved || hub.players["p4"].RollResolved {
		t.Fatalf("rolling players must start with RollResolved=false")
	}
	if !hub.players["p1"].RollResolved || !hub.players["p2"].RollResolved {
		t.Fatalf("non-rolling players must have RollResolved=true")
	}
	if len(hub.roundCardEvents) != 2 {
		t.Fatalf("expected 2 roll events, got %d", len(hub.roundCardEvents))
	}

	// Advance to final round (round 2 of 2) and finish it -> must skip card break.
	hub.startRoundLocked()
	hub.endRoundLocked()
	if hub.isCardBreakActiveLocked() {
		t.Fatalf("final round must skip card break")
	}
	for _, p := range hub.players {
		if p.PendingRoll != nil {
			t.Fatalf("no pending rolls allowed after final round, got %+v", p.PendingRoll)
		}
	}
	hub.mu.Unlock()

	// Odd count (5 players) -> floor(5/2) = 2 rollers.
	hub5 := makeCardTestHub(2, []string{"A", "B", "C", "D", "E"})
	hub5.mu.Lock()
	hub5.startRoundLocked()
	for idx, pid := range hub5.playerOrder {
		hub5.players[pid].RoundAnswered = true
		hub5.players[pid].RoundPoints = (idx + 1) * 100
	}
	hub5.endRoundLocked()
	rollers := 0
	for _, p := range hub5.players {
		if p.PendingRoll != nil {
			rollers++
		}
	}
	hub5.mu.Unlock()
	if rollers != 2 {
		t.Fatalf("expected floor(5/2)=2 rollers, got %d", rollers)
	}

	// 1 player solo testing -> 1 self-buff-only roll.
	hub1 := makeCardTestHub(2, []string{"Solo"})
	hub1.mu.Lock()
	hub1.startRoundLocked()
	hub1.endRoundLocked()
	roll1 := hub1.players["p1"].PendingRoll
	hub1.mu.Unlock()
	if roll1 == nil || roll1.TargetType != cards.TargetSelf {
		t.Fatalf("expected 1 self-buff roll for solo player, got %+v", roll1)
	}
}

func TestCardHandLimitSwapDiscardAndAutoCollect(t *testing.T) {
	hub := makeCardTestHub(3, []string{"Alice", "Bob"})
	c1 := &Client{hub: hub, role: RolePlayer, playerID: "p1"}

	hub.mu.Lock()
	hub.startRoundLocked()
	hub.players["p1"].Hand = []cards.Card{
		{InstanceID: "h1", ID: cards.IDDoublePoints, Name: "Double Points", Category: cards.CategoryBuff, TargetType: cards.TargetSelf},
		{InstanceID: "h2", ID: cards.IDRemoveTwo, Name: "50/50 Cut", Category: cards.CategoryBuff, TargetType: cards.TargetSelf},
	}
	hub.players["p2"].RoundPoints = 900
	hub.players["p1"].RoundPoints = 0
	hub.endRoundLocked()
	hub.mu.Unlock()

	// Keep when < 3
	hub.handleResolveRoll(c1, "keep", "")
	hub.mu.Lock()
	if len(hub.players["p1"].Hand) != 3 || !hub.players["p1"].RollResolved || hub.players["p1"].PendingRoll != nil {
		t.Fatalf("expected keep to grow hand to 3 and resolve roll, got hand=%d resolved=%v", len(hub.players["p1"].Hand), hub.players["p1"].RollResolved)
	}

	// Simulate another pending roll while at 3/3: keep must be rejected, swap must replace.
	rolled := cards.Card{InstanceID: "r-swap", ID: cards.IDHalfPoints, Name: "Half Points", Category: cards.CategoryDebuff, TargetType: cards.TargetOpponent}
	hub.players["p1"].PendingRoll = &rolled
	hub.players["p1"].RollResolved = false
	hub.mu.Unlock()

	hub.handleResolveRoll(c1, "keep", "")
	hub.mu.Lock()
	if hub.players["p1"].RollResolved || len(hub.players["p1"].Hand) != 3 {
		t.Fatalf("keep at 3/3 must not resolve roll or exceed 3")
	}
	hub.mu.Unlock()

	hub.handleResolveRoll(c1, "swap", "h2")
	hub.mu.Lock()
	if !hub.players["p1"].RollResolved || len(hub.players["p1"].Hand) != 3 || hub.players["p1"].Hand[1].InstanceID != "r-swap" {
		t.Fatalf("expected swap to replace h2 with r-swap, got %+v", hub.players["p1"].Hand)
	}

	// Simulate another pending roll at 3/3 and discard it.
	rolled2 := cards.Card{InstanceID: "r-disc", ID: cards.IDScramble, Name: "Word Scramble", Category: cards.CategoryDebuff, TargetType: cards.TargetOpponent}
	hub.players["p1"].PendingRoll = &rolled2
	hub.players["p1"].RollResolved = false
	hub.mu.Unlock()

	hub.handleResolveRoll(c1, "discard", "")
	hub.mu.Lock()
	if !hub.players["p1"].RollResolved || hub.players["p1"].PendingRoll != nil || len(hub.players["p1"].Hand) != 3 {
		t.Fatalf("expected discard to clear pending roll and keep hand at 3")
	}

	// Test auto-collect on round advance when hand < 3.
	hub.players["p1"].Hand = hub.players["p1"].Hand[:1]
	rolled3 := cards.Card{InstanceID: "r-auto", ID: cards.IDDoublePoints, Name: "Double Points", Category: cards.CategoryBuff, TargetType: cards.TargetSelf}
	hub.players["p1"].PendingRoll = &rolled3
	hub.players["p1"].RollResolved = false
	hub.startRoundLocked()
	if len(hub.players["p1"].Hand) != 2 || hub.players["p1"].Hand[1].InstanceID != "r-auto" || !hub.players["p1"].RollResolved {
		t.Fatalf("expected pending roll to auto-collect when advancing with <3 cards, got %+v", hub.players["p1"].Hand)
	}
	hub.mu.Unlock()
}

func TestCardEffectsAndStacking(t *testing.T) {
	hub := makeCardTestHub(3, []string{"Alice", "Bob", "Carol"})
	c1 := &Client{hub: hub, role: RolePlayer, playerID: "p1", send: make(chan []byte, 16)}
	c2 := &Client{hub: hub, role: RolePlayer, playerID: "p2", send: make(chan []byte, 16)}
	c3 := &Client{hub: hub, role: RolePlayer, playerID: "p3", send: make(chan []byte, 16)}

	hub.mu.Lock()
	hub.startRoundLocked()
	hub.players["p1"].RoundPoints = 900
	hub.players["p2"].RoundPoints = 900
	hub.players["p3"].RoundPoints = 900
	hub.endRoundLocked()

	// Alice plays Double on self, Bob plays Half on Alice, Carol plays Half on Alice -> net 2 * 0.5 * 0.5 = 0.5x.
	hub.players["p1"].Hand = []cards.Card{{InstanceID: "c-dbl", ID: cards.IDDoublePoints, Name: "Double Points", Icon: cards.IconDoublePoints, Category: cards.CategoryBuff, TargetType: cards.TargetSelf}}
	hub.players["p2"].Hand = []cards.Card{{InstanceID: "c-h1", ID: cards.IDHalfPoints, Name: "Half Points", Icon: cards.IconHalfPoints, Category: cards.CategoryDebuff, TargetType: cards.TargetOpponent}}
	hub.players["p3"].Hand = []cards.Card{{InstanceID: "c-h2", ID: cards.IDHalfPoints, Name: "Half Points", Icon: cards.IconHalfPoints, Category: cards.CategoryDebuff, TargetType: cards.TargetOpponent}}
	hub.players["p1"].RollResolved = true
	hub.players["p2"].RollResolved = true
	hub.players["p3"].RollResolved = true
	hub.players["p1"].PendingRoll = nil
	hub.players["p2"].PendingRoll = nil
	hub.players["p3"].PendingRoll = nil
	hub.mu.Unlock()

	hub.handlePlayCard(c1, "c-dbl", "")
	hub.handlePlayCard(c2, "c-h1", "p1")
	hub.handlePlayCard(c3, "c-h2", "p1") // all 3 ready -> auto-starts round 2!

	hub.mu.Lock()
	if hub.phase != PhasePlaying || hub.roundNumber != 2 {
		t.Fatalf("expected all players playing cards to advance to round 2 PLAYING, got phase=%s round=%d", hub.phase, hub.roundNumber)
	}
	if hub.players["p1"].ActiveEffects.Multiplier != 0.5 {
		t.Fatalf("expected stacked multiplier 2 * 0.5 * 0.5 = 0.5, got %v", hub.players["p1"].ActiveEffects.Multiplier)
	}
	correctIdx := hub.correctIndex
	hub.mu.Unlock()

	hub.handleSubmitAnswer(c1, 2, correctIdx)
	hub.mu.Lock()
	if !hub.players["p1"].RoundCorrect || hub.players["p1"].RoundPoints < 450 || hub.players["p1"].RoundPoints > 505 {
		t.Fatalf("expected ~500 pts (0.5x of ~1000) for Alice, got %d", hub.players["p1"].RoundPoints)
	}
	hub.mu.Unlock()

	// Now test 50/50 + Scramble + Button Shuffle for round 3.
	hub.mu.Lock()
	hub.endRoundLocked()
	hub.players["p1"].Hand = []cards.Card{{InstanceID: "c-50", ID: cards.IDRemoveTwo, Name: "50/50 Cut", Icon: cards.IconRemoveTwo, Category: cards.CategoryBuff, TargetType: cards.TargetSelf}}
	hub.players["p2"].Hand = []cards.Card{{InstanceID: "c-scr", ID: cards.IDScramble, Name: "Word Scramble", Icon: cards.IconScramble, Category: cards.CategoryDebuff, TargetType: cards.TargetOpponent}}
	hub.players["p3"].Hand = []cards.Card{{InstanceID: "c-shf", ID: cards.IDButtonShuffle, Name: "Button Chaos", Icon: cards.IconButtonShuffle, Category: cards.CategoryDebuff, TargetType: cards.TargetOpponent}}
	hub.players["p1"].RollResolved = true
	hub.players["p2"].RollResolved = true
	hub.players["p3"].RollResolved = true
	hub.players["p1"].PendingRoll = nil
	hub.players["p2"].PendingRoll = nil
	hub.players["p3"].PendingRoll = nil
	hub.mu.Unlock()

	hub.handlePlayCard(c1, "c-50", "")
	hub.handlePlayCard(c2, "c-scr", "p1")
	hub.handlePlayCard(c3, "c-shf", "p1")

	hub.mu.Lock()
	if hub.roundNumber != 3 || hub.phase != PhasePlaying {
		t.Fatalf("expected round 3 PLAYING, got phase=%s round=%d", hub.phase, hub.roundNumber)
	}
	eff := hub.players["p1"].ActiveEffects
	correctIdx3 := hub.correctIndex
	if len(eff.EliminatedIndices) != 2 {
		t.Fatalf("expected 2 eliminated indices, got %v", eff.EliminatedIndices)
	}
	for _, idx := range eff.EliminatedIndices {
		if idx == correctIdx3 {
			t.Fatalf("50/50 must never eliminate correctIndex %d", correctIdx3)
		}
	}
	if !eff.Scramble || !eff.HideLetters || len(eff.DisplayOrder) != 4 || len(eff.ScrambledChoices) != 4 {
		t.Fatalf("expected scramble active with display order and scrambled choices, got %+v", eff)
	}
	if !eff.ButtonShuffle {
		t.Fatalf("expected ButtonShuffle active on p1")
	}

	// Verify state serialized for p1 gets scrambled choices while p2 gets normal choices.
	var p1State, p2State StateMsg
	_ = json.Unmarshal(hub.marshalStateLocked(c1), &p1State)
	_ = json.Unmarshal(hub.marshalStateLocked(c2), &p2State)
	hub.mu.Unlock()

	if p1State.RoundData.Choices[correctIdx3] == p2State.RoundData.Choices[correctIdx3] {
		t.Fatalf("expected p1's choice text to be scrambled vs p2's normal text (%q)", p2State.RoundData.Choices[correctIdx3])
	}
	if p1State.Me.ActiveEffects == nil || p1State.Me.ActiveEffects.ButtonShuffleMs != cards.ButtonShuffleIntervalMs {
		t.Fatalf("expected ButtonShuffleMs=%d on p1 state", cards.ButtonShuffleIntervalMs)
	}

	// Submitting an eliminated option must be rejected.
	elimChoice := eff.EliminatedIndices[0]
	hub.handleSubmitAnswer(c1, 3, elimChoice)
	hub.mu.Lock()
	if hub.players["p1"].RoundAnswered {
		t.Fatalf("expected submission to eliminated index %d to be ignored", elimChoice)
	}
	hub.mu.Unlock()
}

func TestCardModeWebSocketFlow(t *testing.T) {
	hub := makeCardTestHub(2, nil)
	srv := newWSTestServer(hub)
	defer srv.Close()

	wsBase := "ws" + strings.TrimPrefix(srv.URL, "http")
	hostConn, _, err := websocket.DefaultDialer.Dial(wsBase+"/ws?role=host", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer hostConn.Close()
	_ = readWSState(t, hostConn, PhaseLobby)

	p1Conn, _, err := websocket.DefaultDialer.Dial(wsBase+"/ws?role=player", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer p1Conn.Close()
	if err := p1Conn.WriteJSON(InboundMsg{Type: "JOIN", PlayerID: "p1", Name: "Alice"}); err != nil {
		t.Fatal(err)
	}
	_ = readWSState(t, p1Conn, PhaseLobby)

	p2Conn, _, err := websocket.DefaultDialer.Dial(wsBase+"/ws?role=player", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer p2Conn.Close()
	if err := p2Conn.WriteJSON(InboundMsg{Type: "JOIN", PlayerID: "p2", Name: "Bob"}); err != nil {
		t.Fatal(err)
	}
	_ = readWSState(t, p2Conn, PhaseLobby)

	// Host enables Power Cards mode and starts 2-round game.
	if err := hostConn.WriteJSON(InboundMsg{Type: "SET_CARDS_MODE", CardsEnabled: boolPtr(true)}); err != nil {
		t.Fatal(err)
	}
	lobbyCards := readWSStateMatching(t, hostConn, func(st StateMsg) bool {
		return st.Phase == PhaseLobby && st.CardsEnabled
	})
	if !lobbyCards.CardsEnabled {
		t.Fatalf("expected cards_enabled=true")
	}

	if err := hostConn.WriteJSON(InboundMsg{
		Type:         "START_GAME",
		PlaylistID:   "cards-pack",
		Mode:         ModeTitle,
		Shuffle:      false,
		SongCount:    2,
		CardsEnabled: boolPtr(true),
	}); err != nil {
		t.Fatal(err)
	}

	p1Play1 := readWSState(t, p1Conn, PhasePlaying)
	_ = readWSState(t, p2Conn, PhasePlaying)

	// Alice answers correctly, Bob answers wrong -> Bob is bottom 50% and rolls!
	var aliceIdx, bobIdx int
	for i, ch := range p1Play1.RoundData.Choices {
		if ch == "Song A" {
			aliceIdx = i
		} else {
			bobIdx = i
		}
	}
	if err := p1Conn.WriteJSON(InboundMsg{Type: "SUBMIT_ANSWER", Round: 1, ChoiceIndex: aliceIdx}); err != nil {
		t.Fatal(err)
	}
	if err := p2Conn.WriteJSON(InboundMsg{Type: "SUBMIT_ANSWER", Round: 1, ChoiceIndex: bobIdx}); err != nil {
		t.Fatal(err)
	}

	hostRev1 := readWSState(t, hostConn, PhaseReveal)
	if !hostRev1.CardBreakActive || hostRev1.AutoNextRemainingMs < 20000 {
		t.Fatalf("expected active card break with >=25s countdown, got active=%v remMs=%d", hostRev1.CardBreakActive, hostRev1.AutoNextRemainingMs)
	}

	p2Rev1 := readWSStateMatching(t, p2Conn, func(st StateMsg) bool {
		return st.Phase == PhaseReveal && st.Me != nil && st.Me.PendingRoll != nil
	})
	rolledCard := p2Rev1.Me.PendingRoll

	// Bob collects rolled card.
	if err := p2Conn.WriteJSON(InboundMsg{Type: "RESOLVE_ROLL", Action: "keep"}); err != nil {
		t.Fatal(err)
	}
	p2AfterKeep := readWSStateMatching(t, p2Conn, func(st StateMsg) bool {
		return st.Phase == PhaseReveal && st.Me != nil && st.Me.RollResolved && len(st.Me.Hand) == 1
	})

	// Bob plays his card (on self if buff, or on p1 if debuff).
	targetID := ""
	if rolledCard.TargetType == cards.TargetOpponent {
		targetID = "p1"
	}
	if err := p2Conn.WriteJSON(InboundMsg{
		Type:           "PLAY_CARD",
		CardInstanceID: p2AfterKeep.Me.Hand[0].InstanceID,
		TargetPlayerID: targetID,
	}); err != nil {
		t.Fatal(err)
	}

	// Alice marks ready -> both ready -> automatically transitions to Round 2 PLAYING!
	if err := p1Conn.WriteJSON(InboundMsg{Type: "CARD_READY"}); err != nil {
		t.Fatal(err)
	}
	p1Play2 := readWSStateMatching(t, p1Conn, func(st StateMsg) bool {
		return st.Phase == PhasePlaying && st.Round == 2
	})
	p2Play2 := readWSStateMatching(t, p2Conn, func(st StateMsg) bool {
		return st.Phase == PhasePlaying && st.Round == 2
	})

	if rolledCard.ID == cards.IDBlitzRound {
		if !p1Play2.BlitzRound {
			t.Fatalf("expected BlitzRound=true in round 2 after Bob played %s", rolledCard.ID)
		}
	} else if rolledCard.ID == cards.IDSlideToAnswer {
		if !p1Play2.SlideRound {
			t.Fatalf("expected SlideRound=true in round 2 after Bob played %s", rolledCard.ID)
		}
	} else if rolledCard.ID == cards.IDMoneybags {
		if !p1Play2.MoneybagsRound {
			t.Fatalf("expected MoneybagsRound=true in round 2 after Bob played %s", rolledCard.ID)
		}
	} else if rolledCard.Category == cards.CategoryDebuff && p1Play2.Me.ActiveEffects == nil {
		t.Fatalf("expected Alice to have active debuff in round 2 from Bob's %s", rolledCard.ID)
	}
	if rolledCard.Category == cards.CategoryBuff && rolledCard.TargetType != cards.TargetAll && p2Play2.Me.ActiveEffects == nil {
		t.Fatalf("expected Bob to have active buff in round 2 from his %s", rolledCard.ID)
	}

	// Complete Round 2 -> final round must NOT activate card break!
	if err := hostConn.WriteJSON(InboundMsg{Type: "REVEAL_NOW"}); err != nil {
		t.Fatal(err)
	}
	finalRev := readWSStateMatching(t, hostConn, func(st StateMsg) bool {
		return st.Phase == PhaseReveal && st.Round == 2
	})
	if finalRev.CardBreakActive {
		t.Fatalf("expected CardBreakActive=false after final round")
	}

	// Advance to FINISHED
	if err := hostConn.WriteJSON(InboundMsg{Type: "NEXT_ROUND"}); err != nil {
		t.Fatal(err)
	}
	fin := readWSState(t, hostConn, PhaseFinished)
	if fin.Phase != PhaseFinished {
		t.Fatalf("expected FINISHED, got %s", fin.Phase)
	}
}

func mustCardByID(t *testing.T, instanceID, cardID string) cards.Card {
	t.Helper()
	c, ok := cards.ByID(cardID)
	if !ok {
		t.Fatalf("unknown card ID %q", cardID)
	}
	c.InstanceID = instanceID
	return c
}

func TestShieldBlocksAndCleansesDebuffs(t *testing.T) {
	hub := makeCardTestHub(4, []string{"Alice", "Bob", "Carol"})
	c1 := &Client{hub: hub, role: RolePlayer, playerID: "p1", send: make(chan []byte, 16)}
	c2 := &Client{hub: hub, role: RolePlayer, playerID: "p2", send: make(chan []byte, 16)}
	c3 := &Client{hub: hub, role: RolePlayer, playerID: "p3", send: make(chan []byte, 16)}

	// Proactive Shield: Alice plays Shield first, then Bob hits Alice with Half Points -> blocked!
	hub.mu.Lock()
	hub.startRoundLocked()
	hub.players["p1"].RoundPoints = 900
	hub.players["p2"].RoundPoints = 800
	hub.players["p3"].RoundPoints = 700
	hub.endRoundLocked()
	hub.players["p1"].Hand = []cards.Card{mustCardByID(t, "s1", cards.IDShield)}
	hub.players["p2"].Hand = []cards.Card{mustCardByID(t, "h1", cards.IDHalfPoints)}
	hub.players["p1"].RollResolved = true
	hub.players["p2"].RollResolved = true
	hub.players["p3"].RollResolved = true
	hub.players["p1"].PendingRoll = nil
	hub.players["p2"].PendingRoll = nil
	hub.players["p3"].PendingRoll = nil
	hub.mu.Unlock()

	hub.handlePlayCard(c1, "s1", "")
	hub.handlePlayCard(c2, "h1", "p1")
	hub.handleCardReady(c3)

	hub.mu.Lock()
	if hub.players["p1"].ActiveEffects.HalfCount != 0 || hub.players["p1"].ActiveEffects.Multiplier != 1.0 {
		t.Fatalf("expected Shield to block Half Points, got %+v", hub.players["p1"].ActiveEffects)
	}
	if !hub.players["p1"].ActiveEffects.Shield {
		t.Fatalf("expected Shield flag active on p1")
	}
	hub.mu.Unlock()

	// Reactive Shield: Bob & Carol stack debuffs + Alice already had Double Points, then Alice plays Shield -> clears debuffs, keeps Double Points.
	hub.mu.Lock()
	hub.endRoundLocked()
	hub.players["p1"].Hand = []cards.Card{mustCardByID(t, "s2", cards.IDShield)}
	hub.players["p2"].Hand = []cards.Card{mustCardByID(t, "lk", cards.IDLockout)}
	hub.players["p3"].Hand = []cards.Card{mustCardByID(t, "up", cards.IDUpsideDown)}
	cards.ApplyEffect(&hub.players["p1"].NextRoundEffects, mustCardByID(t, "d0", cards.IDDoublePoints), "p1", "Alice")
	hub.players["p1"].RollResolved = true
	hub.players["p2"].RollResolved = true
	hub.players["p3"].RollResolved = true
	hub.players["p1"].PendingRoll = nil
	hub.players["p2"].PendingRoll = nil
	hub.players["p3"].PendingRoll = nil
	hub.mu.Unlock()

	hub.handlePlayCard(c2, "lk", "p1")
	hub.handlePlayCard(c3, "up", "p1")
	hub.handlePlayCard(c1, "s2", "")

	hub.mu.Lock()
	eff := hub.players["p1"].ActiveEffects
	if eff.Lockout || eff.UpsideDown || eff.DoubleCount != 1 || eff.Multiplier != 2.0 || !eff.Shield {
		t.Fatalf("expected Shield to clear debuffs while preserving Double Points, got %+v", eff)
	}
	hub.mu.Unlock()
}

func TestReflectSecretTrapAndBounce(t *testing.T) {
	hub := makeCardTestHub(4, []string{"Alice", "Bob", "Carol"})
	c1 := &Client{hub: hub, role: RolePlayer, playerID: "p1", send: make(chan []byte, 16)}
	c2 := &Client{hub: hub, role: RolePlayer, playerID: "p2", send: make(chan []byte, 16)}
	c3 := &Client{hub: hub, role: RolePlayer, playerID: "p3", send: make(chan []byte, 16)}

	// Proactive secret trap: Alice plays Reverse; must stay hidden from leaderboard/events and visible on Alice's Me state.
	hub.mu.Lock()
	hub.startRoundLocked()
	hub.players["p1"].RoundPoints = 900
	hub.players["p2"].RoundPoints = 800
	hub.players["p3"].RoundPoints = 700
	hub.endRoundLocked()
	hub.players["p1"].Hand = []cards.Card{mustCardByID(t, "r1", cards.IDReflect)}
	hub.players["p2"].Hand = []cards.Card{mustCardByID(t, "lk1", cards.IDLockout)}
	hub.players["p3"].Hand = []cards.Card{mustCardByID(t, "sh1", cards.IDShield)}
	hub.players["p1"].RollResolved = true
	hub.players["p2"].RollResolved = true
	hub.players["p3"].RollResolved = true
	hub.players["p1"].PendingRoll = nil
	hub.players["p2"].PendingRoll = nil
	hub.players["p3"].PendingRoll = nil
	initialEventCount := len(hub.roundCardEvents)
	hub.mu.Unlock()

	hub.handlePlayCard(c1, "r1", "")

	hub.mu.Lock()
	if len(hub.roundCardEvents) != initialEventCount {
		t.Fatalf("expected Reverse trap to add no public card event before trigger, got %+v", hub.roundCardEvents)
	}
	var p1State, p2State StateMsg
	_ = json.Unmarshal(hub.marshalStateLocked(c1), &p1State)
	_ = json.Unmarshal(hub.marshalStateLocked(c2), &p2State)
	if p1State.Me.IncomingEffects == nil || !p1State.Me.IncomingEffects.Reflect {
		t.Fatalf("expected Alice to see her own armed Reverse in IncomingEffects")
	}
	for _, entry := range p2State.Players {
		if entry.PlayerID == "p1" && len(entry.IncomingEffectIcons) > 0 {
			t.Fatalf("expected Alice's Reverse to remain hidden on public leaderboard, got %v", entry.IncomingEffectIcons)
		}
	}
	hub.mu.Unlock()

	// Carol arms Shield, then Bob hits Alice with Lockout -> bounces onto Bob!
	hub.handlePlayCard(c3, "sh1", "")
	hub.handlePlayCard(c2, "lk1", "p1")

	hub.mu.Lock()
	if hub.players["p1"].ActiveEffects.Lockout {
		t.Fatalf("Alice must not be locked out when Reverse bounced it")
	}
	if !hub.players["p2"].ActiveEffects.Lockout {
		t.Fatalf("expected Bob to receive his own Lockout via Reverse")
	}
	hub.mu.Unlock()

	// Reactive Reverse + Shield block: Carol plays Upside Down on Bob, then Bob plays Reverse -> bounced Upside Down is blocked by Carol's Shield (no infinite loop).
	hub.mu.Lock()
	hub.endRoundLocked()
	hub.players["p1"].Hand = nil
	hub.players["p2"].Hand = []cards.Card{mustCardByID(t, "r2", cards.IDReflect)}
	hub.players["p3"].Hand = []cards.Card{mustCardByID(t, "up2", cards.IDUpsideDown)}
	cards.ApplyEffect(&hub.players["p3"].NextRoundEffects, mustCardByID(t, "sh2", cards.IDShield), "p3", "Carol")
	hub.players["p1"].RollResolved = true
	hub.players["p2"].RollResolved = true
	hub.players["p3"].RollResolved = true
	hub.players["p1"].PendingRoll = nil
	hub.players["p2"].PendingRoll = nil
	hub.players["p3"].PendingRoll = nil
	hub.mu.Unlock()

	hub.handlePlayCard(c3, "up2", "p2")
	hub.handlePlayCard(c2, "r2", "")
	hub.handleCardReady(c1)

	hub.mu.Lock()
	if hub.players["p2"].ActiveEffects.UpsideDown {
		t.Fatalf("expected Bob's reactive Reverse to clear Upside Down")
	}
	if hub.players["p3"].ActiveEffects.UpsideDown {
		t.Fatalf("expected Carol's Shield to block reflected Upside Down")
	}
	hub.mu.Unlock()
}

func TestTimeFreezeScoringAndTimeout(t *testing.T) {
	hub := makeCardTestHub(4, []string{"Alice", "Bob"})
	c1 := &Client{hub: hub, role: RolePlayer, playerID: "p1", send: make(chan []byte, 16)}
	c2 := &Client{hub: hub, role: RolePlayer, playerID: "p2", send: make(chan []byte, 16)}

	hub.mu.Lock()
	hub.startRoundLocked()
	hub.players["p1"].RoundPoints = 500
	hub.players["p2"].RoundPoints = 900
	hub.endRoundLocked()
	hub.players["p1"].Hand = []cards.Card{
		mustCardByID(t, "tf1", cards.IDTimeFreeze),
		mustCardByID(t, "d1", cards.IDDoublePoints),
	}
	hub.players["p1"].RollResolved = true
	hub.players["p2"].RollResolved = true
	hub.players["p1"].PendingRoll = nil
	hub.players["p2"].PendingRoll = nil
	hub.mu.Unlock()

	// Round 2: Alice has Time Freeze, answers at 3.5s -> 1000 pts!
	hub.handlePlayCard(c1, "tf1", "")
	hub.handleCardReady(c2)

	hub.mu.Lock()
	correctIdx2 := hub.correctIndex
	hub.roundStartedAt = time.Now().Add(-3500 * time.Millisecond)
	hub.mu.Unlock()

	hub.handleSubmitAnswer(c1, 2, correctIdx2)
	hub.mu.Lock()
	if !hub.players["p1"].RoundCorrect || hub.players["p1"].RoundPoints != 1000 {
		t.Fatalf("expected 1000 pts during 5s Time Freeze at 3.5s, got %d", hub.players["p1"].RoundPoints)
	}
	if hub.players["p1"].RoundElapsedSec < 3.4 {
		t.Fatalf("expected real elapsed time ~3.5s preserved, got %v", hub.players["p1"].RoundElapsedSec)
	}
	hub.mu.Unlock()

	// Round 3: Time Freeze + Double Points at 7.0s -> effective 2.0s -> ~867 base * 2 = ~1734 pts.
	hub.mu.Lock()
	hub.endRoundLocked()
	cards.ApplyEffect(&hub.players["p1"].NextRoundEffects, mustCardByID(t, "tf2", cards.IDTimeFreeze), "p1", "Alice")
	hub.players["p1"].RollResolved = true
	hub.players["p2"].RollResolved = true
	hub.players["p1"].PendingRoll = nil
	hub.players["p2"].PendingRoll = nil
	hub.mu.Unlock()

	hub.handlePlayCard(c1, "d1", "")
	hub.handleCardReady(c2)

	hub.mu.Lock()
	correctIdx3 := hub.correctIndex
	hub.roundStartedAt = time.Now().Add(-7000 * time.Millisecond)
	hub.mu.Unlock()

	hub.handleSubmitAnswer(c1, 3, correctIdx3)
	hub.mu.Lock()
	if !hub.players["p1"].RoundCorrect || hub.players["p1"].RoundPoints < 1720 || hub.players["p1"].RoundPoints > 1740 {
		t.Fatalf("expected ~1734 pts (2x of ~867) at 7s with Time Freeze, got %d", hub.players["p1"].RoundPoints)
	}
	hub.mu.Unlock()

	// Round 4: Past 15.0s must still expire even with Time Freeze.
	hub.mu.Lock()
	hub.endRoundLocked()
	cards.ApplyEffect(&hub.players["p1"].NextRoundEffects, mustCardByID(t, "tf3", cards.IDTimeFreeze), "p1", "Alice")
	hub.players["p1"].RollResolved = true
	hub.players["p2"].RollResolved = true
	hub.players["p1"].PendingRoll = nil
	hub.players["p2"].PendingRoll = nil
	hub.mu.Unlock()

	hub.handleCardReady(c1)
	hub.handleCardReady(c2)

	hub.mu.Lock()
	correctIdx4 := hub.correctIndex
	hub.roundStartedAt = time.Now().Add(-15200 * time.Millisecond)
	hub.mu.Unlock()

	hub.handleSubmitAnswer(c1, 4, correctIdx4)
	hub.mu.Lock()
	if hub.players["p1"].RoundAnswered || hub.phase != PhaseReveal {
		t.Fatalf("expected answer after 15s with Time Freeze to time out into REVEAL, answered=%v phase=%s", hub.players["p1"].RoundAnswered, hub.phase)
	}
	hub.mu.Unlock()
}

func TestLockoutAndUpsideDownEnforcement(t *testing.T) {
	hub := makeCardTestHub(3, []string{"Alice", "Bob"})
	c1 := &Client{hub: hub, role: RolePlayer, playerID: "p1", send: make(chan []byte, 16)}
	c2 := &Client{hub: hub, role: RolePlayer, playerID: "p2", send: make(chan []byte, 16)}

	hub.mu.Lock()
	hub.startRoundLocked()
	hub.players["p1"].RoundPoints = 900
	hub.players["p2"].RoundPoints = 500
	hub.endRoundLocked()
	hub.players["p2"].Hand = []cards.Card{mustCardByID(t, "lk1", cards.IDLockout)}
	cards.ApplyEffect(&hub.players["p1"].NextRoundEffects, mustCardByID(t, "up1", cards.IDUpsideDown), "p2", "Bob")
	hub.players["p1"].RollResolved = true
	hub.players["p2"].RollResolved = true
	hub.players["p1"].PendingRoll = nil
	hub.players["p2"].PendingRoll = nil
	hub.mu.Unlock()

	hub.handlePlayCard(c2, "lk1", "p1")
	hub.handleCardReady(c1)

	hub.mu.Lock()
	var p1State StateMsg
	_ = json.Unmarshal(hub.marshalStateLocked(c1), &p1State)
	correctIdx := hub.correctIndex
	hub.roundStartedAt = time.Now().Add(-2 * time.Second)
	hub.mu.Unlock()

	if p1State.Me.ActiveEffects == nil || !p1State.Me.ActiveEffects.Lockout || p1State.Me.ActiveEffects.LockoutMs != cards.LockoutDurationMs || !p1State.Me.ActiveEffects.UpsideDown {
		t.Fatalf("expected Lockout (4000ms) & UpsideDown in marshaled StateMsg, got %+v", p1State.Me.ActiveEffects)
	}

	// Early answer at 2s must be rejected by Lockout.
	hub.handleSubmitAnswer(c1, 2, correctIdx)
	hub.mu.Lock()
	if hub.players["p1"].RoundAnswered {
		t.Fatalf("expected answer at 2s to be rejected during 4s Lockout")
	}
	hub.roundStartedAt = time.Now().Add(-4500 * time.Millisecond)
	hub.mu.Unlock()

	// Answer at 4.5s must succeed.
	hub.handleSubmitAnswer(c1, 2, correctIdx)
	hub.mu.Lock()
	if !hub.players["p1"].RoundAnswered || !hub.players["p1"].RoundCorrect {
		t.Fatalf("expected answer at 4.5s to succeed after Lockout")
	}
	if !containsIcon(cards.EffectIcons(hub.players["p1"].ActiveEffects), cards.IconUpsideDown) {
		t.Fatalf("expected Upside Down icon in ActiveEffects")
	}
	hub.mu.Unlock()
}

func containsIcon(icons []string, target string) bool {
	for _, icon := range icons {
		if icon == target {
			return true
		}
	}
	return false
}

func wrongChoiceIndex(correctIdx int) int {
	for i := 0; i < 4; i++ {
		if i != correctIdx {
			return i
		}
	}
	return 0
}

func secondWrongChoiceIndex(correctIdx, firstWrong int) int {
	for i := 0; i < 4; i++ {
		if i != correctIdx && i != firstWrong {
			return i
		}
	}
	return 0
}

func TestSecondChanceRetryAndLockout(t *testing.T) {
	hub := makeCardTestHub(3, []string{"Alice", "Bob"})
	c1 := &Client{hub: hub, role: RolePlayer, playerID: "p1", send: make(chan []byte, 16)}
	c2 := &Client{hub: hub, role: RolePlayer, playerID: "p2", send: make(chan []byte, 16)}

	hub.mu.Lock()
	hub.startRoundLocked()
	hub.players["p1"].RoundPoints = 400
	hub.players["p2"].RoundPoints = 900
	hub.endRoundLocked()
	hub.players["p1"].Hand = []cards.Card{
		mustCardByID(t, "sc1", cards.IDSecondChance),
		mustCardByID(t, "sc2", cards.IDSecondChance),
	}
	hub.players["p1"].RollResolved = true
	hub.players["p2"].RollResolved = true
	hub.players["p1"].PendingRoll = nil
	hub.players["p2"].PendingRoll = nil
	hub.mu.Unlock()

	hub.handlePlayCard(c1, "sc1", "")
	hub.handleCardReady(c2)

	hub.mu.Lock()
	correctIdx := hub.correctIndex
	wrong1 := wrongChoiceIndex(correctIdx)
	wrong2 := secondWrongChoiceIndex(correctIdx, wrong1)
	hub.mu.Unlock()

	// First wrong answer uses Second Chance and sends RetryAllowed=true without ending round.
	hub.handleSubmitAnswer(c1, 2, wrong1)
	var retryMsg AnswerResultMsg
	select {
	case raw := <-c1.send:
		_ = json.Unmarshal(raw, &retryMsg)
	default:
		t.Fatalf("expected AnswerResultMsg on c1.send")
	}
	if !retryMsg.RetryAllowed || retryMsg.Correct || retryMsg.ChoiceIndex != wrong1 {
		t.Fatalf("expected RetryAllowed=true on first wrong answer, got %+v", retryMsg)
	}

	hub.mu.Lock()
	p1 := hub.players["p1"]
	if p1.RoundAnswered || !p1.ActiveEffects.SecondChanceUsed || !cards.HasWrongAttempt(p1.ActiveEffects, wrong1) {
		t.Fatalf("expected RoundAnswered=false, SecondChanceUsed=true, WrongAttempts=[%d], got answered=%v eff=%+v", wrong1, p1.RoundAnswered, p1.ActiveEffects)
	}
	hub.mu.Unlock()

	// Re-submitting the same wrong index must be ignored.
	hub.handleSubmitAnswer(c1, 2, wrong1)
	hub.mu.Lock()
	if hub.players["p1"].RoundAnswered {
		t.Fatalf("expected duplicate wrong index %d to be ignored", wrong1)
	}
	hub.mu.Unlock()

	// Correct second attempt locks in and awards points.
	hub.handleSubmitAnswer(c1, 2, correctIdx)
	hub.mu.Lock()
	if !hub.players["p1"].RoundAnswered || !hub.players["p1"].RoundCorrect || hub.players["p1"].RoundPoints <= 0 {
		t.Fatalf("expected correct retry to award points, got answered=%v correct=%v pts=%d", hub.players["p1"].RoundAnswered, hub.players["p1"].RoundCorrect, hub.players["p1"].RoundPoints)
	}
	hub.mu.Unlock()

	// Round 3: two wrong answers lock out on the second try.
	hub.mu.Lock()
	hub.endRoundLocked()
	hub.players["p1"].RollResolved = true
	hub.players["p2"].RollResolved = true
	hub.players["p1"].PendingRoll = nil
	hub.players["p2"].PendingRoll = nil
	hub.mu.Unlock()

	hub.handlePlayCard(c1, "sc2", "")
	hub.handleCardReady(c2)

	hub.mu.Lock()
	correctIdx3 := hub.correctIndex
	w3a := wrongChoiceIndex(correctIdx3)
	w3b := secondWrongChoiceIndex(correctIdx3, w3a)
	hub.mu.Unlock()

	hub.handleSubmitAnswer(c1, 3, w3a)
	hub.handleSubmitAnswer(c1, 3, w3b)

	hub.mu.Lock()
	if !hub.players["p1"].RoundAnswered || hub.players["p1"].RoundCorrect || hub.players["p1"].RoundPoints != 0 {
		t.Fatalf("expected second wrong answer to lock out with 0 pts, got answered=%v correct=%v pts=%d", hub.players["p1"].RoundAnswered, hub.players["p1"].RoundCorrect, hub.players["p1"].RoundPoints)
	}
	hub.mu.Unlock()
	_ = wrong2
}

func TestHighRollerWinMissTimeoutAndSecondChanceCombo(t *testing.T) {
	hub := makeCardTestHub(4, []string{"Alice", "Bob"})
	c1 := &Client{hub: hub, role: RolePlayer, playerID: "p1", send: make(chan []byte, 32)}
	c2 := &Client{hub: hub, role: RolePlayer, playerID: "p2", send: make(chan []byte, 32)}

	// Round 2: Alice wins High Roller (3x points)
	hub.mu.Lock()
	hub.startRoundLocked()
	hub.players["p1"].RoundPoints = 200
	hub.players["p2"].RoundPoints = 900
	hub.endRoundLocked()
	hub.players["p1"].Hand = []cards.Card{
		mustCardByID(t, "hr1", cards.IDHighRoller),
		mustCardByID(t, "hr2", cards.IDHighRoller),
		mustCardByID(t, "hr3", cards.IDHighRoller),
	}
	hub.players["p1"].RollResolved = true
	hub.players["p2"].RollResolved = true
	hub.players["p1"].PendingRoll = nil
	hub.players["p2"].PendingRoll = nil
	hub.mu.Unlock()

	hub.handlePlayCard(c1, "hr1", "")
	hub.handleCardReady(c2)

	hub.mu.Lock()
	correctIdx2 := hub.correctIndex
	hub.mu.Unlock()
	hub.handleSubmitAnswer(c1, 2, correctIdx2)
	hub.mu.Lock()
	if !hub.players["p1"].RoundCorrect || hub.players["p1"].RoundPoints < 2900 || hub.players["p1"].Score != hub.players["p1"].RoundPoints {
		t.Fatalf("expected ~3000 pts (3x) on High Roller win, got round=%d score=%d", hub.players["p1"].RoundPoints, hub.players["p1"].Score)
	}
	scoreAfterWin := hub.players["p1"].Score

	// Round 3: High Roller + Second Chance -> first wrong guess gives NO -500 penalty; second wrong guess gives -500.
	hub.endRoundLocked()
	cards.ApplyEffect(&hub.players["p1"].NextRoundEffects, mustCardByID(t, "sc1", cards.IDSecondChance), "p1", "Alice")
	hub.players["p1"].RollResolved = true
	hub.players["p2"].RollResolved = true
	hub.players["p1"].PendingRoll = nil
	hub.players["p2"].PendingRoll = nil
	hub.mu.Unlock()

	hub.handlePlayCard(c1, "hr2", "")
	hub.handleCardReady(c2)

	hub.mu.Lock()
	correctIdx3 := hub.correctIndex
	w1 := wrongChoiceIndex(correctIdx3)
	w2 := secondWrongChoiceIndex(correctIdx3, w1)
	hub.mu.Unlock()

	hub.handleSubmitAnswer(c1, 3, w1)
	hub.mu.Lock()
	if hub.players["p1"].Score != scoreAfterWin {
		t.Fatalf("expected no High Roller penalty on first wrong attempt with Second Chance: got %d want %d", hub.players["p1"].Score, scoreAfterWin)
	}
	hub.mu.Unlock()

	hub.handleSubmitAnswer(c1, 3, w2)
	hub.mu.Lock()
	if hub.players["p1"].RoundPoints != -cards.HighRollerPenalty || hub.players["p1"].Score != scoreAfterWin-cards.HighRollerPenalty {
		t.Fatalf("expected -%d penalty on final High Roller miss, got round=%d score=%d", cards.HighRollerPenalty, hub.players["p1"].RoundPoints, hub.players["p1"].Score)
	}
	scoreAfterMiss := hub.players["p1"].Score

	// Round 4: High Roller timeout penalty (can go negative if starting at 0).
	hub.endRoundLocked()
	hub.players["p1"].Score = 0
	hub.players["p1"].RollResolved = true
	hub.players["p2"].RollResolved = true
	hub.players["p1"].PendingRoll = nil
	hub.players["p2"].PendingRoll = nil
	hub.mu.Unlock()

	hub.handlePlayCard(c1, "hr3", "")
	hub.handleCardReady(c2)

	hub.mu.Lock()
	hub.endRoundLocked()
	if hub.players["p1"].RoundPoints != -cards.HighRollerPenalty || hub.players["p1"].Score != -cards.HighRollerPenalty {
		t.Fatalf("expected -%d penalty on High Roller timeout (allowing negative score), got round=%d score=%d", cards.HighRollerPenalty, hub.players["p1"].RoundPoints, hub.players["p1"].Score)
	}
	if len(hub.players["p1"].RoundCardNotes) == 0 {
		t.Fatalf("expected High Roller timeout note in RoundCardNotes")
	}
	hub.mu.Unlock()
	_ = scoreAfterMiss
}

func TestStickyButtonsStateAndDefense(t *testing.T) {
	hub := makeCardTestHub(3, []string{"Alice", "Bob", "Carol"})
	c1 := &Client{hub: hub, role: RolePlayer, playerID: "p1", send: make(chan []byte, 16)}
	c2 := &Client{hub: hub, role: RolePlayer, playerID: "p2", send: make(chan []byte, 16)}
	c3 := &Client{hub: hub, role: RolePlayer, playerID: "p3", send: make(chan []byte, 16)}

	hub.mu.Lock()
	hub.startRoundLocked()
	hub.players["p1"].RoundPoints = 900
	hub.players["p2"].RoundPoints = 500
	hub.players["p3"].RoundPoints = 400
	hub.endRoundLocked()
	hub.players["p2"].Hand = []cards.Card{mustCardByID(t, "st1", cards.IDStickyButtons)}
	hub.players["p3"].Hand = []cards.Card{
		mustCardByID(t, "sh1", cards.IDShield),
		mustCardByID(t, "st2", cards.IDStickyButtons),
	}
	hub.players["p1"].Hand = []cards.Card{mustCardByID(t, "rf1", cards.IDReflect)}
	hub.players["p1"].RollResolved = true
	hub.players["p2"].RollResolved = true
	hub.players["p3"].RollResolved = true
	hub.players["p1"].PendingRoll = nil
	hub.players["p2"].PendingRoll = nil
	hub.players["p3"].PendingRoll = nil
	hub.mu.Unlock()

	// Alice arms Reverse, Carol arms Shield, Bob plays Sticky on Alice -> bounces to Bob!
	hub.handlePlayCard(c1, "rf1", "")
	hub.handlePlayCard(c3, "sh1", "")
	hub.handlePlayCard(c2, "st1", "p1")

	hub.mu.Lock()
	var p2State StateMsg
	_ = json.Unmarshal(hub.marshalStateLocked(c2), &p2State)
	if hub.players["p1"].ActiveEffects.StickyButtons {
		t.Fatalf("expected Alice's Reverse to bounce Sticky Buttons")
	}
	if p2State.Me.ActiveEffects == nil || !p2State.Me.ActiveEffects.StickyButtons || p2State.Me.ActiveEffects.StickyTaps != cards.StickyTapsRequired {
		t.Fatalf("expected StickyButtons=true & StickyTaps=%d on Bob's state, got %+v", cards.StickyTapsRequired, p2State.Me.ActiveEffects)
	}

	// Next break: Shield blocks Sticky Buttons.
	hub.endRoundLocked()
	hub.players["p1"].Hand = []cards.Card{mustCardByID(t, "sh2", cards.IDShield)}
	hub.players["p1"].RollResolved = true
	hub.players["p2"].RollResolved = true
	hub.players["p3"].RollResolved = true
	hub.players["p1"].PendingRoll = nil
	hub.players["p2"].PendingRoll = nil
	hub.players["p3"].PendingRoll = nil
	hub.mu.Unlock()

	hub.handlePlayCard(c1, "sh2", "")
	hub.handlePlayCard(c3, "st2", "p1")
	hub.handleCardReady(c2)

	hub.mu.Lock()
	if hub.players["p1"].ActiveEffects.StickyButtons {
		t.Fatalf("expected Shield to block Sticky Buttons")
	}
	hub.mu.Unlock()
}

func TestFrozenScreenStateAndDefense(t *testing.T) {
	hub := makeCardTestHub(3, []string{"Alice", "Bob", "Carol"})
	c1 := &Client{hub: hub, role: RolePlayer, playerID: "p1", send: make(chan []byte, 16)}
	c2 := &Client{hub: hub, role: RolePlayer, playerID: "p2", send: make(chan []byte, 16)}
	c3 := &Client{hub: hub, role: RolePlayer, playerID: "p3", send: make(chan []byte, 16)}

	hub.mu.Lock()
	hub.startRoundLocked()
	hub.players["p1"].RoundPoints = 900
	hub.players["p2"].RoundPoints = 500
	hub.players["p3"].RoundPoints = 400
	hub.endRoundLocked()
	hub.players["p2"].Hand = []cards.Card{mustCardByID(t, "fr1", cards.IDFrozenScreen)}
	hub.players["p3"].Hand = []cards.Card{
		mustCardByID(t, "sh1", cards.IDShield),
		mustCardByID(t, "fr2", cards.IDFrozenScreen),
	}
	hub.players["p1"].Hand = []cards.Card{mustCardByID(t, "rf1", cards.IDReflect)}
	hub.players["p1"].RollResolved = true
	hub.players["p2"].RollResolved = true
	hub.players["p3"].RollResolved = true
	hub.players["p1"].PendingRoll = nil
	hub.players["p2"].PendingRoll = nil
	hub.players["p3"].PendingRoll = nil
	hub.mu.Unlock()

	// Alice arms Reverse, Carol arms Shield, Bob plays Frozen Screen on Alice -> bounces to Bob!
	hub.handlePlayCard(c1, "rf1", "")
	hub.handlePlayCard(c3, "sh1", "")
	hub.handlePlayCard(c2, "fr1", "p1")

	hub.mu.Lock()
	var p2State StateMsg
	_ = json.Unmarshal(hub.marshalStateLocked(c2), &p2State)
	if hub.players["p1"].ActiveEffects.FrozenScreen {
		t.Fatalf("expected Alice's Reverse to bounce Frozen Screen")
	}
	if p2State.Me.ActiveEffects == nil || !p2State.Me.ActiveEffects.FrozenScreen || p2State.Me.ActiveEffects.FrozenShakes != cards.FrozenScreenShakesRequired {
		t.Fatalf("expected FrozenScreen=true & FrozenShakes=%d on Bob's state, got %+v", cards.FrozenScreenShakesRequired, p2State.Me.ActiveEffects)
	}
	if !containsIcon(cards.EffectIcons(hub.players["p2"].ActiveEffects), cards.IconFrozenScreen) {
		t.Fatalf("expected Frozen Screen icon in Bob's ActiveEffects")
	}

	// Next break: Shield blocks Frozen Screen.
	hub.endRoundLocked()
	hub.players["p1"].Hand = []cards.Card{mustCardByID(t, "sh2", cards.IDShield)}
	hub.players["p1"].RollResolved = true
	hub.players["p2"].RollResolved = true
	hub.players["p3"].RollResolved = true
	hub.players["p1"].PendingRoll = nil
	hub.players["p2"].PendingRoll = nil
	hub.players["p3"].PendingRoll = nil
	hub.mu.Unlock()

	hub.handlePlayCard(c1, "sh2", "")
	hub.handlePlayCard(c3, "fr2", "p1")
	hub.handleCardReady(c2)

	hub.mu.Lock()
	if hub.players["p1"].ActiveEffects.FrozenScreen {
		t.Fatalf("expected Shield to block Frozen Screen")
	}
	hub.mu.Unlock()
}

func TestQuicksandStateAndDefense(t *testing.T) {
	hub := makeCardTestHub(3, []string{"Alice", "Bob", "Carol"})
	c1 := &Client{hub: hub, role: RolePlayer, playerID: "p1", send: make(chan []byte, 16)}
	c2 := &Client{hub: hub, role: RolePlayer, playerID: "p2", send: make(chan []byte, 16)}
	c3 := &Client{hub: hub, role: RolePlayer, playerID: "p3", send: make(chan []byte, 16)}

	hub.mu.Lock()
	hub.startRoundLocked()
	hub.players["p1"].RoundPoints = 900
	hub.players["p2"].RoundPoints = 500
	hub.players["p3"].RoundPoints = 400
	hub.endRoundLocked()
	hub.players["p2"].Hand = []cards.Card{mustCardByID(t, "qs1", cards.IDQuicksand)}
	hub.players["p3"].Hand = []cards.Card{
		mustCardByID(t, "sh1", cards.IDShield),
		mustCardByID(t, "qs2", cards.IDQuicksand),
	}
	hub.players["p1"].Hand = []cards.Card{mustCardByID(t, "rf1", cards.IDReflect)}
	hub.players["p1"].RollResolved = true
	hub.players["p2"].RollResolved = true
	hub.players["p3"].RollResolved = true
	hub.players["p1"].PendingRoll = nil
	hub.players["p2"].PendingRoll = nil
	hub.players["p3"].PendingRoll = nil
	hub.mu.Unlock()

	// Alice arms Reverse, Carol arms Shield, Bob plays Quicksand on Alice -> bounces to Bob!
	hub.handlePlayCard(c1, "rf1", "")
	hub.handlePlayCard(c3, "sh1", "")
	hub.handlePlayCard(c2, "qs1", "p1")

	hub.mu.Lock()
	var p2State StateMsg
	_ = json.Unmarshal(hub.marshalStateLocked(c2), &p2State)
	if hub.players["p1"].ActiveEffects.Quicksand {
		t.Fatalf("expected Alice's Reverse to bounce Quicksand")
	}
	if p2State.Me.ActiveEffects == nil || !p2State.Me.ActiveEffects.Quicksand {
		t.Fatalf("expected Quicksand=true on Bob's state, got %+v", p2State.Me.ActiveEffects)
	}
	if !containsIcon(cards.EffectIcons(hub.players["p2"].ActiveEffects), cards.IconQuicksand) {
		t.Fatalf("expected Quicksand icon in Bob's ActiveEffects")
	}

	// Next break: Shield blocks Quicksand.
	hub.endRoundLocked()
	hub.players["p1"].Hand = []cards.Card{mustCardByID(t, "sh2", cards.IDShield)}
	hub.players["p1"].RollResolved = true
	hub.players["p2"].RollResolved = true
	hub.players["p3"].RollResolved = true
	hub.players["p1"].PendingRoll = nil
	hub.players["p2"].PendingRoll = nil
	hub.players["p3"].PendingRoll = nil
	hub.mu.Unlock()

	hub.handlePlayCard(c1, "sh2", "")
	hub.handlePlayCard(c3, "qs2", "p1")
	hub.handleCardReady(c2)

	hub.mu.Lock()
	if hub.players["p1"].ActiveEffects.Quicksand {
		t.Fatalf("expected Shield to block Quicksand")
	}
	hub.mu.Unlock()
}

func TestTaxCollectorRoomSettlementAndDefenses(t *testing.T) {
	hub := makeCardTestHub(4, []string{"Collector", "RivalA", "RivalB", "RivalC"})
	c0 := &Client{hub: hub, role: RolePlayer, playerID: "p1", send: make(chan []byte, 16)}
	c1 := &Client{hub: hub, role: RolePlayer, playerID: "p2", send: make(chan []byte, 16)}
	c2 := &Client{hub: hub, role: RolePlayer, playerID: "p3", send: make(chan []byte, 16)}
	c3 := &Client{hub: hub, role: RolePlayer, playerID: "p4", send: make(chan []byte, 16)}

	// Round 2: Collector plays Tax Collector; RivalA is unprotected, RivalB has Shield, RivalC has Reverse.
	hub.mu.Lock()
	hub.startRoundLocked()
	hub.endRoundLocked()
	hub.players["p1"].Hand = []cards.Card{mustCardByID(t, "tc1", cards.IDTaxCollector)}
	hub.players["p3"].Hand = []cards.Card{mustCardByID(t, "sh1", cards.IDShield)}
	hub.players["p4"].Hand = []cards.Card{mustCardByID(t, "rf1", cards.IDReflect)}
	for _, p := range hub.players {
		p.RollResolved = true
		p.PendingRoll = nil
	}
	hub.mu.Unlock()

	hub.handlePlayCard(c2, "sh1", "")
	hub.handlePlayCard(c3, "rf1", "")
	hub.handlePlayCard(c0, "tc1", "")
	hub.handleCardReady(c1)

	hub.mu.Lock()
	if len(hub.players["p2"].ActiveEffects.TaxedBy) != 1 {
		t.Fatalf("expected RivalA to be taxed by Collector")
	}
	if len(hub.players["p3"].ActiveEffects.TaxedBy) != 0 {
		t.Fatalf("expected Shield to protect RivalB from Tax Collector")
	}
	if len(hub.players["p4"].ActiveEffects.TaxedBy) != 0 {
		t.Fatalf("expected Reverse to protect RivalC from Tax Collector")
	}
	if len(hub.players["p1"].ActiveEffects.TaxedBy) != 1 || hub.players["p1"].ActiveEffects.TaxedBy[0].PlayerID != "p4" {
		t.Fatalf("expected RivalC's Reverse to bounce Tax Collector onto Collector, got %+v", hub.players["p1"].ActiveEffects.TaxedBy)
	}
	// Simulate round 2 earnings: Collector earns 1000 (taxed 150 by RivalC), RivalA earns 1000 (taxed 150 by Collector), RivalB earns 1000 (untaxed).
	hub.players["p1"].RoundPoints = 1000
	hub.players["p1"].Score = 1000
	hub.players["p2"].RoundPoints = 1000
	hub.players["p2"].Score = 1000
	hub.players["p3"].RoundPoints = 1000
	hub.players["p3"].Score = 1000
	hub.players["p4"].RoundPoints = 0
	hub.players["p4"].Score = 0
	hub.endRoundLocked()

	if hub.players["p2"].RoundPoints != 850 || hub.players["p3"].RoundPoints != 1000 {
		t.Fatalf("expected RivalA=850 and RivalB=1000, got A=%d B=%d", hub.players["p2"].RoundPoints, hub.players["p3"].RoundPoints)
	}
	if hub.players["p1"].RoundPoints != 1000 || hub.players["p4"].RoundPoints != 150 {
		t.Fatalf("expected Collector=1000 (1000-150+150) and RivalC=150, got Collector=%d RivalC=%d", hub.players["p1"].RoundPoints, hub.players["p4"].RoundPoints)
	}
	hub.mu.Unlock()

	// Round 3: Test combined Pickpocket (2x 40%) + Tax Collector (2x 15%) = 110% scaled to <= 100% of victim's earned points.
	hub.mu.Lock()
	hub.startRoundLocked()
	hub.players["p1"].RoundPoints = 1000
	hub.players["p1"].Score = 1000
	hub.players["p2"].RoundPoints = 0
	hub.players["p2"].Score = 0
	hub.players["p3"].RoundPoints = 0
	hub.players["p3"].Score = 0
	hub.players["p4"].RoundPoints = 0
	hub.players["p4"].Score = 0
	pp, _ := cards.ByID(cards.IDPickpocket)
	tc, _ := cards.ByID(cards.IDTaxCollector)
	cards.ApplyEffect(&hub.players["p1"].ActiveEffects, pp, "p2", "RivalA")
	cards.ApplyEffect(&hub.players["p1"].ActiveEffects, pp, "p3", "RivalB")
	cards.ApplyEffect(&hub.players["p1"].ActiveEffects, tc, "p4", "RivalC")
	cards.ApplyEffect(&hub.players["p1"].ActiveEffects, tc, "p2", "RivalA")
	hub.endRoundLocked()

	totalTaken := hub.players["p2"].RoundPoints + hub.players["p3"].RoundPoints + hub.players["p4"].RoundPoints
	if totalTaken > 1000 || hub.players["p1"].RoundPoints < 0 {
		t.Fatalf("combined Pickpocket+Tax exceeded victim earnings: victim=%d totalTaken=%d", hub.players["p1"].RoundPoints, totalTaken)
	}
	hub.mu.Unlock()
}

func TestEMPRoomLockoutAndDefenses(t *testing.T) {
	hub := makeCardTestHub(4, []string{"Caster", "RivalA", "RivalB", "RivalC"})
	c0 := &Client{hub: hub, role: RolePlayer, playerID: "p1", send: make(chan []byte, 16)}
	c1 := &Client{hub: hub, role: RolePlayer, playerID: "p2", send: make(chan []byte, 16)}
	c2 := &Client{hub: hub, role: RolePlayer, playerID: "p3", send: make(chan []byte, 16)}
	c3 := &Client{hub: hub, role: RolePlayer, playerID: "p4", send: make(chan []byte, 16)}

	hub.mu.Lock()
	hub.startRoundLocked()
	hub.endRoundLocked()
	hub.players["p1"].Hand = []cards.Card{mustCardByID(t, "emp1", cards.IDEMP)}
	hub.players["p3"].Hand = []cards.Card{mustCardByID(t, "sh1", cards.IDShield)}
	hub.players["p4"].Hand = []cards.Card{mustCardByID(t, "rf1", cards.IDReflect)}
	for _, p := range hub.players {
		p.RollResolved = true
		p.PendingRoll = nil
	}
	hub.mu.Unlock()

	hub.handlePlayCard(c2, "sh1", "")
	hub.handlePlayCard(c3, "rf1", "")
	hub.handlePlayCard(c0, "emp1", "")
	hub.handleCardReady(c1)

	hub.mu.Lock()
	correctIdx := hub.correctIndex
	hub.roundStartedAt = time.Now().Add(-1500 * time.Millisecond)
	var rivalAState StateMsg
	_ = json.Unmarshal(hub.marshalStateLocked(c1), &rivalAState)
	hub.mu.Unlock()

	if rivalAState.Me.ActiveEffects == nil || !rivalAState.Me.ActiveEffects.EMP || rivalAState.Me.ActiveEffects.LockoutMs != cards.EMPLockoutDurationMs {
		t.Fatalf("expected EMP (2500ms) on RivalA, got %+v", rivalAState.Me.ActiveEffects)
	}

	// At 1.5s: RivalA (EMP) and Caster (bounced EMP from RivalC) are blocked; RivalB (Shield) and RivalC (Reverse) can answer.
	hub.handleSubmitAnswer(c1, 2, correctIdx)
	hub.handleSubmitAnswer(c0, 2, correctIdx)
	hub.handleSubmitAnswer(c2, 2, correctIdx)
	hub.handleSubmitAnswer(c3, 2, correctIdx)

	hub.mu.Lock()
	if hub.players["p2"].RoundAnswered || hub.players["p1"].RoundAnswered {
		t.Fatalf("expected EMP-affected players to be locked out at 1.5s")
	}
	if !hub.players["p3"].RoundAnswered || !hub.players["p4"].RoundAnswered {
		t.Fatalf("expected Shield/Reverse players to answer freely at 1.5s")
	}
	// Stack Lockout (4s) onto RivalA to confirm precedence over EMP (2.5s).
	lockCard, _ := cards.ByID(cards.IDLockout)
	cards.ApplyEffect(&hub.players["p2"].ActiveEffects, lockCard, "p3", "RivalB")
	hub.roundStartedAt = time.Now().Add(-2700 * time.Millisecond)
	hub.mu.Unlock()

	// At 2.7s: Caster's EMP has expired (can answer), RivalA's stacked 4s Lockout is still active.
	hub.handleSubmitAnswer(c0, 2, correctIdx)
	hub.handleSubmitAnswer(c1, 2, correctIdx)

	hub.mu.Lock()
	if !hub.players["p1"].RoundAnswered {
		t.Fatalf("expected Caster's EMP to expire by 2.7s")
	}
	if hub.players["p2"].RoundAnswered {
		t.Fatalf("expected stacked 4s Lockout to still block RivalA at 2.7s")
	}
	hub.mu.Unlock()
}

func TestBlitzRoundTimerAndScoring(t *testing.T) {
	hub := makeCardTestHub(3, []string{"Alice", "Bob"})
	c1 := &Client{hub: hub, role: RolePlayer, playerID: "p1", send: make(chan []byte, 16)}
	c2 := &Client{hub: hub, role: RolePlayer, playerID: "p2", send: make(chan []byte, 16)}

	hub.mu.Lock()
	hub.startRoundLocked()
	hub.endRoundLocked()
	hub.players["p1"].Hand = []cards.Card{mustCardByID(t, "bz1", cards.IDBlitzRound)}
	hub.players["p2"].Hand = []cards.Card{mustCardByID(t, "bz2", cards.IDBlitzRound)}
	for _, p := range hub.players {
		p.RollResolved = true
		p.PendingRoll = nil
	}
	hub.mu.Unlock()

	// Alice plays Blitz Round -> NextRoundBlitz should be true during card break.
	hub.handlePlayCard(c1, "bz1", "")
	hub.mu.Lock()
	var breakState StateMsg
	_ = json.Unmarshal(hub.marshalStateLocked(c2), &breakState)
	hub.mu.Unlock()
	if !breakState.NextRoundBlitz {
		t.Fatalf("expected NextRoundBlitz=true during card break after playing Blitz Round")
	}

	// Bob also plays Blitz Round (idempotent: must still be 7.5s, not 3.75s) -> advances to round 2.
	hub.handlePlayCard(c2, "bz2", "")

	hub.mu.Lock()
	var play2State StateMsg
	_ = json.Unmarshal(hub.marshalStateLocked(c1), &play2State)
	correctIdx2 := hub.correctIndex
	hub.mu.Unlock()

	if !play2State.BlitzRound || play2State.RoundDurationMs != 7500 {
		t.Fatalf("expected BlitzRound=true & RoundDurationMs=7500, got blitz=%v dur=%d", play2State.BlitzRound, play2State.RoundDurationMs)
	}

	// Answer at 3.75s (halfway through 7.5s Blitz round) -> ~500 base points.
	hub.mu.Lock()
	hub.roundStartedAt = time.Now().Add(-3750 * time.Millisecond)
	hub.mu.Unlock()
	hub.handleSubmitAnswer(c1, 2, correctIdx2)
	hub.mu.Lock()
	if !hub.players["p1"].RoundCorrect || hub.players["p1"].RoundPoints < 480 || hub.players["p1"].RoundPoints > 520 {
		t.Fatalf("expected ~500 pts at halfway of 7.5s Blitz round, got %d", hub.players["p1"].RoundPoints)
	}
	// Bob answers past 7.5s -> times out into REVEAL.
	hub.roundStartedAt = time.Now().Add(-7700 * time.Millisecond)
	hub.mu.Unlock()
	hub.handleSubmitAnswer(c2, 2, correctIdx2)

	hub.mu.Lock()
	if hub.players["p2"].RoundAnswered || hub.phase != PhaseReveal {
		t.Fatalf("expected answer after 7.5s Blitz window to trigger reveal, answered=%v phase=%s", hub.players["p2"].RoundAnswered, hub.phase)
	}
	// Round 3 should reset back to normal 15s duration.
	hub.startRoundLocked()
	var play3State StateMsg
	_ = json.Unmarshal(hub.marshalStateLocked(c1), &play3State)
	hub.mu.Unlock()
	if play3State.BlitzRound || play3State.RoundDurationMs != 15000 {
		t.Fatalf("expected round 3 to reset to 15000ms non-blitz, got blitz=%v dur=%d", play3State.BlitzRound, play3State.RoundDurationMs)
	}
}

func TestSlideToAnswerRoomWideLifecycle(t *testing.T) {
	hub := makeCardTestHub(4, []string{"Caster", "Shielded", "Reflected", "Other"})
	hostC := &Client{hub: hub, role: RoleHost, send: make(chan []byte, 16)}
	c0 := &Client{hub: hub, role: RolePlayer, playerID: "p1", send: make(chan []byte, 16)}
	c1 := &Client{hub: hub, role: RolePlayer, playerID: "p2", send: make(chan []byte, 16)}
	c2 := &Client{hub: hub, role: RolePlayer, playerID: "p3", send: make(chan []byte, 16)}
	c3 := &Client{hub: hub, role: RolePlayer, playerID: "p4", send: make(chan []byte, 16)}

	hub.mu.Lock()
	hub.startRoundLocked()
	hub.endRoundLocked()
	hub.players["p1"].Hand = []cards.Card{mustCardByID(t, "sl1", cards.IDSlideToAnswer)}
	hub.players["p2"].Hand = []cards.Card{mustCardByID(t, "sh1", cards.IDShield)}
	hub.players["p3"].Hand = []cards.Card{mustCardByID(t, "rf1", cards.IDReflect)}
	hub.players["p4"].Hand = []cards.Card{mustCardByID(t, "sl2", cards.IDSlideToAnswer)}
	for _, p := range hub.players {
		p.RollResolved = true
		p.PendingRoll = nil
	}
	hub.mu.Unlock()

	hub.handlePlayCard(c1, "sh1", "")
	hub.handlePlayCard(c2, "rf1", "")
	hub.handlePlayCard(c0, "sl1", "")

	hub.mu.Lock()
	var breakHost, breakOther StateMsg
	_ = json.Unmarshal(hub.marshalStateLocked(hostC), &breakHost)
	_ = json.Unmarshal(hub.marshalStateLocked(c3), &breakOther)
	eventCount := len(hub.roundCardEvents)
	var foundSlideEvent bool
	for _, ev := range hub.roundCardEvents {
		if ev.CardID == cards.IDSlideToAnswer && ev.Kind == cards.EventKindPlay {
			foundSlideEvent = true
		}
	}
	hub.mu.Unlock()

	if !breakHost.NextRoundSlide || !breakOther.NextRoundSlide {
		t.Fatalf("expected NextRoundSlide=true for host and players during card break, host=%v other=%v", breakHost.NextRoundSlide, breakOther.NextRoundSlide)
	}
	if !foundSlideEvent || eventCount == 0 {
		t.Fatalf("expected Slide to Answer play event in roundCardEvents")
	}

	// Second player also plays Slide to Answer (idempotent) -> advances to round 2.
	hub.handlePlayCard(c3, "sl2", "")

	hub.mu.Lock()
	if hub.phase != PhasePlaying || hub.roundNumber != 2 {
		hub.mu.Unlock()
		t.Fatalf("expected transition to round 2 PLAYING, got phase=%s round=%d", hub.phase, hub.roundNumber)
	}
	for label, cl := range map[string]*Client{"host": hostC, "caster": c0, "shielded": c1, "reflected": c2, "other": c3} {
		var st StateMsg
		_ = json.Unmarshal(hub.marshalStateLocked(cl), &st)
		if !st.SlideRound || st.NextRoundSlide {
			hub.mu.Unlock()
			t.Fatalf("expected %s round 2 SlideRound=true & NextRoundSlide=false, got slide=%v next=%v", label, st.SlideRound, st.NextRoundSlide)
		}
	}

	// Advancing to round 3 clears SlideRound.
	hub.startRoundLocked()
	var play3State StateMsg
	_ = json.Unmarshal(hub.marshalStateLocked(c0), &play3State)
	if play3State.SlideRound || play3State.NextRoundSlide {
		hub.mu.Unlock()
		t.Fatalf("expected round 3 to reset SlideRound=false, got slide=%v next=%v", play3State.SlideRound, play3State.NextRoundSlide)
	}

	// Queue again and confirm handleBackToLobby resets both flags.
	hub.nextRoundSlide = true
	hub.activeRoundSlide = true
	hub.mu.Unlock()

	hub.handleBackToLobby()

	hub.mu.Lock()
	if hub.nextRoundSlide || hub.activeRoundSlide {
		hub.mu.Unlock()
		t.Fatalf("expected handleBackToLobby to reset nextRoundSlide and activeRoundSlide, got next=%v active=%v", hub.nextRoundSlide, hub.activeRoundSlide)
	}
	hub.mu.Unlock()
}

func TestNightVisionRoomBlackoutAndDefenses(t *testing.T) {
	hub := makeCardTestHub(4, []string{"Caster", "RivalA", "RivalB", "RivalC"})
	c0 := &Client{hub: hub, role: RolePlayer, playerID: "p1", send: make(chan []byte, 16)}
	c1 := &Client{hub: hub, role: RolePlayer, playerID: "p2", send: make(chan []byte, 16)}
	c2 := &Client{hub: hub, role: RolePlayer, playerID: "p3", send: make(chan []byte, 16)}
	c3 := &Client{hub: hub, role: RolePlayer, playerID: "p4", send: make(chan []byte, 16)}
	hostC := &Client{hub: hub, role: RoleHost, send: make(chan []byte, 16)}

	hub.mu.Lock()
	hub.startRoundLocked()
	hub.endRoundLocked()
	hub.players["p1"].Hand = []cards.Card{mustCardByID(t, "nv1", cards.IDNightVision)}
	hub.players["p3"].Hand = []cards.Card{mustCardByID(t, "sh1", cards.IDShield)}
	hub.players["p4"].Hand = []cards.Card{mustCardByID(t, "rf1", cards.IDReflect)}
	for _, p := range hub.players {
		p.RollResolved = true
		p.PendingRoll = nil
	}
	hub.mu.Unlock()

	hub.handlePlayCard(c2, "sh1", "")
	hub.handlePlayCard(c3, "rf1", "")
	hub.handlePlayCard(c0, "nv1", "")
	hub.handleCardReady(c1)

	hub.mu.Lock()
	var hostState, casterState, rivalAState, rivalBState, rivalCState StateMsg
	_ = json.Unmarshal(hub.marshalStateLocked(hostC), &hostState)
	_ = json.Unmarshal(hub.marshalStateLocked(c0), &casterState)
	_ = json.Unmarshal(hub.marshalStateLocked(c1), &rivalAState)
	_ = json.Unmarshal(hub.marshalStateLocked(c2), &rivalBState)
	_ = json.Unmarshal(hub.marshalStateLocked(c3), &rivalCState)
	hub.mu.Unlock()

	if !hostState.BlackoutRound {
		t.Fatalf("expected Host StateMsg.BlackoutRound=true in round 2")
	}
	if casterState.Me.ActiveEffects == nil || !casterState.Me.ActiveEffects.NightVision || !casterState.Me.ActiveEffects.Blackout {
		t.Fatalf("expected Caster to have NightVision=true and bounced Blackout=true (from RivalC Reverse), got %+v", casterState.Me.ActiveEffects)
	}
	if rivalAState.Me.ActiveEffects == nil || !rivalAState.Me.ActiveEffects.Blackout {
		t.Fatalf("expected unprotected RivalA to have Blackout=true, got %+v", rivalAState.Me.ActiveEffects)
	}
	if rivalBState.Me.ActiveEffects != nil && rivalBState.Me.ActiveEffects.Blackout {
		t.Fatalf("expected Shielded RivalB to avoid Blackout, got %+v", rivalBState.Me.ActiveEffects)
	}
	if rivalCState.Me.ActiveEffects != nil && rivalCState.Me.ActiveEffects.Blackout {
		t.Fatalf("expected Reverse RivalC to avoid Blackout, got %+v", rivalCState.Me.ActiveEffects)
	}

	// Round 3 resets BlackoutRound back to false.
	hub.mu.Lock()
	hub.startRoundLocked()
	var round3HostState StateMsg
	_ = json.Unmarshal(hub.marshalStateLocked(hostC), &round3HostState)
	hub.mu.Unlock()
	if round3HostState.BlackoutRound {
		t.Fatalf("expected BlackoutRound=false in round 3")
	}
}

func TestRansomwarePayToDecryptAndDefenses(t *testing.T) {
	hub := makeCardTestHub(4, []string{"Hacker", "VictimA", "ShieldB", "ReflectC"})
	cHacker := &Client{hub: hub, role: RolePlayer, playerID: "p1", send: make(chan []byte, 16)}
	cVictim := &Client{hub: hub, role: RolePlayer, playerID: "p2", send: make(chan []byte, 16)}
	cShield := &Client{hub: hub, role: RolePlayer, playerID: "p3", send: make(chan []byte, 16)}
	cReflect := &Client{hub: hub, role: RolePlayer, playerID: "p4", send: make(chan []byte, 16)}

	hub.mu.Lock()
	hub.startRoundLocked()
	hub.players["p1"].Score = 500
	hub.players["p2"].Score = 500
	hub.players["p3"].Score = 500
	hub.players["p4"].Score = 500
	hub.endRoundLocked()
	hub.players["p1"].Hand = []cards.Card{mustCardByID(t, "rw1", cards.IDRansomware)}
	hub.players["p3"].Hand = []cards.Card{mustCardByID(t, "sh1", cards.IDShield)}
	hub.players["p4"].Hand = []cards.Card{mustCardByID(t, "rf1", cards.IDReflect)}
	for _, p := range hub.players {
		p.RollResolved = true
		p.PendingRoll = nil
	}
	hub.mu.Unlock()

	hub.handlePlayCard(cShield, "sh1", "")
	hub.handlePlayCard(cReflect, "rf1", "")
	hub.handlePlayCard(cHacker, "rw1", "")
	hub.handleCardReady(cVictim)

	hub.mu.Lock()
	var victimBefore, shieldState, reflectState, hackerState StateMsg
	_ = json.Unmarshal(hub.marshalStateLocked(cVictim), &victimBefore)
	_ = json.Unmarshal(hub.marshalStateLocked(cShield), &shieldState)
	_ = json.Unmarshal(hub.marshalStateLocked(cReflect), &reflectState)
	_ = json.Unmarshal(hub.marshalStateLocked(cHacker), &hackerState)
	correctIdx := hub.correctIndex
	realCorrect := hub.choices[correctIdx]
	hub.mu.Unlock()

	if victimBefore.Me.ActiveEffects == nil || !victimBefore.Me.ActiveEffects.Ransomware || !victimBefore.Me.ActiveEffects.HideLetters || len(victimBefore.Me.ActiveEffects.DisplayOrder) != 4 {
		t.Fatalf("expected encrypted VictimA state with HideLetters & DisplayOrder, got %+v", victimBefore.Me.ActiveEffects)
	}
	if victimBefore.RoundData.Choices[correctIdx] == realCorrect {
		t.Fatalf("expected VictimA's choices to be encrypted, got plaintext %q", realCorrect)
	}
	if shieldState.Me.ActiveEffects != nil && shieldState.Me.ActiveEffects.Ransomware {
		t.Fatalf("expected ShieldB to block Ransomware")
	}
	if reflectState.Me.ActiveEffects != nil && reflectState.Me.ActiveEffects.Ransomware {
		t.Fatalf("expected ReflectC to bounce Ransomware")
	}
	if hackerState.Me.ActiveEffects == nil || !hackerState.Me.ActiveEffects.Ransomware {
		t.Fatalf("expected ReflectC's Reverse to bounce Ransomware onto Hacker, got %+v", hackerState.Me.ActiveEffects)
	}

	// VictimA pays ransom (calling twice must be idempotent).
	hub.handlePayRansom(cVictim, 2)
	hub.handlePayRansom(cVictim, 2)

	hub.mu.Lock()
	var victimAfter StateMsg
	_ = json.Unmarshal(hub.marshalStateLocked(cVictim), &victimAfter)
	hackerScore := hub.players["p1"].Score
	victimScore := hub.players["p2"].Score
	hub.mu.Unlock()

	if victimScore != 300 || hackerScore != 700 {
		t.Fatalf("expected live score transfer (Victim=300, Hacker=700), got Victim=%d Hacker=%d", victimScore, hackerScore)
	}
	if victimAfter.Me.ActiveEffects == nil || victimAfter.Me.ActiveEffects.Ransomware || !victimAfter.Me.ActiveEffects.RansomPaid || victimAfter.Me.ActiveEffects.HideLetters || len(victimAfter.Me.ActiveEffects.DisplayOrder) != 0 {
		t.Fatalf("expected decrypted VictimA state after paying ransom, got %+v", victimAfter.Me.ActiveEffects)
	}
	if victimAfter.RoundData.Choices[correctIdx] != realCorrect {
		t.Fatalf("expected decrypted choice %q, got %q", realCorrect, victimAfter.RoundData.Choices[correctIdx])
	}

	// VictimA answers correctly; verify settlement adjusts RoundPoints without double-charging Score.
	hub.mu.Lock()
	hub.roundStartedAt = time.Now().Add(-1500 * time.Millisecond)
	hub.mu.Unlock()
	hub.handleSubmitAnswer(cVictim, 2, correctIdx)

	hub.mu.Lock()
	earnedByVictim := hub.players["p2"].RoundPoints
	hub.endRoundLocked()
	finalVictimScore := hub.players["p2"].Score
	finalVictimRoundPts := hub.players["p2"].RoundPoints
	finalHackerScore := hub.players["p1"].Score
	finalHackerRoundPts := hub.players["p1"].RoundPoints
	hub.mu.Unlock()

	if finalVictimScore != 300+earnedByVictim {
		t.Fatalf("Score must not be double-charged at settlement: got %d, want %d", finalVictimScore, 300+earnedByVictim)
	}
	if finalVictimRoundPts != earnedByVictim-cards.RansomwareCost {
		t.Fatalf("expected Victim RoundPoints=%d (earned - ransom), got %d", earnedByVictim-cards.RansomwareCost, finalVictimRoundPts)
	}
	if finalHackerScore != 700 || finalHackerRoundPts != cards.RansomwareCost {
		t.Fatalf("expected Hacker Score=700 RoundPoints=200, got Score=%d RoundPoints=%d", finalHackerScore, finalHackerRoundPts)
	}
}

func TestDDoSStateAndDefense(t *testing.T) {
	hub := makeCardTestHub(3, []string{"Alice", "Bob", "Carol"})
	c1 := &Client{hub: hub, role: RolePlayer, playerID: "p1", send: make(chan []byte, 16)}
	c2 := &Client{hub: hub, role: RolePlayer, playerID: "p2", send: make(chan []byte, 16)}
	c3 := &Client{hub: hub, role: RolePlayer, playerID: "p3", send: make(chan []byte, 16)}

	hub.mu.Lock()
	hub.startRoundLocked()
	hub.endRoundLocked()
	hub.players["p1"].Hand = []cards.Card{mustCardByID(t, "rf1", cards.IDReflect)}
	hub.players["p2"].Hand = []cards.Card{mustCardByID(t, "dd1", cards.IDDDoS)}
	hub.players["p3"].Hand = []cards.Card{
		mustCardByID(t, "sh1", cards.IDShield),
		mustCardByID(t, "dd2", cards.IDDDoS),
	}
	for _, p := range hub.players {
		p.RollResolved = true
		p.PendingRoll = nil
	}
	hub.mu.Unlock()

	hub.handlePlayCard(c1, "rf1", "")
	hub.handlePlayCard(c3, "sh1", "")
	hub.handlePlayCard(c2, "dd1", "p1")

	hub.mu.Lock()
	var p2State StateMsg
	_ = json.Unmarshal(hub.marshalStateLocked(c2), &p2State)
	if hub.players["p1"].ActiveEffects.DDoS {
		t.Fatalf("expected Reverse to bounce DDoS off Alice")
	}
	if p2State.Me.ActiveEffects == nil || !p2State.Me.ActiveEffects.DDoS || p2State.Me.ActiveEffects.DDoSPopups != cards.DDoSPopupCount {
		t.Fatalf("expected DDoS with %d popups bounced onto Bob, got %+v", cards.DDoSPopupCount, p2State.Me.ActiveEffects)
	}

	// Next break: Shield blocks DDoS.
	hub.endRoundLocked()
	hub.players["p1"].Hand = []cards.Card{mustCardByID(t, "sh2", cards.IDShield)}
	for _, p := range hub.players {
		p.RollResolved = true
		p.PendingRoll = nil
	}
	hub.mu.Unlock()

	hub.handlePlayCard(c1, "sh2", "")
	hub.handlePlayCard(c3, "dd2", "p1")
	hub.handleCardReady(c2)

	hub.mu.Lock()
	if hub.players["p1"].ActiveEffects.DDoS {
		t.Fatalf("expected Shield to block DDoS")
	}
	hub.mu.Unlock()
}

func TestSpywareLivePeek(t *testing.T) {
	hub := makeCardTestHub(2, []string{"Spy", "Target"})
	cSpy := &Client{hub: hub, role: RolePlayer, playerID: "p1", send: make(chan []byte, 16)}
	cTarget := &Client{hub: hub, role: RolePlayer, playerID: "p2", send: make(chan []byte, 16)}

	hub.mu.Lock()
	hub.startRoundLocked()
	hub.endRoundLocked()
	hub.players["p1"].Hand = []cards.Card{mustCardByID(t, "sp1", cards.IDSpyware)}
	for _, p := range hub.players {
		p.RollResolved = true
		p.PendingRoll = nil
	}
	hub.mu.Unlock()

	hub.handlePlayCard(cSpy, "sp1", "p2")
	hub.handleCardReady(cTarget)

	hub.mu.Lock()
	var spyBefore StateMsg
	_ = json.Unmarshal(hub.marshalStateLocked(cSpy), &spyBefore)
	targetChoice := hub.correctIndex
	hub.mu.Unlock()

	if spyBefore.Me.ActiveEffects == nil || spyBefore.Me.ActiveEffects.SpywareTargetName != "Target" || spyBefore.Me.ActiveEffects.SpywareChoice != nil {
		t.Fatalf("expected SpywareChoice=nil before Target answers, got %+v", spyBefore.Me.ActiveEffects)
	}

	hub.handleSubmitAnswer(cTarget, 2, targetChoice)

	hub.mu.Lock()
	var spyAfter StateMsg
	_ = json.Unmarshal(hub.marshalStateLocked(cSpy), &spyAfter)
	hub.mu.Unlock()

	if spyAfter.Me.ActiveEffects == nil || spyAfter.Me.ActiveEffects.SpywareChoice == nil || *spyAfter.Me.ActiveEffects.SpywareChoice != targetChoice {
		t.Fatalf("expected SpywareChoice=%d immediately after Target answers, got %+v", targetChoice, spyAfter.Me.ActiveEffects)
	}
}

func TestBruteForceResolveInRound(t *testing.T) {
	hub := makeCardTestHub(3, []string{"Alice", "Bob"})
	c1 := &Client{hub: hub, role: RolePlayer, playerID: "p1", send: make(chan []byte, 16)}
	c2 := &Client{hub: hub, role: RolePlayer, playerID: "p2", send: make(chan []byte, 16)}

	// Round 2: Brute Force alone yields 3 wrong indices excluding correctIndex.
	hub.mu.Lock()
	hub.startRoundLocked()
	hub.endRoundLocked()
	hub.players["p1"].Hand = []cards.Card{mustCardByID(t, "bf1", cards.IDBruteForce)}
	for _, p := range hub.players {
		p.RollResolved = true
		p.PendingRoll = nil
	}
	hub.mu.Unlock()

	hub.handlePlayCard(c1, "bf1", "")
	hub.handleCardReady(c2)

	hub.mu.Lock()
	var st2 StateMsg
	_ = json.Unmarshal(hub.marshalStateLocked(c1), &st2)
	cIdx2 := hub.correctIndex
	hub.mu.Unlock()

	if st2.Me.ActiveEffects == nil || !st2.Me.ActiveEffects.BruteForce || len(st2.Me.ActiveEffects.BruteForceOrder) != 3 {
		t.Fatalf("expected BruteForceOrder len=3, got %+v", st2.Me.ActiveEffects)
	}
	for _, idx := range st2.Me.ActiveEffects.BruteForceOrder {
		if idx == cIdx2 {
			t.Fatalf("BruteForceOrder must not contain correct index %d: %v", cIdx2, st2.Me.ActiveEffects.BruteForceOrder)
		}
	}

	// Round 3: Brute Force + 50/50 leaves only the 1 remaining wrong index in BruteForceOrder.
	hub.mu.Lock()
	hub.endRoundLocked()
	hub.players["p1"].Hand = []cards.Card{mustCardByID(t, "bf2", cards.IDBruteForce)}
	cards.ApplyEffect(&hub.players["p1"].NextRoundEffects, mustCardByID(t, "r2", cards.IDRemoveTwo), "p1", "Alice")
	for _, p := range hub.players {
		p.RollResolved = true
		p.PendingRoll = nil
	}
	hub.mu.Unlock()

	hub.handlePlayCard(c1, "bf2", "")
	hub.handleCardReady(c2)

	hub.mu.Lock()
	var st3 StateMsg
	_ = json.Unmarshal(hub.marshalStateLocked(c1), &st3)
	cIdx3 := hub.correctIndex
	hub.mu.Unlock()

	if st3.Me.ActiveEffects == nil || len(st3.Me.ActiveEffects.EliminatedIndices) != 2 || len(st3.Me.ActiveEffects.BruteForceOrder) != 1 {
		t.Fatalf("expected 2 eliminated + 1 BruteForce index, got %+v", st3.Me.ActiveEffects)
	}
	if st3.Me.ActiveEffects.BruteForceOrder[0] == cIdx3 {
		t.Fatalf("BruteForceOrder must not contain correct index %d", cIdx3)
	}
}

func TestPickpocketSettlementAndDefenses(t *testing.T) {
	// Test 1 thief (40%), 2 thieves (40% each -> 80% stolen), 3 thieves (capped at 100%), and 0-pt victim.
	hub := makeCardTestHub(4, []string{"Victim", "Thief1", "Thief2", "Thief3"})
	cV := &Client{hub: hub, role: RolePlayer, playerID: "p1", send: make(chan []byte, 16)}
	c1 := &Client{hub: hub, role: RolePlayer, playerID: "p2", send: make(chan []byte, 16)}
	c2 := &Client{hub: hub, role: RolePlayer, playerID: "p3", send: make(chan []byte, 16)}
	c3 := &Client{hub: hub, role: RolePlayer, playerID: "p4", send: make(chan []byte, 16)}

	// Round 2: Single thief steals 40% from Victim (1000 -> Victim keeps 600, Thief1 gets +400).
	hub.mu.Lock()
	hub.startRoundLocked()
	hub.players["p1"].RoundPoints = 900
	hub.players["p2"].RoundPoints = 100
	hub.players["p3"].RoundPoints = 200
	hub.players["p4"].RoundPoints = 300
	hub.endRoundLocked()
	hub.players["p2"].Hand = []cards.Card{mustCardByID(t, "pp1", cards.IDPickpocket)}
	for _, pid := range hub.playerOrder {
		hub.players[pid].RollResolved = true
		hub.players[pid].PendingRoll = nil
	}
	hub.mu.Unlock()

	hub.handlePlayCard(c1, "pp1", "p1")
	hub.handleCardReady(cV)
	hub.handleCardReady(c2)
	hub.handleCardReady(c3)

	hub.mu.Lock()
	correct2 := hub.correctIndex
	hub.roundStartedAt = time.Now()
	hub.mu.Unlock()

	hub.handleSubmitAnswer(cV, 2, correct2)
	hub.mu.Lock()
	victimBase := hub.players["p1"].RoundPoints
	hub.endRoundLocked()
	expectedSteal := int(float64(victimBase)*cards.PickpocketRate + 0.5)
	if hub.players["p1"].Score != victimBase-expectedSteal || hub.players["p2"].Score != expectedSteal {
		t.Fatalf("expected Victim=%d Thief1=%d after 40%% pickpocket of %d, got Victim=%d Thief1=%d",
			victimBase-expectedSteal, expectedSteal, victimBase, hub.players["p1"].Score, hub.players["p2"].Score)
	}

	// Round 3: 3 thieves pickpocket Victim -> total stolen capped at 100% of Victim's round points.
	hub.players["p1"].Score = 0
	hub.players["p2"].Score = 0
	hub.players["p3"].Score = 0
	hub.players["p4"].Score = 0
	hub.players["p2"].Hand = []cards.Card{mustCardByID(t, "pp2", cards.IDPickpocket)}
	hub.players["p3"].Hand = []cards.Card{mustCardByID(t, "pp3", cards.IDPickpocket)}
	hub.players["p4"].Hand = []cards.Card{mustCardByID(t, "pp4", cards.IDPickpocket)}
	for _, pid := range hub.playerOrder {
		hub.players[pid].RollResolved = true
		hub.players[pid].PendingRoll = nil
	}
	hub.mu.Unlock()

	hub.handlePlayCard(c1, "pp2", "p1")
	hub.handlePlayCard(c2, "pp3", "p1")
	hub.handlePlayCard(c3, "pp4", "p1")
	hub.handleCardReady(cV)

	hub.mu.Lock()
	correct3 := hub.correctIndex
	hub.roundStartedAt = time.Now()
	hub.mu.Unlock()

	hub.handleSubmitAnswer(cV, 3, correct3)
	hub.mu.Lock()
	vBase3 := hub.players["p1"].RoundPoints
	hub.endRoundLocked()
	totalStolen3 := hub.players["p2"].Score + hub.players["p3"].Score + hub.players["p4"].Score
	if totalStolen3 > vBase3 || hub.players["p1"].Score < 0 {
		t.Fatalf("expected 3 thieves capped at 100%% (%d), got stolen=%d victim=%d", vBase3, totalStolen3, hub.players["p1"].Score)
	}

	// Round 4: Reverse bounces Pickpocket so Victim steals from Thief1!
	hub.players["p1"].Score = 0
	hub.players["p2"].Score = 0
	hub.players["p1"].Hand = []cards.Card{mustCardByID(t, "rf", cards.IDReflect)}
	hub.players["p2"].Hand = []cards.Card{mustCardByID(t, "pp5", cards.IDPickpocket)}
	for _, pid := range hub.playerOrder {
		hub.players[pid].RollResolved = true
		hub.players[pid].PendingRoll = nil
	}
	hub.mu.Unlock()

	hub.handlePlayCard(cV, "rf", "")
	hub.handlePlayCard(c1, "pp5", "p1")
	hub.handleCardReady(c2)
	hub.handleCardReady(c3)

	hub.mu.Lock()
	correct4 := hub.correctIndex
	hub.roundStartedAt = time.Now()
	hub.mu.Unlock()

	hub.handleSubmitAnswer(c1, 4, correct4)
	hub.mu.Lock()
	t1Base := hub.players["p2"].RoundPoints
	hub.endRoundLocked()
	bouncedSteal := int(float64(t1Base)*cards.PickpocketRate + 0.5)
	if hub.players["p1"].Score != bouncedSteal || hub.players["p2"].Score != t1Base-bouncedSteal {
		t.Fatalf("expected bounced Pickpocket to steal %d from Thief1 (base %d), got Victim=%d Thief1=%d",
			bouncedSteal, t1Base, hub.players["p1"].Score, hub.players["p2"].Score)
	}
	hub.mu.Unlock()
}

func TestPiggybackSettlementAndMutualNoCascade(t *testing.T) {
	hub := makeCardTestHub(4, []string{"Alice", "Bob", "Carol"})
	c1 := &Client{hub: hub, role: RolePlayer, playerID: "p1", send: make(chan []byte, 16)}
	c2 := &Client{hub: hub, role: RolePlayer, playerID: "p2", send: make(chan []byte, 16)}
	c3 := &Client{hub: hub, role: RolePlayer, playerID: "p3", send: make(chan []byte, 16)}

	// Round 2: Alice plays Piggyback on Bob, even though Bob has Shield & Reverse active!
	// Piggyback is a buff on Alice so Bob's Shield/Reverse must NOT block or bounce it.
	hub.mu.Lock()
	hub.startRoundLocked()
	hub.players["p1"].RoundPoints = 200
	hub.players["p2"].RoundPoints = 900
	hub.players["p3"].RoundPoints = 500
	hub.endRoundLocked()
	hub.players["p1"].Hand = []cards.Card{
		mustCardByID(t, "pb1", cards.IDPiggyback),
		mustCardByID(t, "pb2", cards.IDPiggyback),
	}
	hub.players["p2"].Hand = []cards.Card{
		mustCardByID(t, "sh1", cards.IDShield),
		mustCardByID(t, "pb3", cards.IDPiggyback),
	}
	cards.ApplyEffect(&hub.players["p2"].NextRoundEffects, mustCardByID(t, "rf1", cards.IDReflect), "p2", "Bob")
	for _, pid := range hub.playerOrder {
		hub.players[pid].RollResolved = true
		hub.players[pid].PendingRoll = nil
	}
	hub.mu.Unlock()

	hub.handlePlayCard(c2, "sh1", "")
	hub.handlePlayCard(c1, "pb1", "p2")
	hub.handleCardReady(c3)

	hub.mu.Lock()
	if hub.players["p1"].ActiveEffects.PiggybackTargetID != "p2" {
		t.Fatalf("expected Alice's Piggyback to remain active despite Bob's Shield/Reverse")
	}
	correct2 := hub.correctIndex
	wrong2 := wrongChoiceIndex(correct2)
	hub.roundStartedAt = time.Now()
	hub.mu.Unlock()

	// Alice misses, Bob gets ~1000 -> Alice gets +75% (~750), Bob keeps full ~1000.
	hub.handleSubmitAnswer(c1, 2, wrong2)
	hub.handleSubmitAnswer(c2, 2, correct2)
	hub.mu.Lock()
	bobBase := hub.players["p2"].RoundPoints
	hub.endRoundLocked()
	expectedBonus := int(float64(bobBase)*cards.PiggybackRate + 0.5)
	if hub.players["p1"].Score != expectedBonus || hub.players["p2"].Score != bobBase {
		t.Fatalf("expected Alice=%d (+75%%) and Bob=%d untouched, got Alice=%d Bob=%d",
			expectedBonus, bobBase, hub.players["p1"].Score, hub.players["p2"].Score)
	}

	// Round 3: Mutual Piggyback (Alice <-> Bob) uses pre-settlement snapshot (no cascade)
	// and ignores negative High Roller points.
	hub.players["p1"].Score = 0
	hub.players["p2"].Score = 0
	for _, pid := range hub.playerOrder {
		hub.players[pid].RollResolved = true
		hub.players[pid].PendingRoll = nil
	}
	hub.mu.Unlock()

	hub.handlePlayCard(c1, "pb2", "p2")
	hub.handlePlayCard(c2, "pb3", "p1")
	hub.handleCardReady(c3)

	hub.mu.Lock()
	correct3 := hub.correctIndex
	hub.roundStartedAt = time.Now()
	hub.mu.Unlock()

	hub.handleSubmitAnswer(c1, 3, correct3)
	hub.handleSubmitAnswer(c2, 3, correct3)

	hub.mu.Lock()
	aBase := hub.players["p1"].RoundPoints
	bBase := hub.players["p2"].RoundPoints
	hub.endRoundLocked()
	wantA := aBase + int(float64(bBase)*cards.PiggybackRate+0.5)
	wantB := bBase + int(float64(aBase)*cards.PiggybackRate+0.5)
	if hub.players["p1"].Score != wantA || hub.players["p2"].Score != wantB {
		t.Fatalf("expected mutual Piggyback without cascade: Alice=%d Bob=%d, got Alice=%d Bob=%d",
			wantA, wantB, hub.players["p1"].Score, hub.players["p2"].Score)
	}
	hub.mu.Unlock()
}

func TestCardRollEveryoneMode(t *testing.T) {
	// Unit check: all 4 connected players receive a roll when CardRollEveryone is set.
	hub := makeCardTestHub(2, []string{"Alice", "Bob", "Carol", "Dave"})
	hub.mu.Lock()
	hub.cardRollMode = CardRollEveryone
	hub.startRoundLocked()
	hub.players["p1"].RoundAnswered = true
	hub.players["p1"].RoundCorrect = true
	hub.players["p1"].RoundPoints = 950
	hub.players["p2"].RoundAnswered = true
	hub.players["p2"].RoundCorrect = true
	hub.players["p2"].RoundPoints = 800
	hub.endRoundLocked()

	rolled := 0
	for _, pid := range hub.playerOrder {
		p := hub.players[pid]
		if p.PendingRoll != nil && !p.RollResolved {
			rolled++
		}
	}
	if rolled != 4 || len(hub.roundCardEvents) != 4 {
		hub.stopRevealTimerLocked()
		hub.mu.Unlock()
		t.Fatalf("expected all 4 players to roll in everyone mode, got rolled=%d events=%d", rolled, len(hub.roundCardEvents))
	}
	hub.stopRevealTimerLocked()
	hub.mu.Unlock()

	// WebSocket check: SET_CARDS_MODE & START_GAME propagate card_roll_mode in StateMsg.
	wsHub := makeCardTestHub(2, nil)
	srv := newWSTestServer(wsHub)
	defer srv.Close()

	wsBase := "ws" + strings.TrimPrefix(srv.URL, "http")
	hostConn, _, err := websocket.DefaultDialer.Dial(wsBase+"/ws?role=host", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer hostConn.Close()
	initLobby := readWSState(t, hostConn, PhaseLobby)
	if initLobby.CardRollMode != CardRollBottomHalf {
		t.Fatalf("expected default CardRollMode=%q, got %q", CardRollBottomHalf, initLobby.CardRollMode)
	}

	if err := hostConn.WriteJSON(InboundMsg{
		Type:         "SET_CARDS_MODE",
		CardsEnabled: boolPtr(true),
		CardRollMode: CardRollEveryone,
	}); err != nil {
		t.Fatal(err)
	}
	updatedLobby := readWSStateMatching(t, hostConn, func(st StateMsg) bool {
		return st.CardsEnabled && st.CardRollMode == CardRollEveryone
	})
	if updatedLobby.CardRollMode != CardRollEveryone {
		t.Fatalf("expected updated CardRollMode=%q", CardRollEveryone)
	}

	if err := hostConn.WriteJSON(InboundMsg{
		Type:         "START_GAME",
		PlaylistID:   "cards-pack",
		CardsEnabled: boolPtr(true),
		CardRollMode: CardRollEveryone,
	}); err != nil {
		t.Fatal(err)
	}
	playing := readWSState(t, hostConn, PhasePlaying)
	if playing.CardRollMode != CardRollEveryone {
		t.Fatalf("expected PLAYING StateMsg CardRollMode=%q, got %q", CardRollEveryone, playing.CardRollMode)
	}
}

func TestTurkeyStreakBonusesAndReset(t *testing.T) {
	// Part 1: Full 3-round Turkey streak (1 -> 2 (+500) -> 3 (+1500) -> cleared in round 4).
	hub := makeCardTestHub(6, []string{"Alice", "Bob"})
	c1 := &Client{hub: hub, role: RolePlayer, playerID: "p1", send: make(chan []byte, 16)}
	c2 := &Client{hub: hub, role: RolePlayer, playerID: "p2", send: make(chan []byte, 16)}

	hub.mu.Lock()
	hub.startRoundLocked()
	hub.endRoundLocked()
	hub.players["p1"].Hand = []cards.Card{
		mustCardByID(t, "tk1", cards.IDTurkey),
		mustCardByID(t, "tk2", cards.IDTurkey),
	}
	for _, p := range hub.players {
		p.RollResolved = true
		p.PendingRoll = nil
	}
	hub.mu.Unlock()

	hub.handlePlayCard(c1, "tk1", "")
	hub.mu.Lock()
	var foundPlayEvent bool
	for _, ev := range hub.roundCardEvents {
		if ev.CardID == cards.IDTurkey && ev.Kind == cards.EventKindPlay && ev.Text == "🦃 Alice played Turkey!" {
			foundPlayEvent = true
		}
	}
	if !foundPlayEvent {
		t.Fatalf("expected '🦃 Alice played Turkey!' event, got %+v", hub.roundCardEvents)
	}
	// Duplicate play while queued must be rejected without consuming tk2.
	hub.players["p1"].CardPlayedThisBreak = false
	hub.mu.Unlock()

	hub.handlePlayCard(c1, "tk2", "")
	hub.mu.Lock()
	if len(hub.players["p1"].Hand) != 1 || hub.players["p1"].Hand[0].InstanceID != "tk2" {
		hub.mu.Unlock()
		t.Fatalf("expected duplicate queued Turkey to be rejected without consuming card, got hand=%+v", hub.players["p1"].Hand)
	}
	hub.mu.Unlock()

	// Advance to Round 2 (streak round 1).
	hub.handleCardReady(c2)
	hub.mu.Lock()
	if !hub.players["p1"].TurkeyActive || hub.players["p1"].TurkeyStreak != 0 || !hub.players["p1"].ActiveEffects.Turkey {
		hub.mu.Unlock()
		t.Fatalf("expected Turkey active entering round 2, got active=%v streak=%d eff=%v", hub.players["p1"].TurkeyActive, hub.players["p1"].TurkeyStreak, hub.players["p1"].ActiveEffects.Turkey)
	}
	correct2 := hub.correctIndex
	hub.mu.Unlock()

	// Correct on Round 2 -> streak=1, no bonus yet.
	hub.handleSubmitAnswer(c1, 2, correct2)
	hub.mu.Lock()
	base2 := hub.players["p1"].RoundPoints
	scoreBeforeSettle2 := hub.players["p1"].Score
	hub.endRoundLocked()
	if hub.players["p1"].TurkeyStreak != 1 || !hub.players["p1"].TurkeyActive {
		hub.mu.Unlock()
		t.Fatalf("expected streak=1 & active after round 2 correct, got streak=%d active=%v", hub.players["p1"].TurkeyStreak, hub.players["p1"].TurkeyActive)
	}
	if hub.players["p1"].RoundPoints != base2 || hub.players["p1"].Score != scoreBeforeSettle2 {
		hub.mu.Unlock()
		t.Fatalf("expected no Turkey bonus at streak=1, got roundPts=%d (want %d) score=%d (want %d)", hub.players["p1"].RoundPoints, base2, hub.players["p1"].Score, scoreBeforeSettle2)
	}
	// Duplicate play while active must also be rejected without consuming tk2.
	for _, p := range hub.players {
		p.RollResolved = true
		p.PendingRoll = nil
		p.CardPlayedThisBreak = false
		p.CardBreakReady = false
	}
	hub.mu.Unlock()

	hub.handlePlayCard(c1, "tk2", "")
	hub.mu.Lock()
	if len(hub.players["p1"].Hand) != 1 || hub.players["p1"].Hand[0].InstanceID != "tk2" {
		hub.mu.Unlock()
		t.Fatalf("expected duplicate active Turkey to be rejected without consuming card, got hand=%+v", hub.players["p1"].Hand)
	}
	hub.mu.Unlock()

	// Advance to Round 3 (streak round 2 -> +500 bonus).
	hub.handleCardReady(c1)
	hub.handleCardReady(c2)
	hub.mu.Lock()
	if !hub.players["p1"].ActiveEffects.Turkey {
		hub.mu.Unlock()
		t.Fatalf("expected Turkey carried forward into round 3 ActiveEffects")
	}
	correct3 := hub.correctIndex
	hub.mu.Unlock()

	hub.handleSubmitAnswer(c1, 3, correct3)
	hub.mu.Lock()
	base3 := hub.players["p1"].RoundPoints
	scoreBeforeSettle3 := hub.players["p1"].Score
	hub.endRoundLocked()
	if hub.players["p1"].TurkeyStreak != 2 || !hub.players["p1"].TurkeyActive {
		hub.mu.Unlock()
		t.Fatalf("expected streak=2 & active after round 3 correct, got streak=%d active=%v", hub.players["p1"].TurkeyStreak, hub.players["p1"].TurkeyActive)
	}
	if hub.players["p1"].RoundPoints != base3+cards.TurkeyDoubleBonus || hub.players["p1"].Score != scoreBeforeSettle3+cards.TurkeyDoubleBonus {
		hub.mu.Unlock()
		t.Fatalf("expected +%d Turkey double bonus at streak=2, got roundPts=%d score=%d", cards.TurkeyDoubleBonus, hub.players["p1"].RoundPoints, hub.players["p1"].Score)
	}
	if len(hub.players["p1"].RoundCardNotes) == 0 || !strings.Contains(hub.players["p1"].RoundCardNotes[0], "+500") {
		hub.mu.Unlock()
		t.Fatalf("expected RoundCardNotes to mention +500, got %v", hub.players["p1"].RoundCardNotes)
	}
	var foundDoubleEvent bool
	for _, ev := range hub.roundCardEvents {
		if ev.CardID == cards.IDTurkey && strings.Contains(ev.Text, "+500") {
			foundDoubleEvent = true
		}
	}
	if !foundDoubleEvent {
		hub.mu.Unlock()
		t.Fatalf("expected +500 Turkey feed event, got %+v", hub.roundCardEvents)
	}
	hub.stopRevealTimerLocked()

	// Advance to Round 4 (streak round 3 -> +1500 bonus & complete).
	hub.startRoundLocked()
	if !hub.players["p1"].ActiveEffects.Turkey {
		hub.mu.Unlock()
		t.Fatalf("expected Turkey carried forward into round 4 ActiveEffects")
	}
	correct4 := hub.correctIndex
	hub.mu.Unlock()

	hub.handleSubmitAnswer(c1, 4, correct4)
	hub.mu.Lock()
	base4 := hub.players["p1"].RoundPoints
	scoreBeforeSettle4 := hub.players["p1"].Score
	hub.endRoundLocked()
	if hub.players["p1"].TurkeyActive || hub.players["p1"].TurkeyStreak != 0 {
		hub.mu.Unlock()
		t.Fatalf("expected Turkey completed after 3 in a row, got active=%v streak=%d", hub.players["p1"].TurkeyActive, hub.players["p1"].TurkeyStreak)
	}
	if hub.players["p1"].RoundPoints != base4+cards.TurkeyTripleBonus || hub.players["p1"].Score != scoreBeforeSettle4+cards.TurkeyTripleBonus {
		hub.mu.Unlock()
		t.Fatalf("expected +%d Turkey triple bonus at streak=3, got roundPts=%d score=%d", cards.TurkeyTripleBonus, hub.players["p1"].RoundPoints, hub.players["p1"].Score)
	}
	var foundTripleEvent bool
	for _, ev := range hub.roundCardEvents {
		if ev.CardID == cards.IDTurkey && strings.Contains(ev.Text, "+1500") {
			foundTripleEvent = true
		}
	}
	if !foundTripleEvent {
		hub.mu.Unlock()
		t.Fatalf("expected +1500 Turkey feed event, got %+v", hub.roundCardEvents)
	}
	hub.stopRevealTimerLocked()

	// Round 5 should have no Turkey active and no bonus.
	hub.startRoundLocked()
	if hub.players["p1"].ActiveEffects.Turkey {
		hub.mu.Unlock()
		t.Fatalf("expected Turkey cleared in round 5")
	}
	hub.mu.Unlock()

	// Part 2: Missing after 1 correct cancels Turkey so next correct grants no bonus.
	hub2 := makeCardTestHub(4, []string{"Alice", "Bob"})
	a1 := &Client{hub: hub2, role: RolePlayer, playerID: "p1", send: make(chan []byte, 16)}
	a2 := &Client{hub: hub2, role: RolePlayer, playerID: "p2", send: make(chan []byte, 16)}

	hub2.mu.Lock()
	hub2.startRoundLocked()
	hub2.endRoundLocked()
	hub2.players["p1"].Hand = []cards.Card{mustCardByID(t, "tk-miss", cards.IDTurkey)}
	for _, p := range hub2.players {
		p.RollResolved = true
		p.PendingRoll = nil
	}
	hub2.mu.Unlock()

	hub2.handlePlayCard(a1, "tk-miss", "")
	hub2.handleCardReady(a2)

	// Round 2 correct -> streak=1.
	hub2.mu.Lock()
	cIdx2 := hub2.correctIndex
	hub2.mu.Unlock()
	hub2.handleSubmitAnswer(a1, 2, cIdx2)
	hub2.mu.Lock()
	hub2.endRoundLocked()
	hub2.stopRevealTimerLocked()
	hub2.startRoundLocked()
	wIdx3 := wrongChoiceIndex(hub2.correctIndex)
	hub2.mu.Unlock()

	// Round 3 wrong -> cancels Turkey.
	hub2.handleSubmitAnswer(a1, 3, wIdx3)
	hub2.mu.Lock()
	hub2.endRoundLocked()
	if hub2.players["p1"].TurkeyActive || hub2.players["p1"].TurkeyStreak != 0 {
		hub2.mu.Unlock()
		t.Fatalf("expected miss to cancel Turkey, got active=%v streak=%d", hub2.players["p1"].TurkeyActive, hub2.players["p1"].TurkeyStreak)
	}
	hub2.stopRevealTimerLocked()
	hub2.startRoundLocked()
	cIdx4 := hub2.correctIndex
	hub2.mu.Unlock()

	// Round 4 correct -> no bonus.
	hub2.handleSubmitAnswer(a1, 4, cIdx4)
	hub2.mu.Lock()
	base4Miss := hub2.players["p1"].RoundPoints
	hub2.endRoundLocked()
	if hub2.players["p1"].RoundPoints != base4Miss {
		hub2.mu.Unlock()
		t.Fatalf("expected no bonus after broken streak, got %d (want %d)", hub2.players["p1"].RoundPoints, base4Miss)
	}
	hub2.mu.Unlock()
}

func readAnswerResultFromChan(t *testing.T, ch <-chan []byte) AnswerResultMsg {
	t.Helper()
	for {
		select {
		case raw := <-ch:
			var probe struct {
				Type string `json:"type"`
			}
			if err := json.Unmarshal(raw, &probe); err != nil {
				t.Fatalf("failed to unmarshal message: %v", err)
			}
			if probe.Type == "ANSWER_RESULT" {
				var res AnswerResultMsg
				if err := json.Unmarshal(raw, &res); err != nil {
					t.Fatalf("failed to unmarshal ANSWER_RESULT: %v", err)
				}
				return res
			}
		default:
			t.Fatalf("expected ANSWER_RESULT message in client channel, found none")
		}
	}
}

func drainClientChan(ch <-chan []byte) {
	for {
		select {
		case <-ch:
		default:
			return
		}
	}
}

func TestMoneybagsRoomWideLifecycle(t *testing.T) {
	hub := makeCardTestHub(4, []string{"Caster", "Shielded", "Reflected", "Other"})
	hostC := &Client{hub: hub, role: RoleHost, send: make(chan []byte, 32)}
	c0 := &Client{hub: hub, role: RolePlayer, playerID: "p1", send: make(chan []byte, 32)}
	c1 := &Client{hub: hub, role: RolePlayer, playerID: "p2", send: make(chan []byte, 32)}
	c2 := &Client{hub: hub, role: RolePlayer, playerID: "p3", send: make(chan []byte, 32)}
	c3 := &Client{hub: hub, role: RolePlayer, playerID: "p4", send: make(chan []byte, 32)}

	hub.mu.Lock()
	hub.startRoundLocked()
	hub.endRoundLocked()
	hub.players["p1"].Hand = []cards.Card{mustCardByID(t, "mb1", cards.IDMoneybags)}
	hub.players["p2"].Hand = []cards.Card{mustCardByID(t, "sh1", cards.IDShield)}
	hub.players["p3"].Hand = []cards.Card{mustCardByID(t, "rf1", cards.IDReflect)}
	hub.players["p4"].Hand = []cards.Card{mustCardByID(t, "mb2", cards.IDMoneybags)}
	for _, p := range hub.players {
		p.RollResolved = true
		p.PendingRoll = nil
	}
	hub.mu.Unlock()

	hub.handlePlayCard(c1, "sh1", "")
	hub.handlePlayCard(c2, "rf1", "")
	hub.handlePlayCard(c0, "mb1", "")

	hub.mu.Lock()
	var breakHost, breakOther StateMsg
	_ = json.Unmarshal(hub.marshalStateLocked(hostC), &breakHost)
	_ = json.Unmarshal(hub.marshalStateLocked(c3), &breakOther)
	var foundMoneybagsEvent bool
	for _, ev := range hub.roundCardEvents {
		if ev.CardID == cards.IDMoneybags && ev.Kind == cards.EventKindPlay {
			foundMoneybagsEvent = true
		}
	}
	hub.mu.Unlock()

	if !breakHost.NextRoundMoneybags || !breakOther.NextRoundMoneybags {
		t.Fatalf("expected NextRoundMoneybags=true during break, host=%v other=%v", breakHost.NextRoundMoneybags, breakOther.NextRoundMoneybags)
	}
	if !foundMoneybagsEvent {
		t.Fatalf("expected Moneybags play event in roundCardEvents")
	}

	// Second player also plays Moneybags (idempotent) -> advances to round 2.
	hub.handlePlayCard(c3, "mb2", "")

	hub.mu.Lock()
	if hub.phase != PhasePlaying || hub.roundNumber != 2 {
		hub.mu.Unlock()
		t.Fatalf("expected round 2 PLAYING, got phase=%s round=%d", hub.phase, hub.roundNumber)
	}
	for label, cl := range map[string]*Client{"host": hostC, "caster": c0, "shielded": c1, "reflected": c2, "other": c3} {
		var st StateMsg
		_ = json.Unmarshal(hub.marshalStateLocked(cl), &st)
		if !st.MoneybagsRound || st.NextRoundMoneybags || st.MoneybagsPtsPerTap != cards.MoneybagsPointsPerTap {
			hub.mu.Unlock()
			t.Fatalf("expected %s round 2 MoneybagsRound=true pts=%d, got active=%v next=%v pts=%d", label, cards.MoneybagsPointsPerTap, st.MoneybagsRound, st.NextRoundMoneybags, st.MoneybagsPtsPerTap)
		}
	}

	// Advancing to round 3 resets MoneybagsRound.
	hub.startRoundLocked()
	var play3State StateMsg
	_ = json.Unmarshal(hub.marshalStateLocked(c0), &play3State)
	if play3State.MoneybagsRound || play3State.NextRoundMoneybags || play3State.MoneybagsPtsPerTap != 0 {
		hub.mu.Unlock()
		t.Fatalf("expected round 3 Moneybags reset, got active=%v next=%v pts=%d", play3State.MoneybagsRound, play3State.NextRoundMoneybags, play3State.MoneybagsPtsPerTap)
	}
	hub.mu.Unlock()
}

func TestMoneybagsTappingRateLimitMultiplierAndSettlement(t *testing.T) {
	hub := makeCardTestHub(4, []string{"Alice", "Bob", "Carol"})
	c1 := &Client{hub: hub, role: RolePlayer, playerID: "p1", send: make(chan []byte, 32)}
	c2 := &Client{hub: hub, role: RolePlayer, playerID: "p2", send: make(chan []byte, 32)}
	c3 := &Client{hub: hub, role: RolePlayer, playerID: "p3", send: make(chan []byte, 32)}

	hub.mu.Lock()
	hub.startRoundLocked()
	hub.endRoundLocked()
	hub.players["p1"].Hand = []cards.Card{mustCardByID(t, "mb1", cards.IDMoneybags)}
	hub.players["p2"].Hand = []cards.Card{mustCardByID(t, "dp1", cards.IDDoublePoints)}
	hub.players["p3"].Hand = []cards.Card{mustCardByID(t, "pg1", cards.IDPiggyback)}
	// Also apply Turkey to Alice (start streak = 1 via round 2) and Pickpocket Alice from Carol.
	hub.players["p1"].TurkeyActive = true
	hub.players["p1"].TurkeyStreak = 1
	cards.ApplyEffect(&hub.players["p1"].NextRoundEffects, mustCardByID(t, "pk1", cards.IDPickpocket), "p3", "Carol")
	for _, p := range hub.players {
		p.RollResolved = true
		p.PendingRoll = nil
	}
	hub.mu.Unlock()

	hub.handlePlayCard(c1, "mb1", "")
	hub.handlePlayCard(c2, "dp1", "")
	hub.handlePlayCard(c3, "pg1", "p1")

	hub.mu.Lock()
	correctIdx := hub.correctIndex
	hub.mu.Unlock()

	// Alice taps once -> +50, round stays PLAYING.
	drainClientChan(c1.send)
	hub.handleSubmitAnswer(c1, 2, correctIdx)
	res1 := readAnswerResultFromChan(t, c1.send)
	if !res1.MoneybagsActive || !res1.Correct || res1.Points != 50 || res1.DeltaPoints != 50 || res1.MoneybagsTaps != 1 {
		t.Fatalf("unexpected Alice tap 1 result: %+v", res1)
	}

	// Immediate duplicate tap within 80ms must be ignored.
	drainClientChan(c1.send)
	hub.handleSubmitAnswer(c1, 2, correctIdx)
	select {
	case raw := <-c1.send:
		t.Fatalf("expected rapid tap within min interval to be ignored, got %s", string(raw))
	default:
	}

	// Rewind LastMoneybagsTapAt to test spaced taps without sleeping.
	hub.mu.Lock()
	hub.players["p1"].LastMoneybagsTapAt = time.Now().Add(-cards.MoneybagsMinTapIntervalMs * time.Millisecond * 2)
	if hub.phase != PhasePlaying {
		hub.mu.Unlock()
		t.Fatalf("expected round to remain PLAYING while Moneybags tapping, got %s", hub.phase)
	}
	hub.mu.Unlock()

	// Alice taps 2nd & 3rd times -> 150 total.
	drainClientChan(c1.send)
	hub.handleSubmitAnswer(c1, 2, correctIdx)
	res2 := readAnswerResultFromChan(t, c1.send)
	if res2.Points != 100 || res2.MoneybagsTaps != 2 || res2.DeltaPoints != 50 {
		t.Fatalf("unexpected Alice tap 2 result: %+v", res2)
	}
	hub.mu.Lock()
	hub.players["p1"].LastMoneybagsTapAt = time.Now().Add(-cards.MoneybagsMinTapIntervalMs * time.Millisecond * 2)
	hub.mu.Unlock()
	drainClientChan(c1.send)
	hub.handleSubmitAnswer(c1, 2, correctIdx)
	res3 := readAnswerResultFromChan(t, c1.send)
	if res3.Points != 150 || res3.MoneybagsTaps != 3 {
		t.Fatalf("unexpected Alice tap 3 result: %+v", res3)
	}

	// Bob (Double Points 2x) taps twice slightly later -> +100, +200 total.
	hub.mu.Lock()
	hub.roundStartedAt = time.Now().Add(-500 * time.Millisecond)
	hub.mu.Unlock()
	drainClientChan(c2.send)
	hub.handleSubmitAnswer(c2, 2, correctIdx)
	bRes1 := readAnswerResultFromChan(t, c2.send)
	if bRes1.Points != 100 || bRes1.DeltaPoints != 100 || bRes1.Multiplier != 2 {
		t.Fatalf("unexpected Bob tap 1 result: %+v", bRes1)
	}
	hub.mu.Lock()
	hub.players["p2"].LastMoneybagsTapAt = time.Now().Add(-cards.MoneybagsMinTapIntervalMs * time.Millisecond * 2)
	hub.mu.Unlock()
	drainClientChan(c2.send)
	hub.handleSubmitAnswer(c2, 2, correctIdx)
	bRes2 := readAnswerResultFromChan(t, c2.send)
	if bRes2.Points != 200 || bRes2.DeltaPoints != 100 {
		t.Fatalf("unexpected Bob tap 2 result: %+v", bRes2)
	}

	// Spyware / state check while Alice is still active (RoundAnswered=false).
	hub.mu.Lock()
	if hub.players["p1"].RoundAnswered || hub.players["p1"].Score != 0 {
		hub.mu.Unlock()
		t.Fatalf("expected Alice RoundAnswered=false and banked score not yet committed, got answered=%v score=%d", hub.players["p1"].RoundAnswered, hub.players["p1"].Score)
	}
	hub.endRoundLocked()

	p1 := hub.players["p1"]
	p2 := hub.players["p2"]
	p3 := hub.players["p3"]
	hub.mu.Unlock()

	if !p1.RoundAnswered || !p1.RoundCorrect || !p2.RoundAnswered || !p2.RoundCorrect {
		t.Fatalf("expected Alice and Bob finalized as answered & correct, got p1=(%v,%v) p2=(%v,%v)", p1.RoundAnswered, p1.RoundCorrect, p2.RoundAnswered, p2.RoundCorrect)
	}
	// Alice earned 150, Carol pickpocketed 40% (60), Alice got Turkey 2-in-a-row (+500) -> 150 - 60 + 500 = 590.
	if p1.Score != 590 {
		t.Fatalf("expected Alice final score 590 (150 - 60 pickpocket + 500 turkey), got %d (notes=%v)", p1.Score, p1.RoundCardNotes)
	}
	if p2.Score != 200 {
		t.Fatalf("expected Bob final score 200, got %d", p2.Score)
	}
	// Carol piggybacked 75% of 150 (113) + pickpocketed 40% of 150 (60) = 173.
	if p3.Score != 173 {
		t.Fatalf("expected Carol final score 173 (113 piggyback + 60 pickpocket), got %d (notes=%v)", p3.Score, p3.RoundCardNotes)
	}
	if hub.choiceCounts[correctIdx] != 2 {
		t.Fatalf("expected choiceCounts[correct]=2, got %d", hub.choiceCounts[correctIdx])
	}
	if hub.fastest == nil || hub.fastest.PlayerID != "p1" {
		t.Fatalf("expected Alice as fastest answer, got %+v", hub.fastest)
	}
}

func TestMoneybagsBustAndWipe(t *testing.T) {
	hub := makeCardTestHub(4, []string{"Alice", "Bob"})
	c1 := &Client{hub: hub, role: RolePlayer, playerID: "p1", send: make(chan []byte, 32)}
	c2 := &Client{hub: hub, role: RolePlayer, playerID: "p2", send: make(chan []byte, 32)}

	hub.mu.Lock()
	hub.startRoundLocked()
	hub.endRoundLocked()
	hub.players["p1"].Hand = []cards.Card{mustCardByID(t, "mb1", cards.IDMoneybags)}
	for _, p := range hub.players {
		p.RollResolved = true
		p.PendingRoll = nil
	}
	hub.mu.Unlock()

	hub.handlePlayCard(c1, "mb1", "")
	hub.handleCardReady(c2)

	hub.mu.Lock()
	correctIdx := hub.correctIndex
	wrongIdx := wrongChoiceIndex(correctIdx)
	hub.mu.Unlock()

	// Alice banks 3 taps (+150).
	for i := 0; i < 3; i++ {
		hub.mu.Lock()
		hub.players["p1"].LastMoneybagsTapAt = time.Now().Add(-cards.MoneybagsMinTapIntervalMs * time.Millisecond * 2)
		hub.mu.Unlock()
		drainClientChan(c1.send)
		hub.handleSubmitAnswer(c1, 2, correctIdx)
		_ = readAnswerResultFromChan(t, c1.send)
	}

	// Alice taps wrong -> busted & wiped!
	drainClientChan(c1.send)
	hub.handleSubmitAnswer(c1, 2, wrongIdx)
	bustRes := readAnswerResultFromChan(t, c1.send)
	if !bustRes.Busted || bustRes.Correct || bustRes.WipedPoints != 150 || bustRes.Points != 0 || bustRes.TotalScore != 0 {
		t.Fatalf("unexpected Alice bust result: %+v", bustRes)
	}

	hub.mu.Lock()
	if hub.phase != PhasePlaying {
		hub.mu.Unlock()
		t.Fatalf("expected round to stay PLAYING while Bob hasn't busted, got %s", hub.phase)
	}
	if !hub.players["p1"].RoundMoneybagsBusted || hub.players["p1"].RoundPoints != 0 || hub.players["p1"].RoundMoneybagsTaps != 0 {
		hub.mu.Unlock()
		t.Fatalf("unexpected Alice busted state: %+v", hub.players["p1"])
	}
	hub.mu.Unlock()

	// Further taps by Alice are ignored.
	drainClientChan(c1.send)
	hub.handleSubmitAnswer(c1, 2, correctIdx)
	select {
	case raw := <-c1.send:
		t.Fatalf("expected busted player's tap to be ignored, got %s", string(raw))
	default:
	}

	// Bob also busts -> all connected answered -> round ends immediately!
	drainClientChan(c2.send)
	hub.handleSubmitAnswer(c2, 2, wrongIdx)
	bBust := readAnswerResultFromChan(t, c2.send)
	if !bBust.Busted || bBust.WipedPoints != 0 {
		t.Fatalf("unexpected Bob bust result: %+v", bBust)
	}
	hub.mu.Lock()
	phase := hub.phase
	hub.mu.Unlock()
	if phase != PhaseReveal {
		t.Fatalf("expected PhaseReveal after all connected players busted, got %s", phase)
	}
}

func TestMoneybagsSecondChanceAndHighRoller(t *testing.T) {
	hub := makeCardTestHub(4, []string{"Safe", "Risky"})
	c1 := &Client{hub: hub, role: RolePlayer, playerID: "p1", send: make(chan []byte, 32)}
	c2 := &Client{hub: hub, role: RolePlayer, playerID: "p2", send: make(chan []byte, 32)}

	hub.mu.Lock()
	hub.startRoundLocked()
	hub.endRoundLocked()
	hub.players["p1"].Hand = []cards.Card{mustCardByID(t, "sc1", cards.IDSecondChance)}
	hub.players["p2"].Hand = []cards.Card{mustCardByID(t, "hr1", cards.IDHighRoller)}
	hub.nextRoundMoneybags = true
	for _, p := range hub.players {
		p.RollResolved = true
		p.PendingRoll = nil
	}
	hub.mu.Unlock()

	hub.handlePlayCard(c1, "sc1", "")
	hub.handlePlayCard(c2, "hr1", "")

	hub.mu.Lock()
	correctIdx := hub.correctIndex
	wrongIdx := wrongChoiceIndex(correctIdx)
	hub.mu.Unlock()

	// Safe banks 1 tap (+50), hits wrong -> Second Chance saves banked points!
	drainClientChan(c1.send)
	hub.handleSubmitAnswer(c1, 2, correctIdx)
	_ = readAnswerResultFromChan(t, c1.send)

	drainClientChan(c1.send)
	hub.handleSubmitAnswer(c1, 2, wrongIdx)
	saveRes := readAnswerResultFromChan(t, c1.send)
	if !saveRes.RetryAllowed || saveRes.Busted || saveRes.Points != 50 || saveRes.MoneybagsTaps != 1 || saveRes.TotalScore != 50 {
		t.Fatalf("expected Second Chance to save Safe's banked points, got %+v", saveRes)
	}

	// Safe taps correct again -> +100!
	hub.mu.Lock()
	hub.players["p1"].LastMoneybagsTapAt = time.Now().Add(-cards.MoneybagsMinTapIntervalMs * time.Millisecond * 2)
	hub.mu.Unlock()
	drainClientChan(c1.send)
	hub.handleSubmitAnswer(c1, 2, correctIdx)
	tapAfterSave := readAnswerResultFromChan(t, c1.send)
	if !tapAfterSave.MoneybagsActive || tapAfterSave.Points != 100 || tapAfterSave.MoneybagsTaps != 2 {
		t.Fatalf("expected Safe to keep banking after Second Chance, got %+v", tapAfterSave)
	}

	// Risky (High Roller 3x / -500) banks 1 tap (+150), then misses -> wipes 150 and applies -500!
	drainClientChan(c2.send)
	hub.handleSubmitAnswer(c2, 2, correctIdx)
	hrTap := readAnswerResultFromChan(t, c2.send)
	if hrTap.Points != 150 || hrTap.Multiplier != 3 {
		t.Fatalf("expected High Roller tap to earn 150 (3x), got %+v", hrTap)
	}

	drainClientChan(c2.send)
	hub.handleSubmitAnswer(c2, 2, wrongIdx)
	hrBust := readAnswerResultFromChan(t, c2.send)
	if !hrBust.Busted || hrBust.WipedPoints != 150 || hrBust.Points != -cards.HighRollerPenalty || hrBust.TotalScore != -cards.HighRollerPenalty {
		t.Fatalf("expected High Roller bust to wipe 150 and apply -%d, got %+v", cards.HighRollerPenalty, hrBust)
	}

	hub.mu.Lock()
	hub.endRoundLocked()
	safeScore := hub.players["p1"].Score
	riskyScore := hub.players["p2"].Score
	hub.mu.Unlock()
	if safeScore != 100 || riskyScore != -cards.HighRollerPenalty {
		t.Fatalf("expected final scores safe=100 risky=-%d, got safe=%d risky=%d", cards.HighRollerPenalty, safeScore, riskyScore)
	}
}

func TestBombCardGameplay(t *testing.T) {
	// Part 1: Play Bomb, promote to ActiveEffects, enforce fuse detonation, grace period, and reveal note.
	hub := makeCardTestHub(4, []string{"Attacker", "Victim", "FastVictim"})
	cAtt := &Client{hub: hub, role: RolePlayer, playerID: "p1", send: make(chan []byte, 32)}
	cVic := &Client{hub: hub, role: RolePlayer, playerID: "p2", send: make(chan []byte, 32)}
	cFast := &Client{hub: hub, role: RolePlayer, playerID: "p3", send: make(chan []byte, 32)}

	hub.mu.Lock()
	hub.startRoundLocked()
	hub.endRoundLocked()
	hub.players["p1"].Hand = []cards.Card{mustCardByID(t, "b-vic", cards.IDBomb)}
	hub.players["p2"].Hand = []cards.Card{mustCardByID(t, "b-fast", cards.IDBomb)}
	for _, p := range hub.players {
		p.RollResolved = true
		p.PendingRoll = nil
	}
	hub.mu.Unlock()

	hub.handlePlayCard(cAtt, "b-vic", "p2")
	hub.handlePlayCard(cVic, "b-fast", "p3")

	hub.mu.Lock()
	if !hub.players["p2"].NextRoundEffects.Bomb || !hub.players["p3"].NextRoundEffects.Bomb {
		hub.mu.Unlock()
		t.Fatalf("expected NextRoundEffects.Bomb queued on both targets")
	}
	hub.mu.Unlock()

	hub.handleCardReady(cFast)

	hub.mu.Lock()
	if hub.phase != PhasePlaying || hub.roundNumber != 2 {
		hub.mu.Unlock()
		t.Fatalf("expected round 2 PLAYING, got phase=%s round=%d", hub.phase, hub.roundNumber)
	}
	if !hub.players["p2"].ActiveEffects.Bomb || !hub.players["p3"].ActiveEffects.Bomb {
		hub.mu.Unlock()
		t.Fatalf("expected ActiveEffects.Bomb promoted on both targets")
	}
	var vicState StateMsg
	_ = json.Unmarshal(hub.marshalStateLocked(cVic), &vicState)
	if vicState.Me.ActiveEffects == nil || !vicState.Me.ActiveEffects.Bomb || vicState.Me.ActiveEffects.BombMs != cards.BombFuseMs {
		hub.mu.Unlock()
		t.Fatalf("expected Victim EffectsView Bomb=true BombMs=%d, got %+v", cards.BombFuseMs, vicState.Me.ActiveEffects)
	}
	correctIdx := hub.correctIndex
	hub.mu.Unlock()

	// FastVictim answers before fuse expires -> defuses bomb and scores points.
	hub.handleSubmitAnswer(cFast, 2, correctIdx)
	hub.handleSubmitAnswer(cAtt, 2, correctIdx)
	hub.mu.Lock()
	if !hub.players["p3"].RoundAnswered || !hub.players["p3"].RoundCorrect {
		hub.mu.Unlock()
		t.Fatalf("expected FastVictim to defuse bomb by answering before fuse")
	}
	// Shift roundStartedAt past BombFuseSec (6s) but before BombFuseSec+BombPostBlastGraceSec (8.2s).
	hub.roundStartedAt = time.Now().Add(-time.Duration(cards.BombFuseSec*1000+200) * time.Millisecond)
	hub.mu.Unlock()

	// Victim tries to answer after detonation -> rejected!
	hub.handleSubmitAnswer(cVic, 2, correctIdx)
	hub.mu.Lock()
	if hub.players["p2"].RoundAnswered {
		hub.mu.Unlock()
		t.Fatalf("expected Victim answer after BombFuseSec to be rejected")
	}
	if hub.allConnectedAnsweredLocked() {
		hub.mu.Unlock()
		t.Fatalf("expected allConnectedAnsweredLocked()=false during post-blast grace period")
	}
	// Advance past grace period -> Victim counts as done so round can reveal.
	hub.roundStartedAt = time.Now().Add(-time.Duration((cards.BombFuseSec+cards.BombPostBlastGraceSec)*1000+200) * time.Millisecond)
	if !hub.allConnectedAnsweredLocked() {
		hub.mu.Unlock()
		t.Fatalf("expected allConnectedAnsweredLocked()=true after post-blast grace period")
	}
	hub.endRoundLocked()
	vicNotes := strings.Join(hub.players["p2"].RoundCardNotes, " | ")
	fastNotes := strings.Join(hub.players["p3"].RoundCardNotes, " | ")
	hub.mu.Unlock()

	if !strings.Contains(vicNotes, "Bomb") {
		t.Fatalf("expected Victim reveal notes to mention Bomb, got %q", vicNotes)
	}
	if strings.Contains(fastNotes, "Bomb") {
		t.Fatalf("expected FastVictim who beat the fuse to have no Bomb note, got %q", fastNotes)
	}

	// Part 2: Shield blocks Bomb and Reverse reflects Bomb back onto sender.
	hub2 := makeCardTestHub(3, []string{"SenderA", "Shielded", "SenderB", "Reverser"})
	sA := &Client{hub: hub2, role: RolePlayer, playerID: "p1", send: make(chan []byte, 16)}
	sh := &Client{hub: hub2, role: RolePlayer, playerID: "p2", send: make(chan []byte, 16)}
	sB := &Client{hub: hub2, role: RolePlayer, playerID: "p3", send: make(chan []byte, 16)}
	rv := &Client{hub: hub2, role: RolePlayer, playerID: "p4", send: make(chan []byte, 16)}

	hub2.mu.Lock()
	hub2.startRoundLocked()
	hub2.endRoundLocked()
	hub2.players["p1"].Hand = []cards.Card{mustCardByID(t, "b1", cards.IDBomb)}
	hub2.players["p2"].Hand = []cards.Card{mustCardByID(t, "sh1", cards.IDShield)}
	hub2.players["p3"].Hand = []cards.Card{mustCardByID(t, "b2", cards.IDBomb)}
	hub2.players["p4"].Hand = []cards.Card{mustCardByID(t, "rv1", cards.IDReflect)}
	for _, p := range hub2.players {
		p.RollResolved = true
		p.PendingRoll = nil
	}
	hub2.mu.Unlock()

	hub2.handlePlayCard(sh, "sh1", "")
	hub2.handlePlayCard(sA, "b1", "p2")
	hub2.handlePlayCard(rv, "rv1", "")
	hub2.handlePlayCard(sB, "b2", "p4")

	hub2.mu.Lock()
	shieldedBombed := hub2.players["p2"].ActiveEffects.Bomb
	reverserBombed := hub2.players["p4"].ActiveEffects.Bomb
	senderBBombed := hub2.players["p3"].ActiveEffects.Bomb
	hub2.mu.Unlock()

	if shieldedBombed {
		t.Fatalf("expected Shield to block Bomb")
	}
	if reverserBombed {
		t.Fatalf("expected Reverse to deflect Bomb")
	}
	if !senderBBombed {
		t.Fatalf("expected Reverse to bounce Bomb back onto SenderB")
	}
}

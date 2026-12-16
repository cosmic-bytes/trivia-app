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

	if rolledCard.Category == cards.CategoryDebuff && p1Play2.Me.ActiveEffects == nil {
		t.Fatalf("expected Alice to have active debuff in round 2 from Bob's %s", rolledCard.ID)
	}
	if rolledCard.Category == cards.CategoryBuff && p2Play2.Me.ActiveEffects == nil {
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

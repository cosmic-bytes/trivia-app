package game

import (
	"encoding/json"
	"strings"
	"time"

	"music-trivia/internal/cards"
)

func (h *Hub) prepareBroadcastLocked() []outboundDelivery {
	deliveries := make([]outboundDelivery, 0, len(h.clients))
	for cl := range h.clients {
		if cl.role == RolePlayer && cl.playerID == "" {
			continue
		}
		data := h.marshalStateLocked(cl)
		deliveries = append(deliveries, outboundDelivery{client: cl, data: data})
	}
	return deliveries
}

func (h *Hub) playerCountsLocked() (connected, answered, cardReady int) {
	for _, p := range h.players {
		if p.Connected {
			connected++
			if p.RollResolved && p.CardBreakReady {
				cardReady++
			}
		}
		if p.RoundAnswered {
			answered++
		}
	}
	return connected, answered, cardReady
}

func (h *Hub) buildRoundPayloadLocked(c *Client, plPrefix string) *RoundPayload {
	if h.phase != PhasePlaying && h.phase != PhaseReveal {
		return nil
	}

	prompt := h.currentItem.Prompt
	if prompt == "" {
		prompt = "Answer the Question"
	}

	var choicesCopy []string
	if h.phase == PhasePlaying && h.audioPending {
		prompt = "Get Ready..."
		choicesCopy = []string{}
	} else {
		choicesCopy = make([]string, len(h.choices))
		copy(choicesCopy, h.choices)
		if h.phase == PhasePlaying && c.role == RolePlayer && c.playerID != "" {
			if p, ok := h.players[c.playerID]; ok {
				if p.ActiveEffects.RansomwareBy != "" && !p.ActiveEffects.RansomPaid && len(p.ActiveEffects.EncryptedChoices) == len(h.choices) {
					copy(choicesCopy, p.ActiveEffects.EncryptedChoices)
				} else if p.ActiveEffects.Scramble && len(p.ActiveEffects.ScrambledChoices) == len(h.choices) {
					copy(choicesCopy, p.ActiveEffects.ScrambledChoices)
				}
			}
		}
	}

	rp := &RoundPayload{
		Kind:         h.currentItem.Kind,
		QuestionType: h.questionType,
		Category:     h.currentItem.Category,
		Prompt:       prompt,
		Choices:      choicesCopy,
	}
	if h.currentItem.ImageFile != "" && !(h.phase == PhasePlaying && h.audioPending) {
		rp.ImageURL = plPrefix + strings.TrimPrefix(h.currentItem.ImageFile, "/")
	}
	if h.isClientAudioHostLocked(c) {
		if h.currentItem.AudioFile != "" {
			rp.AudioURL = plPrefix + strings.TrimPrefix(h.currentItem.AudioFile, "/")
		}
		// Expose the next round's audio URL to the active Music Host so it can preload in the background.
		if h.roundNumber >= 1 && h.roundNumber < len(h.queue) {
			nextItem := h.queue[h.roundNumber]
			if nextItem.AudioFile != "" {
				rp.NextAudioURL = plPrefix + strings.TrimPrefix(nextItem.AudioFile, "/")
			}
		}
	}
	if c.role == RoleHost {
		// Expose the next round's art/image URLs only to the host screen for preloading.
		if h.roundNumber >= 1 && h.roundNumber < len(h.queue) {
			nextItem := h.queue[h.roundNumber]
			if nextItem.RevealImageFile != "" {
				rp.NextArtURL = plPrefix + strings.TrimPrefix(nextItem.RevealImageFile, "/")
			}
			if nextItem.ImageFile != "" {
				rp.NextImageURL = plPrefix + strings.TrimPrefix(nextItem.ImageFile, "/")
			}
		}
	}
	if h.phase == PhaseReveal {
		if h.currentItem.RevealImageFile != "" {
			rp.ArtURL = plPrefix + strings.TrimPrefix(h.currentItem.RevealImageFile, "/")
		}
		rp.Title = h.currentItem.RevealTitle
		rp.Artist = h.currentItem.RevealSubline
		rp.Year = h.currentItem.RevealYear
		rp.Badge = h.currentItem.RevealBadge
		rp.Explanation = h.currentItem.Explanation
		idx := h.correctIndex
		rp.CorrectIndex = &idx
		if idx >= 0 && idx < len(h.choices) {
			rp.CorrectAnswer = h.choices[idx]
		}
		rp.ChoiceCounts = h.choiceCounts
		rp.Fastest = h.fastest
	}
	return rp
}

func (h *Hub) buildPlayerSelfStateLocked(c *Client, leaderboard []LeaderboardEntry) *PlayerSelfState {
	if c.role != RolePlayer || c.playerID == "" {
		return nil
	}
	p, ok := h.players[c.playerID]
	if !ok {
		return nil
	}

	rank := 0
	for _, e := range leaderboard {
		if e.PlayerID == p.ID {
			rank = e.Rank
			break
		}
	}

	var handCopy []cards.Card
	if len(p.Hand) > 0 {
		handCopy = append([]cards.Card(nil), p.Hand...)
	}
	var pendingRollCopy *cards.Card
	if p.PendingRoll != nil {
		cCopy := *p.PendingRoll
		pendingRollCopy = &cCopy
	}

	var cardNotesCopy []string
	if len(p.RoundCardNotes) > 0 {
		cardNotesCopy = append([]string(nil), p.RoundCardNotes...)
	}

	activeView := cards.ToEffectsView(p.ActiveEffects)
	if h.phase == PhasePlaying && !h.audioPending && activeView != nil && p.ActiveEffects.SpywareTargetID != "" {
		if target := h.players[p.ActiveEffects.SpywareTargetID]; target != nil && (target.RoundAnswered || target.RoundMoneybagsTaps > 0) && target.RoundChoice >= 0 {
			ch := target.RoundChoice
			activeView.SpywareChoice = &ch
		}
	}

	return &PlayerSelfState{
		ID:                  p.ID,
		Name:                p.Name,
		Score:               p.Score,
		Rank:                rank,
		Answered:            p.RoundAnswered,
		ChoiceIndex:         p.RoundChoice,
		Correct:             p.RoundCorrect,
		Points:              p.RoundPoints,
		ElapsedSec:          p.RoundElapsedSec,
		RoundMultiplier:     p.RoundMultiplier,
		CardNotes:           cardNotesCopy,
		Hand:                handCopy,
		PendingRoll:         pendingRollCopy,
		RollResolved:        p.RollResolved,
		CardPlayedThisBreak: p.CardPlayedThisBreak,
		CardBreakReady:      p.CardBreakReady,
		ActiveEffects:       activeView,
		IncomingEffects:     cards.ToEffectsView(p.NextRoundEffects),
		MoneybagsTaps:       p.RoundMoneybagsTaps,
		MoneybagsBusted:     p.RoundMoneybagsBusted,
	}
}

func (h *Hub) marshalStateLocked(c *Client) []byte {
	plTitle := ""
	plPrefix := ""
	plKind := h.playlistKind
	if pl := h.playlists[h.playlistID]; pl != nil {
		plTitle = pl.Title
		plPrefix = pl.URLPrefix
		plKind = pl.EffectiveKind()
	}

	connectedCount, answeredCount, cardReadyCount := h.playerCountsLocked()

	roundDur := h.effectiveRoundDurationLocked()
	var remainingMs int64
	if h.phase == PhasePlaying {
		if h.audioPending {
			remainingMs = roundDur.Milliseconds()
		} else {
			rem := roundDur - time.Since(h.roundStartedAt)
			if rem > 0 {
				remainingMs = rem.Milliseconds()
			}
		}
	}

	var autoNextRemainingMs int64
	if h.phase == PhaseReveal && h.autoAdvance && !h.revealAutoDeadline.IsZero() {
		rem := time.Until(h.revealAutoDeadline)
		if rem > 0 {
			autoNextRemainingMs = rem.Milliseconds()
		}
	}

	leaderboard := h.leaderboardLocked()
	roundPayload := h.buildRoundPayloadLocked(c, plPrefix)
	me := h.buildPlayerSelfStateLocked(c, leaderboard)

	cardBreakActive := h.isCardBreakActiveLocked()
	var cardEventsCopy []cards.Event
	if cardBreakActive && len(h.roundCardEvents) > 0 {
		cardEventsCopy = append([]cards.Event(nil), h.roundCardEvents...)
	}
	var catalogCopy []cards.Card
	if h.cardsEnabled {
		catalogCopy = cards.Catalog()
	}

	audioHostName := ""
	if h.audioHostPlayerID != "" {
		if p := h.players[h.audioHostPlayerID]; p != nil {
			audioHostName = p.Name
		}
	}

	moneybagsRound := h.phase == PhasePlaying && h.cardsEnabled && h.activeRoundMoneybags
	moneybagsPtsPerTap := 0
	if moneybagsRound {
		moneybagsPtsPerTap = cards.MoneybagsPointsPerTap
	}

	state := StateMsg{
		Type:                "STATE",
		Phase:               h.phase,
		PlaylistID:          h.playlistID,
		PlaylistTitle:       plTitle,
		PlaylistKind:        plKind,
		Mode:                h.mode,
		CardsEnabled:        h.cardsEnabled,
		CardRollMode:        normalizeCardRollMode(h.cardRollMode),
		CardBreakActive:     cardBreakActive,
		CardReadyCount:      cardReadyCount,
		CardEvents:          cardEventsCopy,
		CardCatalog:         catalogCopy,
		Round:               h.roundNumber,
		TotalRounds:         len(h.queue),
		RoundSeq:            h.roundSeq,
		RoundDurationMs:     roundDur.Milliseconds(),
		BlitzRound:          h.phase == PhasePlaying && h.cardsEnabled && h.activeRoundBlitz,
		NextRoundBlitz:      cardBreakActive && h.nextRoundBlitz,
		SlideRound:          h.phase == PhasePlaying && h.cardsEnabled && h.activeRoundSlide,
		NextRoundSlide:      cardBreakActive && h.nextRoundSlide,
		BlackoutRound:       h.phase == PhasePlaying && h.cardsEnabled && h.activeRoundBlackout,
		MoneybagsRound:      moneybagsRound,
		NextRoundMoneybags:  cardBreakActive && h.nextRoundMoneybags,
		MoneybagsPtsPerTap:  moneybagsPtsPerTap,
		AudioPending:        h.phase == PhasePlaying && h.audioPending,
		AudioHostPlayerID:   h.audioHostPlayerID,
		AudioHostName:       audioHostName,
		AudioHostReady:      h.audioHostPlayerID != "" && h.audioHostReady,
		IsAudioHost:         h.isClientAudioHostLocked(c),
		RemainingMs:         remainingMs,
		AutoAdvance:         h.autoAdvance,
		AutoAdvanceSec:      h.autoAdvanceSec,
		AutoNextRemainingMs: autoNextRemainingMs,
		AnsweredCount:       answeredCount,
		ConnectedCount:      connectedCount,
		RoundData:           roundPayload,
		Players:             leaderboard,
		SessionGamesPlayed:  h.sessionGamesPlayed,
		SessionLeaderboard:  h.sessionLeaderboardLocked(),
		Me:                  me,
	}
	b, _ := json.Marshal(state)
	return b
}

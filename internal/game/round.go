package game

import (
	"encoding/json"
	"fmt"
	"math"
	"math/rand"
	"strings"
	"time"

	"music-trivia/internal/cards"
	"music-trivia/internal/playlist"
)

func (h *Hub) stopAudioReadyTimerLocked() {
	if h.audioReadyTimer != nil {
		h.audioReadyTimer.Stop()
		h.audioReadyTimer = nil
	}
	h.audioPending = false
}

func (h *Hub) stopRoundTimerLocked() {
	h.stopAudioReadyTimerLocked()
	if h.roundTimer != nil {
		h.roundTimer.Stop()
		h.roundTimer = nil
	}
}

func (h *Hub) stopRevealTimerLocked() {
	if h.revealTimer != nil {
		h.revealTimer.Stop()
		h.revealTimer = nil
	}
	h.revealAutoDeadline = time.Time{}
}

func (h *Hub) handleJoin(c *Client, playerID, name string) {
	cleanID := strings.TrimSpace(playerID)
	if cleanID == "" {
		cleanID = fmt.Sprintf("p-%d-%d", time.Now().UnixNano(), rand.Intn(10000))
	}
	cleanName := strings.TrimSpace(name)
	if len([]rune(cleanName)) > 20 {
		cleanName = string([]rune(cleanName)[:20])
	}
	if cleanName == "" {
		h.sendError(c, "Please enter a nickname.")
		return
	}

	h.mu.Lock()
	c.playerID = cleanID

	existing, ok := h.players[cleanID]
	if ok {
		existing.Connected = true
		if h.phase == PhaseLobby && !strings.EqualFold(existing.Name, cleanName) {
			existing.Name = h.uniqueNameLocked(cleanName, cleanID)
		}
	} else {
		if len(h.players) >= h.maxPlayersLimit() {
			h.mu.Unlock()
			h.sendError(c, "Lobby is full.")
			return
		}
		unique := h.uniqueNameLocked(cleanName, cleanID)
		p := &Player{
			ID:              cleanID,
			Name:            unique,
			Connected:       true,
			RoundChoice:     -1,
			RoundMultiplier: 1.0,
			RollResolved:    true,
		}
		h.players[cleanID] = p
		h.playerOrder = append(h.playerOrder, cleanID)
	}
	if ss, exists := h.sessionScores[cleanID]; exists {
		ss.Name = h.players[cleanID].Name
	}

	deliveries := h.prepareBroadcastLocked()
	h.mu.Unlock()

	h.sendDeliveries(deliveries)
}

func (h *Hub) uniqueNameLocked(base, selfID string) string {
	taken := func(candidate string) bool {
		for id, p := range h.players {
			if id == selfID {
				continue
			}
			if strings.EqualFold(p.Name, candidate) {
				return true
			}
		}
		return false
	}

	if !taken(base) {
		return base
	}
	for i := 2; i < 100; i++ {
		candidate := fmt.Sprintf("%s (%d)", base, i)
		if !taken(candidate) {
			return candidate
		}
	}
	return base
}

func (h *Hub) handleStartGame(c *Client, playlistID, mode string, shuffle bool, songCount int, cardsEnabled *bool, audioSync bool) {
	h.mu.Lock()
	if playlistID == "" {
		playlistID = h.playlistID
	}
	pl, ok := h.playlists[playlistID]
	if !ok {
		h.mu.Unlock()
		h.sendError(c, "Selected playlist not found.")
		return
	}
	if len(pl.Tracks) == 0 {
		h.mu.Unlock()
		h.sendError(c, "Selected playlist has no tracks.")
		return
	}

	if mode != ModeTitle && mode != ModeArtist && mode != ModeMix {
		mode = ModeMix
	}

	h.stopRoundTimerLocked()
	h.stopRevealTimerLocked()

	h.playlistID = pl.ID
	h.mode = mode
	h.shuffle = shuffle
	h.audioSyncEnabled = audioSync
	if cardsEnabled != nil {
		h.cardsEnabled = *cardsEnabled
	}

	tracks := make([]playlist.Track, len(pl.Tracks))
	copy(tracks, pl.Tracks)
	if shuffle {
		h.rng.Shuffle(len(tracks), func(i, j int) {
			tracks[i], tracks[j] = tracks[j], tracks[i]
		})
	}
	if songCount > 0 && songCount < len(tracks) {
		tracks = tracks[:songCount]
	}
	h.queue = tracks
	h.roundNumber = 0

	// Drop disconnected players at game start; reset connected scores.
	keptOrder := make([]string, 0, len(h.playerOrder))
	for _, pid := range h.playerOrder {
		p := h.players[pid]
		if p == nil {
			continue
		}
		if !p.Connected {
			delete(h.players, pid)
			continue
		}
		p.resetGame()
		keptOrder = append(keptOrder, pid)
	}
	h.playerOrder = keptOrder
	h.resetAllCardsLocked()

	h.startRoundLocked()
	deliveries := h.prepareBroadcastLocked()
	h.mu.Unlock()

	h.sendDeliveries(deliveries)
}

func (h *Hub) handleNextRound() {
	h.mu.Lock()
	if h.phase != PhaseReveal && h.phase != PhasePlaying {
		h.mu.Unlock()
		return
	}
	h.stopRoundTimerLocked()
	h.stopRevealTimerLocked()
	if h.roundNumber >= len(h.queue) {
		h.finishGameLocked(true)
	} else {
		h.startRoundLocked()
	}
	deliveries := h.prepareBroadcastLocked()
	h.mu.Unlock()

	h.sendDeliveries(deliveries)
}

func (h *Hub) handleRevealNow() {
	h.mu.Lock()
	if h.phase != PhasePlaying {
		h.mu.Unlock()
		return
	}
	h.endRoundLocked()
	deliveries := h.prepareBroadcastLocked()
	h.mu.Unlock()

	h.sendDeliveries(deliveries)
}

func (h *Hub) handleEndGame() {
	h.mu.Lock()
	h.stopRoundTimerLocked()
	h.stopRevealTimerLocked()
	h.finishGameLocked(false)
	deliveries := h.prepareBroadcastLocked()
	h.mu.Unlock()

	h.sendDeliveries(deliveries)
}

func (h *Hub) handleResetScoreboard() {
	h.mu.Lock()
	h.sessionScores = make(map[string]*SessionScore)
	h.sessionOrder = nil
	h.sessionGamesPlayed = 0
	deliveries := h.prepareBroadcastLocked()
	h.mu.Unlock()

	h.sendDeliveries(deliveries)
}

func (h *Hub) handleBackToLobby() {
	h.mu.Lock()
	h.stopRoundTimerLocked()
	h.stopRevealTimerLocked()
	h.phase = PhaseLobby
	h.roundNumber = 0
	h.queue = nil
	h.choices = nil
	h.correctIndex = -1
	h.fastest = nil
	h.choiceCounts = [4]int{}

	for _, p := range h.players {
		p.resetGame()
	}
	h.resetAllCardsLocked()

	deliveries := h.prepareBroadcastLocked()
	h.mu.Unlock()

	h.sendDeliveries(deliveries)
}

func (h *Hub) handleKickPlayer(playerID string) {
	if playerID == "" {
		return
	}
	h.mu.Lock()
	delete(h.players, playerID)
	filtered := make([]string, 0, len(h.playerOrder))
	for _, id := range h.playerOrder {
		if id != playerID {
			filtered = append(filtered, id)
		}
	}
	h.playerOrder = filtered
	if h.phase == PhasePlaying && h.allConnectedAnsweredLocked() {
		h.endRoundLocked()
	} else if h.isCardBreakActiveLocked() && h.allConnectedCardReadyLocked() {
		h.stopRevealTimerLocked()
		h.startRoundLocked()
	}
	deliveries := h.prepareBroadcastLocked()
	h.mu.Unlock()

	h.sendDeliveries(deliveries)
}

func (h *Hub) startRoundLocked() {
	h.roundNumber++
	h.roundSeq++
	h.phase = PhasePlaying
	h.currentTrack = h.queue[h.roundNumber-1]
	h.fastest = nil
	h.choiceCounts = [4]int{}

	switch h.mode {
	case ModeTitle:
		h.questionType = ModeTitle
	case ModeArtist:
		h.questionType = ModeArtist
	default:
		if h.roundNumber%2 == 1 {
			h.questionType = ModeTitle
		} else {
			h.questionType = ModeArtist
		}
	}

	var correctAnswer string
	var distractors []string
	if h.questionType == ModeArtist {
		correctAnswer = h.currentTrack.Artist
		distractors = h.currentTrack.ArtistDistractors
	} else {
		correctAnswer = h.currentTrack.Title
		distractors = h.currentTrack.TitleDistractors
	}

	h.choices, h.correctIndex = h.buildChoicesLocked(correctAnswer, distractors)
	h.promoteCardsForRoundLocked()

	for _, p := range h.players {
		p.resetRound()
	}

	if h.audioSyncEnabled && h.currentTrack.AudioFile != "" && h.hasHostConnLocked() {
		h.audioPending = true
		h.roundStartedAt = time.Time{}
		seq := h.roundSeq
		h.audioReadyTimer = time.AfterFunc(AudioReadyTimeout, func() {
			h.onAudioReadyTimeout(seq)
		})
		return
	}

	h.beginPlayClockLocked()
}

func (h *Hub) hasHostConnLocked() bool {
	for cl := range h.clients {
		if cl.role == RoleHost {
			return true
		}
	}
	return false
}

func (h *Hub) beginPlayClockLocked() {
	h.stopAudioReadyTimerLocked()
	if h.roundTimer != nil {
		h.roundTimer.Stop()
		h.roundTimer = nil
	}
	h.roundStartedAt = time.Now()
	seq := h.roundSeq
	h.roundTimer = time.AfterFunc(RoundDuration, func() {
		h.onRoundTimeout(seq)
	})
}

func (h *Hub) handleAudioStarted(seq int64) {
	var deliveries []outboundDelivery

	h.mu.Lock()
	if h.phase == PhasePlaying && h.audioPending && h.roundSeq == seq {
		h.beginPlayClockLocked()
		deliveries = h.prepareBroadcastLocked()
	}
	h.mu.Unlock()

	h.sendDeliveries(deliveries)
}

func (h *Hub) onAudioReadyTimeout(seq int64) {
	var deliveries []outboundDelivery

	h.mu.Lock()
	if h.phase == PhasePlaying && h.audioPending && h.roundSeq == seq {
		h.beginPlayClockLocked()
		deliveries = h.prepareBroadcastLocked()
	}
	h.mu.Unlock()

	h.sendDeliveries(deliveries)
}

func (h *Hub) buildChoicesLocked(correct string, distractors []string) ([]string, int) {
	opts := make([]string, 0, 4)
	seen := map[string]bool{strings.ToLower(strings.TrimSpace(correct)): true}
	opts = append(opts, correct)

	for _, d := range distractors {
		trimmed := strings.TrimSpace(d)
		key := strings.ToLower(trimmed)
		if trimmed == "" || seen[key] {
			continue
		}
		seen[key] = true
		opts = append(opts, trimmed)
		if len(opts) == 4 {
			break
		}
	}

	// Fallback pool from other tracks in the playlist if fewer than 3 unique distractors exist.
	if len(opts) < 4 {
		for _, t := range h.queue {
			cand := t.Title
			if h.questionType == ModeArtist {
				cand = t.Artist
			}
			key := strings.ToLower(strings.TrimSpace(cand))
			if cand != "" && !seen[key] {
				seen[key] = true
				opts = append(opts, cand)
				if len(opts) == 4 {
					break
				}
			}
		}
	}
	for len(opts) < 4 {
		opts = append(opts, fmt.Sprintf("Option %d", len(opts)+1))
	}

	indices := []int{0, 1, 2, 3}
	h.rng.Shuffle(len(indices), func(i, j int) {
		indices[i], indices[j] = indices[j], indices[i]
	})

	shuffled := make([]string, 4)
	correctIdx := 0
	for newPos, origPos := range indices {
		shuffled[newPos] = opts[origPos]
		if origPos == 0 {
			correctIdx = newPos
		}
	}
	return shuffled, correctIdx
}

func (h *Hub) onRoundTimeout(seq int64) {
	var deliveries []outboundDelivery

	h.mu.Lock()
	if h.phase == PhasePlaying && h.roundSeq == seq {
		h.endRoundLocked()
		deliveries = h.prepareBroadcastLocked()
	}
	h.mu.Unlock()

	h.sendDeliveries(deliveries)
}

func (h *Hub) handleSubmitAnswer(c *Client, round int, choiceIndex int) {
	if c.playerID == "" {
		h.sendError(c, "Join with a nickname first.")
		return
	}

	var resultPayload []byte
	var deliveries []outboundDelivery

	h.mu.Lock()
	if h.phase != PhasePlaying || h.audioPending || round != h.roundNumber {
		h.mu.Unlock()
		return
	}
	p, ok := h.players[c.playerID]
	if !ok || p.RoundAnswered {
		h.mu.Unlock()
		return
	}
	if choiceIndex < 0 || choiceIndex >= len(h.choices) || cards.HasEliminatedChoice(p.ActiveEffects, choiceIndex) || cards.HasWrongAttempt(p.ActiveEffects, choiceIndex) {
		h.mu.Unlock()
		return
	}

	elapsed := time.Since(h.roundStartedAt).Seconds()
	if elapsed > RoundSeconds {
		// Round window has expired; trigger reveal.
		h.endRoundLocked()
		deliveries = h.prepareBroadcastLocked()
		h.mu.Unlock()
		h.sendDeliveries(deliveries)
		return
	}
	if elapsed < 0 {
		elapsed = 0
	}
	if h.cardsEnabled && p.ActiveEffects.Lockout && elapsed < cards.LockoutSec {
		h.mu.Unlock()
		return
	}

	correct := choiceIndex == h.correctIndex
	if !correct && h.cardsEnabled && p.ActiveEffects.SecondChance && !p.ActiveEffects.SecondChanceUsed {
		p.ActiveEffects.SecondChanceUsed = true
		p.ActiveEffects.WrongAttempts = append(p.ActiveEffects.WrongAttempts, choiceIndex)

		res := AnswerResultMsg{
			Type:         "ANSWER_RESULT",
			Round:        h.roundNumber,
			ChoiceIndex:  choiceIndex,
			Correct:      false,
			Points:       0,
			ElapsedSec:   math.Round(elapsed*100) / 100,
			TotalScore:   p.Score,
			RetryAllowed: true,
		}
		resultPayload, _ = json.Marshal(res)
		deliveries = h.prepareBroadcastLocked()
		h.mu.Unlock()

		if resultPayload != nil {
			c.enqueue(resultPayload)
		}
		h.sendDeliveries(deliveries)
		return
	}

	scoringElapsed := elapsed
	if h.cardsEnabled {
		scoringElapsed = cards.EffectiveScoringElapsed(elapsed, p.ActiveEffects)
	}
	basePts := CalculatePoints(correct, scoringElapsed)
	mult := 1.0
	if h.cardsEnabled && p.ActiveEffects.Multiplier > 0 {
		mult = p.ActiveEffects.Multiplier
	}
	pts := cards.ApplyScoreMultiplier(basePts, mult)
	if !correct && h.cardsEnabled && p.ActiveEffects.HighRoller {
		pts = -cards.HighRollerPenalty
		p.RoundCardNotes = append(p.RoundCardNotes, fmt.Sprintf("%s High Roller miss (-%d pts)", cards.IconHighRoller, cards.HighRollerPenalty))
	}

	p.RoundAnswered = true
	p.RoundChoice = choiceIndex
	p.RoundCorrect = correct
	p.RoundPoints = pts
	p.RoundElapsedSec = math.Round(elapsed*100) / 100
	p.RoundMultiplier = mult
	if correct {
		p.Score += pts
		p.TotalElapsedSec += elapsed
	} else if pts != 0 {
		p.Score += pts
	}
	h.choiceCounts[choiceIndex]++

	res := AnswerResultMsg{
		Type:        "ANSWER_RESULT",
		Round:       h.roundNumber,
		ChoiceIndex: choiceIndex,
		Correct:     correct,
		BasePoints:  basePts,
		Multiplier:  mult,
		Points:      pts,
		ElapsedSec:  p.RoundElapsedSec,
		TotalScore:  p.Score,
	}
	resultPayload, _ = json.Marshal(res)

	if h.allConnectedAnsweredLocked() {
		h.endRoundLocked()
	}
	deliveries = h.prepareBroadcastLocked()
	h.mu.Unlock()

	if resultPayload != nil {
		c.enqueue(resultPayload)
	}
	h.sendDeliveries(deliveries)
}

func (h *Hub) allConnectedAnsweredLocked() bool {
	connected := 0
	for _, p := range h.players {
		if p.Connected {
			connected++
			if !p.RoundAnswered {
				return false
			}
		}
	}
	return connected > 0
}

func (h *Hub) handleSetAutoAdvance(enabled bool, sec int) {
	h.mu.Lock()
	h.autoAdvance = enabled
	if sec > 0 {
		h.autoAdvanceSec = NormalizeAutoAdvanceSec(sec)
	}
	if h.phase == PhaseReveal {
		if h.autoAdvance {
			h.scheduleRevealAutoAdvanceLocked()
		} else {
			h.stopRevealTimerLocked()
		}
	}
	deliveries := h.prepareBroadcastLocked()
	h.mu.Unlock()

	h.sendDeliveries(deliveries)
}

func (h *Hub) handleSetPlaylist(playlistID string) {
	h.mu.Lock()
	if h.phase != PhaseLobby {
		h.mu.Unlock()
		return
	}
	if _, ok := h.playlists[playlistID]; !ok {
		h.mu.Unlock()
		return
	}
	h.playlistID = playlistID
	deliveries := h.prepareBroadcastLocked()
	h.mu.Unlock()

	h.sendDeliveries(deliveries)
}

func (h *Hub) scheduleRevealAutoAdvanceLocked() {
	h.stopRevealTimerLocked()
	if h.phase != PhaseReveal || !h.autoAdvance {
		return
	}
	sec := NormalizeAutoAdvanceSec(h.autoAdvanceSec)
	if h.isCardBreakActiveLocked() && sec < cards.BreakMinSec {
		sec = cards.BreakMinSec
	}
	delay := time.Duration(sec) * time.Second
	h.revealAutoDeadline = time.Now().Add(delay)
	seq := h.roundSeq
	h.revealTimer = time.AfterFunc(delay, func() {
		h.onRevealAutoAdvance(seq)
	})
}

func (h *Hub) onRevealAutoAdvance(seq int64) {
	var deliveries []outboundDelivery

	h.mu.Lock()
	if h.phase == PhaseReveal && h.roundSeq == seq && h.autoAdvance {
		h.stopRevealTimerLocked()
		if h.roundNumber >= len(h.queue) {
			h.finishGameLocked(true)
		} else {
			h.startRoundLocked()
		}
		deliveries = h.prepareBroadcastLocked()
	}
	h.mu.Unlock()

	h.sendDeliveries(deliveries)
}

func (h *Hub) endRoundLocked() {
	if h.phase != PhasePlaying {
		return
	}
	h.stopRoundTimerLocked()
	h.phase = PhaseReveal

	var settlementEvents []cards.Event
	if h.cardsEnabled {
		settlementEvents = h.settleRoundCardsLocked()
	}

	var fastest *FastestInfo
	for _, p := range h.players {
		if p.RoundAnswered && p.RoundCorrect {
			if fastest == nil || p.RoundElapsedSec < fastest.ElapsedSec {
				fastest = &FastestInfo{
					PlayerID:   p.ID,
					Name:       p.Name,
					ElapsedSec: p.RoundElapsedSec,
					Points:     p.RoundPoints,
				}
			}
		}
	}
	h.fastest = fastest
	if h.cardsEnabled && h.roundNumber < len(h.queue) {
		h.startCardBreakLocked()
		if len(settlementEvents) > 0 {
			h.roundCardEvents = append(settlementEvents, h.roundCardEvents...)
		}
	}
	h.scheduleRevealAutoAdvanceLocked()
}

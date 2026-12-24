package game

import (
	"encoding/json"
	"fmt"
	"math"
	"math/rand"
	"strconv"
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
	if h.bombTimer != nil {
		h.bombTimer.Stop()
		h.bombTimer = nil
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

func resolveRoundSeconds(pl *playlist.Playlist) float64 {
	if pl != nil && pl.RoundSeconds > 0 {
		sec := float64(pl.RoundSeconds)
		if sec < MinRoundSeconds {
			return MinRoundSeconds
		}
		if sec > MaxRoundSeconds {
			return MaxRoundSeconds
		}
		return sec
	}
	if pl != nil && pl.EffectiveKind() == playlist.KindTrivia {
		return DefaultTriviaRoundSeconds
	}
	return RoundSeconds
}

func (h *Hub) effectiveRoundDurationLocked() time.Duration {
	if h.roundDuration > 0 {
		return h.roundDuration
	}
	return RoundDuration
}

func (h *Hub) buildRoundItemsLocked(pl *playlist.Playlist, mode string, shuffle bool, count int) []RoundItem {
	if pl == nil {
		return nil
	}
	durSec := resolveRoundSeconds(pl)

	if pl.EffectiveKind() == playlist.KindTrivia {
		qs := make([]playlist.Question, len(pl.Questions))
		copy(qs, pl.Questions)
		if shuffle {
			h.rng.Shuffle(len(qs), func(i, j int) {
				qs[i], qs[j] = qs[j], qs[i]
			})
		}
		if count > 0 && count < len(qs) {
			qs = qs[:count]
		}
		items := make([]RoundItem, 0, len(qs))
		for _, q := range qs {
			img := strings.TrimSpace(q.ImageFile)
			revImg := strings.TrimSpace(q.RevealImageFile)
			if revImg == "" {
				revImg = img
			}
			items = append(items, RoundItem{
				Kind:            playlist.KindTrivia,
				QuestionType:    ModeTrivia,
				Category:        strings.TrimSpace(q.Category),
				Prompt:          strings.TrimSpace(q.Prompt),
				CorrectAnswer:   strings.TrimSpace(q.Answer),
				Distractors:     append([]string(nil), q.Distractors...),
				DurationSec:     durSec,
				AudioFile:       strings.TrimSpace(q.AudioFile),
				ImageFile:       img,
				RevealImageFile: revImg,
				RevealTitle:     strings.TrimSpace(q.Answer),
				RevealSubline:   strings.TrimSpace(q.Category),
				RevealBadge:     strings.TrimSpace(q.Difficulty),
				Explanation:     strings.TrimSpace(q.Explanation),
			})
		}
		return items
	}

	tracks := make([]playlist.Track, len(pl.Tracks))
	copy(tracks, pl.Tracks)
	if shuffle {
		h.rng.Shuffle(len(tracks), func(i, j int) {
			tracks[i], tracks[j] = tracks[j], tracks[i]
		})
	}
	if count > 0 && count < len(tracks) {
		tracks = tracks[:count]
	}
	items := make([]RoundItem, 0, len(tracks))
	for i, tr := range tracks {
		qType := mode
		if qType != ModeTitle && qType != ModeArtist {
			if (i+1)%2 == 1 {
				qType = ModeTitle
			} else {
				qType = ModeArtist
			}
		}
		prompt := "Name the Song Title"
		correct := tr.Title
		distractors := tr.TitleDistractors
		if qType == ModeArtist {
			prompt = "Name the Artist / Band"
			correct = tr.Artist
			distractors = tr.ArtistDistractors
		}
		badge := ""
		if tr.Year > 0 {
			badge = strconv.Itoa(tr.Year)
		}
		items = append(items, RoundItem{
			Kind:            playlist.KindMusic,
			QuestionType:    qType,
			Prompt:          prompt,
			CorrectAnswer:   correct,
			Distractors:     append([]string(nil), distractors...),
			DurationSec:     durSec,
			AudioFile:       tr.AudioFile,
			RevealImageFile: tr.ArtFile,
			RevealTitle:     tr.Title,
			RevealSubline:   tr.Artist,
			RevealYear:      tr.Year,
			RevealBadge:     badge,
		})
	}
	return items
}

func (h *Hub) handleStartGame(c *Client, playlistID, mode string, shuffle bool, songCount int, cardsEnabled *bool, cardRollMode string, audioSync bool) {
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
	if pl.ItemCount() == 0 {
		h.mu.Unlock()
		h.sendError(c, "Selected pack has no playable items.")
		return
	}

	kind := pl.EffectiveKind()
	if kind == playlist.KindTrivia {
		mode = ModeTrivia
	} else if mode != ModeTitle && mode != ModeArtist && mode != ModeMix {
		mode = ModeMix
	}

	h.stopRoundTimerLocked()
	h.stopRevealTimerLocked()

	h.playlistID = pl.ID
	h.playlistKind = kind
	h.mode = mode
	h.shuffle = shuffle
	h.audioSyncEnabled = audioSync
	if cardsEnabled != nil {
		h.cardsEnabled = *cardsEnabled
	}
	if cardRollMode != "" {
		h.cardRollMode = normalizeCardRollMode(cardRollMode)
	}

	h.queue = h.buildRoundItemsLocked(pl, mode, shuffle, songCount)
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
	if h.audioHostPlayerID != "" && h.players[h.audioHostPlayerID] == nil {
		h.audioHostPlayerID = ""
		h.audioHostReady = false
	}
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
	if h.audioHostPlayerID != "" && h.players[h.audioHostPlayerID] == nil {
		h.audioHostPlayerID = ""
		h.audioHostReady = false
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
	if h.audioHostPlayerID == playerID {
		h.audioHostPlayerID = ""
		h.audioHostReady = false
	}
	if h.phase == PhasePlaying && h.audioPending && !h.hasAudioHostConnLocked() {
		h.beginPlayClockLocked()
	}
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
	h.currentItem = h.queue[h.roundNumber-1]
	h.questionType = h.currentItem.QuestionType
	if h.currentItem.DurationSec > 0 {
		h.roundDuration = time.Duration(math.Round(h.currentItem.DurationSec * float64(time.Second)))
	} else {
		h.roundDuration = RoundDuration
	}
	h.fastest = nil
	h.choiceCounts = [4]int{}

	h.choices, h.correctIndex = h.buildChoicesLocked(h.currentItem.CorrectAnswer, h.currentItem.Distractors)
	h.promoteCardsForRoundLocked()
	if h.cardsEnabled && h.activeRoundBlitz {
		blitzSec := h.roundDuration.Seconds() * cards.BlitzDurationScale
		if blitzSec < cards.BlitzMinRoundSec {
			blitzSec = cards.BlitzMinRoundSec
		}
		h.roundDuration = time.Duration(math.Round(blitzSec * float64(time.Second)))
	}

	for _, p := range h.players {
		p.resetRound()
	}

	if h.audioSyncEnabled && h.currentItem.AudioFile != "" && h.hasAudioHostConnLocked() {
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

func (h *Hub) beginPlayClockLocked() {
	h.stopAudioReadyTimerLocked()
	if h.roundTimer != nil {
		h.roundTimer.Stop()
		h.roundTimer = nil
	}
	if h.bombTimer != nil {
		h.bombTimer.Stop()
		h.bombTimer = nil
	}
	h.roundStartedAt = time.Now()
	seq := h.roundSeq
	dur := h.effectiveRoundDurationLocked()
	h.roundTimer = time.AfterFunc(dur, func() {
		h.onRoundTimeout(seq)
	})
	if h.cardsEnabled {
		hasBombTarget := false
		for _, p := range h.players {
			if p != nil && p.Connected && p.ActiveEffects.Bomb {
				hasBombTarget = true
				break
			}
		}
		if hasBombTarget {
			blastGraceDur := time.Duration(math.Round((cards.BombFuseSec + cards.BombPostBlastGraceSec) * float64(time.Second)))
			if blastGraceDur < dur {
				h.bombTimer = time.AfterFunc(blastGraceDur, func() {
					h.onBombGraceElapsed(seq)
				})
			}
		}
	}
}

func (h *Hub) onBombGraceElapsed(seq int64) {
	var deliveries []outboundDelivery

	h.mu.Lock()
	if h.phase == PhasePlaying && h.roundSeq == seq && h.allConnectedAnsweredLocked() {
		h.endRoundLocked()
		deliveries = h.prepareBroadcastLocked()
	}
	h.mu.Unlock()

	h.sendDeliveries(deliveries)
}

func (h *Hub) handleSetAudioHost(c *Client, playerID string) {
	cleanID := strings.TrimSpace(playerID)
	var deliveries []outboundDelivery

	h.mu.Lock()
	if cleanID == "" {
		h.audioHostPlayerID = ""
		h.audioHostReady = false
	} else {
		if _, ok := h.players[cleanID]; !ok {
			h.mu.Unlock()
			h.sendError(c, "Selected player is not in the game.")
			return
		}
		if h.audioHostPlayerID != cleanID {
			h.audioHostPlayerID = cleanID
			h.audioHostReady = false
		}
	}
	if h.phase == PhasePlaying && h.audioPending && !h.hasAudioHostConnLocked() {
		h.beginPlayClockLocked()
	}
	deliveries = h.prepareBroadcastLocked()
	h.mu.Unlock()

	h.sendDeliveries(deliveries)
}

func (h *Hub) handleAudioReady(c *Client) {
	var deliveries []outboundDelivery

	h.mu.Lock()
	if h.audioHostPlayerID != "" && c.role == RolePlayer && c.playerID == h.audioHostPlayerID && !h.audioHostReady {
		h.audioHostReady = true
		deliveries = h.prepareBroadcastLocked()
	}
	h.mu.Unlock()

	h.sendDeliveries(deliveries)
}

func (h *Hub) handleAudioStarted(c *Client, seq int64) {
	var deliveries []outboundDelivery

	h.mu.Lock()
	if h.phase == PhasePlaying && h.audioPending && h.roundSeq == seq && h.isClientAudioHostLocked(c) {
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

	// Fallback pool from other tracks in the music playlist if fewer than 3 unique distractors exist.
	if len(opts) < 4 && h.currentItem.Kind == playlist.KindMusic {
		for _, item := range h.queue {
			cand := item.RevealTitle
			if h.questionType == ModeArtist {
				cand = item.RevealSubline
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

	roundSec := h.effectiveRoundDurationLocked().Seconds()
	elapsed := time.Since(h.roundStartedAt).Seconds()
	if elapsed > roundSec {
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
	if h.cardsEnabled {
		if lockSec := cards.EffectiveLockoutSec(p.ActiveEffects); lockSec > 0 && elapsed < lockSec {
			h.mu.Unlock()
			return
		}
		if p.ActiveEffects.Bomb && elapsed >= cards.BombFuseSec {
			h.mu.Unlock()
			return
		}
	}

	correct := choiceIndex == h.correctIndex
	if h.cardsEnabled && h.activeRoundMoneybags {
		if !correct {
			if p.ActiveEffects.SecondChance && !p.ActiveEffects.SecondChanceUsed {
				p.ActiveEffects.SecondChanceUsed = true
				p.ActiveEffects.WrongAttempts = append(p.ActiveEffects.WrongAttempts, choiceIndex)

				res := AnswerResultMsg{
					Type:          "ANSWER_RESULT",
					Round:         h.roundNumber,
					ChoiceIndex:   choiceIndex,
					Correct:       false,
					Points:        p.RoundPoints,
					MoneybagsTaps: p.RoundMoneybagsTaps,
					ElapsedSec:    math.Round(elapsed*100) / 100,
					TotalScore:    p.Score + p.RoundPoints,
					RetryAllowed:  true,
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

			wiped := p.RoundPoints
			p.RoundMoneybagsTaps = 0
			p.RoundMoneybagsBusted = true
			p.RoundAnswered = true
			p.RoundChoice = choiceIndex
			p.RoundCorrect = false
			p.RoundElapsedSec = math.Round(elapsed*100) / 100
			mult := 1.0
			if p.ActiveEffects.Multiplier > 0 {
				mult = p.ActiveEffects.Multiplier
			}
			p.RoundMultiplier = mult
			pts := 0
			if p.ActiveEffects.HighRoller {
				pts = -cards.HighRollerPenalty
				p.Score += pts
				p.RoundCardNotes = append(p.RoundCardNotes, fmt.Sprintf("%s High Roller miss (-%d pts)", cards.IconHighRoller, cards.HighRollerPenalty))
			}
			p.RoundPoints = pts
			if wiped > 0 {
				p.RoundCardNotes = append(p.RoundCardNotes, fmt.Sprintf("%s Busted! Lost %d banked pts", cards.IconMoneybags, wiped))
			}
			h.choiceCounts[choiceIndex]++

			res := AnswerResultMsg{
				Type:          "ANSWER_RESULT",
				Round:         h.roundNumber,
				ChoiceIndex:   choiceIndex,
				Correct:       false,
				Points:        pts,
				Multiplier:    mult,
				Busted:        true,
				WipedPoints:   wiped,
				ElapsedSec:    p.RoundElapsedSec,
				TotalScore:    p.Score,
				MoneybagsTaps: 0,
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
			return
		}

		// Correct tap in Moneybags round: rate-limit to prevent packet spam / multi-touch exploits.
		now := time.Now()
		minGap := time.Duration(cards.MoneybagsMinTapIntervalMs) * time.Millisecond
		if !p.LastMoneybagsTapAt.IsZero() && now.Sub(p.LastMoneybagsTapAt) < minGap {
			h.mu.Unlock()
			return
		}
		p.LastMoneybagsTapAt = now
		if p.RoundMoneybagsTaps == 0 {
			p.RoundElapsedSec = math.Round(elapsed*100) / 100
			p.RoundChoice = choiceIndex
		}
		p.RoundMoneybagsTaps++
		basePts := p.RoundMoneybagsTaps * cards.MoneybagsPointsPerTap
		mult := 1.0
		if p.ActiveEffects.Multiplier > 0 {
			mult = p.ActiveEffects.Multiplier
		}
		pts := cards.ApplyScoreMultiplier(basePts, mult)
		deltaPts := pts - p.RoundPoints
		p.RoundPoints = pts
		p.RoundMultiplier = mult

		res := AnswerResultMsg{
			Type:            "ANSWER_RESULT",
			Round:           h.roundNumber,
			ChoiceIndex:     choiceIndex,
			Correct:         true,
			BasePoints:      basePts,
			Multiplier:      mult,
			Points:          pts,
			DeltaPoints:     deltaPts,
			MoneybagsTaps:   p.RoundMoneybagsTaps,
			MoneybagsActive: true,
			ElapsedSec:      p.RoundElapsedSec,
			TotalScore:      p.Score + pts,
		}
		resultPayload, _ = json.Marshal(res)

		if p.RoundMoneybagsTaps == 1 || h.lastMoneybagsBroadcastAt.IsZero() || now.Sub(h.lastMoneybagsBroadcastAt) >= 250*time.Millisecond {
			h.lastMoneybagsBroadcastAt = now
			deliveries = h.prepareBroadcastLocked()
		}
		h.mu.Unlock()

		if resultPayload != nil {
			c.enqueue(resultPayload)
		}
		if len(deliveries) > 0 {
			h.sendDeliveries(deliveries)
		}
		return
	}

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
	basePts := CalculatePointsForDuration(correct, scoringElapsed, roundSec)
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
				if h.cardsEnabled && p.ActiveEffects.Bomb && !h.roundStartedAt.IsZero() && time.Since(h.roundStartedAt).Seconds() >= cards.BombFuseSec+cards.BombPostBlastGraceSec {
					continue
				}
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
	pl, ok := h.playlists[playlistID]
	if !ok {
		h.mu.Unlock()
		return
	}
	h.playlistID = playlistID
	if pl != nil {
		h.playlistKind = pl.EffectiveKind()
	}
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

	if h.cardsEnabled && h.activeRoundMoneybags {
		for _, pid := range h.playerOrder {
			p := h.players[pid]
			if p == nil || p.RoundAnswered || p.RoundMoneybagsBusted || p.RoundMoneybagsTaps <= 0 {
				continue
			}
			p.RoundAnswered = true
			p.RoundCorrect = true
			p.RoundChoice = h.correctIndex
			p.Score += p.RoundPoints
			p.TotalElapsedSec += p.RoundElapsedSec
			if h.correctIndex >= 0 && h.correctIndex < len(h.choiceCounts) {
				h.choiceCounts[h.correctIndex]++
			}
			p.RoundCardNotes = append(p.RoundCardNotes, fmt.Sprintf("%s %d taps (+%d pts)", cards.IconMoneybags, p.RoundMoneybagsTaps, p.RoundPoints))
		}
	}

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

package game

import (
	"math"
	"sort"
	"strings"

	"music-trivia/internal/cards"
)

// NormalizeAutoAdvanceSec clamps and rounds auto-advance seconds into 5s steps between 15s and 30s.
func NormalizeAutoAdvanceSec(sec int) int {
	if sec <= 15 {
		return 15
	}
	if sec >= 30 {
		return 30
	}
	return ((sec + 2) / 5) * 5
}

// CalculatePoints implements:
// Wrong or >15s: 0 points.
// Correct at elapsed t in [0, 15]: round(max(100, 1000 * (1 - t/15))).
func CalculatePoints(correct bool, elapsedSec float64) int {
	return CalculatePointsForDuration(correct, elapsedSec, RoundSeconds)
}

// CalculatePointsForDuration scales speed scoring over the given round duration in seconds.
func CalculatePointsForDuration(correct bool, elapsedSec, roundSeconds float64) int {
	if roundSeconds <= 0 {
		roundSeconds = RoundSeconds
	}
	if !correct || elapsedSec > roundSeconds {
		return 0
	}
	if elapsedSec < 0 {
		elapsedSec = 0
	}
	pts := 1000.0 * (1.0 - elapsedSec/roundSeconds)
	if pts < 100.0 {
		pts = 100.0
	}
	return int(math.Round(pts))
}

// finishGameLocked transitions the game to FINISHED once and optionally records cumulative session scores.
func (h *Hub) finishGameLocked(recordSession bool) {
	if h.phase == PhaseFinished {
		return
	}
	h.phase = PhaseFinished
	if !recordSession || len(h.players) == 0 {
		return
	}

	h.sessionGamesPlayed++
	for _, pid := range h.playerOrder {
		p := h.players[pid]
		if p == nil {
			continue
		}
		entry, ok := h.sessionScores[pid]
		if !ok {
			if len(h.sessionScores) >= h.maxSessionScoresLimit() {
				continue
			}
			entry = &SessionScore{
				PlayerID: pid,
			}
			h.sessionScores[pid] = entry
			h.sessionOrder = append(h.sessionOrder, pid)
		}
		entry.Name = p.Name
		entry.TotalScore += p.Score
		entry.GamesPlayed++
		entry.TotalElapsedSec += p.TotalElapsedSec
	}
}

func (h *Hub) leaderboardLocked() []LeaderboardEntry {
	list := make([]*Player, 0, len(h.players))
	for _, pid := range h.playerOrder {
		if p := h.players[pid]; p != nil {
			list = append(list, p)
		}
	}

	sort.SliceStable(list, func(i, j int) bool {
		if list[i].Score != list[j].Score {
			return list[i].Score > list[j].Score
		}
		if list[i].TotalElapsedSec != list[j].TotalElapsedSec {
			return list[i].TotalElapsedSec < list[j].TotalElapsedSec
		}
		return strings.ToLower(list[i].Name) < strings.ToLower(list[j].Name)
	})

	entries := make([]LeaderboardEntry, len(list))
	for i, p := range list {
		entries[i] = LeaderboardEntry{
			Rank:                i + 1,
			PlayerID:            p.ID,
			Name:                p.Name,
			Score:               p.Score,
			Connected:           p.Connected,
			RoundAnswered:       p.RoundAnswered,
			RoundCorrect:        p.RoundCorrect,
			RoundPoints:         p.RoundPoints,
			RoundElapsedSec:     p.RoundElapsedSec,
			CardBreakReady:      p.CardBreakReady,
			HasPendingRoll:      p.PendingRoll != nil,
			CardCount:           len(p.Hand),
			ActiveEffectIcons:   cards.EffectIcons(p.ActiveEffects),
			IncomingEffectIcons: cards.PublicIncomingEffectIcons(p.NextRoundEffects),
			IsAudioHost:         h.audioHostPlayerID != "" && p.ID == h.audioHostPlayerID,
			MoneybagsTaps:       p.RoundMoneybagsTaps,
		}
	}
	return entries
}

func (h *Hub) sessionLeaderboardLocked() []SessionLeaderboardEntry {
	list := make([]*SessionScore, 0, len(h.sessionScores))
	for _, pid := range h.sessionOrder {
		if s := h.sessionScores[pid]; s != nil {
			list = append(list, s)
		}
	}

	sort.SliceStable(list, func(i, j int) bool {
		if list[i].TotalScore != list[j].TotalScore {
			return list[i].TotalScore > list[j].TotalScore
		}
		if list[i].TotalElapsedSec != list[j].TotalElapsedSec {
			return list[i].TotalElapsedSec < list[j].TotalElapsedSec
		}
		return strings.ToLower(list[i].Name) < strings.ToLower(list[j].Name)
	})

	entries := make([]SessionLeaderboardEntry, len(list))
	for i, s := range list {
		connected := false
		if p := h.players[s.PlayerID]; p != nil {
			connected = p.Connected
		}
		entries[i] = SessionLeaderboardEntry{
			Rank:        i + 1,
			PlayerID:    s.PlayerID,
			Name:        s.Name,
			Score:       s.TotalScore,
			GamesPlayed: s.GamesPlayed,
			Connected:   connected,
		}
	}
	return entries
}

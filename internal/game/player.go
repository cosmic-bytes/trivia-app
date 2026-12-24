package game

import (
	"time"

	"music-trivia/internal/cards"
)

// Player holds per-player state across rounds and reconnects.
type Player struct {
	ID              string
	Name            string
	Score           int
	TotalElapsedSec float64
	Connected       bool
	RoundAnswered   bool
	RoundChoice     int
	RoundCorrect    bool
	RoundPoints     int
	RoundElapsedSec float64
	RoundMultiplier float64
	RoundCardNotes  []string

	Hand                []cards.Card
	PendingRoll         *cards.Card
	RollResolved        bool
	CardPlayedThisBreak bool
	CardBreakReady      bool
	NextRoundEffects    cards.RoundEffects
	ActiveEffects       cards.RoundEffects
	TurkeyActive        bool
	TurkeyStreak        int
	RoundMoneybagsTaps   int
	RoundMoneybagsBusted bool
	LastMoneybagsTapAt   time.Time
}

// SessionScore accumulates a player's points across completed games in memory.
type SessionScore struct {
	PlayerID        string
	Name            string
	TotalScore      int
	GamesPlayed     int
	TotalElapsedSec float64
}

func (p *Player) resetRound() {
	p.RoundAnswered = false
	p.RoundChoice = -1
	p.RoundCorrect = false
	p.RoundPoints = 0
	p.RoundElapsedSec = 0
	p.RoundCardNotes = nil
	p.RoundMoneybagsTaps = 0
	p.RoundMoneybagsBusted = false
	p.LastMoneybagsTapAt = time.Time{}
}

func (p *Player) resetGame() {
	p.Score = 0
	p.TotalElapsedSec = 0
	p.TurkeyActive = false
	p.TurkeyStreak = 0
	p.resetRound()
}

func (p *Player) resetCards() {
	p.Hand = nil
	p.PendingRoll = nil
	p.RollResolved = true
	p.CardPlayedThisBreak = false
	p.CardBreakReady = false
	p.NextRoundEffects = cards.RoundEffects{}
	p.ActiveEffects = cards.RoundEffects{}
	p.RoundMultiplier = 1.0
	p.RoundCardNotes = nil
	p.TurkeyActive = false
	p.TurkeyStreak = 0
}

func (p *Player) findCardIndex(instanceID string) int {
	for i := range p.Hand {
		if p.Hand[i].InstanceID == instanceID {
			return i
		}
	}
	return -1
}

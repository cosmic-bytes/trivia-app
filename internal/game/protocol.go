package game

import (
	"time"

	"music-trivia/internal/cards"
)

const (
	RoundDuration             = 15 * time.Second
	RoundSeconds              = 15.0
	DefaultTriviaRoundSeconds = 20.0
	MinRoundSeconds           = 10.0
	MaxRoundSeconds           = 45.0
	AudioReadyTimeout         = 3 * time.Second

	PhaseLobby    = "LOBBY"
	PhasePlaying  = "PLAYING"
	PhaseReveal   = "REVEAL"
	PhaseFinished = "FINISHED"

	ModeTitle  = "title"
	ModeArtist = "artist"
	ModeMix    = "mix"
	ModeTrivia = "trivia"

	CardRollBottomHalf = "bottom_50"
	CardRollEveryone   = "everyone"

	RoleHost   = "host"
	RolePlayer = "player"
)

// RoundItem is the normalized per-round model used by Hub for both music and trivia packs.
type RoundItem struct {
	Kind            string
	QuestionType    string
	Category        string
	Prompt          string
	CorrectAnswer   string
	Distractors     []string
	DurationSec     float64
	AudioFile       string
	ImageFile       string
	RevealImageFile string
	RevealTitle     string
	RevealSubline   string
	RevealYear      int
	RevealBadge     string
	Explanation     string
}

// InboundMsg models JSON commands sent over WebSocket from host or player.
type InboundMsg struct {
	Type              string `json:"type"`
	PlaylistID        string `json:"playlist_id,omitempty"`
	Mode              string `json:"mode,omitempty"`
	Shuffle           bool   `json:"shuffle,omitempty"`
	CardsEnabled      *bool  `json:"cards_enabled,omitempty"`
	CardRollMode      string `json:"card_roll_mode,omitempty"`
	AudioSync         bool   `json:"audio_sync,omitempty"`
	RoundSeq          int64  `json:"round_seq,omitempty"`
	PlayerID          string `json:"player_id,omitempty"`
	Name              string `json:"name,omitempty"`
	Round             int    `json:"round,omitempty"`
	ChoiceIndex       int    `json:"choice_index,omitempty"`
	SongCount         int    `json:"song_count,omitempty"`
	AutoAdvance       bool   `json:"auto_advance,omitempty"`
	AutoAdvanceSec    int    `json:"auto_advance_sec,omitempty"`
	Action            string `json:"action,omitempty"`
	CardInstanceID    string `json:"card_instance_id,omitempty"`
	ReplaceInstanceID string `json:"replace_instance_id,omitempty"`
	TargetPlayerID    string `json:"target_player_id,omitempty"`
}

// LeaderboardEntry represents a ranked player row.
type LeaderboardEntry struct {
	Rank                int      `json:"rank"`
	PlayerID            string   `json:"player_id"`
	Name                string   `json:"name"`
	Score               int      `json:"score"`
	Connected           bool     `json:"connected"`
	RoundAnswered       bool     `json:"round_answered"`
	RoundCorrect        bool     `json:"round_correct"`
	RoundPoints         int      `json:"round_points"`
	RoundElapsedSec     float64  `json:"round_elapsed_sec"`
	CardBreakReady      bool     `json:"card_break_ready,omitempty"`
	HasPendingRoll      bool     `json:"has_pending_roll,omitempty"`
	CardCount           int      `json:"card_count,omitempty"`
	ActiveEffectIcons   []string `json:"active_effect_icons,omitempty"`
	IncomingEffectIcons []string `json:"incoming_effect_icons,omitempty"`
	IsAudioHost         bool     `json:"is_audio_host,omitempty"`
	MoneybagsTaps       int      `json:"moneybags_taps,omitempty"`
}

// SessionLeaderboardEntry represents a ranked player row across the session.
type SessionLeaderboardEntry struct {
	Rank        int    `json:"rank"`
	PlayerID    string `json:"player_id"`
	Name        string `json:"name"`
	Score       int    `json:"score"`
	GamesPlayed int    `json:"games_played"`
	Connected   bool   `json:"connected"`
}

// FastestInfo describes the fastest correct player in a round.
type FastestInfo struct {
	PlayerID   string  `json:"player_id"`
	Name       string  `json:"name"`
	ElapsedSec float64 `json:"elapsed_sec"`
	Points     int     `json:"points"`
}

// RoundPayload carries round details tailored to host vs player and PLAYING vs REVEAL.
type RoundPayload struct {
	Kind          string       `json:"kind,omitempty"`
	QuestionType  string       `json:"question_type"`
	Category      string       `json:"category,omitempty"`
	Prompt        string       `json:"prompt"`
	Choices       []string     `json:"choices"`
	AudioURL      string       `json:"audio_url,omitempty"`
	NextAudioURL  string       `json:"next_audio_url,omitempty"`
	ImageURL      string       `json:"image_url,omitempty"`
	NextImageURL  string       `json:"next_image_url,omitempty"`
	ArtURL        string       `json:"art_url,omitempty"`
	NextArtURL    string       `json:"next_art_url,omitempty"`
	Title         string       `json:"title,omitempty"`
	Artist        string       `json:"artist,omitempty"`
	Year          int          `json:"year,omitempty"`
	Badge         string       `json:"badge,omitempty"`
	Explanation   string       `json:"explanation,omitempty"`
	CorrectIndex  *int         `json:"correct_index,omitempty"`
	CorrectAnswer string       `json:"correct_answer,omitempty"`
	ChoiceCounts  [4]int       `json:"choice_counts,omitempty"`
	Fastest       *FastestInfo `json:"fastest,omitempty"`
}

// PlayerSelfState carries a player's personal status.
type PlayerSelfState struct {
	ID                  string             `json:"id"`
	Name                string             `json:"name"`
	Score               int                `json:"score"`
	Rank                int                `json:"rank"`
	Answered            bool               `json:"answered"`
	ChoiceIndex         int                `json:"choice_index"`
	Correct             bool               `json:"correct"`
	Points              int                `json:"points"`
	ElapsedSec          float64            `json:"elapsed_sec"`
	RoundMultiplier     float64            `json:"round_multiplier,omitempty"`
	CardNotes           []string           `json:"card_notes,omitempty"`
	Hand                []cards.Card       `json:"hand,omitempty"`
	PendingRoll         *cards.Card        `json:"pending_roll,omitempty"`
	RollResolved        bool               `json:"roll_resolved"`
	CardPlayedThisBreak bool               `json:"card_played_this_break"`
	CardBreakReady      bool               `json:"card_break_ready"`
	ActiveEffects       *cards.EffectsView `json:"active_effects,omitempty"`
	IncomingEffects     *cards.EffectsView `json:"incoming_effects,omitempty"`
	MoneybagsTaps       int                `json:"moneybags_taps,omitempty"`
	MoneybagsBusted     bool               `json:"moneybags_busted,omitempty"`
}

// StateMsg is the authoritative server state broadcast over WebSocket.
type StateMsg struct {
	Type                string                    `json:"type"`
	Phase               string                    `json:"phase"`
	PlaylistID          string                    `json:"playlist_id"`
	PlaylistTitle       string                    `json:"playlist_title"`
	PlaylistKind        string                    `json:"playlist_kind,omitempty"`
	Mode                string                    `json:"mode"`
	CardsEnabled        bool                      `json:"cards_enabled"`
	CardRollMode        string                    `json:"card_roll_mode,omitempty"`
	CardBreakActive     bool                      `json:"card_break_active"`
	CardReadyCount      int                       `json:"card_ready_count"`
	CardEvents          []cards.Event             `json:"card_events,omitempty"`
	CardCatalog         []cards.Card              `json:"card_catalog,omitempty"`
	Round               int                       `json:"round"`
	TotalRounds         int                       `json:"total_rounds"`
	RoundSeq            int64                     `json:"round_seq"`
	RoundDurationMs     int64                     `json:"round_duration_ms,omitempty"`
	BlitzRound          bool                      `json:"blitz_round,omitempty"`
	NextRoundBlitz      bool                      `json:"next_round_blitz,omitempty"`
	SlideRound          bool                      `json:"slide_round,omitempty"`
	NextRoundSlide      bool                      `json:"next_round_slide,omitempty"`
	BlackoutRound       bool                      `json:"blackout_round,omitempty"`
	MoneybagsRound      bool                      `json:"moneybags_round,omitempty"`
	NextRoundMoneybags  bool                      `json:"next_round_moneybags,omitempty"`
	MoneybagsPtsPerTap  int                       `json:"moneybags_pts_per_tap,omitempty"`
	AudioPending        bool                      `json:"audio_pending,omitempty"`
	AudioHostPlayerID   string                    `json:"audio_host_player_id,omitempty"`
	AudioHostName       string                    `json:"audio_host_name,omitempty"`
	AudioHostReady      bool                      `json:"audio_host_ready,omitempty"`
	IsAudioHost         bool                      `json:"is_audio_host,omitempty"`
	RemainingMs         int64                     `json:"remaining_ms"`
	AutoAdvance         bool                      `json:"auto_advance"`
	AutoAdvanceSec      int                       `json:"auto_advance_sec"`
	AutoNextRemainingMs int64                     `json:"auto_next_remaining_ms"`
	AnsweredCount       int                       `json:"answered_count"`
	ConnectedCount      int                       `json:"connected_count"`
	RoundData           *RoundPayload             `json:"round_data,omitempty"`
	Players             []LeaderboardEntry        `json:"players"`
	SessionGamesPlayed  int                       `json:"session_games_played"`
	SessionLeaderboard  []SessionLeaderboardEntry `json:"session_leaderboard"`
	Me                  *PlayerSelfState          `json:"me,omitempty"`
}

// AnswerResultMsg gives immediate tap feedback to the submitting player.
type AnswerResultMsg struct {
	Type        string  `json:"type"`
	Round       int     `json:"round"`
	ChoiceIndex int     `json:"choice_index"`
	Correct     bool    `json:"correct"`
	BasePoints  int     `json:"base_points,omitempty"`
	Multiplier  float64 `json:"multiplier,omitempty"`
	Points       int     `json:"points"`
	ElapsedSec   float64 `json:"elapsed_sec"`
	TotalScore      int     `json:"total_score"`
	RetryAllowed    bool    `json:"retry_allowed,omitempty"`
	DeltaPoints     int     `json:"delta_points,omitempty"`
	MoneybagsTaps   int     `json:"moneybags_taps,omitempty"`
	MoneybagsActive bool    `json:"moneybags_active,omitempty"`
	Busted          bool    `json:"busted,omitempty"`
	WipedPoints     int     `json:"wiped_points,omitempty"`
}

// ErrorMsg notifies a single client of an invalid action.
type ErrorMsg struct {
	Type    string `json:"type"`
	Message string `json:"message"`
}

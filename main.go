package main

import (
	"embed"
	"encoding/json"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"math"
	"math/rand"
	"mime"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
	qrcode "github.com/skip2/go-qrcode"
)

//go:embed web/*
var webFS embed.FS

func init() {
	_ = mime.AddExtensionType(".m4a", "audio/mp4")
	_ = mime.AddExtensionType(".jpg", "image/jpeg")
	_ = mime.AddExtensionType(".jpeg", "image/jpeg")
	_ = mime.AddExtensionType(".png", "image/png")
}

const (
	roundDuration = 15 * time.Second
	roundSeconds  = 15.0

	phaseLobby    = "LOBBY"
	phasePlaying  = "PLAYING"
	phaseReveal   = "REVEAL"
	phaseFinished = "FINISHED"

	modeTitle  = "title"
	modeArtist = "artist"
	modeMix    = "mix"

	wsWriteWait  = 10 * time.Second
	wsPongWait   = 45 * time.Second
	wsPingPeriod = 20 * time.Second
)

// Playlist represents a loaded trivia playlist matching playlists/<id>/playlist.json.
type Playlist struct {
	ID        string  `json:"id"`
	Title     string  `json:"title"`
	Tracks    []Track `json:"tracks"`
	URLPrefix string  `json:"-"`
}

// Track represents a single song entry inside a playlist.
type Track struct {
	ITunesID          int64    `json:"itunes_id"`
	Title             string   `json:"title"`
	Artist            string   `json:"artist"`
	Year              int      `json:"year"`
	AudioFile         string   `json:"audio_file"`
	ArtFile           string   `json:"art_file"`
	TitleDistractors  []string `json:"title_distractors"`
	ArtistDistractors []string `json:"artist_distractors"`
}

// PlaylistSummary is returned by GET /api/playlists.
type PlaylistSummary struct {
	ID         string `json:"id"`
	Title      string `json:"title"`
	TrackCount int    `json:"track_count"`
}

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
}

// Client represents a connected WebSocket client (host or player).
type Client struct {
	hub      *Hub
	conn     *websocket.Conn
	send     chan []byte
	role     string // "host" or "player"
	playerID string
	closeMu  sync.Mutex
	closed   bool
}

func (c *Client) enqueue(msg []byte) bool {
	c.closeMu.Lock()
	defer c.closeMu.Unlock()
	if c.closed {
		return false
	}
	select {
	case c.send <- msg:
		return true
	default:
		return false
	}
}

func (c *Client) closeSend() {
	c.closeMu.Lock()
	defer c.closeMu.Unlock()
	if !c.closed {
		c.closed = true
		close(c.send)
	}
}

// InboundMsg models JSON commands sent over WebSocket from host or player.
type InboundMsg struct {
	Type           string `json:"type"`
	PlaylistID     string `json:"playlist_id,omitempty"`
	Mode           string `json:"mode,omitempty"`
	Shuffle        bool   `json:"shuffle,omitempty"`
	PlayerID       string `json:"player_id,omitempty"`
	Name           string `json:"name,omitempty"`
	Round          int    `json:"round,omitempty"`
	ChoiceIndex    int    `json:"choice_index,omitempty"`
	SongCount      int    `json:"song_count,omitempty"`
	AutoAdvance    bool   `json:"auto_advance,omitempty"`
	AutoAdvanceSec int    `json:"auto_advance_sec,omitempty"`
}

// LeaderboardEntry represents a ranked player row.
type LeaderboardEntry struct {
	Rank            int     `json:"rank"`
	PlayerID        string  `json:"player_id"`
	Name            string  `json:"name"`
	Score           int     `json:"score"`
	Connected       bool    `json:"connected"`
	RoundAnswered   bool    `json:"round_answered"`
	RoundCorrect    bool    `json:"round_correct"`
	RoundPoints     int     `json:"round_points"`
	RoundElapsedSec float64 `json:"round_elapsed_sec"`
}

// SessionScore accumulates a player's points across completed games in memory.
type SessionScore struct {
	PlayerID        string
	Name            string
	TotalScore      int
	GamesPlayed     int
	TotalElapsedSec float64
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
	QuestionType  string       `json:"question_type"`
	Prompt        string       `json:"prompt"`
	Choices       []string     `json:"choices"`
	AudioURL      string       `json:"audio_url,omitempty"`
	ArtURL        string       `json:"art_url,omitempty"`
	Title         string       `json:"title,omitempty"`
	Artist        string       `json:"artist,omitempty"`
	Year          int          `json:"year,omitempty"`
	CorrectIndex  *int         `json:"correct_index,omitempty"`
	CorrectAnswer string       `json:"correct_answer,omitempty"`
	ChoiceCounts  [4]int       `json:"choice_counts,omitempty"`
	Fastest       *FastestInfo `json:"fastest,omitempty"`
}

// PlayerSelfState carries a player's personal status.
type PlayerSelfState struct {
	ID          string  `json:"id"`
	Name        string  `json:"name"`
	Score       int     `json:"score"`
	Rank        int     `json:"rank"`
	Answered    bool    `json:"answered"`
	ChoiceIndex int     `json:"choice_index"`
	Correct     bool    `json:"correct"`
	Points      int     `json:"points"`
	ElapsedSec  float64 `json:"elapsed_sec"`
}

// StateMsg is the authoritative server state broadcast over WebSocket.
type StateMsg struct {
	Type                string             `json:"type"`
	Phase               string             `json:"phase"`
	PlaylistID          string             `json:"playlist_id"`
	PlaylistTitle       string             `json:"playlist_title"`
	Mode                string             `json:"mode"`
	Round               int                `json:"round"`
	TotalRounds         int                `json:"total_rounds"`
	RoundSeq            int64              `json:"round_seq"`
	RemainingMs         int64              `json:"remaining_ms"`
	AutoAdvance         bool               `json:"auto_advance"`
	AutoAdvanceSec      int                `json:"auto_advance_sec"`
	AutoNextRemainingMs int64              `json:"auto_next_remaining_ms"`
	AnsweredCount       int                `json:"answered_count"`
	ConnectedCount      int                `json:"connected_count"`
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
	Points      int     `json:"points"`
	ElapsedSec  float64 `json:"elapsed_sec"`
	TotalScore  int     `json:"total_score"`
}

// ErrorMsg notifies a single client of an invalid action.
type ErrorMsg struct {
	Type    string `json:"type"`
	Message string `json:"message"`
}

// Hub manages WebSocket clients, playlists, and the server-authoritative game state.
type Hub struct {
	mu            sync.Mutex
	playlists     map[string]*Playlist
	playlistOrder []string
	clients            map[*Client]struct{}
	players            map[string]*Player
	playerOrder        []string
	sessionScores      map[string]*SessionScore
	sessionOrder       []string
	sessionGamesPlayed int
	rng                *rand.Rand

	phase              string
	playlistID         string
	mode               string
	shuffle            bool
	autoAdvance        bool
	autoAdvanceSec     int
	queue              []Track
	roundNumber        int
	roundSeq           int64
	roundStartedAt     time.Time
	roundTimer         *time.Timer
	revealTimer        *time.Timer
	revealAutoDeadline time.Time
	currentTrack       Track
	questionType       string
	choices            []string
	correctIndex       int
	fastest            *FastestInfo
	choiceCounts       [4]int
}

func newHub(playlists map[string]*Playlist, order []string) *Hub {
	defaultPlaylistID := ""
	if len(order) > 0 {
		defaultPlaylistID = order[0]
	}
	return &Hub{
		playlists:      playlists,
		playlistOrder:  order,
		clients:        make(map[*Client]struct{}),
		players:        make(map[string]*Player),
		sessionScores:  make(map[string]*SessionScore),
		rng:            rand.New(rand.NewSource(time.Now().UnixNano())),
		phase:          phaseLobby,
		playlistID:     defaultPlaylistID,
		mode:           modeMix,
		autoAdvance:    true,
		autoAdvanceSec: 15,
		correctIndex:   -1,
	}
}

func normalizeAutoAdvanceSec(sec int) int {
	if sec <= 15 {
		return 15
	}
	if sec >= 30 {
		return 30
	}
	return ((sec + 2) / 5) * 5
}

// calculatePoints implements:
// Wrong or >15s: 0 points.
// Correct at elapsed t in [0, 15]: round(max(100, 1000 * (1 - t/15))).
func calculatePoints(correct bool, elapsedSec float64) int {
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

type outboundDelivery struct {
	client *Client
	data   []byte
}

func (h *Hub) registerClient(c *Client) {
	h.mu.Lock()
	h.clients[c] = struct{}{}
	var initData []byte
	if c.role == "host" {
		initData = h.marshalStateLocked(c)
	}
	h.mu.Unlock()

	if initData != nil {
		c.enqueue(initData)
	}
}

func (h *Hub) unregisterClient(c *Client) {
	var deliveries []outboundDelivery
	var drop bool

	h.mu.Lock()
	if _, ok := h.clients[c]; ok {
		delete(h.clients, c)
		drop = true
	}
	if c.role == "player" && c.playerID != "" {
		if p, exists := h.players[c.playerID]; exists {
			if !h.hasOtherPlayerConnLocked(c.playerID, c) {
				p.Connected = false
			}
		}
		if h.phase == phasePlaying && h.allConnectedAnsweredLocked() {
			h.endRoundLocked()
		}
		deliveries = h.prepareBroadcastLocked()
	}
	h.mu.Unlock()

	if drop {
		c.closeSend()
	}
	h.sendDeliveries(deliveries)
}

func (h *Hub) hasOtherPlayerConnLocked(playerID string, exclude *Client) bool {
	for cl := range h.clients {
		if cl != exclude && cl.role == "player" && cl.playerID == playerID {
			return true
		}
	}
	return false
}

func (h *Hub) handleMessage(c *Client, raw []byte) {
	var msg InboundMsg
	if err := json.Unmarshal(raw, &msg); err != nil {
		h.sendError(c, "Invalid JSON payload")
		return
	}

	switch msg.Type {
	case "JOIN":
		if c.role != "player" {
			return
		}
		h.handleJoin(c, msg.PlayerID, msg.Name)
	case "SUBMIT_ANSWER":
		if c.role != "player" {
			return
		}
		h.handleSubmitAnswer(c, msg.Round, msg.ChoiceIndex)
	case "START_GAME":
		if c.role != "host" {
			return
		}
		h.handleStartGame(c, msg.PlaylistID, msg.Mode, msg.Shuffle, msg.SongCount)
	case "NEXT_ROUND":
		if c.role != "host" {
			return
		}
		h.handleNextRound(c)
	case "REVEAL_NOW":
		if c.role != "host" {
			return
		}
		h.handleRevealNow()
	case "END_GAME":
		if c.role != "host" {
			return
		}
		h.handleEndGame()
	case "BACK_TO_LOBBY":
		if c.role != "host" {
			return
		}
		h.handleBackToLobby()
	case "KICK_PLAYER":
		if c.role != "host" {
			return
		}
		h.handleKickPlayer(msg.PlayerID)
	case "SET_AUTO_ADVANCE":
		if c.role != "host" {
			return
		}
		h.handleSetAutoAdvance(msg.AutoAdvance, msg.AutoAdvanceSec)
	case "SET_PLAYLIST":
		if c.role != "host" {
			return
		}
		h.handleSetPlaylist(msg.PlaylistID)
	case "RESET_SCOREBOARD":
		if c.role != "host" {
			return
		}
		h.handleResetScoreboard()
	}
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
		if h.phase == phaseLobby && !strings.EqualFold(existing.Name, cleanName) {
			existing.Name = h.uniqueNameLocked(cleanName, cleanID)
		}
	} else {
		unique := h.uniqueNameLocked(cleanName, cleanID)
		p := &Player{
			ID:          cleanID,
			Name:        unique,
			Connected:   true,
			RoundChoice: -1,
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

func (h *Hub) handleStartGame(c *Client, playlistID, mode string, shuffle bool, songCount int) {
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

	if mode != modeTitle && mode != modeArtist && mode != modeMix {
		mode = modeMix
	}

	if h.roundTimer != nil {
		h.roundTimer.Stop()
		h.roundTimer = nil
	}
	h.stopRevealTimerLocked()

	h.playlistID = pl.ID
	h.mode = mode
	h.shuffle = shuffle

	tracks := make([]Track, len(pl.Tracks))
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
		p.Score = 0
		p.TotalElapsedSec = 0
		p.RoundAnswered = false
		p.RoundChoice = -1
		p.RoundCorrect = false
		p.RoundPoints = 0
		p.RoundElapsedSec = 0
		keptOrder = append(keptOrder, pid)
	}
	h.playerOrder = keptOrder

	h.startRoundLocked()
	deliveries := h.prepareBroadcastLocked()
	h.mu.Unlock()

	h.sendDeliveries(deliveries)
}

func (h *Hub) handleNextRound(c *Client) {
	h.mu.Lock()
	if h.phase != phaseReveal && h.phase != phasePlaying {
		h.mu.Unlock()
		return
	}
	if h.roundTimer != nil {
		h.roundTimer.Stop()
		h.roundTimer = nil
	}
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
	if h.phase != phasePlaying {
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
	if h.roundTimer != nil {
		h.roundTimer.Stop()
		h.roundTimer = nil
	}
	h.stopRevealTimerLocked()
	h.finishGameLocked(false)
	deliveries := h.prepareBroadcastLocked()
	h.mu.Unlock()

	h.sendDeliveries(deliveries)
}

// finishGameLocked transitions the game to FINISHED once and optionally records cumulative session scores.
func (h *Hub) finishGameLocked(recordSession bool) {
	if h.phase == phaseFinished {
		return
	}
	h.phase = phaseFinished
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
	if h.roundTimer != nil {
		h.roundTimer.Stop()
		h.roundTimer = nil
	}
	h.stopRevealTimerLocked()
	h.phase = phaseLobby
	h.roundNumber = 0
	h.queue = nil
	h.choices = nil
	h.correctIndex = -1
	h.fastest = nil
	h.choiceCounts = [4]int{}

	for _, p := range h.players {
		p.Score = 0
		p.TotalElapsedSec = 0
		p.RoundAnswered = false
		p.RoundChoice = -1
		p.RoundCorrect = false
		p.RoundPoints = 0
		p.RoundElapsedSec = 0
	}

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
	if h.phase == phasePlaying && h.allConnectedAnsweredLocked() {
		h.endRoundLocked()
	}
	deliveries := h.prepareBroadcastLocked()
	h.mu.Unlock()

	h.sendDeliveries(deliveries)
}

func (h *Hub) startRoundLocked() {
	h.roundNumber++
	h.roundSeq++
	h.phase = phasePlaying
	h.currentTrack = h.queue[h.roundNumber-1]
	h.fastest = nil
	h.choiceCounts = [4]int{}

	switch h.mode {
	case modeTitle:
		h.questionType = modeTitle
	case modeArtist:
		h.questionType = modeArtist
	default:
		if h.roundNumber%2 == 1 {
			h.questionType = modeTitle
		} else {
			h.questionType = modeArtist
		}
	}

	var correctAnswer string
	var distractors []string
	if h.questionType == modeArtist {
		correctAnswer = h.currentTrack.Artist
		distractors = h.currentTrack.ArtistDistractors
	} else {
		correctAnswer = h.currentTrack.Title
		distractors = h.currentTrack.TitleDistractors
	}

	h.choices, h.correctIndex = h.buildChoicesLocked(correctAnswer, distractors)

	for _, p := range h.players {
		p.RoundAnswered = false
		p.RoundChoice = -1
		p.RoundCorrect = false
		p.RoundPoints = 0
		p.RoundElapsedSec = 0
	}

	h.roundStartedAt = time.Now()
	seq := h.roundSeq
	h.roundTimer = time.AfterFunc(roundDuration, func() {
		h.onRoundTimeout(seq)
	})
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
			if h.questionType == modeArtist {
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
	if h.phase == phasePlaying && h.roundSeq == seq {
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
	if h.phase != phasePlaying || round != h.roundNumber {
		h.mu.Unlock()
		return
	}
	p, ok := h.players[c.playerID]
	if !ok || p.RoundAnswered {
		h.mu.Unlock()
		return
	}
	if choiceIndex < 0 || choiceIndex >= len(h.choices) {
		h.mu.Unlock()
		return
	}

	elapsed := time.Since(h.roundStartedAt).Seconds()
	if elapsed > roundSeconds {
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

	correct := choiceIndex == h.correctIndex
	pts := calculatePoints(correct, elapsed)

	p.RoundAnswered = true
	p.RoundChoice = choiceIndex
	p.RoundCorrect = correct
	p.RoundPoints = pts
	p.RoundElapsedSec = math.Round(elapsed*100) / 100
	if correct {
		p.Score += pts
		p.TotalElapsedSec += elapsed
	}
	h.choiceCounts[choiceIndex]++

	res := AnswerResultMsg{
		Type:        "ANSWER_RESULT",
		Round:       h.roundNumber,
		ChoiceIndex: choiceIndex,
		Correct:     correct,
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
		h.autoAdvanceSec = normalizeAutoAdvanceSec(sec)
	}
	if h.phase == phaseReveal {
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
	if h.phase != phaseLobby {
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

func (h *Hub) stopRevealTimerLocked() {
	if h.revealTimer != nil {
		h.revealTimer.Stop()
		h.revealTimer = nil
	}
	h.revealAutoDeadline = time.Time{}
}

func (h *Hub) scheduleRevealAutoAdvanceLocked() {
	h.stopRevealTimerLocked()
	if h.phase != phaseReveal || !h.autoAdvance {
		return
	}
	delay := time.Duration(normalizeAutoAdvanceSec(h.autoAdvanceSec)) * time.Second
	h.revealAutoDeadline = time.Now().Add(delay)
	seq := h.roundSeq
	h.revealTimer = time.AfterFunc(delay, func() {
		h.onRevealAutoAdvance(seq)
	})
}

func (h *Hub) onRevealAutoAdvance(seq int64) {
	var deliveries []outboundDelivery

	h.mu.Lock()
	if h.phase == phaseReveal && h.roundSeq == seq && h.autoAdvance {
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
	if h.phase != phasePlaying {
		return
	}
	if h.roundTimer != nil {
		h.roundTimer.Stop()
		h.roundTimer = nil
	}
	h.phase = phaseReveal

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
	h.scheduleRevealAutoAdvanceLocked()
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
			Rank:            i + 1,
			PlayerID:        p.ID,
			Name:            p.Name,
			Score:           p.Score,
			Connected:       p.Connected,
			RoundAnswered:   p.RoundAnswered,
			RoundCorrect:    p.RoundCorrect,
			RoundPoints:     p.RoundPoints,
			RoundElapsedSec: p.RoundElapsedSec,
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

func (h *Hub) prepareBroadcastLocked() []outboundDelivery {
	deliveries := make([]outboundDelivery, 0, len(h.clients))
	for cl := range h.clients {
		if cl.role == "player" && cl.playerID == "" {
			continue
		}
		data := h.marshalStateLocked(cl)
		deliveries = append(deliveries, outboundDelivery{client: cl, data: data})
	}
	return deliveries
}

func (h *Hub) marshalStateLocked(c *Client) []byte {
	plTitle := ""
	plPrefix := ""
	if pl := h.playlists[h.playlistID]; pl != nil {
		plTitle = pl.Title
		plPrefix = pl.URLPrefix
	}

	answeredCount := 0
	connectedCount := 0
	for _, p := range h.players {
		if p.Connected {
			connectedCount++
		}
		if p.RoundAnswered {
			answeredCount++
		}
	}

	var remainingMs int64
	if h.phase == phasePlaying {
		rem := roundDuration - time.Since(h.roundStartedAt)
		if rem > 0 {
			remainingMs = rem.Milliseconds()
		}
	}

	var autoNextRemainingMs int64
	if h.phase == phaseReveal && h.autoAdvance && !h.revealAutoDeadline.IsZero() {
		rem := time.Until(h.revealAutoDeadline)
		if rem > 0 {
			autoNextRemainingMs = rem.Milliseconds()
		}
	}

	leaderboard := h.leaderboardLocked()

	var roundPayload *RoundPayload
	if h.phase == phasePlaying || h.phase == phaseReveal {
		prompt := "Name the Song Title"
		if h.questionType == modeArtist {
			prompt = "Name the Artist / Band"
		}
		choicesCopy := make([]string, len(h.choices))
		copy(choicesCopy, h.choices)

		rp := &RoundPayload{
			QuestionType: h.questionType,
			Prompt:       prompt,
			Choices:      choicesCopy,
		}
		if c.role == "host" && h.currentTrack.AudioFile != "" {
			rp.AudioURL = plPrefix + strings.TrimPrefix(h.currentTrack.AudioFile, "/")
		}
		if h.phase == phaseReveal {
			if h.currentTrack.ArtFile != "" {
				rp.ArtURL = plPrefix + strings.TrimPrefix(h.currentTrack.ArtFile, "/")
			}
			rp.Title = h.currentTrack.Title
			rp.Artist = h.currentTrack.Artist
			rp.Year = h.currentTrack.Year
			idx := h.correctIndex
			rp.CorrectIndex = &idx
			if idx >= 0 && idx < len(h.choices) {
				rp.CorrectAnswer = h.choices[idx]
			}
			rp.ChoiceCounts = h.choiceCounts
			rp.Fastest = h.fastest
		}
		roundPayload = rp
	}

	var me *PlayerSelfState
	if c.role == "player" && c.playerID != "" {
		if p, ok := h.players[c.playerID]; ok {
			rank := 0
			for _, e := range leaderboard {
				if e.PlayerID == p.ID {
					rank = e.Rank
					break
				}
			}
			me = &PlayerSelfState{
				ID:          p.ID,
				Name:        p.Name,
				Score:       p.Score,
				Rank:        rank,
				Answered:    p.RoundAnswered,
				ChoiceIndex: p.RoundChoice,
				Correct:     p.RoundCorrect,
				Points:      p.RoundPoints,
				ElapsedSec:  p.RoundElapsedSec,
			}
		}
	}

	state := StateMsg{
		Type:                "STATE",
		Phase:               h.phase,
		PlaylistID:          h.playlistID,
		PlaylistTitle:       plTitle,
		Mode:                h.mode,
		Round:               h.roundNumber,
		TotalRounds:         len(h.queue),
		RoundSeq:            h.roundSeq,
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

func (h *Hub) sendDeliveries(deliveries []outboundDelivery) {
	for _, d := range deliveries {
		if !d.client.enqueue(d.data) {
			h.unregisterClient(d.client)
		}
	}
}

func (h *Hub) sendError(c *Client, message string) {
	b, _ := json.Marshal(ErrorMsg{Type: "ERROR", Message: message})
	c.enqueue(b)
}

var upgrader = websocket.Upgrader{
	ReadBufferSize:  1024,
	WriteBufferSize: 4096,
	CheckOrigin:     func(r *http.Request) bool { return true },
}

func (c *Client) readPump() {
	defer func() {
		c.hub.unregisterClient(c)
		_ = c.conn.Close()
	}()
	c.conn.SetReadLimit(32 * 1024)
	_ = c.conn.SetReadDeadline(time.Now().Add(wsPongWait))
	c.conn.SetPongHandler(func(string) error {
		_ = c.conn.SetReadDeadline(time.Now().Add(wsPongWait))
		return nil
	})
	for {
		_, message, err := c.conn.ReadMessage()
		if err != nil {
			break
		}
		c.hub.handleMessage(c, message)
	}
}

func (c *Client) writePump() {
	ticker := time.NewTicker(wsPingPeriod)
	defer func() {
		ticker.Stop()
		_ = c.conn.Close()
	}()
	for {
		select {
		case msg, ok := <-c.send:
			_ = c.conn.SetWriteDeadline(time.Now().Add(wsWriteWait))
			if !ok {
				_ = c.conn.WriteMessage(websocket.CloseMessage, []byte{})
				return
			}
			if err := c.conn.WriteMessage(websocket.TextMessage, msg); err != nil {
				return
			}
		case <-ticker.C:
			_ = c.conn.SetWriteDeadline(time.Now().Add(wsWriteWait))
			if err := c.conn.WriteMessage(websocket.PingMessage, nil); err != nil {
				return
			}
		}
	}
}

// loadPlaylists loads playlists from ./playlists/<id>/playlist.json (and top-level ./playlists/*.json).
func loadPlaylists(dir string) (map[string]*Playlist, []string, error) {
	playlists := make(map[string]*Playlist)

	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return playlists, nil, nil
		}
		return nil, nil, err
	}

	readOne := func(path string, urlPrefix string, fallbackID string) {
		raw, err := os.ReadFile(path)
		if err != nil {
			log.Printf("warning: failed reading %s: %v", path, err)
			return
		}
		var pl Playlist
		if err := json.Unmarshal(raw, &pl); err != nil {
			log.Printf("warning: invalid JSON in %s: %v", path, err)
			return
		}
		if pl.ID == "" {
			pl.ID = fallbackID
		}
		if pl.Title == "" {
			pl.Title = pl.ID
		}
		pl.URLPrefix = urlPrefix
		if _, exists := playlists[pl.ID]; !exists {
			playlists[pl.ID] = &pl
		}
	}

	// First scan subdirectories for playlist.json
	for _, entry := range entries {
		if !entry.IsDir() || strings.HasPrefix(entry.Name(), ".") {
			continue
		}
		subPath := filepath.Join(dir, entry.Name(), "playlist.json")
		if _, statErr := os.Stat(subPath); statErr == nil {
			readOne(subPath, "/playlists/"+entry.Name()+"/", entry.Name())
		}
	}

	// Also support top-level ./playlists/*.json
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(strings.ToLower(entry.Name()), ".json") {
			continue
		}
		topPath := filepath.Join(dir, entry.Name())
		fallback := strings.TrimSuffix(entry.Name(), filepath.Ext(entry.Name()))
		readOne(topPath, "/playlists/", fallback)
	}

	order := make([]string, 0, len(playlists))
	for id := range playlists {
		order = append(order, id)
	}
	sort.Slice(order, func(i, j int) bool {
		ti := strings.ToLower(playlists[order[i]].Title)
		tj := strings.ToLower(playlists[order[j]].Title)
		if ti != tj {
			return ti < tj
		}
		return order[i] < order[j]
	})

	return playlists, order, nil
}

// detectLANIP picks the best non-loopback IPv4 LAN address for QR codes and terminal output.
func detectLANIP() string {
	ifaces, err := net.Interfaces()
	if err != nil {
		return "127.0.0.1"
	}

	type candidate struct {
		ip    string
		score int
	}
	var candidates []candidate

	virtualPrefixes := []string{"utun", "docker", "br-", "veth", "awdl", "llw", "bridge", "lo", "vmnet", "vboxnet", "tun", "tap"}

	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}

		ifaceName := strings.ToLower(iface.Name)
		isVirtual := false
		for _, pfx := range virtualPrefixes {
			if strings.HasPrefix(ifaceName, pfx) {
				isVirtual = true
				break
			}
		}

		for _, addr := range addrs {
			var ip net.IP
			switch v := addr.(type) {
			case *net.IPNet:
				ip = v.IP
			case *net.IPAddr:
				ip = v.IP
			}
			if ip == nil {
				continue
			}
			ipv4 := ip.To4()
			if ipv4 == nil || ipv4.IsLoopback() || ipv4.IsLinkLocalUnicast() {
				continue
			}

			score := 10
			if ipv4[0] == 192 && ipv4[1] == 168 {
				score = 100
			} else if ipv4[0] == 10 {
				score = 90
			} else if ipv4[0] == 172 && ipv4[1] >= 16 && ipv4[1] <= 31 {
				score = 80
			}
			if isVirtual {
				score -= 60
			}
			if strings.HasPrefix(ifaceName, "en") || strings.HasPrefix(ifaceName, "wl") || strings.HasPrefix(ifaceName, "eth") {
				score += 20
			}
			candidates = append(candidates, candidate{ip: ipv4.String(), score: score})
		}
	}

	if len(candidates) == 0 {
		return "127.0.0.1"
	}
	sort.SliceStable(candidates, func(i, j int) bool {
		return candidates[i].score > candidates[j].score
	})
	return candidates[0].ip
}

func serveEmbeddedFile(w http.ResponseWriter, path, contentType string) {
	data, err := fs.ReadFile(webFS, path)
	if err != nil {
		http.NotFound(w, nil)
		return
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Cache-Control", "no-store, no-cache, must-revalidate")
	_, _ = w.Write(data)
}

func buildRouter(hub *Hub, playlistsDir string, playURL string) http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		http.Redirect(w, r, "/host", http.StatusFound)
	})

	mux.HandleFunc("/host", func(w http.ResponseWriter, r *http.Request) {
		serveEmbeddedFile(w, "web/host.html", "text/html; charset=utf-8")
	})

	mux.HandleFunc("/play", func(w http.ResponseWriter, r *http.Request) {
		serveEmbeddedFile(w, "web/play.html", "text/html; charset=utf-8")
	})

	mux.HandleFunc("/style.css", func(w http.ResponseWriter, r *http.Request) {
		serveEmbeddedFile(w, "web/style.css", "text/css; charset=utf-8")
	})

	mux.HandleFunc("/app.js", func(w http.ResponseWriter, r *http.Request) {
		serveEmbeddedFile(w, "web/app.js", "application/javascript; charset=utf-8")
	})

	mux.HandleFunc("/qr.png", func(w http.ResponseWriter, r *http.Request) {
		png, err := qrcode.Encode(playURL, qrcode.Medium, 320)
		if err != nil {
			http.Error(w, "Failed to generate QR code", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "image/png")
		w.Header().Set("Cache-Control", "no-cache")
		_, _ = w.Write(png)
	})

	mux.HandleFunc("/api/playlists", func(w http.ResponseWriter, r *http.Request) {
		hub.mu.Lock()
		summaries := make([]PlaylistSummary, 0, len(hub.playlistOrder))
		for _, id := range hub.playlistOrder {
			if pl := hub.playlists[id]; pl != nil {
				summaries = append(summaries, PlaylistSummary{
					ID:         pl.ID,
					Title:      pl.Title,
					TrackCount: len(pl.Tracks),
				})
			}
		}
		hub.mu.Unlock()

		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_ = json.NewEncoder(w).Encode(summaries)
	})

	mux.Handle("/playlists/", http.StripPrefix("/playlists/", http.FileServer(http.Dir(playlistsDir))))

	mux.HandleFunc("/ws", func(w http.ResponseWriter, r *http.Request) {
		role := r.URL.Query().Get("role")
		if role != "host" && role != "player" {
			role = "player"
		}
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		client := &Client{
			hub:  hub,
			conn: conn,
			send: make(chan []byte, 64),
			role: role,
		}
		hub.registerClient(client)
		go client.writePump()
		go client.readPump()
	})

	return mux
}

func main() {
	port := flag.Int("port", 8080, "HTTP server port")
	playlistsDir := flag.String("playlists", "./playlists", "Path to playlists directory")
	hostOverride := flag.String("host", "", "Override detected LAN IP address")
	flag.Parse()

	playlists, order, err := loadPlaylists(*playlistsDir)
	if err != nil {
		log.Fatalf("Failed to load playlists from %s: %v", *playlistsDir, err)
	}

	lanIP := strings.TrimSpace(*hostOverride)
	if lanIP == "" {
		lanIP = detectLANIP()
	}

	hostURL := fmt.Sprintf("http://%s:%d/host", lanIP, *port)
	playURL := fmt.Sprintf("http://%s:%d/play", lanIP, *port)

	hub := newHub(playlists, order)
	router := buildRouter(hub, *playlistsDir, playURL)

	fmt.Println("========================================")
	fmt.Println("  Party Music Trivia (LAN Server)")
	fmt.Println("========================================")
	fmt.Printf("  Playlists loaded: %d\n", len(order))
	for _, id := range order {
		pl := playlists[id]
		fmt.Printf("    - %s (%s, %d tracks)\n", pl.Title, pl.ID, len(pl.Tracks))
	}
	fmt.Println("----------------------------------------")
	fmt.Printf("  Host Screen:   %s\n", hostURL)
	fmt.Printf("  Player Join:   %s\n", playURL)
	fmt.Println("========================================")

	addr := fmt.Sprintf(":%d", *port)
	srv := &http.Server{
		Addr:              addr,
		Handler:           router,
		ReadHeaderTimeout: 10 * time.Second,
	}
	if err := srv.ListenAndServe(); err != nil {
		log.Fatalf("Server failed: %v", err)
	}
}

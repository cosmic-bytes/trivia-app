package game

import (
	"encoding/json"
	"math/rand"
	"sync"
	"time"

	"music-trivia/internal/cards"
	"music-trivia/internal/playlist"
)

const (
	DefaultMaxPlayerConns   = 100
	DefaultMaxHostConns     = 10
	DefaultMaxPlayers       = 50
	DefaultMaxSessionScores = 200
)

type outboundDelivery struct {
	client *Client
	data   []byte
}

// Hub manages WebSocket clients, playlists, and the server-authoritative game state.
type Hub struct {
	mu                 sync.Mutex
	playlists          map[string]*playlist.Playlist
	playlistOrder      []string
	clients            map[*Client]struct{}
	players            map[string]*Player
	playerOrder        []string
	sessionScores      map[string]*SessionScore
	sessionOrder       []string
	sessionGamesPlayed int
	rng                *rand.Rand

	maxPlayerConns   int
	maxHostConns     int
	maxPlayers       int
	maxSessionScores int

	phase              string
	playlistID         string
	playlistKind       string
	mode               string
	shuffle            bool
	cardsEnabled       bool
	cardRollMode       string
	nextRoundBlitz      bool
	activeRoundBlitz    bool
	nextRoundSlide      bool
	activeRoundSlide    bool
	nextRoundBlackout   bool
	activeRoundBlackout bool
	nextRoundMoneybags       bool
	activeRoundMoneybags     bool
	lastMoneybagsBroadcastAt time.Time
	audioSyncEnabled    bool
	audioPending        bool
	audioReadyTimer     *time.Timer
	audioHostPlayerID   string
	audioHostReady      bool
	cardSeq             int64
	roundCardEvents    []cards.Event
	autoAdvance        bool
	autoAdvanceSec     int
	queue              []RoundItem
	roundNumber        int
	roundSeq           int64
	roundDuration      time.Duration
	roundStartedAt     time.Time
	roundTimer         *time.Timer
	bombTimer          *time.Timer
	revealTimer        *time.Timer
	revealAutoDeadline time.Time
	currentItem        RoundItem
	questionType       string
	choices            []string
	correctIndex       int
	fastest            *FastestInfo
	choiceCounts       [4]int
}

// NewHub initializes a Hub with the loaded playlists and ordered playlist IDs.
func NewHub(playlists map[string]*playlist.Playlist, order []string) *Hub {
	defaultPlaylistID := ""
	defaultKind := playlist.KindMusic
	if len(order) > 0 {
		defaultPlaylistID = order[0]
		if pl := playlists[defaultPlaylistID]; pl != nil {
			defaultKind = pl.EffectiveKind()
		}
	}
	return &Hub{
		playlists:      playlists,
		playlistOrder:  order,
		clients:        make(map[*Client]struct{}),
		players:        make(map[string]*Player),
		sessionScores:    make(map[string]*SessionScore),
		rng:              rand.New(rand.NewSource(time.Now().UnixNano())),
		maxPlayerConns:   DefaultMaxPlayerConns,
		maxHostConns:     DefaultMaxHostConns,
		maxPlayers:       DefaultMaxPlayers,
		maxSessionScores: DefaultMaxSessionScores,
		phase:            PhaseLobby,
		playlistID:     defaultPlaylistID,
		playlistKind:   defaultKind,
		mode:           ModeMix,
		cardRollMode:   CardRollBottomHalf,
		autoAdvance:    true,
		autoAdvanceSec: 15,
		roundDuration:  RoundDuration,
		correctIndex:   -1,
	}
}

// PlaylistSummaries returns the ordered playlist summaries for GET /api/playlists.
func (h *Hub) PlaylistSummaries() []playlist.Summary {
	h.mu.Lock()
	defer h.mu.Unlock()

	summaries := make([]playlist.Summary, 0, len(h.playlistOrder))
	for _, id := range h.playlistOrder {
		if pl := h.playlists[id]; pl != nil {
			r := playlist.CheckReadiness(pl)
			kind := pl.EffectiveKind()
			summaries = append(summaries, playlist.Summary{
				ID:            pl.ID,
				Title:         pl.Title,
				Kind:          kind,
				NeedsDownload: kind == playlist.KindMusic,
				RoundSeconds:  pl.RoundSeconds,
				TrackCount:    r.Total,
				ReadyTracks:   r.Ready,
				MissingTracks: r.Missing,
				Ready:         r.Total > 0 && r.Missing == 0,
			})
		}
	}
	return summaries
}

// GetPlaylistCopy returns a deep copy of the named playlist if it exists.
func (h *Hub) GetPlaylistCopy(id string) (*playlist.Playlist, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()

	pl, ok := h.playlists[id]
	if !ok || pl == nil {
		return nil, false
	}
	return pl.Clone(), true
}

// AllPlaylistCopies returns deep copies of all playlists in display order.
func (h *Hub) AllPlaylistCopies() []*playlist.Playlist {
	h.mu.Lock()
	defer h.mu.Unlock()

	out := make([]*playlist.Playlist, 0, len(h.playlistOrder))
	for _, id := range h.playlistOrder {
		if pl := h.playlists[id]; pl != nil {
			out = append(out, pl.Clone())
		}
	}
	return out
}

// UpdatePlaylistTracks replaces the tracks slice on an existing playlist safely.
func (h *Hub) UpdatePlaylistTracks(id string, tracks []playlist.Track) {
	h.mu.Lock()
	defer h.mu.Unlock()

	pl, ok := h.playlists[id]
	if !ok || pl == nil {
		return
	}
	copied := make([]playlist.Track, len(tracks))
	for i, tr := range tracks {
		copied[i] = tr
		if len(tr.TitleDistractors) > 0 {
			copied[i].TitleDistractors = append([]string(nil), tr.TitleDistractors...)
		}
		if len(tr.ArtistDistractors) > 0 {
			copied[i].ArtistDistractors = append([]string(nil), tr.ArtistDistractors...)
		}
	}
	pl.Tracks = copied
}

// SetLimits overrides the Hub's connection and player caps (values <= 0 keep defaults).
func (h *Hub) SetLimits(maxPlayerConns, maxHostConns, maxPlayers, maxSessionScores int) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if maxPlayerConns > 0 {
		h.maxPlayerConns = maxPlayerConns
	}
	if maxHostConns > 0 {
		h.maxHostConns = maxHostConns
	}
	if maxPlayers > 0 {
		h.maxPlayers = maxPlayers
	}
	if maxSessionScores > 0 {
		h.maxSessionScores = maxSessionScores
	}
}

func (h *Hub) maxPlayersLimit() int {
	if h.maxPlayers > 0 {
		return h.maxPlayers
	}
	return DefaultMaxPlayers
}

func (h *Hub) maxSessionScoresLimit() int {
	if h.maxSessionScores > 0 {
		return h.maxSessionScores
	}
	return DefaultMaxSessionScores
}

func (h *Hub) canAcceptClient(role string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.canAcceptClientLocked(role)
}

func (h *Hub) canAcceptClientLocked(role string) bool {
	hostConns, playerConns := 0, 0
	for cl := range h.clients {
		if cl.role == RoleHost {
			hostConns++
		} else {
			playerConns++
		}
	}
	if role == RoleHost {
		limit := h.maxHostConns
		if limit <= 0 {
			limit = DefaultMaxHostConns
		}
		return hostConns < limit
	}
	limit := h.maxPlayerConns
	if limit <= 0 {
		limit = DefaultMaxPlayerConns
	}
	return playerConns < limit
}

func (h *Hub) registerClient(c *Client) bool {
	h.mu.Lock()
	if !h.canAcceptClientLocked(c.role) {
		h.mu.Unlock()
		return false
	}
	h.clients[c] = struct{}{}
	var initData []byte
	if c.role == RoleHost {
		initData = h.marshalStateLocked(c)
	}
	h.mu.Unlock()

	if initData != nil {
		c.enqueue(initData)
	}
	return true
}

func (h *Hub) unregisterClient(c *Client) {
	var deliveries []outboundDelivery
	var drop bool

	h.mu.Lock()
	if _, ok := h.clients[c]; ok {
		delete(h.clients, c)
		drop = true
	}
	if h.isClientAudioHostLocked(c) && h.phase == PhasePlaying && h.audioPending && !h.hasOtherAudioHostConnLocked(c) {
		h.beginPlayClockLocked()
		deliveries = h.prepareBroadcastLocked()
	}
	if c.role == RolePlayer && c.playerID != "" {
		if p, exists := h.players[c.playerID]; exists {
			if !h.hasOtherPlayerConnLocked(c.playerID, c) {
				p.Connected = false
				if c.playerID == h.audioHostPlayerID {
					h.audioHostReady = false
				}
			}
		}
		if h.phase == PhasePlaying && h.allConnectedAnsweredLocked() {
			h.endRoundLocked()
		} else if h.isCardBreakActiveLocked() && h.allConnectedCardReadyLocked() {
			h.stopRevealTimerLocked()
			h.startRoundLocked()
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
		if cl != exclude && cl.role == RolePlayer && cl.playerID == playerID {
			return true
		}
	}
	return false
}

func (h *Hub) hasOtherHostConnLocked(exclude *Client) bool {
	for cl := range h.clients {
		if cl != exclude && cl.role == RoleHost {
			return true
		}
	}
	return false
}

func (h *Hub) isClientAudioHostLocked(c *Client) bool {
	if c == nil {
		return false
	}
	if h.audioHostPlayerID == "" {
		return c.role == RoleHost
	}
	return c.role == RolePlayer && c.playerID == h.audioHostPlayerID
}

func (h *Hub) hasAudioHostConnLocked() bool {
	for cl := range h.clients {
		if h.isClientAudioHostLocked(cl) {
			return true
		}
	}
	return false
}

func (h *Hub) hasOtherAudioHostConnLocked(exclude *Client) bool {
	for cl := range h.clients {
		if cl != exclude && h.isClientAudioHostLocked(cl) {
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
		if c.role != RolePlayer {
			return
		}
		h.handleJoin(c, msg.PlayerID, msg.Name)
	case "SUBMIT_ANSWER":
		if c.role != RolePlayer {
			return
		}
		h.handleSubmitAnswer(c, msg.Round, msg.ChoiceIndex)
	case "PAY_RANSOM":
		if c.role != RolePlayer {
			return
		}
		h.handlePayRansom(c, msg.Round)
	case "START_GAME":
		if c.role != RoleHost {
			return
		}
		h.handleStartGame(c, msg.PlaylistID, msg.Mode, msg.Shuffle, msg.SongCount, msg.CardsEnabled, msg.CardRollMode, msg.AudioSync)
	case "AUDIO_STARTED":
		h.handleAudioStarted(c, msg.RoundSeq)
	case "SET_AUDIO_HOST":
		if c.role != RoleHost {
			return
		}
		h.handleSetAudioHost(c, msg.PlayerID)
	case "AUDIO_READY":
		if c.role != RolePlayer {
			return
		}
		h.handleAudioReady(c)
	case "SET_CARDS_MODE":
		if c.role != RoleHost {
			return
		}
		if msg.CardsEnabled != nil || msg.CardRollMode != "" {
			h.handleSetCardsMode(msg.CardsEnabled, msg.CardRollMode)
		}
	case "RESOLVE_ROLL":
		if c.role != RolePlayer {
			return
		}
		h.handleResolveRoll(c, msg.Action, msg.ReplaceInstanceID)
	case "PLAY_CARD":
		if c.role != RolePlayer {
			return
		}
		h.handlePlayCard(c, msg.CardInstanceID, msg.TargetPlayerID)
	case "CARD_READY":
		if c.role != RolePlayer {
			return
		}
		h.handleCardReady(c)
	case "NEXT_ROUND":
		if c.role != RoleHost {
			return
		}
		h.handleNextRound()
	case "REVEAL_NOW":
		if c.role != RoleHost {
			return
		}
		h.handleRevealNow()
	case "END_GAME":
		if c.role != RoleHost {
			return
		}
		h.handleEndGame()
	case "BACK_TO_LOBBY":
		if c.role != RoleHost {
			return
		}
		h.handleBackToLobby()
	case "KICK_PLAYER":
		if c.role != RoleHost {
			return
		}
		h.handleKickPlayer(msg.PlayerID)
	case "SET_AUTO_ADVANCE":
		if c.role != RoleHost {
			return
		}
		h.handleSetAutoAdvance(msg.AutoAdvance, msg.AutoAdvanceSec)
	case "SET_PLAYLIST":
		if c.role != RoleHost {
			return
		}
		h.handleSetPlaylist(msg.PlaylistID)
	case "RESET_SCOREBOARD":
		if c.role != RoleHost {
			return
		}
		h.handleResetScoreboard()
	}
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

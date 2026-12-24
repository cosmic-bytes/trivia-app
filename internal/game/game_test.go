package game

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"music-trivia/internal/playlist"
)

func TestCalculatePoints(t *testing.T) {
	cases := []struct {
		name    string
		correct bool
		elapsed float64
		want    int
	}{
		{"wrong_fast", false, 0.5, 0},
		{"wrong_slow", false, 14.0, 0},
		{"correct_0s", true, 0.0, 1000},
		{"correct_halfway", true, 7.5, 500},
		{"correct_floor_13_5s", true, 13.5, 100},
		{"correct_floor_15s", true, 15.0, 100},
		{"correct_timeout", true, 15.01, 0},
		{"correct_negative_clamp", true, -0.2, 1000},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := CalculatePoints(tc.correct, tc.elapsed)
			if got != tc.want {
				t.Fatalf("CalculatePoints(%v, %v) = %d, want %d", tc.correct, tc.elapsed, got, tc.want)
			}
		})
	}
}

func testFixtureHub(t *testing.T) *Hub {
	t.Helper()
	tmp := t.TempDir()
	plDir := filepath.Join(tmp, "test-pack")
	if err := os.MkdirAll(plDir, 0755); err != nil {
		t.Fatal(err)
	}

	pl := playlist.Playlist{
		ID:    "test-pack",
		Title: "Test Pack",
		Tracks: []playlist.Track{
			{
				ITunesID:          123,
				Title:             "Test Song",
				Artist:            "Test Artist",
				Year:              2001,
				AudioFile:         "audio/123.m4a",
				ArtFile:           "art/123.jpg",
				TitleDistractors:  []string{"Wrong A", "Wrong B", "Wrong C"},
				ArtistDistractors: []string{"Band A", "Band B", "Band C"},
			},
		},
	}
	raw, _ := json.MarshalIndent(pl, "", "  ")
	if err := os.WriteFile(filepath.Join(plDir, "playlist.json"), raw, 0644); err != nil {
		t.Fatal(err)
	}

	playlists, order, err := playlist.Load(tmp)
	if err != nil {
		t.Fatal(err)
	}
	return NewHub(playlists, order)
}

func newWSTestServer(hub *Hub) *httptest.Server {
	mux := http.NewServeMux()
	mux.HandleFunc("/ws", hub.ServeWS)
	return httptest.NewServer(mux)
}

func readWSState(t *testing.T, conn *websocket.Conn, wantPhase string) StateMsg {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	_ = conn.SetReadDeadline(deadline)
	for {
		_, data, err := conn.ReadMessage()
		if err != nil {
			t.Fatalf("WS read failed waiting for phase %s: %v", wantPhase, err)
		}
		var envelope struct {
			Type string `json:"type"`
		}
		if err := json.Unmarshal(data, &envelope); err != nil {
			continue
		}
		if envelope.Type == "STATE" {
			var st StateMsg
			if err := json.Unmarshal(data, &st); err != nil {
				t.Fatal(err)
			}
			if wantPhase == "" || st.Phase == wantPhase {
				return st
			}
		}
	}
}

func readWSStateMatching(t *testing.T, conn *websocket.Conn, match func(StateMsg) bool) StateMsg {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	_ = conn.SetReadDeadline(deadline)
	for {
		_, data, err := conn.ReadMessage()
		if err != nil {
			t.Fatalf("WS read failed waiting for matching STATE: %v", err)
		}
		var envelope struct {
			Type string `json:"type"`
		}
		if err := json.Unmarshal(data, &envelope); err != nil {
			continue
		}
		if envelope.Type == "STATE" {
			var st StateMsg
			if err := json.Unmarshal(data, &st); err != nil {
				t.Fatal(err)
			}
			if match(st) {
				return st
			}
		}
	}
}

func TestWebSocketGameLoop(t *testing.T) {
	hub := testFixtureHub(t)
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
	p1State := readWSState(t, p1Conn, PhaseLobby)
	if p1State.Me == nil || p1State.Me.Name != "Alice" {
		t.Fatalf("unexpected player state after JOIN: %+v", p1State)
	}

	// Start game
	if err := hostConn.WriteJSON(InboundMsg{
		Type:       "START_GAME",
		PlaylistID: "test-pack",
		Mode:       ModeTitle,
		Shuffle:    false,
	}); err != nil {
		t.Fatal(err)
	}

	hostPlaying := readWSState(t, hostConn, PhasePlaying)
	if hostPlaying.RoundData == nil || hostPlaying.RoundData.AudioURL == "" {
		t.Fatalf("expected host audio URL in PLAYING state")
	}
	if hostPlaying.RoundData.CorrectIndex != nil {
		t.Fatalf("correct_index must not leak during PLAYING")
	}

	p1Playing := readWSState(t, p1Conn, PhasePlaying)
	if p1Playing.RoundData == nil || len(p1Playing.RoundData.Choices) != 4 {
		t.Fatalf("expected 4 choices for player")
	}
	if p1Playing.RoundData.AudioURL != "" {
		t.Fatalf("player should not receive audio_url")
	}

	// Find index of "Test Song"
	correctIdx := -1
	for i, ch := range p1Playing.RoundData.Choices {
		if ch == "Test Song" {
			correctIdx = i
			break
		}
	}
	if correctIdx == -1 {
		t.Fatalf("correct answer missing from choices: %v", p1Playing.RoundData.Choices)
	}

	if err := p1Conn.WriteJSON(InboundMsg{
		Type:        "SUBMIT_ANSWER",
		Round:       1,
		ChoiceIndex: correctIdx,
	}); err != nil {
		t.Fatal(err)
	}

	// Only 1 connected player -> answering immediately ends round & reveals!
	hostReveal := readWSState(t, hostConn, PhaseReveal)
	if hostReveal.RoundData == nil || hostReveal.RoundData.Title != "Test Song" {
		t.Fatalf("expected reveal track metadata, got %+v", hostReveal.RoundData)
	}
	if len(hostReveal.Players) != 1 || hostReveal.Players[0].Score < 900 {
		t.Fatalf("expected high fast score for Alice, got %+v", hostReveal.Players)
	}
}

func TestAutoAdvanceToggleAndReveal(t *testing.T) {
	cases := []struct {
		in   int
		want int
	}{
		{0, 15},
		{15, 15},
		{20, 20},
		{25, 25},
		{30, 30},
		{45, 30},
	}
	for _, tc := range cases {
		if got := NormalizeAutoAdvanceSec(tc.in); got != tc.want {
			t.Fatalf("NormalizeAutoAdvanceSec(%d) = %d, want %d", tc.in, got, tc.want)
		}
	}

	hub := testFixtureHub(t)
	srv := newWSTestServer(hub)
	defer srv.Close()

	wsBase := "ws" + strings.TrimPrefix(srv.URL, "http")
	hostConn, _, err := websocket.DefaultDialer.Dial(wsBase+"/ws?role=host", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer hostConn.Close()
	initState := readWSState(t, hostConn, PhaseLobby)
	if !initState.AutoAdvance || initState.AutoAdvanceSec != 15 {
		t.Fatalf("expected default auto-advance ON at 15s, got auto=%v sec=%d", initState.AutoAdvance, initState.AutoAdvanceSec)
	}

	// Start game and immediately reveal
	if err := hostConn.WriteJSON(InboundMsg{Type: "START_GAME", PlaylistID: "test-pack", Mode: ModeTitle}); err != nil {
		t.Fatal(err)
	}
	_ = readWSState(t, hostConn, PhasePlaying)

	if err := hostConn.WriteJSON(InboundMsg{Type: "REVEAL_NOW"}); err != nil {
		t.Fatal(err)
	}
	rev := readWSState(t, hostConn, PhaseReveal)
	if !rev.AutoAdvance || rev.AutoNextRemainingMs <= 0 {
		t.Fatalf("expected active 15s auto-next countdown on reveal by default, got %+v", rev)
	}

	// Toggle Auto-Next ON at 20s while in REVEAL
	if err := hostConn.WriteJSON(InboundMsg{
		Type:           "SET_AUTO_ADVANCE",
		AutoAdvance:    true,
		AutoAdvanceSec: 20,
	}); err != nil {
		t.Fatal(err)
	}
	revOn := readWSState(t, hostConn, PhaseReveal)
	if !revOn.AutoAdvance || revOn.AutoAdvanceSec != 20 || revOn.AutoNextRemainingMs <= 0 {
		t.Fatalf("expected active 20s auto-next countdown, got %+v", revOn)
	}

	// Toggle Auto-Next OFF
	if err := hostConn.WriteJSON(InboundMsg{
		Type:           "SET_AUTO_ADVANCE",
		AutoAdvance:    false,
		AutoAdvanceSec: 20,
	}); err != nil {
		t.Fatal(err)
	}
	revOff := readWSState(t, hostConn, PhaseReveal)
	if revOff.AutoAdvance || revOff.AutoNextRemainingMs != 0 {
		t.Fatalf("expected auto-next cancelled when toggled off, got %+v", revOff)
	}

	// Re-enable and verify onRevealAutoAdvance transitions to FINISHED
	if err := hostConn.WriteJSON(InboundMsg{
		Type:           "SET_AUTO_ADVANCE",
		AutoAdvance:    true,
		AutoAdvanceSec: 25,
	}); err != nil {
		t.Fatal(err)
	}
	rev25 := readWSState(t, hostConn, PhaseReveal)
	if !rev25.AutoAdvance || rev25.AutoAdvanceSec != 25 {
		t.Fatalf("expected 25s auto-next, got %+v", rev25)
	}

	hub.onRevealAutoAdvance(rev25.RoundSeq)
	fin := readWSState(t, hostConn, PhaseFinished)
	if fin.Phase != PhaseFinished {
		t.Fatalf("expected FINISHED after auto-advance, got %s", fin.Phase)
	}
}

func TestSongCountLimit(t *testing.T) {
	hub := testFixtureHub(t)
	// Expand test-pack to 10 tracks
	pl := hub.playlists["test-pack"]
	baseTrack := pl.Tracks[0]
	for i := 1; i < 10; i++ {
		tr := baseTrack
		tr.Title = baseTrack.Title + " #" + string(rune('A'+i))
		pl.Tracks = append(pl.Tracks, tr)
	}

	srv := newWSTestServer(hub)
	defer srv.Close()

	wsBase := "ws" + strings.TrimPrefix(srv.URL, "http")
	hostConn, _, err := websocket.DefaultDialer.Dial(wsBase+"/ws?role=host", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer hostConn.Close()
	_ = readWSState(t, hostConn, PhaseLobby)

	// Select 5 of 10 tracks
	if err := hostConn.WriteJSON(InboundMsg{
		Type:       "START_GAME",
		PlaylistID: "test-pack",
		Mode:       ModeTitle,
		Shuffle:    true,
		SongCount:  5,
	}); err != nil {
		t.Fatal(err)
	}
	st := readWSState(t, hostConn, PhasePlaying)
	if st.TotalRounds != 5 {
		t.Fatalf("expected TotalRounds = 5, got %d", st.TotalRounds)
	}

	// Out-of-range song_count (99) or 0 falls back to all 10 tracks
	if err := hostConn.WriteJSON(InboundMsg{
		Type:       "START_GAME",
		PlaylistID: "test-pack",
		Mode:       ModeTitle,
		SongCount:  99,
	}); err != nil {
		t.Fatal(err)
	}
	stAll := readWSState(t, hostConn, PhasePlaying)
	if stAll.TotalRounds != 10 {
		t.Fatalf("expected TotalRounds = 10 when song_count > len, got %d", stAll.TotalRounds)
	}
}

func TestSetPlaylistInLobby(t *testing.T) {
	tmp := t.TempDir()
	packs := []playlist.Playlist{
		{
			ID:    "pack-a",
			Title: "Alpha Pack",
			Tracks: []playlist.Track{
				{
					ITunesID:          111,
					Title:             "Alpha Song",
					Artist:            "Alpha Artist",
					Year:              2001,
					AudioFile:         "audio/111.m4a",
					ArtFile:           "art/111.jpg",
					TitleDistractors:  []string{"Wrong 1", "Wrong 2", "Wrong 3"},
					ArtistDistractors: []string{"Band 1", "Band 2", "Band 3"},
				},
			},
		},
		{
			ID:    "pack-b",
			Title: "Beta Pack",
			Tracks: []playlist.Track{
				{
					ITunesID:          222,
					Title:             "Beta Song",
					Artist:            "Beta Artist",
					Year:              2002,
					AudioFile:         "audio/222.m4a",
					ArtFile:           "art/222.jpg",
					TitleDistractors:  []string{"Wrong A", "Wrong B", "Wrong C"},
					ArtistDistractors: []string{"Band A", "Band B", "Band C"},
				},
			},
		},
	}

	for _, pl := range packs {
		plDir := filepath.Join(tmp, pl.ID)
		if err := os.MkdirAll(plDir, 0755); err != nil {
			t.Fatal(err)
		}
		raw, _ := json.MarshalIndent(pl, "", "  ")
		if err := os.WriteFile(filepath.Join(plDir, "playlist.json"), raw, 0644); err != nil {
			t.Fatal(err)
		}
	}

	playlists, order, err := playlist.Load(tmp)
	if err != nil {
		t.Fatal(err)
	}
	hub := NewHub(playlists, order)
	srv := newWSTestServer(hub)
	defer srv.Close()

	wsBase := "ws" + strings.TrimPrefix(srv.URL, "http")
	hostConn, _, err := websocket.DefaultDialer.Dial(wsBase+"/ws?role=host", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer hostConn.Close()

	initState := readWSState(t, hostConn, PhaseLobby)
	if initState.PlaylistID != "pack-a" {
		t.Fatalf("expected initial PlaylistID = pack-a, got %q", initState.PlaylistID)
	}

	if err := hostConn.WriteJSON(InboundMsg{Type: "SET_PLAYLIST", PlaylistID: "pack-b"}); err != nil {
		t.Fatal(err)
	}
	updatedState := readWSState(t, hostConn, PhaseLobby)
	if updatedState.PlaylistID != "pack-b" || updatedState.PlaylistTitle != "Beta Pack" {
		t.Fatalf("expected updated lobby playlist pack-b / Beta Pack, got %q / %q", updatedState.PlaylistID, updatedState.PlaylistTitle)
	}

	p1Conn, _, err := websocket.DefaultDialer.Dial(wsBase+"/ws?role=player", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer p1Conn.Close()
	if err := p1Conn.WriteJSON(InboundMsg{Type: "JOIN", PlayerID: "p1", Name: "Alice"}); err != nil {
		t.Fatal(err)
	}
	_ = readWSState(t, p1Conn, PhaseLobby)
	hostAfterJoin := readWSState(t, hostConn, PhaseLobby)
	if hostAfterJoin.PlaylistID != "pack-b" {
		t.Fatalf("expected PlaylistID = pack-b after player join, got %q", hostAfterJoin.PlaylistID)
	}

	if err := hostConn.WriteJSON(InboundMsg{
		Type:       "START_GAME",
		PlaylistID: "pack-b",
		Mode:       ModeTitle,
	}); err != nil {
		t.Fatal(err)
	}
	playingState := readWSState(t, hostConn, PhasePlaying)
	if playingState.PlaylistID != "pack-b" || playingState.PlaylistTitle != "Beta Pack" {
		t.Fatalf("expected playing playlist pack-b / Beta Pack, got %q / %q", playingState.PlaylistID, playingState.PlaylistTitle)
	}
	if playingState.RoundData == nil || !strings.HasPrefix(playingState.RoundData.AudioURL, "/playlists/pack-b/") {
		t.Fatalf("expected playing audio URL under /playlists/pack-b/, got %+v", playingState.RoundData)
	}

	// SET_PLAYLIST should be ignored outside LOBBY
	if err := hostConn.WriteJSON(InboundMsg{Type: "SET_PLAYLIST", PlaylistID: "pack-a"}); err != nil {
		t.Fatal(err)
	}
	if err := hostConn.WriteJSON(InboundMsg{Type: "REVEAL_NOW"}); err != nil {
		t.Fatal(err)
	}
	revealState := readWSState(t, hostConn, PhaseReveal)
	if revealState.PlaylistID != "pack-b" {
		t.Fatalf("expected PlaylistID to remain pack-b in REVEAL, got %q", revealState.PlaylistID)
	}
}

func TestSessionScoreboardPersistence(t *testing.T) {
	hub := testFixtureHub(t)
	pl := hub.playlists["test-pack"]
	secondTrack := pl.Tracks[0]
	secondTrack.ITunesID = 456
	secondTrack.Title = "Second Song"
	secondTrack.Artist = "Second Artist"
	pl.Tracks = append(pl.Tracks, secondTrack)

	srv := newWSTestServer(hub)
	defer srv.Close()

	wsBase := "ws" + strings.TrimPrefix(srv.URL, "http")

	hostConn, _, err := websocket.DefaultDialer.Dial(wsBase+"/ws?role=host", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer hostConn.Close()

	// 1. Initial lobby has 0 games played and empty non-nil session leaderboard.
	initLobby := readWSState(t, hostConn, PhaseLobby)
	if initLobby.SessionGamesPlayed != 0 {
		t.Fatalf("expected initial SessionGamesPlayed = 0, got %d", initLobby.SessionGamesPlayed)
	}
	if initLobby.SessionLeaderboard == nil || len(initLobby.SessionLeaderboard) != 0 {
		t.Fatalf("expected empty non-nil SessionLeaderboard, got %#v", initLobby.SessionLeaderboard)
	}

	p1Conn, _, err := websocket.DefaultDialer.Dial(wsBase+"/ws?role=player", nil)
	if err != nil {
		t.Fatal(err)
	}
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
	_ = readWSStateMatching(t, hostConn, func(st StateMsg) bool {
		return st.Phase == PhaseLobby && len(st.Players) == 2
	})

	// 2. Game 1 (1 round): Alice answers correctly, Bob answers incorrectly, finish via NEXT_ROUND.
	if err := hostConn.WriteJSON(InboundMsg{
		Type:       "START_GAME",
		PlaylistID: "test-pack",
		Mode:       ModeTitle,
		Shuffle:    false,
		SongCount:  1,
	}); err != nil {
		t.Fatal(err)
	}
	p1Playing := readWSState(t, p1Conn, PhasePlaying)
	_ = readWSState(t, p2Conn, PhasePlaying)

	correctIdx := -1
	wrongIdx := -1
	for i, ch := range p1Playing.RoundData.Choices {
		if ch == "Test Song" {
			correctIdx = i
		} else if wrongIdx == -1 {
			wrongIdx = i
		}
	}
	if correctIdx == -1 || wrongIdx == -1 {
		t.Fatalf("expected both correct and wrong choices, got %v", p1Playing.RoundData.Choices)
	}

	if err := p1Conn.WriteJSON(InboundMsg{Type: "SUBMIT_ANSWER", Round: 1, ChoiceIndex: correctIdx}); err != nil {
		t.Fatal(err)
	}
	if err := p2Conn.WriteJSON(InboundMsg{Type: "SUBMIT_ANSWER", Round: 1, ChoiceIndex: wrongIdx}); err != nil {
		t.Fatal(err)
	}
	rev1 := readWSState(t, hostConn, PhaseReveal)
	var aliceGame1Score int
	for _, p := range rev1.Players {
		if p.PlayerID == "p1" {
			aliceGame1Score = p.Score
		}
	}
	if aliceGame1Score <= 0 {
		t.Fatalf("expected Alice to score > 0 in game 1, got %d", aliceGame1Score)
	}

	if err := hostConn.WriteJSON(InboundMsg{Type: "NEXT_ROUND"}); err != nil {
		t.Fatal(err)
	}
	fin1 := readWSState(t, hostConn, PhaseFinished)
	if fin1.SessionGamesPlayed != 1 {
		t.Fatalf("expected SessionGamesPlayed = 1 after game 1, got %d", fin1.SessionGamesPlayed)
	}
	if len(fin1.SessionLeaderboard) != 2 {
		t.Fatalf("expected 2 entries in SessionLeaderboard, got %+v", fin1.SessionLeaderboard)
	}
	if fin1.SessionLeaderboard[0].PlayerID != "p1" || fin1.SessionLeaderboard[0].Score != aliceGame1Score || fin1.SessionLeaderboard[0].GamesPlayed != 1 {
		t.Fatalf("unexpected rank 1 entry after game 1: %+v", fin1.SessionLeaderboard[0])
	}
	if fin1.SessionLeaderboard[1].PlayerID != "p2" || fin1.SessionLeaderboard[1].Score != 0 || fin1.SessionLeaderboard[1].GamesPlayed != 1 {
		t.Fatalf("unexpected rank 2 entry after game 1: %+v", fin1.SessionLeaderboard[1])
	}

	// 3. BACK_TO_LOBBY resets per-game scores while preserving SessionLeaderboard.
	if err := hostConn.WriteJSON(InboundMsg{Type: "BACK_TO_LOBBY"}); err != nil {
		t.Fatal(err)
	}
	lobbyAfter1 := readWSState(t, hostConn, PhaseLobby)
	for _, p := range lobbyAfter1.Players {
		if p.Score != 0 {
			t.Fatalf("expected per-game score reset to 0 in lobby, got %+v", p)
		}
	}
	if lobbyAfter1.SessionGamesPlayed != 1 || len(lobbyAfter1.SessionLeaderboard) != 2 {
		t.Fatalf("expected session scoreboard preserved in lobby, got games=%d lb=%+v", lobbyAfter1.SessionGamesPlayed, lobbyAfter1.SessionLeaderboard)
	}

	// 4. Newly connected host immediately receives persisted SessionLeaderboard.
	hostConn2, _, err := websocket.DefaultDialer.Dial(wsBase+"/ws?role=host", nil)
	if err != nil {
		t.Fatal(err)
	}
	refreshState := readWSState(t, hostConn2, PhaseLobby)
	hostConn2.Close()
	if refreshState.SessionGamesPlayed != 1 || len(refreshState.SessionLeaderboard) != 2 || refreshState.SessionLeaderboard[0].Score != aliceGame1Score {
		t.Fatalf("expected refreshed host to receive persisted scoreboard, got games=%d lb=%+v", refreshState.SessionGamesPlayed, refreshState.SessionLeaderboard)
	}

	// 5. Disconnect Alice before Game 2; Bob finishes Game 2 via onRevealAutoAdvance.
	p1Conn.Close()
	_ = readWSStateMatching(t, hostConn, func(st StateMsg) bool {
		return st.Phase == PhaseLobby && st.ConnectedCount == 1
	})

	if err := hostConn.WriteJSON(InboundMsg{
		Type:       "START_GAME",
		PlaylistID: "test-pack",
		Mode:       ModeTitle,
		Shuffle:    false,
		SongCount:  1,
	}); err != nil {
		t.Fatal(err)
	}
	p2Playing2 := readWSStateMatching(t, p2Conn, func(st StateMsg) bool {
		return st.Phase == PhasePlaying && st.RoundSeq > rev1.RoundSeq
	})
	correctIdx2 := -1
	for i, ch := range p2Playing2.RoundData.Choices {
		if ch == "Test Song" {
			correctIdx2 = i
			break
		}
	}
	if correctIdx2 == -1 {
		t.Fatalf("missing correct choice in game 2: %v", p2Playing2.RoundData.Choices)
	}
	if err := p2Conn.WriteJSON(InboundMsg{Type: "SUBMIT_ANSWER", Round: 1, ChoiceIndex: correctIdx2}); err != nil {
		t.Fatal(err)
	}
	rev2 := readWSStateMatching(t, hostConn, func(st StateMsg) bool {
		return st.Phase == PhaseReveal && st.RoundSeq == p2Playing2.RoundSeq
	})
	var bobGame2Score int
	for _, p := range rev2.Players {
		if p.PlayerID == "p2" {
			bobGame2Score = p.Score
		}
	}
	if bobGame2Score <= 0 {
		t.Fatalf("expected Bob to score > 0 in game 2, got %d", bobGame2Score)
	}

	if err := hostConn.WriteJSON(InboundMsg{
		Type:           "SET_AUTO_ADVANCE",
		AutoAdvance:    true,
		AutoAdvanceSec: 15,
	}); err != nil {
		t.Fatal(err)
	}
	_ = readWSStateMatching(t, hostConn, func(st StateMsg) bool {
		return st.Phase == PhaseReveal && st.RoundSeq == rev2.RoundSeq && st.AutoAdvance
	})
	hub.onRevealAutoAdvance(rev2.RoundSeq)

	fin2 := readWSState(t, hostConn, PhaseFinished)
	if fin2.SessionGamesPlayed != 2 {
		t.Fatalf("expected SessionGamesPlayed = 2 after game 2, got %d", fin2.SessionGamesPlayed)
	}
	if len(fin2.SessionLeaderboard) != 2 {
		t.Fatalf("expected both Alice and Bob preserved in SessionLeaderboard, got %+v", fin2.SessionLeaderboard)
	}
	byID := map[string]SessionLeaderboardEntry{}
	for _, e := range fin2.SessionLeaderboard {
		byID[e.PlayerID] = e
	}
	if byID["p1"].Score != aliceGame1Score || byID["p1"].GamesPlayed != 1 {
		t.Fatalf("expected Alice preserved at %d pts / 1 game, got %+v", aliceGame1Score, byID["p1"])
	}
	if byID["p2"].Score != bobGame2Score || byID["p2"].GamesPlayed != 2 {
		t.Fatalf("expected Bob accumulated at %d pts / 2 games, got %+v", bobGame2Score, byID["p2"])
	}

	// 6. Start a 2-round Game 3, answer round 1, and END_GAME early -> must NOT record session scores.
	if err := hostConn.WriteJSON(InboundMsg{Type: "BACK_TO_LOBBY"}); err != nil {
		t.Fatal(err)
	}
	_ = readWSState(t, hostConn, PhaseLobby)

	if err := hostConn.WriteJSON(InboundMsg{
		Type:       "START_GAME",
		PlaylistID: "test-pack",
		Mode:       ModeTitle,
		Shuffle:    false,
		SongCount:  2,
	}); err != nil {
		t.Fatal(err)
	}
	p2Playing3 := readWSStateMatching(t, p2Conn, func(st StateMsg) bool {
		return st.Phase == PhasePlaying && st.RoundSeq > rev2.RoundSeq
	})
	correctIdx3 := -1
	for i, ch := range p2Playing3.RoundData.Choices {
		if ch == "Test Song" {
			correctIdx3 = i
			break
		}
	}
	if err := p2Conn.WriteJSON(InboundMsg{Type: "SUBMIT_ANSWER", Round: 1, ChoiceIndex: correctIdx3}); err != nil {
		t.Fatal(err)
	}
	_ = readWSStateMatching(t, hostConn, func(st StateMsg) bool {
		return st.Phase == PhaseReveal && st.RoundSeq == p2Playing3.RoundSeq
	})

	if err := hostConn.WriteJSON(InboundMsg{Type: "END_GAME"}); err != nil {
		t.Fatal(err)
	}
	finEarly := readWSState(t, hostConn, PhaseFinished)
	if finEarly.SessionGamesPlayed != 2 {
		t.Fatalf("early END_GAME must not increment SessionGamesPlayed; got %d", finEarly.SessionGamesPlayed)
	}
	for _, e := range finEarly.SessionLeaderboard {
		if e.PlayerID == "p2" && e.Score != bobGame2Score {
			t.Fatalf("early END_GAME must not add points to Bob; got %d, want %d", e.Score, bobGame2Score)
		}
	}

	// 7. Rejoin Alice in lobby with a new nickname -> updates name in SessionLeaderboard.
	if err := hostConn.WriteJSON(InboundMsg{Type: "BACK_TO_LOBBY"}); err != nil {
		t.Fatal(err)
	}
	_ = readWSState(t, hostConn, PhaseLobby)

	p1Rejoin, _, err := websocket.DefaultDialer.Dial(wsBase+"/ws?role=player", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer p1Rejoin.Close()
	if err := p1Rejoin.WriteJSON(InboundMsg{Type: "JOIN", PlayerID: "p1", Name: "AliceRenamed"}); err != nil {
		t.Fatal(err)
	}
	renamedState := readWSStateMatching(t, hostConn, func(st StateMsg) bool {
		for _, e := range st.SessionLeaderboard {
			if e.PlayerID == "p1" && e.Name == "AliceRenamed" {
				return true
			}
		}
		return false
	})
	if renamedState.SessionGamesPlayed != 2 {
		t.Fatalf("expected SessionGamesPlayed = 2 after rejoin, got %d", renamedState.SessionGamesPlayed)
	}

	// 8. Non-host RESET_SCOREBOARD is ignored; host RESET_SCOREBOARD clears everything.
	if err := p2Conn.WriteJSON(InboundMsg{Type: "RESET_SCOREBOARD"}); err != nil {
		t.Fatal(err)
	}
	if err := hostConn.WriteJSON(InboundMsg{Type: "SET_PLAYLIST", PlaylistID: "test-pack"}); err != nil {
		t.Fatal(err)
	}
	afterIgnoredReset := readWSStateMatching(t, hostConn, func(st StateMsg) bool {
		return st.Phase == PhaseLobby && st.PlaylistID == "test-pack"
	})
	if afterIgnoredReset.SessionGamesPlayed != 2 || len(afterIgnoredReset.SessionLeaderboard) != 2 {
		t.Fatalf("non-host RESET_SCOREBOARD should be ignored; got games=%d lb=%+v", afterIgnoredReset.SessionGamesPlayed, afterIgnoredReset.SessionLeaderboard)
	}

	if err := hostConn.WriteJSON(InboundMsg{Type: "RESET_SCOREBOARD"}); err != nil {
		t.Fatal(err)
	}
	afterReset := readWSStateMatching(t, hostConn, func(st StateMsg) bool {
		return st.SessionGamesPlayed == 0 && len(st.SessionLeaderboard) == 0
	})
	if afterReset.SessionLeaderboard == nil {
		t.Fatalf("expected non-nil empty SessionLeaderboard after reset")
	}
}

func TestHostNextRoundPreloadURLs(t *testing.T) {
	pl := &playlist.Playlist{
		ID:        "preload-pack",
		Title:     "Preload Pack",
		URLPrefix: "/playlists/preload-pack/",
		Tracks: []playlist.Track{
			{
				ITunesID:          101,
				Title:             "Track 1",
				Artist:            "Artist 1",
				AudioFile:         "audio/101.m4a",
				ArtFile:           "art/101.jpg",
				TitleDistractors:  []string{"D1", "D2", "D3"},
				ArtistDistractors: []string{"A1", "A2", "A3"},
			},
			{
				ITunesID:          102,
				Title:             "Track 2",
				Artist:            "Artist 2",
				AudioFile:         "audio/102.m4a",
				ArtFile:           "art/102.jpg",
				TitleDistractors:  []string{"D4", "D5", "D6"},
				ArtistDistractors: []string{"A4", "A5", "A6"},
			},
		},
	}
	hub := NewHub(map[string]*playlist.Playlist{"preload-pack": pl}, []string{"preload-pack"})
	hostClient := &Client{role: RoleHost}
	playerClient := &Client{role: RolePlayer, playerID: "p1"}

	hub.mu.Lock()
	hub.playlistID = "preload-pack"
	hub.queue = hub.buildRoundItemsLocked(pl, ModeTitle, false, 0)
	hub.startRoundLocked() // Round 1 of 2
	hostR1 := hub.buildRoundPayloadLocked(hostClient, pl.URLPrefix)
	playerR1 := hub.buildRoundPayloadLocked(playerClient, pl.URLPrefix)

	if hostR1.AudioURL != "/playlists/preload-pack/audio/101.m4a" {
		t.Fatalf("unexpected host R1 AudioURL: %q", hostR1.AudioURL)
	}
	if hostR1.NextAudioURL != "/playlists/preload-pack/audio/102.m4a" {
		t.Fatalf("unexpected host R1 NextAudioURL: %q", hostR1.NextAudioURL)
	}
	if hostR1.NextArtURL != "/playlists/preload-pack/art/102.jpg" {
		t.Fatalf("unexpected host R1 NextArtURL: %q", hostR1.NextArtURL)
	}
	if playerR1.AudioURL != "" || playerR1.NextAudioURL != "" || playerR1.NextArtURL != "" {
		t.Fatalf("player should never receive host audio/preload URLs: %+v", playerR1)
	}

	// Advance to final round (Round 2 of 2) -> next URLs must be empty.
	hub.stopRoundTimerLocked()
	hub.startRoundLocked()
	hostR2 := hub.buildRoundPayloadLocked(hostClient, pl.URLPrefix)
	hub.stopRoundTimerLocked()
	hub.mu.Unlock()

	if hostR2.AudioURL != "/playlists/preload-pack/audio/102.m4a" {
		t.Fatalf("unexpected host R2 AudioURL: %q", hostR2.AudioURL)
	}
	if hostR2.NextAudioURL != "" || hostR2.NextArtURL != "" {
		t.Fatalf("expected empty NextAudioURL/NextArtURL on final round, got %+v", hostR2)
	}
}

func TestHostAudioSyncHandshakeAndFailsafe(t *testing.T) {
	pl := &playlist.Playlist{
		ID:        "test-pack",
		Title:     "Test Pack",
		URLPrefix: "/playlists/test-pack/",
		Tracks: []playlist.Track{
			{
				ITunesID:          123,
				Title:             "Test Song 1",
				Artist:            "Test Artist 1",
				Year:              2001,
				AudioFile:         "audio/123.m4a",
				ArtFile:           "art/123.jpg",
				TitleDistractors:  []string{"Wrong A", "Wrong B", "Wrong C"},
				ArtistDistractors: []string{"Band A", "Band B", "Band C"},
			},
			{
				ITunesID:          124,
				Title:             "Test Song 2",
				Artist:            "Test Artist 2",
				Year:              2002,
				AudioFile:         "audio/124.m4a",
				ArtFile:           "art/124.jpg",
				TitleDistractors:  []string{"Wrong D", "Wrong E", "Wrong F"},
				ArtistDistractors: []string{"Band D", "Band E", "Band F"},
			},
		},
	}
	hub := NewHub(map[string]*playlist.Playlist{"test-pack": pl}, []string{"test-pack"})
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

	// Start game with audio_sync enabled.
	if err := hostConn.WriteJSON(InboundMsg{
		Type:       "START_GAME",
		PlaylistID: "test-pack",
		Mode:       ModeTitle,
		Shuffle:    false,
		AudioSync:  true,
	}); err != nil {
		t.Fatal(err)
	}

	hostPending := readWSStateMatching(t, hostConn, func(st StateMsg) bool {
		return st.Phase == PhasePlaying && st.AudioPending
	})
	if hostPending.RemainingMs != RoundDuration.Milliseconds() {
		t.Fatalf("expected full 15000ms while audio_pending, got %d", hostPending.RemainingMs)
	}
	if hostPending.RoundData == nil || hostPending.RoundData.AudioURL == "" {
		t.Fatalf("host must receive audio_url while audio_pending")
	}
	if len(hostPending.RoundData.Choices) != 0 {
		t.Fatalf("choices should be hidden while audio_pending, got %v", hostPending.RoundData.Choices)
	}

	playerPending := readWSStateMatching(t, p1Conn, func(st StateMsg) bool {
		return st.Phase == PhasePlaying && st.AudioPending
	})
	if playerPending.RoundData == nil || len(playerPending.RoundData.Choices) != 0 {
		t.Fatalf("player should not see choices while audio_pending, got %+v", playerPending.RoundData)
	}

	// Player attempts to spoof AUDIO_STARTED or answer early -> both ignored.
	if err := p1Conn.WriteJSON(InboundMsg{Type: "AUDIO_STARTED", RoundSeq: hostPending.RoundSeq}); err != nil {
		t.Fatal(err)
	}
	if err := p1Conn.WriteJSON(InboundMsg{Type: "SUBMIT_ANSWER", Round: 1, ChoiceIndex: 0}); err != nil {
		t.Fatal(err)
	}
	// Host sends wrong round_seq -> ignored.
	if err := hostConn.WriteJSON(InboundMsg{Type: "AUDIO_STARTED", RoundSeq: hostPending.RoundSeq + 99}); err != nil {
		t.Fatal(err)
	}
	time.Sleep(40 * time.Millisecond)
	hub.mu.Lock()
	stillPending := hub.audioPending
	answered := hub.players["p1"].RoundAnswered
	hub.mu.Unlock()
	if !stillPending || answered {
		t.Fatalf("expected round to remain pending and unanswered, got pending=%v answered=%v", stillPending, answered)
	}

	// Host sends matching AUDIO_STARTED -> timer starts and choices unlock.
	if err := hostConn.WriteJSON(InboundMsg{Type: "AUDIO_STARTED", RoundSeq: hostPending.RoundSeq}); err != nil {
		t.Fatal(err)
	}
	hostLive := readWSStateMatching(t, hostConn, func(st StateMsg) bool {
		return st.Phase == PhasePlaying && !st.AudioPending
	})
	if hostLive.RoundData == nil || len(hostLive.RoundData.Choices) != 4 {
		t.Fatalf("expected 4 choices once audio starts, got %+v", hostLive.RoundData)
	}
	p1Live := readWSStateMatching(t, p1Conn, func(st StateMsg) bool {
		return st.Phase == PhasePlaying && !st.AudioPending
	})
	if p1Live.RoundData == nil || len(p1Live.RoundData.Choices) != 4 {
		t.Fatalf("expected 4 choices on player once audio starts, got %+v", p1Live.RoundData)
	}

	// Advance to Round 2 and verify failsafe timeout unlocks audioPending cleanly.
	if err := hostConn.WriteJSON(InboundMsg{Type: "NEXT_ROUND"}); err != nil {
		t.Fatal(err)
	}
	r2Pending := readWSStateMatching(t, hostConn, func(st StateMsg) bool {
		return st.Phase == PhasePlaying && st.Round == 2 && st.AudioPending
	})
	hub.onAudioReadyTimeout(r2Pending.RoundSeq)
	r2Live := readWSStateMatching(t, hostConn, func(st StateMsg) bool {
		return st.Phase == PhasePlaying && st.Round == 2 && !st.AudioPending
	})
	if r2Live.RoundData == nil || len(r2Live.RoundData.Choices) != 4 {
		t.Fatalf("expected failsafe timeout to unlock round 2 choices, got %+v", r2Live.RoundData)
	}
}

func TestCheckWebSocketOrigin(t *testing.T) {
	cases := []struct {
		name   string
		host   string
		xfHost string
		origin string
		want   bool
	}{
		{"empty_origin", "192.168.1.50:8080", "", "", true},
		{"same_host_lan", "192.168.1.50:8080", "", "http://192.168.1.50:8080", true},
		{"same_host_localhost", "localhost:8080", "", "http://localhost:8080", true},
		{"tailscale_funnel_xf_host", "127.0.0.1:8080", "party.tail1234.ts.net", "https://party.tail1234.ts.net", true},
		{"tailscale_funnel_explicit_443", "127.0.0.1:8080", "party.tail1234.ts.net", "https://party.tail1234.ts.net:443", true},
		{"cross_site_rejected", "party.tail1234.ts.net", "", "https://evil.example.com", false},
		{"invalid_scheme_rejected", "localhost:8080", "", "javascript://localhost:8080", false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req, _ := http.NewRequest(http.MethodGet, "/ws", nil)
			req.Host = tc.host
			if tc.xfHost != "" {
				req.Header.Set("X-Forwarded-Host", tc.xfHost)
			}
			if tc.origin != "" {
				req.Header.Set("Origin", tc.origin)
			}
			if got := checkWebSocketOrigin(req); got != tc.want {
				t.Fatalf("checkWebSocketOrigin() = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestHubConnectionAndPlayerCaps(t *testing.T) {
	hub := testFixtureHub(t)
	hub.SetLimits(2, 1, 2, 2)

	srv := newWSTestServer(hub)
	defer srv.Close()
	wsBase := "ws" + strings.TrimPrefix(srv.URL, "http")

	// Fill player connection cap (2).
	p1, _, err := websocket.DefaultDialer.Dial(wsBase+"/ws?role=player", nil)
	if err != nil {
		t.Fatalf("p1 dial failed: %v", err)
	}
	defer p1.Close()

	p2, _, err := websocket.DefaultDialer.Dial(wsBase+"/ws?role=player", nil)
	if err != nil {
		t.Fatalf("p2 dial failed: %v", err)
	}
	defer p2.Close()

	// 3rd player connection rejected with 503.
	_, resp, err := websocket.DefaultDialer.Dial(wsBase+"/ws?role=player", nil)
	if err == nil {
		t.Fatalf("expected 3rd player connection to be rejected")
	}
	if resp == nil || resp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 for excess player WS, got resp=%v err=%v", resp, err)
	}

	// Host connection uses separate cap and still succeeds.
	host, _, err := websocket.DefaultDialer.Dial(wsBase+"/ws?role=host", nil)
	if err != nil {
		t.Fatalf("host dial failed despite separate host cap: %v", err)
	}
	defer host.Close()

	// Fill maxPlayers (2) via JOIN on p1 and p2.
	if err := p1.WriteJSON(InboundMsg{Type: "JOIN", PlayerID: "id-1", Name: "Alice"}); err != nil {
		t.Fatal(err)
	}
	readWSStateMatching(t, p1, func(st StateMsg) bool {
		return st.Me != nil && st.Me.Name == "Alice"
	})
	if err := p2.WriteJSON(InboundMsg{Type: "JOIN", PlayerID: "id-2", Name: "Bob"}); err != nil {
		t.Fatal(err)
	}
	readWSStateMatching(t, p2, func(st StateMsg) bool {
		return st.Me != nil && st.Me.Name == "Bob"
	})

	// Close p2 so a WS slot opens, then verify a brand-new id-3 is blocked by maxPlayers=2.
	_ = p2.Close()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if hub.canAcceptClient(RolePlayer) {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}

	p3, _, err := websocket.DefaultDialer.Dial(wsBase+"/ws?role=player", nil)
	if err != nil {
		t.Fatalf("p3 dial failed after p2 closed: %v", err)
	}
	defer p3.Close()

	if err := p3.WriteJSON(InboundMsg{Type: "JOIN", PlayerID: "id-3", Name: "Carol"}); err != nil {
		t.Fatal(err)
	}
	_ = p3.SetReadDeadline(time.Now().Add(2 * time.Second))
	_, msgBytes, err := p3.ReadMessage()
	if err != nil {
		t.Fatalf("expected ERROR message on full lobby, got %v", err)
	}
	var errMsg ErrorMsg
	if err := json.Unmarshal(msgBytes, &errMsg); err != nil {
		t.Fatal(err)
	}
	if errMsg.Type != "ERROR" || !strings.Contains(errMsg.Message, "full") {
		t.Fatalf("expected lobby full ERROR, got %+v", errMsg)
	}

	// Existing player id-2 can still reconnect despite lobby being at maxPlayers.
	if err := p3.WriteJSON(InboundMsg{Type: "JOIN", PlayerID: "id-2", Name: "Bob"}); err != nil {
		t.Fatal(err)
	}
	reconnected := readWSStateMatching(t, p3, func(st StateMsg) bool {
		return st.Me != nil && st.Me.ID == "id-2"
	})
	if reconnected.Me == nil || reconnected.Me.Name != "Bob" {
		t.Fatalf("expected existing player id-2 to reconnect, got %+v", reconnected.Me)
	}
}

func TestCalculatePointsForDuration(t *testing.T) {
	cases := []struct {
		name     string
		correct  bool
		elapsed  float64
		duration float64
		want     int
	}{
		{"20s_instant", true, 0.0, 20.0, 1000},
		{"20s_halfway", true, 10.0, 20.0, 500},
		{"20s_end", true, 20.0, 20.0, 100},
		{"20s_timeout", true, 20.1, 20.0, 0},
		{"20s_wrong", false, 2.0, 20.0, 0},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := CalculatePointsForDuration(tc.correct, tc.elapsed, tc.duration)
			if got != tc.want {
				t.Fatalf("CalculatePointsForDuration(%v, %v, %v) = %d, want %d", tc.correct, tc.elapsed, tc.duration, got, tc.want)
			}
		})
	}
}

func TestTriviaPackWebSocketGameLoopAndCards(t *testing.T) {
	tmp := t.TempDir()
	packDir := filepath.Join(tmp, "gk-pack")
	if err := os.MkdirAll(filepath.Join(packDir, "images"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(packDir, "images", "q1.jpg"), []byte("img1"), 0644); err != nil {
		t.Fatal(err)
	}

	pl := playlist.Playlist{
		ID:           "gk-pack",
		Title:        "General Knowledge Test",
		Kind:         playlist.KindTrivia,
		RoundSeconds: 20,
		Questions: []playlist.Question{
			{
				Prompt:      "Which planet is closest to the Sun?",
				Category:    "Astronomy",
				Difficulty:  "easy",
				Answer:      "Mercury",
				Distractors: []string{"Venus", "Mars", "Earth"},
				Explanation: "Mercury orbits closer to the Sun than any other planet.",
				ImageFile:   "images/q1.jpg",
			},
			{
				Prompt:      "What is the capital of Canada?",
				Category:    "Geography",
				Difficulty:  "easy",
				Answer:      "Ottawa",
				Distractors: []string{"Toronto", "Vancouver", "Montreal"},
				Explanation: "Ottawa was chosen as Canada's capital in 1857.",
			},
		},
	}
	raw, _ := json.MarshalIndent(pl, "", "  ")
	if err := os.WriteFile(filepath.Join(packDir, "playlist.json"), raw, 0644); err != nil {
		t.Fatal(err)
	}

	playlists, order, err := playlist.Load(tmp)
	if err != nil {
		t.Fatal(err)
	}
	hub := NewHub(playlists, order)
	srv := newWSTestServer(hub)
	defer srv.Close()

	wsBase := "ws" + strings.TrimPrefix(srv.URL, "http")
	hostConn, _, err := websocket.DefaultDialer.Dial(wsBase+"/ws?role=host", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer hostConn.Close()
	lobbyState := readWSState(t, hostConn, PhaseLobby)
	if lobbyState.PlaylistKind != playlist.KindTrivia {
		t.Fatalf("expected lobby PlaylistKind=trivia, got %q", lobbyState.PlaylistKind)
	}

	p1Conn, _, err := websocket.DefaultDialer.Dial(wsBase+"/ws?role=player", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer p1Conn.Close()
	if err := p1Conn.WriteJSON(InboundMsg{Type: "JOIN", PlayerID: "p1", Name: "Alice"}); err != nil {
		t.Fatal(err)
	}
	_ = readWSState(t, p1Conn, PhaseLobby)

	// Start trivia game in Power Cards mode.
	if err := hostConn.WriteJSON(InboundMsg{
		Type:         "START_GAME",
		PlaylistID:   "gk-pack",
		Shuffle:      false,
		CardsEnabled: boolPtr(true),
		AudioSync:    true,
	}); err != nil {
		t.Fatal(err)
	}

	hostPlaying := readWSState(t, hostConn, PhasePlaying)
	if hostPlaying.AudioPending {
		t.Fatalf("trivia round without audio_file must not enter audio_pending")
	}
	if hostPlaying.RoundDurationMs != 20000 {
		t.Fatalf("expected RoundDurationMs=20000, got %d", hostPlaying.RoundDurationMs)
	}
	if hostPlaying.RoundData == nil || hostPlaying.RoundData.Kind != playlist.KindTrivia {
		t.Fatalf("expected trivia RoundData, got %+v", hostPlaying.RoundData)
	}
	if hostPlaying.RoundData.AudioURL != "" {
		t.Fatalf("expected empty AudioURL on text/image trivia round, got %q", hostPlaying.RoundData.AudioURL)
	}
	if hostPlaying.RoundData.ImageURL != "/playlists/gk-pack/images/q1.jpg" {
		t.Fatalf("expected host ImageURL, got %q", hostPlaying.RoundData.ImageURL)
	}
	if hostPlaying.RoundData.CorrectIndex != nil {
		t.Fatalf("correct_index must not leak during PLAYING")
	}

	p1Playing := readWSState(t, p1Conn, PhasePlaying)
	if p1Playing.RoundData == nil || p1Playing.RoundData.Prompt != "Which planet is closest to the Sun?" {
		t.Fatalf("unexpected player trivia prompt: %+v", p1Playing.RoundData)
	}
	if p1Playing.RoundData.Category != "Astronomy" {
		t.Fatalf("expected Category=Astronomy, got %q", p1Playing.RoundData.Category)
	}
	if p1Playing.RoundData.ImageURL != "/playlists/gk-pack/images/q1.jpg" {
		t.Fatalf("expected player ImageURL, got %q", p1Playing.RoundData.ImageURL)
	}

	correctIdx := -1
	for i, ch := range p1Playing.RoundData.Choices {
		if ch == "Mercury" {
			correctIdx = i
			break
		}
	}
	if correctIdx < 0 {
		t.Fatalf("correct answer Mercury not found in choices %v", p1Playing.RoundData.Choices)
	}

	if err := p1Conn.WriteJSON(InboundMsg{
		Type:        "SUBMIT_ANSWER",
		Round:       1,
		ChoiceIndex: correctIdx,
	}); err != nil {
		t.Fatal(err)
	}

	// Because only Alice is connected, submitting transitions to REVEAL + card break.
	hostReveal := readWSState(t, hostConn, PhaseReveal)
	if hostReveal.RoundData == nil || hostReveal.RoundData.CorrectIndex == nil || *hostReveal.RoundData.CorrectIndex != correctIdx {
		t.Fatalf("unexpected reveal CorrectIndex: %+v", hostReveal.RoundData)
	}
	if hostReveal.RoundData.Explanation == "" || hostReveal.RoundData.Title != "Mercury" {
		t.Fatalf("expected reveal explanation and answer title, got %+v", hostReveal.RoundData)
	}
	if hostReveal.RoundData.ArtURL != "/playlists/gk-pack/images/q1.jpg" {
		t.Fatalf("expected reveal ArtURL fallback to question ImageFile, got %q", hostReveal.RoundData.ArtURL)
	}
	if !hostReveal.CardBreakActive {
		t.Fatalf("expected CardBreakActive during Round 1 reveal of 2-round trivia game")
	}

	p1Reveal := readWSState(t, p1Conn, PhaseReveal)
	if p1Reveal.Me == nil || !p1Reveal.Me.Correct || p1Reveal.Me.Points < 900 {
		t.Fatalf("expected fast correct trivia answer points >= 900, got %+v", p1Reveal.Me)
	}
	if p1Reveal.Me.PendingRoll == nil {
		t.Fatalf("expected solo player to receive a self-buff card roll during trivia card break")
	}

	// Keep the rolled card and play it; with 1 player, playing marks ready and advances into Round 2.
	if err := p1Conn.WriteJSON(InboundMsg{Type: "RESOLVE_ROLL", Action: "keep"}); err != nil {
		t.Fatal(err)
	}
	p1Kept := readWSStateMatching(t, p1Conn, func(st StateMsg) bool {
		return st.Me != nil && st.Me.RollResolved && len(st.Me.Hand) == 1
	})
	if err := p1Conn.WriteJSON(InboundMsg{
		Type:           "PLAY_CARD",
		CardInstanceID: p1Kept.Me.Hand[0].InstanceID,
	}); err != nil {
		t.Fatal(err)
	}

	p1Round2 := readWSStateMatching(t, p1Conn, func(st StateMsg) bool {
		return st.Phase == PhasePlaying && st.Round == 2
	})
	if p1Round2.RoundData == nil || p1Round2.RoundData.Prompt != "What is the capital of Canada?" {
		t.Fatalf("expected Round 2 trivia prompt, got %+v", p1Round2.RoundData)
	}
	if p1Round2.RoundData.ImageURL != "" {
		t.Fatalf("expected empty ImageURL for text-only Round 2, got %q", p1Round2.RoundData.ImageURL)
	}
	if p1Round2.Me == nil || p1Round2.Me.ActiveEffects == nil {
		t.Fatalf("expected active card effect on Round 2 after playing rolled self-buff")
	}
}

func TestSelectableMusicHostLifecycle(t *testing.T) {
	tmp := t.TempDir()
	plDir := filepath.Join(tmp, "dj-pack")
	if err := os.MkdirAll(plDir, 0755); err != nil {
		t.Fatal(err)
	}
	pl := playlist.Playlist{
		ID:    "dj-pack",
		Title: "DJ Pack",
		Tracks: []playlist.Track{
			{
				ITunesID:          201,
				Title:             "Track One",
				Artist:            "Artist One",
				Year:              2020,
				AudioFile:         "audio/201.m4a",
				ArtFile:           "art/201.jpg",
				TitleDistractors:  []string{"Wrong 1", "Wrong 2", "Wrong 3"},
				ArtistDistractors: []string{"Band 1", "Band 2", "Band 3"},
			},
			{
				ITunesID:          202,
				Title:             "Track Two",
				Artist:            "Artist Two",
				Year:              2021,
				AudioFile:         "audio/202.m4a",
				ArtFile:           "art/202.jpg",
				TitleDistractors:  []string{"Wrong A", "Wrong B", "Wrong C"},
				ArtistDistractors: []string{"Band A", "Band B", "Band C"},
			},
		},
	}
	raw, _ := json.MarshalIndent(pl, "", "  ")
	if err := os.WriteFile(filepath.Join(plDir, "playlist.json"), raw, 0644); err != nil {
		t.Fatal(err)
	}
	playlists, order, err := playlist.Load(tmp)
	if err != nil {
		t.Fatal(err)
	}
	hub := NewHub(playlists, order)
	srv := newWSTestServer(hub)
	defer srv.Close()

	wsBase := "ws" + strings.TrimPrefix(srv.URL, "http")

	hostConn, _, err := websocket.DefaultDialer.Dial(wsBase+"/ws?role=host", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer hostConn.Close()
	hostInit := readWSState(t, hostConn, PhaseLobby)
	if !hostInit.IsAudioHost {
		t.Fatalf("expected Host Screen to be default audio host")
	}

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

	// Player cannot invoke SET_AUDIO_HOST.
	if err := p1Conn.WriteJSON(InboundMsg{Type: "SET_AUDIO_HOST", PlayerID: "p1"}); err != nil {
		t.Fatal(err)
	}
	time.Sleep(50 * time.Millisecond)
	hub.mu.Lock()
	if hub.audioHostPlayerID != "" {
		hub.mu.Unlock()
		t.Fatalf("player must not be able to assign audio host")
	}
	hub.mu.Unlock()

	// Host assigns Alice (p1) as Music Host.
	if err := hostConn.WriteJSON(InboundMsg{Type: "SET_AUDIO_HOST", PlayerID: "p1"}); err != nil {
		t.Fatal(err)
	}
	hostAfterAssign := readWSStateMatching(t, hostConn, func(st StateMsg) bool {
		return st.AudioHostPlayerID == "p1"
	})
	if hostAfterAssign.IsAudioHost || hostAfterAssign.AudioHostName != "Alice" || hostAfterAssign.AudioHostReady {
		t.Fatalf("unexpected host state after assign: %+v", hostAfterAssign)
	}
	p1Assigned := readWSStateMatching(t, p1Conn, func(st StateMsg) bool {
		return st.AudioHostPlayerID == "p1"
	})
	if !p1Assigned.IsAudioHost {
		t.Fatalf("expected p1 to have IsAudioHost=true")
	}
	p2Assigned := readWSStateMatching(t, p2Conn, func(st StateMsg) bool {
		return st.AudioHostPlayerID == "p1"
	})
	if p2Assigned.IsAudioHost {
		t.Fatalf("expected p2 to have IsAudioHost=false")
	}

	// Non-audio-host AUDIO_READY is ignored.
	if err := p2Conn.WriteJSON(InboundMsg{Type: "AUDIO_READY"}); err != nil {
		t.Fatal(err)
	}
	time.Sleep(50 * time.Millisecond)
	hub.mu.Lock()
	if hub.audioHostReady {
		hub.mu.Unlock()
		t.Fatalf("non-audio-host AUDIO_READY must be ignored")
	}
	hub.mu.Unlock()

	// Selected Music Host sends AUDIO_READY.
	if err := p1Conn.WriteJSON(InboundMsg{Type: "AUDIO_READY"}); err != nil {
		t.Fatal(err)
	}
	hostReady := readWSStateMatching(t, hostConn, func(st StateMsg) bool {
		return st.AudioHostReady
	})
	if !hostReady.AudioHostReady {
		t.Fatalf("expected AudioHostReady=true after p1 reports ready")
	}

	// Start game with audio_sync enabled. Only p1 receives AudioURL / NextAudioURL (and no NextArtURL).
	if err := hostConn.WriteJSON(InboundMsg{
		Type:       "START_GAME",
		PlaylistID: "dj-pack",
		Mode:       ModeTitle,
		Shuffle:    false,
		AudioSync:  true,
	}); err != nil {
		t.Fatal(err)
	}
	hostPlaying := readWSStateMatching(t, hostConn, func(st StateMsg) bool {
		return st.Phase == PhasePlaying && st.AudioPending
	})
	if hostPlaying.RoundData == nil || hostPlaying.RoundData.AudioURL != "" || hostPlaying.RoundData.NextAudioURL != "" {
		t.Fatalf("Host Screen must not receive audio URLs when player is Music Host: %+v", hostPlaying.RoundData)
	}
	if hostPlaying.RoundData.NextArtURL != "/playlists/dj-pack/art/202.jpg" {
		t.Fatalf("Host Screen should still receive NextArtURL: %+v", hostPlaying.RoundData)
	}
	p1Playing := readWSStateMatching(t, p1Conn, func(st StateMsg) bool {
		return st.Phase == PhasePlaying && st.AudioPending
	})
	if p1Playing.RoundData == nil || p1Playing.RoundData.AudioURL != "/playlists/dj-pack/audio/201.m4a" {
		t.Fatalf("expected p1 AudioURL, got %+v", p1Playing.RoundData)
	}
	if p1Playing.RoundData.NextAudioURL != "/playlists/dj-pack/audio/202.m4a" {
		t.Fatalf("expected p1 NextAudioURL, got %+v", p1Playing.RoundData)
	}
	if p1Playing.RoundData.NextArtURL != "" || p1Playing.RoundData.NextImageURL != "" {
		t.Fatalf("player Music Host must not receive NextArtURL/NextImageURL: %+v", p1Playing.RoundData)
	}
	p2Playing := readWSStateMatching(t, p2Conn, func(st StateMsg) bool {
		return st.Phase == PhasePlaying && st.AudioPending
	})
	if p2Playing.RoundData == nil || p2Playing.RoundData.AudioURL != "" || p2Playing.RoundData.NextAudioURL != "" {
		t.Fatalf("non-DJ player must not receive audio URLs: %+v", p2Playing.RoundData)
	}

	// Host Screen AUDIO_STARTED must be ignored while p1 is Music Host.
	if err := hostConn.WriteJSON(InboundMsg{Type: "AUDIO_STARTED", RoundSeq: p1Playing.RoundSeq}); err != nil {
		t.Fatal(err)
	}
	time.Sleep(50 * time.Millisecond)
	hub.mu.Lock()
	if !hub.audioPending {
		hub.mu.Unlock()
		t.Fatalf("AUDIO_STARTED from non-audio-host must not start round clock")
	}
	hub.mu.Unlock()

	// p1 AUDIO_STARTED starts the round clock.
	if err := p1Conn.WriteJSON(InboundMsg{Type: "AUDIO_STARTED", RoundSeq: p1Playing.RoundSeq}); err != nil {
		t.Fatal(err)
	}
	_ = readWSStateMatching(t, p1Conn, func(st StateMsg) bool {
		return st.Phase == PhasePlaying && !st.AudioPending
	})

	// Mid-round switch from p1 to p2 clears AudioHostReady and moves AudioURL to p2.
	if err := hostConn.WriteJSON(InboundMsg{Type: "SET_AUDIO_HOST", PlayerID: "p2"}); err != nil {
		t.Fatal(err)
	}
	p2Switched := readWSStateMatching(t, p2Conn, func(st StateMsg) bool {
		return st.Phase == PhasePlaying && st.AudioHostPlayerID == "p2" && st.IsAudioHost
	})
	if p2Switched.AudioHostReady {
		t.Fatalf("expected AudioHostReady reset when switching Music Host")
	}
	if p2Switched.RoundData == nil || p2Switched.RoundData.AudioURL != "/playlists/dj-pack/audio/201.m4a" {
		t.Fatalf("expected p2 to receive current round AudioURL on mid-round switch: %+v", p2Switched.RoundData)
	}
	p1AfterSwitch := readWSStateMatching(t, p1Conn, func(st StateMsg) bool {
		return st.AudioHostPlayerID == "p2"
	})
	if p1AfterSwitch.IsAudioHost || (p1AfterSwitch.RoundData != nil && p1AfterSwitch.RoundData.AudioURL != "") {
		t.Fatalf("expected p1 to lose IsAudioHost and AudioURL after switch: %+v", p1AfterSwitch)
	}

	// Kicking the active Music Host resets back to Host Screen.
	if err := hostConn.WriteJSON(InboundMsg{Type: "KICK_PLAYER", PlayerID: "p2"}); err != nil {
		t.Fatal(err)
	}
	hostAfterKick := readWSStateMatching(t, hostConn, func(st StateMsg) bool {
		return st.AudioHostPlayerID == "" && st.IsAudioHost
	})
	if hostAfterKick.RoundData == nil || hostAfterKick.RoundData.AudioURL != "/playlists/dj-pack/audio/201.m4a" {
		t.Fatalf("expected Host Screen to regain AudioURL after kicking DJ: %+v", hostAfterKick.RoundData)
	}

	// Reassign to p1, advance to Round 2 (audio_pending), then disconnect p1 -> failsafe starts clock.
	if err := hostConn.WriteJSON(InboundMsg{Type: "SET_AUDIO_HOST", PlayerID: "p1"}); err != nil {
		t.Fatal(err)
	}
	_ = readWSStateMatching(t, hostConn, func(st StateMsg) bool {
		return st.AudioHostPlayerID == "p1"
	})
	if err := hostConn.WriteJSON(InboundMsg{Type: "NEXT_ROUND"}); err != nil {
		t.Fatal(err)
	}
	_ = readWSStateMatching(t, hostConn, func(st StateMsg) bool {
		return st.Phase == PhasePlaying && st.Round == 2 && st.AudioPending
	})
	_ = p1Conn.Close()
	hostAfterDisconnect := readWSStateMatching(t, hostConn, func(st StateMsg) bool {
		return st.Phase == PhasePlaying && st.Round == 2 && !st.AudioPending
	})
	if hostAfterDisconnect.AudioHostReady {
		t.Fatalf("expected AudioHostReady=false after DJ disconnects")
	}

	// Switch back to Host Screen explicitly.
	if err := hostConn.WriteJSON(InboundMsg{Type: "SET_AUDIO_HOST", PlayerID: ""}); err != nil {
		t.Fatal(err)
	}
	hostFinal := readWSStateMatching(t, hostConn, func(st StateMsg) bool {
		return st.AudioHostPlayerID == "" && st.IsAudioHost
	})
	if hostFinal.RoundData == nil || hostFinal.RoundData.AudioURL != "/playlists/dj-pack/audio/202.m4a" {
		t.Fatalf("expected Host Screen AudioURL for Round 2: %+v", hostFinal.RoundData)
	}
}

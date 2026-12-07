package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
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
			got := calculatePoints(tc.correct, tc.elapsed)
			if got != tc.want {
				t.Fatalf("calculatePoints(%v, %v) = %d, want %d", tc.correct, tc.elapsed, got, tc.want)
			}
		})
	}
}

func testFixtureHub(t *testing.T) (*Hub, string) {
	t.Helper()
	tmp := t.TempDir()
	plDir := filepath.Join(tmp, "test-pack")
	if err := os.MkdirAll(filepath.Join(plDir, "audio"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(plDir, "art"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(plDir, "audio", "123.m4a"), []byte("fake-m4a"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(plDir, "art", "123.jpg"), []byte("fake-jpg"), 0644); err != nil {
		t.Fatal(err)
	}

	pl := Playlist{
		ID:    "test-pack",
		Title: "Test Pack",
		Tracks: []Track{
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

	playlists, order, err := loadPlaylists(tmp)
	if err != nil {
		t.Fatal(err)
	}
	return newHub(playlists, order), tmp
}

func TestHTTPEndpoints(t *testing.T) {
	hub, tmp := testFixtureHub(t)
	router := buildRouter(hub, tmp, "http://192.168.1.50:8080/play")
	srv := httptest.NewServer(router)
	defer srv.Close()

	// /host, /play, /style.css, /app.js
	for _, path := range []string{"/host", "/play", "/style.css", "/app.js"} {
		resp, err := http.Get(srv.URL + path)
		if err != nil {
			t.Fatalf("GET %s failed: %v", path, err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("GET %s status = %d, want 200", path, resp.StatusCode)
		}
	}

	// /qr.png
	resp, err := http.Get(srv.URL + "/qr.png")
	if err != nil {
		t.Fatal(err)
	}
	var qrBuf bytes.Buffer
	_, _ = qrBuf.ReadFrom(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /qr.png status = %d, want 200", resp.StatusCode)
	}
	if !bytes.HasPrefix(qrBuf.Bytes(), []byte("\x89PNG")) {
		t.Fatalf("/qr.png did not return valid PNG header")
	}

	// /api/playlists
	resp, err = http.Get(srv.URL + "/api/playlists")
	if err != nil {
		t.Fatal(err)
	}
	var summaries []PlaylistSummary
	if err := json.NewDecoder(resp.Body).Decode(&summaries); err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if len(summaries) != 1 || summaries[0].ID != "test-pack" || summaries[0].TrackCount != 1 {
		t.Fatalf("unexpected /api/playlists output: %+v", summaries)
	}

	// /playlists/.../*.m4a
	resp, err = http.Get(srv.URL + "/playlists/test-pack/audio/123.m4a")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET m4a status = %d, want 200", resp.StatusCode)
	}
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

func TestWebSocketGameLoop(t *testing.T) {
	hub, tmp := testFixtureHub(t)
	router := buildRouter(hub, tmp, "http://127.0.0.1:8080/play")
	srv := httptest.NewServer(router)
	defer srv.Close()

	wsBase := "ws" + strings.TrimPrefix(srv.URL, "http")

	hostConn, _, err := websocket.DefaultDialer.Dial(wsBase+"/ws?role=host", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer hostConn.Close()
	_ = readWSState(t, hostConn, phaseLobby)

	p1Conn, _, err := websocket.DefaultDialer.Dial(wsBase+"/ws?role=player", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer p1Conn.Close()

	if err := p1Conn.WriteJSON(InboundMsg{Type: "JOIN", PlayerID: "p1", Name: "Alice"}); err != nil {
		t.Fatal(err)
	}
	p1State := readWSState(t, p1Conn, phaseLobby)
	if p1State.Me == nil || p1State.Me.Name != "Alice" {
		t.Fatalf("unexpected player state after JOIN: %+v", p1State)
	}

	// Start game
	if err := hostConn.WriteJSON(InboundMsg{
		Type:       "START_GAME",
		PlaylistID: "test-pack",
		Mode:       modeTitle,
		Shuffle:    false,
	}); err != nil {
		t.Fatal(err)
	}

	hostPlaying := readWSState(t, hostConn, phasePlaying)
	if hostPlaying.RoundData == nil || hostPlaying.RoundData.AudioURL == "" {
		t.Fatalf("expected host audio URL in PLAYING state")
	}
	if hostPlaying.RoundData.CorrectIndex != nil {
		t.Fatalf("correct_index must not leak during PLAYING")
	}

	p1Playing := readWSState(t, p1Conn, phasePlaying)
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
	hostReveal := readWSState(t, hostConn, phaseReveal)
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
		if got := normalizeAutoAdvanceSec(tc.in); got != tc.want {
			t.Fatalf("normalizeAutoAdvanceSec(%d) = %d, want %d", tc.in, got, tc.want)
		}
	}

	hub, tmp := testFixtureHub(t)
	router := buildRouter(hub, tmp, "http://127.0.0.1:8080/play")
	srv := httptest.NewServer(router)
	defer srv.Close()

	wsBase := "ws" + strings.TrimPrefix(srv.URL, "http")
	hostConn, _, err := websocket.DefaultDialer.Dial(wsBase+"/ws?role=host", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer hostConn.Close()
	initState := readWSState(t, hostConn, phaseLobby)
	if !initState.AutoAdvance || initState.AutoAdvanceSec != 15 {
		t.Fatalf("expected default auto-advance ON at 15s, got auto=%v sec=%d", initState.AutoAdvance, initState.AutoAdvanceSec)
	}

	// Start game and immediately reveal
	if err := hostConn.WriteJSON(InboundMsg{Type: "START_GAME", PlaylistID: "test-pack", Mode: modeTitle}); err != nil {
		t.Fatal(err)
	}
	_ = readWSState(t, hostConn, phasePlaying)

	if err := hostConn.WriteJSON(InboundMsg{Type: "REVEAL_NOW"}); err != nil {
		t.Fatal(err)
	}
	rev := readWSState(t, hostConn, phaseReveal)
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
	revOn := readWSState(t, hostConn, phaseReveal)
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
	revOff := readWSState(t, hostConn, phaseReveal)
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
	rev25 := readWSState(t, hostConn, phaseReveal)
	if !rev25.AutoAdvance || rev25.AutoAdvanceSec != 25 {
		t.Fatalf("expected 25s auto-next, got %+v", rev25)
	}

	hub.onRevealAutoAdvance(rev25.RoundSeq)
	fin := readWSState(t, hostConn, phaseFinished)
	if fin.Phase != phaseFinished {
		t.Fatalf("expected FINISHED after auto-advance, got %s", fin.Phase)
	}
}

func TestSongCountLimit(t *testing.T) {
	hub, tmp := testFixtureHub(t)
	// Expand test-pack to 10 tracks
	pl := hub.playlists["test-pack"]
	baseTrack := pl.Tracks[0]
	for i := 1; i < 10; i++ {
		tr := baseTrack
		tr.Title = baseTrack.Title + " #" + string(rune('A'+i))
		pl.Tracks = append(pl.Tracks, tr)
	}

	router := buildRouter(hub, tmp, "http://127.0.0.1:8080/play")
	srv := httptest.NewServer(router)
	defer srv.Close()

	wsBase := "ws" + strings.TrimPrefix(srv.URL, "http")
	hostConn, _, err := websocket.DefaultDialer.Dial(wsBase+"/ws?role=host", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer hostConn.Close()
	_ = readWSState(t, hostConn, phaseLobby)

	// Select 5 of 10 tracks
	if err := hostConn.WriteJSON(InboundMsg{
		Type:       "START_GAME",
		PlaylistID: "test-pack",
		Mode:       modeTitle,
		Shuffle:    true,
		SongCount:  5,
	}); err != nil {
		t.Fatal(err)
	}
	st := readWSState(t, hostConn, phasePlaying)
	if st.TotalRounds != 5 {
		t.Fatalf("expected TotalRounds = 5, got %d", st.TotalRounds)
	}

	// Out-of-range song_count (99) or 0 falls back to all 10 tracks
	if err := hostConn.WriteJSON(InboundMsg{
		Type:       "START_GAME",
		PlaylistID: "test-pack",
		Mode:       modeTitle,
		SongCount:  99,
	}); err != nil {
		t.Fatal(err)
	}
	stAll := readWSState(t, hostConn, phasePlaying)
	if stAll.TotalRounds != 10 {
		t.Fatalf("expected TotalRounds = 10 when song_count > len, got %d", stAll.TotalRounds)
	}
}

func TestSetPlaylistInLobby(t *testing.T) {
	tmp := t.TempDir()
	packs := []Playlist{
		{
			ID:    "pack-a",
			Title: "Alpha Pack",
			Tracks: []Track{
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
			Tracks: []Track{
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
		if err := os.MkdirAll(filepath.Join(plDir, "audio"), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Join(plDir, "art"), 0755); err != nil {
			t.Fatal(err)
		}
		audioPath := filepath.Join(plDir, pl.Tracks[0].AudioFile)
		if err := os.WriteFile(audioPath, []byte("fake-m4a"), 0644); err != nil {
			t.Fatal(err)
		}
		artPath := filepath.Join(plDir, pl.Tracks[0].ArtFile)
		if err := os.WriteFile(artPath, []byte("fake-jpg"), 0644); err != nil {
			t.Fatal(err)
		}
		raw, _ := json.MarshalIndent(pl, "", "  ")
		if err := os.WriteFile(filepath.Join(plDir, "playlist.json"), raw, 0644); err != nil {
			t.Fatal(err)
		}
	}

	playlists, order, err := loadPlaylists(tmp)
	if err != nil {
		t.Fatal(err)
	}
	hub := newHub(playlists, order)
	router := buildRouter(hub, tmp, "http://127.0.0.1:8080/play")
	srv := httptest.NewServer(router)
	defer srv.Close()

	wsBase := "ws" + strings.TrimPrefix(srv.URL, "http")
	hostConn, _, err := websocket.DefaultDialer.Dial(wsBase+"/ws?role=host", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer hostConn.Close()

	initState := readWSState(t, hostConn, phaseLobby)
	if initState.PlaylistID != "pack-a" {
		t.Fatalf("expected initial PlaylistID = pack-a, got %q", initState.PlaylistID)
	}

	if err := hostConn.WriteJSON(InboundMsg{Type: "SET_PLAYLIST", PlaylistID: "pack-b"}); err != nil {
		t.Fatal(err)
	}
	updatedState := readWSState(t, hostConn, phaseLobby)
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
	_ = readWSState(t, p1Conn, phaseLobby)
	hostAfterJoin := readWSState(t, hostConn, phaseLobby)
	if hostAfterJoin.PlaylistID != "pack-b" {
		t.Fatalf("expected PlaylistID = pack-b after player join, got %q", hostAfterJoin.PlaylistID)
	}

	if err := hostConn.WriteJSON(InboundMsg{
		Type:       "START_GAME",
		PlaylistID: "pack-b",
		Mode:       modeTitle,
	}); err != nil {
		t.Fatal(err)
	}
	playingState := readWSState(t, hostConn, phasePlaying)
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
	revealState := readWSState(t, hostConn, phaseReveal)
	if revealState.PlaylistID != "pack-b" {
		t.Fatalf("expected PlaylistID to remain pack-b in REVEAL, got %q", revealState.PlaylistID)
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

func TestSessionScoreboardPersistence(t *testing.T) {
	hub, tmp := testFixtureHub(t)
	pl := hub.playlists["test-pack"]
	secondTrack := pl.Tracks[0]
	secondTrack.ITunesID = 456
	secondTrack.Title = "Second Song"
	secondTrack.Artist = "Second Artist"
	pl.Tracks = append(pl.Tracks, secondTrack)

	router := buildRouter(hub, tmp, "http://127.0.0.1:8080/play")
	srv := httptest.NewServer(router)
	defer srv.Close()

	wsBase := "ws" + strings.TrimPrefix(srv.URL, "http")

	hostConn, _, err := websocket.DefaultDialer.Dial(wsBase+"/ws?role=host", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer hostConn.Close()

	// 1. Initial lobby has 0 games played and empty non-nil session leaderboard.
	initLobby := readWSState(t, hostConn, phaseLobby)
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
	_ = readWSState(t, p1Conn, phaseLobby)

	p2Conn, _, err := websocket.DefaultDialer.Dial(wsBase+"/ws?role=player", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer p2Conn.Close()
	if err := p2Conn.WriteJSON(InboundMsg{Type: "JOIN", PlayerID: "p2", Name: "Bob"}); err != nil {
		t.Fatal(err)
	}
	_ = readWSState(t, p2Conn, phaseLobby)
	_ = readWSStateMatching(t, hostConn, func(st StateMsg) bool {
		return st.Phase == phaseLobby && len(st.Players) == 2
	})

	// 2. Game 1 (1 round): Alice answers correctly, Bob answers incorrectly, finish via NEXT_ROUND.
	if err := hostConn.WriteJSON(InboundMsg{
		Type:       "START_GAME",
		PlaylistID: "test-pack",
		Mode:       modeTitle,
		Shuffle:    false,
		SongCount:  1,
	}); err != nil {
		t.Fatal(err)
	}
	p1Playing := readWSState(t, p1Conn, phasePlaying)
	_ = readWSState(t, p2Conn, phasePlaying)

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
	rev1 := readWSState(t, hostConn, phaseReveal)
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
	fin1 := readWSState(t, hostConn, phaseFinished)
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
	lobbyAfter1 := readWSState(t, hostConn, phaseLobby)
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
	refreshState := readWSState(t, hostConn2, phaseLobby)
	hostConn2.Close()
	if refreshState.SessionGamesPlayed != 1 || len(refreshState.SessionLeaderboard) != 2 || refreshState.SessionLeaderboard[0].Score != aliceGame1Score {
		t.Fatalf("expected refreshed host to receive persisted scoreboard, got games=%d lb=%+v", refreshState.SessionGamesPlayed, refreshState.SessionLeaderboard)
	}

	// 5. Disconnect Alice before Game 2; Bob finishes Game 2 via onRevealAutoAdvance.
	p1Conn.Close()
	_ = readWSStateMatching(t, hostConn, func(st StateMsg) bool {
		return st.Phase == phaseLobby && st.ConnectedCount == 1
	})

	if err := hostConn.WriteJSON(InboundMsg{
		Type:       "START_GAME",
		PlaylistID: "test-pack",
		Mode:       modeTitle,
		Shuffle:    false,
		SongCount:  1,
	}); err != nil {
		t.Fatal(err)
	}
	p2Playing2 := readWSStateMatching(t, p2Conn, func(st StateMsg) bool {
		return st.Phase == phasePlaying && st.RoundSeq > rev1.RoundSeq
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
		return st.Phase == phaseReveal && st.RoundSeq == p2Playing2.RoundSeq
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
		return st.Phase == phaseReveal && st.RoundSeq == rev2.RoundSeq && st.AutoAdvance
	})
	hub.onRevealAutoAdvance(rev2.RoundSeq)

	fin2 := readWSState(t, hostConn, phaseFinished)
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
	_ = readWSState(t, hostConn, phaseLobby)

	if err := hostConn.WriteJSON(InboundMsg{
		Type:       "START_GAME",
		PlaylistID: "test-pack",
		Mode:       modeTitle,
		Shuffle:    false,
		SongCount:  2,
	}); err != nil {
		t.Fatal(err)
	}
	p2Playing3 := readWSStateMatching(t, p2Conn, func(st StateMsg) bool {
		return st.Phase == phasePlaying && st.RoundSeq > rev2.RoundSeq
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
		return st.Phase == phaseReveal && st.RoundSeq == p2Playing3.RoundSeq
	})

	if err := hostConn.WriteJSON(InboundMsg{Type: "END_GAME"}); err != nil {
		t.Fatal(err)
	}
	finEarly := readWSState(t, hostConn, phaseFinished)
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
	_ = readWSState(t, hostConn, phaseLobby)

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
	// Trigger a state update via SET_PLAYLIST to observe state after ignored player RESET_SCOREBOARD.
	if err := hostConn.WriteJSON(InboundMsg{Type: "SET_PLAYLIST", PlaylistID: "test-pack"}); err != nil {
		t.Fatal(err)
	}
	afterIgnoredReset := readWSStateMatching(t, hostConn, func(st StateMsg) bool {
		return st.Phase == phaseLobby && st.PlaylistID == "test-pack"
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

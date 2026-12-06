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
	if initState.AutoAdvance || initState.AutoAdvanceSec != 15 {
		t.Fatalf("expected default manual control at 15s, got auto=%v sec=%d", initState.AutoAdvance, initState.AutoAdvanceSec)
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
	if rev.AutoNextRemainingMs != 0 {
		t.Fatalf("expected 0 auto-next remaining ms in manual mode, got %d", rev.AutoNextRemainingMs)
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

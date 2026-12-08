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

	"music-trivia/internal/game"
	"music-trivia/internal/playlist"
	"music-trivia/internal/server"
)

func TestEndToEndEmbeddedApp(t *testing.T) {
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
	hub := game.NewHub(playlists, order)
	router := server.NewRouter(hub, webFS, tmp, "http://127.0.0.1:8080/play")
	srv := httptest.NewServer(router)
	defer srv.Close()

	// Verify real embedded web/* assets.
	for _, path := range []string{"/host", "/play", "/style.css", "/app.js", "/cards.js"} {
		resp, err := http.Get(srv.URL + path)
		if err != nil {
			t.Fatalf("GET %s failed: %v", path, err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("GET %s status = %d, want 200", path, resp.StatusCode)
		}
	}

	// Verify /qr.png
	resp, err := http.Get(srv.URL + "/qr.png")
	if err != nil {
		t.Fatal(err)
	}
	var qrBuf bytes.Buffer
	_, _ = qrBuf.ReadFrom(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !bytes.HasPrefix(qrBuf.Bytes(), []byte("\x89PNG")) {
		t.Fatalf("unexpected /qr.png response: status=%d", resp.StatusCode)
	}

	// Verify /api/playlists
	resp, err = http.Get(srv.URL + "/api/playlists")
	if err != nil {
		t.Fatal(err)
	}
	var summaries []playlist.Summary
	if err := json.NewDecoder(resp.Body).Decode(&summaries); err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if len(summaries) != 1 || summaries[0].ID != "test-pack" || summaries[0].TrackCount != 1 {
		t.Fatalf("unexpected /api/playlists output: %+v", summaries)
	}

	// Verify /playlists/.../*.m4a
	resp, err = http.Get(srv.URL + "/playlists/test-pack/audio/123.m4a")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET m4a status = %d, want 200", resp.StatusCode)
	}

	// Verify /ws integrates cleanly end-to-end.
	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http") + "/ws?role=host"
	conn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))
	_, data, err := conn.ReadMessage()
	if err != nil {
		t.Fatal(err)
	}
	var st game.StateMsg
	if err := json.Unmarshal(data, &st); err != nil {
		t.Fatal(err)
	}
	if st.Type != "STATE" || st.Phase != game.PhaseLobby || st.PlaylistID != "test-pack" {
		t.Fatalf("unexpected initial WS state: %+v", st)
	}
}

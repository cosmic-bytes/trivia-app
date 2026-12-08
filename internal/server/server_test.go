package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"testing/fstest"

	"music-trivia/internal/playlist"
)

type stubGameHandler struct {
	summaries []playlist.Summary
	wsCalled  bool
}

func (s *stubGameHandler) PlaylistSummaries() []playlist.Summary {
	return s.summaries
}

func (s *stubGameHandler) ServeWS(w http.ResponseWriter, r *http.Request) {
	s.wsCalled = true
	w.WriteHeader(http.StatusOK)
}

func TestRouterEndpoints(t *testing.T) {
	tmp := t.TempDir()
	audioDir := filepath.Join(tmp, "test-pack", "audio")
	if err := os.MkdirAll(audioDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(audioDir, "123.m4a"), []byte("fake-m4a"), 0644); err != nil {
		t.Fatal(err)
	}

	webFS := fstest.MapFS{
		"web/host.html": {Data: []byte("<html>host</html>")},
		"web/play.html": {Data: []byte("<html>play</html>")},
		"web/style.css": {Data: []byte("body{}")},
		"web/app.js":    {Data: []byte("console.log('app');")},
		"web/cards.js":  {Data: []byte("console.log('cards');")},
	}
	stub := &stubGameHandler{
		summaries: []playlist.Summary{{ID: "test-pack", Title: "Test Pack", TrackCount: 1}},
	}

	srv := httptest.NewServer(NewRouter(stub, webFS, tmp, "http://192.168.1.50:8080/play"))
	defer srv.Close()

	// Embedded assets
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

	// Root redirects to /host (don't follow redirect)
	noRedirect := &http.Client{
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	resp, err := noRedirect.Get(srv.URL + "/")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusFound || resp.Header.Get("Location") != "/host" {
		t.Fatalf("GET / = %d loc=%q, want 302 -> /host", resp.StatusCode, resp.Header.Get("Location"))
	}

	// Unknown path -> 404
	resp, err = http.Get(srv.URL + "/nonexistent")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("GET /nonexistent status = %d, want 404", resp.StatusCode)
	}

	// /qr.png
	resp, err = http.Get(srv.URL + "/qr.png")
	if err != nil {
		t.Fatal(err)
	}
	var qrBuf bytes.Buffer
	_, _ = qrBuf.ReadFrom(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !bytes.HasPrefix(qrBuf.Bytes(), []byte("\x89PNG")) {
		t.Fatalf("unexpected /qr.png response: status=%d", resp.StatusCode)
	}

	// /api/playlists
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

	// /playlists/.../*.m4a
	resp, err = http.Get(srv.URL + "/playlists/test-pack/audio/123.m4a")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET m4a status = %d, want 200", resp.StatusCode)
	}

	// /ws delegates to GameHandler.ServeWS
	resp, err = http.Get(srv.URL + "/ws")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if !stub.wsCalled {
		t.Fatalf("expected /ws to invoke ServeWS")
	}
}

package server

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"music-trivia/internal/playlist"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func httpResp(status int, body string) *http.Response {
	return &http.Response{
		StatusCode: status,
		Body:       io.NopCloser(strings.NewReader(body)),
		Header:     make(http.Header),
	}
}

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
	if cc := resp.Header.Get("Cache-Control"); cc != "public, max-age=86400" {
		t.Fatalf("GET m4a Cache-Control = %q, want %q", cc, "public, max-age=86400")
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

func TestDownloadEndpoints(t *testing.T) {
	tmp := t.TempDir()
	plDir := filepath.Join(tmp, "pack-one")
	if err := os.MkdirAll(plDir, 0755); err != nil {
		t.Fatal(err)
	}
	pl := playlist.Playlist{
		ID:       "pack-one",
		Title:    "Pack One",
		BaseDir:  plDir,
		JSONPath: filepath.Join(plDir, "playlist.json"),
		Tracks: []playlist.Track{
			{
				ITunesID:  111,
				Title:     "Song One",
				Artist:    "Artist One",
				AudioFile: "audio/111.m4a",
				ArtFile:   "art/111.jpg",
			},
		},
	}
	raw, _ := json.MarshalIndent(pl, "", "  ")
	if err := os.WriteFile(pl.JSONPath, raw, 0644); err != nil {
		t.Fatal(err)
	}

	releaseLookup := make(chan struct{})
	lookupEntered := make(chan struct{})

	fetcher := &playlist.Fetcher{
		Client: &http.Client{
			Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				switch {
				case strings.HasPrefix(r.URL.String(), "https://mock.test/lookup"):
					select {
					case <-lookupEntered:
					default:
						close(lookupEntered)
					}
					select {
					case <-releaseLookup:
					case <-r.Context().Done():
						return nil, r.Context().Err()
					}
					return httpResp(200, `{"resultCount":1,"results":[{
						"trackId":111,
						"trackName":"Song One",
						"artistName":"Artist One",
						"previewUrl":"https://cdn.mock.test/111.m4a",
						"artworkUrl100":"https://cdn.mock.test/111/100x100bb.jpg"
					}]}`), nil
				case r.URL.String() == "https://cdn.mock.test/111.m4a":
					return httpResp(200, "m4a-data"), nil
				case r.URL.String() == "https://cdn.mock.test/111/600x600bb.jpg":
					return httpResp(200, "jpg-data"), nil
				default:
					return httpResp(404, "not found"), nil
				}
			}),
		},
		LookupURL:   "https://mock.test/lookup",
		SearchURL:   "https://mock.test/search",
		Concurrency: 1,
		BatchDelay:  0,
	}

	stub := &stubGameHandler{
		summaries: []playlist.Summary{{ID: "pack-one", Title: "Pack One", TrackCount: 1}},
	}
	router := NewRouterWithFetcher(stub, fstest.MapFS{}, tmp, "http://127.0.0.1:8080/play", fetcher)

	// Method not allowed checks via httptest.ResponseRecorder (works without TCP sockets).
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodDelete, "/api/downloads", nil))
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("DELETE /api/downloads = %d, want 405", rec.Code)
	}

	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/downloads/cancel", nil))
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("GET /api/downloads/cancel = %d, want 405", rec.Code)
	}

	// Unknown playlist -> 400
	rec = httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/downloads", strings.NewReader(`{"playlist_ids":["missing"]}`))
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("POST unknown playlist = %d, want 400", rec.Code)
	}

	// Start download for pack-one -> 202
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/downloads", strings.NewReader(`{"playlist_ids":["pack-one"]}`))
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("POST /api/downloads = %d (%s), want 202", rec.Code, rec.Body.String())
	}

	<-lookupEntered

	// Concurrent download start -> 409
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/downloads", strings.NewReader(`{"playlist_ids":["pack-one"]}`))
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusConflict {
		t.Fatalf("concurrent POST /api/downloads = %d, want 409", rec.Code)
	}

	close(releaseLookup)

	// Wait for completion via GET /api/downloads
	deadline := time.Now().Add(3 * time.Second)
	var st playlist.DownloadStatus
	for time.Now().Before(deadline) {
		rec = httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/downloads", nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("GET /api/downloads = %d", rec.Code)
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &st); err != nil {
			t.Fatal(err)
		}
		if !st.Active {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if st.Active || st.Status != "completed" || st.DownloadedTracks != 1 {
		t.Fatalf("expected completed download status, got %+v", st)
	}

	// Already-ready download with empty playlist_ids and force=false -> 200 completed immediately.
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/downloads", strings.NewReader(`{}`))
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST already-ready /api/downloads = %d, want 200", rec.Code)
	}

	// Cancel endpoint returns 200.
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/downloads/cancel", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /api/downloads/cancel = %d, want 200", rec.Code)
	}
}

func TestResolveQRPlayURL(t *testing.T) {
	fallback := "http://192.168.1.50:8080/play"

	cases := []struct {
		name           string
		host           string
		xfHost         string
		xfProto        string
		want           string
	}{
		{
			name: "localhost fallback",
			host: "localhost:8080",
			want: fallback,
		},
		{
			name: "127.0.0.1 fallback",
			host: "127.0.0.1:8080",
			want: fallback,
		},
		{
			name: "ipv6 loopback fallback",
			host: "[::1]:8080",
			want: fallback,
		},
		{
			name:    "tailscale funnel via x-forwarded headers",
			host:    "127.0.0.1:8080",
			xfHost:  "party.tail1234.ts.net",
			xfProto: "https",
			want:    "https://party.tail1234.ts.net/play",
		},
		{
			name:    "proxy via host + x-forwarded-proto",
			host:    "party.tail1234.ts.net",
			xfProto: "https",
			want:    "https://party.tail1234.ts.net/play",
		},
		{
			name:    "comma separated forwarded headers",
			host:    "127.0.0.1:8080",
			xfHost:  "party.tail1234.ts.net, internal-proxy:8080",
			xfProto: "https, http",
			want:    "https://party.tail1234.ts.net/play",
		},
		{
			name: "direct lan ip",
			host: "192.168.1.50:8080",
			want: "http://192.168.1.50:8080/play",
		},
		{
			name:   "malformed x-forwarded-host with path falls back",
			host:   "127.0.0.1:8080",
			xfHost: "evil.com/path",
			want:   fallback,
		},
		{
			name:   "malformed x-forwarded-host with space falls back",
			host:   "127.0.0.1:8080",
			xfHost: "bad host",
			want:   fallback,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/qr.png", nil)
			req.Host = tc.host
			if tc.xfHost != "" {
				req.Header.Set("X-Forwarded-Host", tc.xfHost)
			}
			if tc.xfProto != "" {
				req.Header.Set("X-Forwarded-Proto", tc.xfProto)
			}
			got := resolveQRPlayURL(req, fallback)
			if got != tc.want {
				t.Fatalf("resolveQRPlayURL() = %q, want %q", got, tc.want)
			}
		})
	}

	// Verify /qr.png returns valid PNG bytes and produces distinct QR codes for Funnel vs localhost.
	stub := &stubGameHandler{}
	router := NewRouter(stub, fstest.MapFS{}, t.TempDir(), fallback)

	localRec := httptest.NewRecorder()
	localReq := httptest.NewRequest(http.MethodGet, "/qr.png", nil)
	localReq.Host = "127.0.0.1:8080"
	router.ServeHTTP(localRec, localReq)
	if localRec.Code != http.StatusOK || !bytes.HasPrefix(localRec.Body.Bytes(), []byte("\x89PNG")) {
		t.Fatalf("unexpected local /qr.png response: status=%d", localRec.Code)
	}
	if cc := localRec.Header().Get("Cache-Control"); cc != "no-store" {
		t.Fatalf("Cache-Control = %q, want no-store", cc)
	}
	if vary := localRec.Header().Get("Vary"); vary != "Host, X-Forwarded-Host, X-Forwarded-Proto" {
		t.Fatalf("Vary = %q", vary)
	}

	funnelRec := httptest.NewRecorder()
	funnelReq := httptest.NewRequest(http.MethodGet, "/qr.png", nil)
	funnelReq.Host = "127.0.0.1:8080"
	funnelReq.Header.Set("X-Forwarded-Host", "party.tail1234.ts.net")
	funnelReq.Header.Set("X-Forwarded-Proto", "https")
	router.ServeHTTP(funnelRec, funnelReq)
	if funnelRec.Code != http.StatusOK || !bytes.HasPrefix(funnelRec.Body.Bytes(), []byte("\x89PNG")) {
		t.Fatalf("unexpected funnel /qr.png response: status=%d", funnelRec.Code)
	}
	if bytes.Equal(localRec.Body.Bytes(), funnelRec.Body.Bytes()) {
		t.Fatalf("expected different QR PNG bytes for Tailscale Funnel vs localhost fallback")
	}
}

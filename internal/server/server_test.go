package server

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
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
		"web/host.html":         {Data: []byte("<html>host</html>")},
		"web/play.html":         {Data: []byte("<html>play</html>")},
		"web/style.css":         {Data: []byte("body{}")},
		"web/app.js":            {Data: []byte("console.log('app');")},
		"web/cards.js":          {Data: []byte("console.log('cards');")},
		"web/favicon.ico":       {Data: []byte("fake-ico")},
		"web/favicon-32x32.png": {Data: []byte("fake-png-32")},
		"web/favicon-96x96.png": {Data: []byte("fake-png-96")},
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

	for path, wantCT := range map[string]string{
		"/favicon.ico":       "image/x-icon",
		"/favicon-32x32.png": "image/png",
		"/favicon-96x96.png": "image/png",
	} {
		resp, err := http.Get(srv.URL + path)
		if err != nil {
			t.Fatalf("GET %s failed: %v", path, err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("GET %s status = %d, want 200", path, resp.StatusCode)
		}
		if gotCT := resp.Header.Get("Content-Type"); gotCT != wantCT {
			t.Fatalf("GET %s Content-Type = %q, want %q", path, gotCT, wantCT)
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

func TestEmbeddedAssetGzip(t *testing.T) {
	assets := map[string]struct {
		file string
		body []byte
	}{
		"/host":      {file: "web/host.html", body: []byte(strings.Repeat("<html><body>host party trivia</body></html>\n", 40))},
		"/play":      {file: "web/play.html", body: []byte(strings.Repeat("<html><body>play party trivia</body></html>\n", 40))},
		"/style.css": {file: "web/style.css", body: []byte(strings.Repeat(".card { display: flex; padding: 1rem; }\n", 40))},
		"/app.js":    {file: "web/app.js", body: []byte(strings.Repeat("console.log('party trivia app');\n", 40))},
		"/cards.js":  {file: "web/cards.js", body: []byte(strings.Repeat("console.log('party trivia cards');\n", 40))},
	}

	webFS := fstest.MapFS{}
	for _, asset := range assets {
		webFS[asset.file] = &fstest.MapFile{Data: asset.body}
	}

	router := NewRouter(&stubGameHandler{}, webFS, t.TempDir(), "http://192.168.1.50:8080/play")

	for path, asset := range assets {
		// Accept-Encoding: gzip, deflate, br -> gzipped response
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.Header.Set("Accept-Encoding", "gzip, deflate, br")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s (gzip) status = %d, want 200", path, rec.Code)
		}
		if got := rec.Header().Get("Content-Encoding"); got != "gzip" {
			t.Fatalf("GET %s (gzip) Content-Encoding = %q, want gzip", path, got)
		}
		if got := rec.Header().Get("Vary"); got != "Accept-Encoding" {
			t.Fatalf("GET %s (gzip) Vary = %q, want Accept-Encoding", path, got)
		}
		if got := rec.Header().Get("Cache-Control"); got != "no-store, no-cache, must-revalidate" {
			t.Fatalf("GET %s (gzip) Cache-Control = %q, want no-store, no-cache, must-revalidate", path, got)
		}
		gzBody := rec.Body.Bytes()
		if got := rec.Header().Get("Content-Length"); got != strconv.Itoa(len(gzBody)) {
			t.Fatalf("GET %s (gzip) Content-Length = %q, want %d", path, got, len(gzBody))
		}
		if len(gzBody) >= len(asset.body) {
			t.Fatalf("GET %s (gzip) body size %d not smaller than raw %d", path, len(gzBody), len(asset.body))
		}
		zr, err := gzip.NewReader(bytes.NewReader(gzBody))
		if err != nil {
			t.Fatalf("GET %s (gzip) gzip.NewReader failed: %v", path, err)
		}
		unzipped, err := io.ReadAll(zr)
		_ = zr.Close()
		if err != nil {
			t.Fatalf("GET %s (gzip) reading unzipped body failed: %v", path, err)
		}
		if !bytes.Equal(unzipped, asset.body) {
			t.Fatalf("GET %s (gzip) unzipped body mismatch", path)
		}

		// Missing Accept-Encoding -> raw response
		reqRaw := httptest.NewRequest(http.MethodGet, path, nil)
		recRaw := httptest.NewRecorder()
		router.ServeHTTP(recRaw, reqRaw)

		if recRaw.Code != http.StatusOK {
			t.Fatalf("GET %s (raw) status = %d, want 200", path, recRaw.Code)
		}
		if got := recRaw.Header().Get("Content-Encoding"); got != "" {
			t.Fatalf("GET %s (raw) Content-Encoding = %q, want empty", path, got)
		}
		if got := recRaw.Header().Get("Vary"); got != "Accept-Encoding" {
			t.Fatalf("GET %s (raw) Vary = %q, want Accept-Encoding", path, got)
		}
		if !bytes.Equal(recRaw.Body.Bytes(), asset.body) {
			t.Fatalf("GET %s (raw) body mismatch", path)
		}

		// HEAD with Accept-Encoding: gzip -> gzip headers, empty body
		reqHead := httptest.NewRequest(http.MethodHead, path, nil)
		reqHead.Header.Set("Accept-Encoding", "gzip")
		recHead := httptest.NewRecorder()
		router.ServeHTTP(recHead, reqHead)

		if recHead.Code != http.StatusOK {
			t.Fatalf("HEAD %s (gzip) status = %d, want 200", path, recHead.Code)
		}
		if got := recHead.Header().Get("Content-Encoding"); got != "gzip" {
			t.Fatalf("HEAD %s (gzip) Content-Encoding = %q, want gzip", path, got)
		}
		if got := recHead.Header().Get("Content-Length"); got != strconv.Itoa(len(gzBody)) {
			t.Fatalf("HEAD %s (gzip) Content-Length = %q, want %d", path, got, len(gzBody))
		}
		if recHead.Body.Len() != 0 {
			t.Fatalf("HEAD %s (gzip) body len = %d, want 0", path, recHead.Body.Len())
		}
	}

	// gzip;q=0 -> raw response
	reqQ0 := httptest.NewRequest(http.MethodGet, "/play", nil)
	reqQ0.Header.Set("Accept-Encoding", "br, gzip;q=0")
	recQ0 := httptest.NewRecorder()
	router.ServeHTTP(recQ0, reqQ0)
	if recQ0.Code != http.StatusOK {
		t.Fatalf("GET /play (gzip;q=0) status = %d, want 200", recQ0.Code)
	}
	if got := recQ0.Header().Get("Content-Encoding"); got != "" {
		t.Fatalf("GET /play (gzip;q=0) Content-Encoding = %q, want empty", got)
	}
	if !bytes.Equal(recQ0.Body.Bytes(), assets["/play"].body) {
		t.Fatalf("GET /play (gzip;q=0) body mismatch")
	}

	// gzip;q=0.5 -> gzipped response
	reqQ05 := httptest.NewRequest(http.MethodGet, "/play", nil)
	reqQ05.Header.Set("Accept-Encoding", "br, gzip;q=0.5")
	recQ05 := httptest.NewRecorder()
	router.ServeHTTP(recQ05, reqQ05)
	if recQ05.Code != http.StatusOK {
		t.Fatalf("GET /play (gzip;q=0.5) status = %d, want 200", recQ05.Code)
	}
	if got := recQ05.Header().Get("Content-Encoding"); got != "gzip" {
		t.Fatalf("GET /play (gzip;q=0.5) Content-Encoding = %q, want gzip", got)
	}
	zr, err := gzip.NewReader(bytes.NewReader(recQ05.Body.Bytes()))
	if err != nil {
		t.Fatalf("GET /play (gzip;q=0.5) gzip.NewReader failed: %v", err)
	}
	unzipped, err := io.ReadAll(zr)
	_ = zr.Close()
	if err != nil || !bytes.Equal(unzipped, assets["/play"].body) {
		t.Fatalf("GET /play (gzip;q=0.5) unzipped body mismatch (err=%v)", err)
	}

	// Missing file in webFS -> 404
	emptyRouter := NewRouter(&stubGameHandler{}, fstest.MapFS{}, t.TempDir(), "http://192.168.1.50:8080/play")
	reqMissing := httptest.NewRequest(http.MethodGet, "/play", nil)
	recMissing := httptest.NewRecorder()
	emptyRouter.ServeHTTP(recMissing, reqMissing)
	if recMissing.Code != http.StatusNotFound {
		t.Fatalf("GET /play (missing) status = %d, want 404", recMissing.Code)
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

func TestPlaylistAssetAllowlist(t *testing.T) {
	tmp := t.TempDir()
	plDir := filepath.Join(tmp, "test-pack")
	if err := os.MkdirAll(filepath.Join(plDir, "audio"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(plDir, "art"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(plDir, "audio", "123.m4a"), []byte("audio"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(plDir, "art", "123.jpg"), []byte("art"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(plDir, "playlist.json"), []byte(`{"id":"test-pack"}`), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(plDir, "secret.txt"), []byte("nope"), 0644); err != nil {
		t.Fatal(err)
	}

	router := NewRouter(&stubGameHandler{}, fstest.MapFS{}, tmp, "http://127.0.0.1:8080/play")

	for _, allowed := range []string{"/playlists/test-pack/audio/123.m4a", "/playlists/test-pack/art/123.jpg"} {
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, allowed, nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s = %d, want 200", allowed, rec.Code)
		}
	}

	for _, blocked := range []string{
		"/playlists/",
		"/playlists/test-pack/",
		"/playlists/test-pack/audio/",
		"/playlists/test-pack/playlist.json",
		"/playlists/test-pack/secret.txt",
	} {
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, blocked, nil))
		if rec.Code != http.StatusNotFound {
			t.Fatalf("GET %s = %d, want 404", blocked, rec.Code)
		}
	}
}

func TestHostPINAuthAndDisableDownloads(t *testing.T) {
	tmp := t.TempDir()
	stub := &stubGameHandler{}
	router := NewRouterWithOptions(stub, fstest.MapFS{}, tmp, "http://127.0.0.1:8080/play", RouterOptions{
		HostPIN: "4321",
	})

	// Unauthenticated GET /api/host-auth reports pin_required=true, authenticated=false.
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/host-auth", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/host-auth = %d, want 200", rec.Code)
	}
	var authState map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &authState); err != nil {
		t.Fatal(err)
	}
	if authState["pin_required"] != true || authState["authenticated"] != false || authState["downloads_enabled"] != true {
		t.Fatalf("unexpected /api/host-auth payload: %+v", authState)
	}

	// Unauthenticated /api/downloads, /api/downloads/cancel, and /ws?role=host -> 401.
	for _, tc := range []struct {
		method string
		path   string
	}{
		{http.MethodGet, "/api/downloads"},
		{http.MethodPost, "/api/downloads"},
		{http.MethodPost, "/api/downloads/cancel"},
		{http.MethodGet, "/ws?role=host"},
	} {
		rec = httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(tc.method, tc.path, nil))
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("%s %s without PIN = %d, want 401", tc.method, tc.path, rec.Code)
		}
	}

	// Player WebSocket remains accessible without host PIN.
	stub.wsCalled = false
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/ws?role=player", nil))
	if rec.Code != http.StatusOK || !stub.wsCalled {
		t.Fatalf("GET /ws?role=player = %d (wsCalled=%v), want 200 and ServeWS", rec.Code, stub.wsCalled)
	}

	// Wrong PIN -> 401, then rate-limited -> 429 on 6th attempt.
	for i := 0; i < defaultMaxPinAttempts; i++ {
		rec = httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/api/host-auth", strings.NewReader(`{"pin":"0000"}`))
		req.RemoteAddr = "192.168.1.99:12345"
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("wrong PIN attempt %d = %d, want 401", i+1, rec.Code)
		}
	}
	rec = httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/host-auth", strings.NewReader(`{"pin":"4321"}`))
	req.RemoteAddr = "192.168.1.99:12345"
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("6th attempt = %d, want 429", rec.Code)
	}

	// Valid PIN from another IP sets cookie and unlocks /api/downloads + /ws?role=host.
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/host-auth", strings.NewReader(`{"pin":"4321"}`))
	req.RemoteAddr = "192.168.1.100:12345"
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("valid PIN = %d (%s), want 200", rec.Code, rec.Body.String())
	}
	cookies := rec.Result().Cookies()
	if len(cookies) == 0 {
		t.Fatalf("expected session cookie after valid PIN")
	}

	dlReq := httptest.NewRequest(http.MethodGet, "/api/downloads", nil)
	dlReq.AddCookie(cookies[0])
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, dlReq)
	if rec.Code != http.StatusOK {
		t.Fatalf("authenticated GET /api/downloads = %d, want 200", rec.Code)
	}

	stub.wsCalled = false
	wsReq := httptest.NewRequest(http.MethodGet, "/ws?role=host", nil)
	wsReq.AddCookie(cookies[0])
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, wsReq)
	if rec.Code != http.StatusOK || !stub.wsCalled {
		t.Fatalf("authenticated GET /ws?role=host = %d (wsCalled=%v), want 200", rec.Code, stub.wsCalled)
	}

	// DisableDownloads: true -> 403 on /api/downloads and /api/downloads/cancel, downloads_enabled=false.
	roRouter := NewRouterWithOptions(&stubGameHandler{}, fstest.MapFS{}, tmp, "http://127.0.0.1:8080/play", RouterOptions{
		DisableDownloads: true,
	})
	rec = httptest.NewRecorder()
	roRouter.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/host-auth", nil))
	if err := json.Unmarshal(rec.Body.Bytes(), &authState); err != nil {
		t.Fatal(err)
	}
	if authState["downloads_enabled"] != false {
		t.Fatalf("expected downloads_enabled=false, got %+v", authState)
	}
	for _, tc := range []struct {
		method string
		path   string
	}{
		{http.MethodGet, "/api/downloads"},
		{http.MethodPost, "/api/downloads"},
		{http.MethodPost, "/api/downloads/cancel"},
	} {
		rec = httptest.NewRecorder()
		roRouter.ServeHTTP(rec, httptest.NewRequest(tc.method, tc.path, nil))
		if rec.Code != http.StatusForbidden {
			t.Fatalf("%s %s with DisableDownloads = %d, want 403", tc.method, tc.path, rec.Code)
		}
	}
}

func TestTriviaPackSummariesDownloadSkipAndAllowedAssets(t *testing.T) {
	tmp := t.TempDir()
	triviaDir := filepath.Join(tmp, "gk-trivia")
	if err := os.MkdirAll(filepath.Join(triviaDir, "images"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(triviaDir, "images", "flag.webp"), []byte("webp"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(triviaDir, "images", "icon.svg"), []byte("<svg></svg>"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(triviaDir, "playlist.json"), []byte(`{
		"id": "gk-trivia",
		"title": "GK Trivia",
		"kind": "trivia",
		"questions": [
			{"prompt": "Q1", "answer": "A1", "distractors": ["B", "C", "D"], "image_file": "images/flag.webp"}
		]
	}`), 0644); err != nil {
		t.Fatal(err)
	}

	stub := &stubGameHandler{
		summaries: []playlist.Summary{
			{ID: "gk-trivia", Title: "GK Trivia", Kind: playlist.KindTrivia, NeedsDownload: false, TrackCount: 1, ReadyTracks: 1, Ready: true},
		},
	}
	router := NewRouter(stub, fstest.MapFS{}, tmp, "http://127.0.0.1:8080/play")

	// /api/playlists includes kind and needs_download.
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/playlists", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/playlists = %d, want 200", rec.Code)
	}
	var summaries []playlist.Summary
	if err := json.Unmarshal(rec.Body.Bytes(), &summaries); err != nil {
		t.Fatal(err)
	}
	if len(summaries) != 1 || summaries[0].Kind != playlist.KindTrivia || summaries[0].NeedsDownload {
		t.Fatalf("unexpected trivia summary: %+v", summaries)
	}

	// POST /api/downloads skips trivia packs and returns completed no-op.
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/downloads", strings.NewReader(`{}`)))
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /api/downloads with only trivia packs = %d (%s), want 200", rec.Code, rec.Body.String())
	}

	// .webp allowed, .svg and .json blocked.
	if !isAllowedPlaylistAsset("/playlists/gk-trivia/images/flag.webp") {
		t.Fatalf("expected .webp to be allowed")
	}
	if !isAllowedPlaylistAsset("/playlists/gk-trivia/audio/clip.mp3") {
		t.Fatalf("expected .mp3 to be allowed")
	}
	if isAllowedPlaylistAsset("/playlists/gk-trivia/images/icon.svg") {
		t.Fatalf("expected .svg to be blocked")
	}
	if isAllowedPlaylistAsset("/playlists/gk-trivia/playlist.json") {
		t.Fatalf("expected .json to be blocked")
	}
}

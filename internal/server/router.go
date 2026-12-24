package server

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math"
	"mime"
	"net"
	"net/http"
	"path"
	"strconv"
	"strings"
	"time"

	qrcode "github.com/skip2/go-qrcode"

	"music-trivia/internal/playlist"
)

func init() {
	_ = mime.AddExtensionType(".m4a", "audio/mp4")
	_ = mime.AddExtensionType(".mp3", "audio/mpeg")
	_ = mime.AddExtensionType(".jpg", "image/jpeg")
	_ = mime.AddExtensionType(".jpeg", "image/jpeg")
	_ = mime.AddExtensionType(".png", "image/png")
	_ = mime.AddExtensionType(".webp", "image/webp")
	_ = mime.AddExtensionType(".gif", "image/gif")
}

// GameHandler defines the game operations required by the HTTP/WebSocket router.
type GameHandler interface {
	PlaylistSummaries() []playlist.Summary
	ServeWS(w http.ResponseWriter, r *http.Request)
}

// PlaylistProvider is an optional interface implemented by Hub to supply deep-copied
// playlists and accept metadata updates from background downloads.
type PlaylistProvider interface {
	GetPlaylistCopy(id string) (*playlist.Playlist, bool)
	AllPlaylistCopies() []*playlist.Playlist
	UpdatePlaylistTracks(id string, tracks []playlist.Track)
}

type startDownloadReq struct {
	PlaylistIDs []string `json:"playlist_ids"`
	Force       bool     `json:"force"`
}

type hostAuthReq struct {
	PIN string `json:"pin"`
}

// RouterOptions configures optional security and download features on the HTTP router.
type RouterOptions struct {
	Fetcher          *playlist.Fetcher
	HostPIN          string
	DisableDownloads bool
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

type embeddedAsset struct {
	raw         []byte
	gzipped     []byte
	contentType string
	found       bool
}

func newEmbeddedAsset(webFS fs.FS, filePath, contentType string) embeddedAsset {
	if webFS == nil {
		return embeddedAsset{}
	}
	raw, err := fs.ReadFile(webFS, filePath)
	if err != nil {
		return embeddedAsset{}
	}

	var gzipped []byte
	var buf bytes.Buffer
	gz, err := gzip.NewWriterLevel(&buf, gzip.BestCompression)
	if err == nil {
		_, writeErr := gz.Write(raw)
		closeErr := gz.Close()
		if writeErr == nil && closeErr == nil && buf.Len() < len(raw) {
			gzipped = buf.Bytes()
		}
	}

	return embeddedAsset{
		raw:         raw,
		gzipped:     gzipped,
		contentType: contentType,
		found:       true,
	}
}

func (a embeddedAsset) serve(w http.ResponseWriter, r *http.Request) {
	if !a.found {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", a.contentType)
	w.Header().Set("Cache-Control", "no-store, no-cache, must-revalidate")
	w.Header().Add("Vary", "Accept-Encoding")

	body := a.raw
	if len(a.gzipped) > 0 && acceptsGzip(r) {
		w.Header().Set("Content-Encoding", "gzip")
		body = a.gzipped
	}
	w.Header().Set("Content-Length", strconv.Itoa(len(body)))
	if r.Method == http.MethodHead {
		w.WriteHeader(http.StatusOK)
		return
	}
	_, _ = w.Write(body)
}

func acceptsGzip(r *http.Request) bool {
	for _, header := range r.Header.Values("Accept-Encoding") {
		for _, item := range strings.Split(header, ",") {
			parts := strings.Split(item, ";")
			encoding := strings.TrimSpace(parts[0])
			if !strings.EqualFold(encoding, "gzip") {
				continue
			}
			for _, param := range parts[1:] {
				key, val, ok := strings.Cut(param, "=")
				if !ok || !strings.EqualFold(strings.TrimSpace(key), "q") {
					continue
				}
				q, err := strconv.ParseFloat(strings.TrimSpace(val), 64)
				if err != nil || q <= 0 {
					return false
				}
			}
			return true
		}
	}
	return false
}

// NewRouter builds the HTTP mux serving embedded web assets, QR codes, playlists, and WebSockets.
func NewRouter(hub GameHandler, webFS fs.FS, playlistsDir string, playURL string) http.Handler {
	return NewRouterWithOptions(hub, webFS, playlistsDir, playURL, RouterOptions{})
}

// NewRouterWithFetcher builds the HTTP mux using a custom playlist.Fetcher (for testing).
func NewRouterWithFetcher(hub GameHandler, webFS fs.FS, playlistsDir string, playURL string, fetcher *playlist.Fetcher) http.Handler {
	return NewRouterWithOptions(hub, webFS, playlistsDir, playURL, RouterOptions{Fetcher: fetcher})
}

// NewRouterWithOptions builds the HTTP mux with custom security, download, and fetcher options.
func NewRouterWithOptions(hub GameHandler, webFS fs.FS, playlistsDir string, playURL string, opts RouterOptions) http.Handler {
	mux := http.NewServeMux()
	hostAuth := NewHostAuth(opts.HostPIN)

	provider, hasProvider := hub.(PlaylistProvider)
	var onUpdated func(string, []playlist.Track)
	if hasProvider {
		onUpdated = provider.UpdatePlaylistTracks
	}
	dlManager := playlist.NewDownloadManager(opts.Fetcher, onUpdated)

	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		http.Redirect(w, r, "/host", http.StatusFound)
	})

	hostHTML := newEmbeddedAsset(webFS, "web/host.html", "text/html; charset=utf-8")
	playHTML := newEmbeddedAsset(webFS, "web/play.html", "text/html; charset=utf-8")
	styleCSS := newEmbeddedAsset(webFS, "web/style.css", "text/css; charset=utf-8")
	appJS := newEmbeddedAsset(webFS, "web/app.js", "application/javascript; charset=utf-8")
	cardsJS := newEmbeddedAsset(webFS, "web/cards.js", "application/javascript; charset=utf-8")
	faviconICO := newEmbeddedAsset(webFS, "web/favicon.ico", "image/x-icon")
	favicon32 := newEmbeddedAsset(webFS, "web/favicon-32x32.png", "image/png")
	favicon96 := newEmbeddedAsset(webFS, "web/favicon-96x96.png", "image/png")

	mux.HandleFunc("/host", hostHTML.serve)
	mux.HandleFunc("/play", playHTML.serve)
	mux.HandleFunc("/style.css", styleCSS.serve)
	mux.HandleFunc("/app.js", appJS.serve)
	mux.HandleFunc("/cards.js", cardsJS.serve)
	mux.HandleFunc("/favicon.ico", faviconICO.serve)
	mux.HandleFunc("/favicon-32x32.png", favicon32.serve)
	mux.HandleFunc("/favicon-96x96.png", favicon96.serve)

	mux.HandleFunc("/qr.png", func(w http.ResponseWriter, r *http.Request) {
		targetURL := resolveQRPlayURL(r, playURL)
		png, err := qrcode.Encode(targetURL, qrcode.Medium, 320)
		if err != nil {
			http.Error(w, "Failed to generate QR code", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "image/png")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Vary", "Host, X-Forwarded-Host, X-Forwarded-Proto")
		_, _ = w.Write(png)
	})

	mux.HandleFunc("/api/host-auth", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		switch r.Method {
		case http.MethodGet:
			writeJSON(w, http.StatusOK, map[string]any{
				"pin_required":      hostAuth.Enabled(),
				"authenticated":     hostAuth.IsAuthenticated(r),
				"downloads_enabled": !opts.DisableDownloads,
			})
		case http.MethodPost:
			var req hostAuthReq
			if r.Body != nil {
				body, err := io.ReadAll(io.LimitReader(r.Body, 4096))
				if err != nil {
					writeJSON(w, http.StatusBadRequest, map[string]string{"error": "failed reading request body"})
					return
				}
				if len(strings.TrimSpace(string(body))) > 0 {
					if err := json.Unmarshal(body, &req); err != nil {
						writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid JSON request body"})
						return
					}
				}
			}

			ok, limited, retryAfter := hostAuth.VerifyPIN(r, req.PIN)
			if limited {
				secs := int(math.Ceil(retryAfter.Seconds()))
				if secs < 1 {
					secs = 1
				}
				w.Header().Set("Retry-After", strconv.Itoa(secs))
				writeJSON(w, http.StatusTooManyRequests, map[string]any{
					"error":           fmt.Sprintf("Too many PIN attempts. Try again in %ds.", secs),
					"retry_after_sec": secs,
				})
				return
			}
			if !ok {
				writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "Invalid host PIN."})
				return
			}

			hostAuth.SetSessionCookie(w, r)
			writeJSON(w, http.StatusOK, map[string]any{
				"pin_required":      hostAuth.Enabled(),
				"authenticated":     true,
				"downloads_enabled": !opts.DisableDownloads,
			})
		default:
			w.Header().Set("Allow", "GET, POST")
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		}
	})

	mux.HandleFunc("/api/playlists", func(w http.ResponseWriter, r *http.Request) {
		summaries := hub.PlaylistSummaries()
		writeJSON(w, http.StatusOK, summaries)
	})

	mux.HandleFunc("/api/downloads", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodPost {
			w.Header().Set("Allow", "GET, POST")
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if !hostAuth.IsAuthenticated(r) {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "Host authentication required"})
			return
		}
		if opts.DisableDownloads {
			writeJSON(w, http.StatusForbidden, map[string]string{"error": "HTTP downloads are disabled (-no-downloads)"})
			return
		}

		switch r.Method {
		case http.MethodGet:
			writeJSON(w, http.StatusOK, dlManager.Status())
		case http.MethodPost:
			var req startDownloadReq
			if r.Body != nil {
				body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
				if err != nil {
					writeJSON(w, http.StatusBadRequest, map[string]string{"error": "failed reading request body"})
					return
				}
				if len(strings.TrimSpace(string(body))) > 0 {
					if err := json.Unmarshal(body, &req); err != nil {
						writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid JSON request body"})
						return
					}
				}
			}

			targets, err := resolveDownloadTargets(provider, hasProvider, playlistsDir, req.PlaylistIDs, req.Force)
			if err != nil {
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
				return
			}
			if len(targets) == 0 {
				writeJSON(w, http.StatusOK, playlist.DownloadStatus{
					Active:    false,
					Status:    "completed",
					UpdatedAt: time.Now(),
				})
				return
			}

			st, err := dlManager.Start(targets, req.Force)
			if err != nil {
				if errors.Is(err, playlist.ErrDownloadInProgress) {
					writeJSON(w, http.StatusConflict, map[string]string{"error": err.Error()})
					return
				}
				writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
				return
			}
			writeJSON(w, http.StatusAccepted, st)
		}
	})

	mux.HandleFunc("/api/downloads/cancel", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", "POST")
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if !hostAuth.IsAuthenticated(r) {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "Host authentication required"})
			return
		}
		if opts.DisableDownloads {
			writeJSON(w, http.StatusForbidden, map[string]string{"error": "HTTP downloads are disabled (-no-downloads)"})
			return
		}
		writeJSON(w, http.StatusOK, dlManager.Cancel())
	})

	playlistFiles := http.StripPrefix("/playlists/", http.FileServer(http.Dir(playlistsDir)))
	mux.Handle("/playlists/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if !isAllowedPlaylistAsset(r.URL.Path) {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Cache-Control", "public, max-age=86400")
		playlistFiles.ServeHTTP(w, r)
	}))

	mux.HandleFunc("/ws", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("role") == "host" && !hostAuth.IsAuthenticated(r) {
			http.Error(w, "Host authentication required", http.StatusUnauthorized)
			return
		}
		hub.ServeWS(w, r)
	})

	return mux
}

func resolveDownloadTargets(
	provider PlaylistProvider,
	hasProvider bool,
	playlistsDir string,
	requestedIDs []string,
	force bool,
) ([]*playlist.Playlist, error) {
	var getOne func(string) (*playlist.Playlist, bool)
	var getAll func() []*playlist.Playlist

	if hasProvider {
		getOne = provider.GetPlaylistCopy
		getAll = provider.AllPlaylistCopies
	} else {
		loaded, order, err := playlist.Load(playlistsDir)
		if err != nil {
			return nil, fmt.Errorf("failed loading playlists: %w", err)
		}
		getOne = func(id string) (*playlist.Playlist, bool) {
			pl, ok := loaded[id]
			if !ok {
				return nil, false
			}
			return pl.Clone(), true
		}
		getAll = func() []*playlist.Playlist {
			out := make([]*playlist.Playlist, 0, len(order))
			for _, id := range order {
				if pl := loaded[id]; pl != nil {
					out = append(out, pl.Clone())
				}
			}
			return out
		}
	}

	if len(requestedIDs) > 0 {
		seen := make(map[string]struct{}, len(requestedIDs))
		targets := make([]*playlist.Playlist, 0, len(requestedIDs))
		for _, id := range requestedIDs {
			clean := strings.TrimSpace(id)
			if clean == "" {
				continue
			}
			if _, dup := seen[clean]; dup {
				continue
			}
			seen[clean] = struct{}{}
			pl, ok := getOne(clean)
			if !ok {
				return nil, fmt.Errorf("playlist %q not found", clean)
			}
			if pl.EffectiveKind() != playlist.KindMusic {
				continue
			}
			targets = append(targets, pl)
		}
		return targets, nil
	}

	all := getAll()
	if force {
		targets := make([]*playlist.Playlist, 0, len(all))
		for _, pl := range all {
			if pl.EffectiveKind() == playlist.KindMusic {
				targets = append(targets, pl)
			}
		}
		return targets, nil
	}
	targets := make([]*playlist.Playlist, 0, len(all))
	for _, pl := range all {
		if pl.EffectiveKind() != playlist.KindMusic {
			continue
		}
		if playlist.CheckReadiness(pl).Missing > 0 {
			targets = append(targets, pl)
		}
	}
	return targets, nil
}

func firstHeaderValue(val string) string {
	if idx := strings.IndexByte(val, ','); idx >= 0 {
		val = val[:idx]
	}
	return strings.TrimSpace(val)
}

func resolveQRPlayURL(r *http.Request, fallbackPlayURL string) string {
	if r == nil {
		return fallbackPlayURL
	}

	host := firstHeaderValue(r.Header.Get("X-Forwarded-Host"))
	if host == "" {
		host = strings.TrimSpace(r.Host)
	}
	if host == "" || strings.ContainsAny(host, " \t\r\n/\\?#@") {
		return fallbackPlayURL
	}

	hostname := host
	if h, _, err := net.SplitHostPort(host); err == nil {
		hostname = h
	} else {
		hostname = strings.TrimPrefix(strings.TrimSuffix(hostname, "]"), "[")
	}

	if hostname == "" || strings.EqualFold(hostname, "localhost") {
		return fallbackPlayURL
	}
	if ip := net.ParseIP(hostname); ip != nil && ip.IsLoopback() {
		return fallbackPlayURL
	}

	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	if xfProto := strings.ToLower(firstHeaderValue(r.Header.Get("X-Forwarded-Proto"))); xfProto == "https" || xfProto == "http" {
		scheme = xfProto
	}

	return fmt.Sprintf("%s://%s/play", scheme, host)
}

func isAllowedPlaylistAsset(urlPath string) bool {
	if urlPath == "" || strings.HasSuffix(urlPath, "/") {
		return false
	}
	switch strings.ToLower(path.Ext(urlPath)) {
	case ".m4a", ".mp3", ".jpg", ".jpeg", ".png", ".webp", ".gif":
		return true
	default:
		return false
	}
}

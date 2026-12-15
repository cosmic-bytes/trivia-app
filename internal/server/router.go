package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"mime"
	"net"
	"net/http"
	"path"
	"strings"
	"time"

	qrcode "github.com/skip2/go-qrcode"

	"music-trivia/internal/playlist"
)

func init() {
	_ = mime.AddExtensionType(".m4a", "audio/mp4")
	_ = mime.AddExtensionType(".jpg", "image/jpeg")
	_ = mime.AddExtensionType(".jpeg", "image/jpeg")
	_ = mime.AddExtensionType(".png", "image/png")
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

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func serveEmbeddedFile(w http.ResponseWriter, r *http.Request, webFS fs.FS, path, contentType string) {
	data, err := fs.ReadFile(webFS, path)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Cache-Control", "no-store, no-cache, must-revalidate")
	_, _ = w.Write(data)
}

// NewRouter builds the HTTP mux serving embedded web assets, QR codes, playlists, and WebSockets.
func NewRouter(hub GameHandler, webFS fs.FS, playlistsDir string, playURL string) http.Handler {
	return NewRouterWithFetcher(hub, webFS, playlistsDir, playURL, playlist.NewFetcher())
}

// NewRouterWithFetcher builds the HTTP mux using a custom playlist.Fetcher (for testing).
func NewRouterWithFetcher(hub GameHandler, webFS fs.FS, playlistsDir string, playURL string, fetcher *playlist.Fetcher) http.Handler {
	mux := http.NewServeMux()

	provider, hasProvider := hub.(PlaylistProvider)
	var onUpdated func(string, []playlist.Track)
	if hasProvider {
		onUpdated = provider.UpdatePlaylistTracks
	}
	dlManager := playlist.NewDownloadManager(fetcher, onUpdated)

	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		http.Redirect(w, r, "/host", http.StatusFound)
	})

	mux.HandleFunc("/host", func(w http.ResponseWriter, r *http.Request) {
		serveEmbeddedFile(w, r, webFS, "web/host.html", "text/html; charset=utf-8")
	})

	mux.HandleFunc("/play", func(w http.ResponseWriter, r *http.Request) {
		serveEmbeddedFile(w, r, webFS, "web/play.html", "text/html; charset=utf-8")
	})

	mux.HandleFunc("/style.css", func(w http.ResponseWriter, r *http.Request) {
		serveEmbeddedFile(w, r, webFS, "web/style.css", "text/css; charset=utf-8")
	})

	mux.HandleFunc("/app.js", func(w http.ResponseWriter, r *http.Request) {
		serveEmbeddedFile(w, r, webFS, "web/app.js", "application/javascript; charset=utf-8")
	})

	mux.HandleFunc("/cards.js", func(w http.ResponseWriter, r *http.Request) {
		serveEmbeddedFile(w, r, webFS, "web/cards.js", "application/javascript; charset=utf-8")
	})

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

	mux.HandleFunc("/api/playlists", func(w http.ResponseWriter, r *http.Request) {
		summaries := hub.PlaylistSummaries()
		writeJSON(w, http.StatusOK, summaries)
	})

	mux.HandleFunc("/api/downloads", func(w http.ResponseWriter, r *http.Request) {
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
		default:
			w.Header().Set("Allow", "GET, POST")
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		}
	})

	mux.HandleFunc("/api/downloads/cancel", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", "POST")
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}
		writeJSON(w, http.StatusOK, dlManager.Cancel())
	})

	playlistFiles := http.StripPrefix("/playlists/", http.FileServer(http.Dir(playlistsDir)))
	mux.Handle("/playlists/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch strings.ToLower(path.Ext(r.URL.Path)) {
		case ".m4a", ".jpg", ".jpeg", ".png":
			w.Header().Set("Cache-Control", "public, max-age=86400")
		}
		playlistFiles.ServeHTTP(w, r)
	}))

	mux.HandleFunc("/ws", hub.ServeWS)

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
			targets = append(targets, pl)
		}
		return targets, nil
	}

	all := getAll()
	if force {
		return all, nil
	}
	targets := make([]*playlist.Playlist, 0, len(all))
	for _, pl := range all {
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

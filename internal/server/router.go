package server

import (
	"encoding/json"
	"io/fs"
	"mime"
	"net/http"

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
	mux := http.NewServeMux()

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
		png, err := qrcode.Encode(playURL, qrcode.Medium, 320)
		if err != nil {
			http.Error(w, "Failed to generate QR code", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "image/png")
		w.Header().Set("Cache-Control", "no-cache")
		_, _ = w.Write(png)
	})

	mux.HandleFunc("/api/playlists", func(w http.ResponseWriter, r *http.Request) {
		summaries := hub.PlaylistSummaries()
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_ = json.NewEncoder(w).Encode(summaries)
	})

	mux.Handle("/playlists/", http.StripPrefix("/playlists/", http.FileServer(http.Dir(playlistsDir))))

	mux.HandleFunc("/ws", hub.ServeWS)

	return mux
}

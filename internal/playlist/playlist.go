package playlist

import (
	"encoding/json"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// Playlist represents a loaded trivia playlist matching playlists/<id>/playlist.json.
type Playlist struct {
	ID        string  `json:"id"`
	Title     string  `json:"title"`
	Tracks    []Track `json:"tracks"`
	URLPrefix string  `json:"-"`
	BaseDir   string  `json:"-"`
	JSONPath  string  `json:"-"`
}

// Track represents a single song entry inside a playlist.
type Track struct {
	ITunesID          int64    `json:"itunes_id"`
	Title             string   `json:"title"`
	Artist            string   `json:"artist"`
	Year              int      `json:"year"`
	AudioFile         string   `json:"audio_file"`
	ArtFile           string   `json:"art_file"`
	TitleDistractors  []string `json:"title_distractors"`
	ArtistDistractors []string `json:"artist_distractors"`
}

// Summary is returned by GET /api/playlists.
type Summary struct {
	ID            string `json:"id"`
	Title         string `json:"title"`
	TrackCount    int    `json:"track_count"`
	ReadyTracks   int    `json:"ready_tracks"`
	MissingTracks int    `json:"missing_tracks"`
	Ready         bool   `json:"ready"`
}

// Readiness summarizes how many tracks in a playlist have local audio and artwork files.
type Readiness struct {
	Total   int
	Ready   int
	Missing int
}

// Clone returns a deep copy of the Playlist and its track slices.
func (p *Playlist) Clone() *Playlist {
	if p == nil {
		return nil
	}
	cp := *p
	if len(p.Tracks) > 0 {
		cp.Tracks = make([]Track, len(p.Tracks))
		for i, tr := range p.Tracks {
			cp.Tracks[i] = tr
			if len(tr.TitleDistractors) > 0 {
				cp.Tracks[i].TitleDistractors = append([]string(nil), tr.TitleDistractors...)
			}
			if len(tr.ArtistDistractors) > 0 {
				cp.Tracks[i].ArtistDistractors = append([]string(nil), tr.ArtistDistractors...)
			}
		}
	}
	return &cp
}

// FileNonEmpty reports whether path exists as a regular non-empty file.
func FileNonEmpty(path string) bool {
	if path == "" {
		return false
	}
	info, err := os.Stat(path)
	return err == nil && !info.IsDir() && info.Size() > 0
}

// TrackAssetPaths resolves the filesystem paths for a track's audio and artwork files.
func TrackAssetPaths(baseDir string, tr Track) (audioPath, artPath string) {
	if baseDir == "" {
		return "", ""
	}
	if strings.TrimSpace(tr.AudioFile) != "" {
		audioPath = filepath.Join(baseDir, filepath.FromSlash(strings.TrimPrefix(tr.AudioFile, "/")))
	}
	if strings.TrimSpace(tr.ArtFile) != "" {
		artPath = filepath.Join(baseDir, filepath.FromSlash(strings.TrimPrefix(tr.ArtFile, "/")))
	}
	return audioPath, artPath
}

// IsTrackReady reports whether both audio and artwork files for tr exist and are non-empty.
func IsTrackReady(baseDir string, tr Track) bool {
	audioPath, artPath := TrackAssetPaths(baseDir, tr)
	return FileNonEmpty(audioPath) && FileNonEmpty(artPath)
}

// CheckReadiness counts how many tracks in pl have both audio and artwork ready locally.
func CheckReadiness(pl *Playlist) Readiness {
	if pl == nil {
		return Readiness{}
	}
	total := len(pl.Tracks)
	ready := 0
	for _, tr := range pl.Tracks {
		if IsTrackReady(pl.BaseDir, tr) {
			ready++
		}
	}
	return Readiness{
		Total:   total,
		Ready:   ready,
		Missing: total - ready,
	}
}

// Load loads playlists from ./playlists/<id>/playlist.json (and top-level ./playlists/*.json).
func Load(dir string) (map[string]*Playlist, []string, error) {
	playlists := make(map[string]*Playlist)

	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return playlists, nil, nil
		}
		return nil, nil, err
	}

	readOne := func(path string, urlPrefix string, fallbackID string) {
		raw, err := os.ReadFile(path)
		if err != nil {
			log.Printf("warning: failed reading %s: %v", path, err)
			return
		}
		var pl Playlist
		if err := json.Unmarshal(raw, &pl); err != nil {
			log.Printf("warning: invalid JSON in %s: %v", path, err)
			return
		}
		if pl.ID == "" {
			pl.ID = fallbackID
		}
		if pl.Title == "" {
			pl.Title = pl.ID
		}
		pl.URLPrefix = urlPrefix
		pl.BaseDir = filepath.Dir(path)
		pl.JSONPath = path
		if _, exists := playlists[pl.ID]; !exists {
			playlists[pl.ID] = &pl
		}
	}

	// First scan subdirectories for playlist.json.
	for _, entry := range entries {
		if !entry.IsDir() || strings.HasPrefix(entry.Name(), ".") {
			continue
		}
		subPath := filepath.Join(dir, entry.Name(), "playlist.json")
		if _, statErr := os.Stat(subPath); statErr == nil {
			readOne(subPath, "/playlists/"+entry.Name()+"/", entry.Name())
		}
	}

	// Also support top-level ./playlists/*.json.
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(strings.ToLower(entry.Name()), ".json") {
			continue
		}
		topPath := filepath.Join(dir, entry.Name())
		fallback := strings.TrimSuffix(entry.Name(), filepath.Ext(entry.Name()))
		readOne(topPath, "/playlists/", fallback)
	}

	order := make([]string, 0, len(playlists))
	for id := range playlists {
		order = append(order, id)
	}
	sort.Slice(order, func(i, j int) bool {
		ti := strings.ToLower(playlists[order[i]].Title)
		tj := strings.ToLower(playlists[order[j]].Title)
		if ti != tj {
			return ti < tj
		}
		return order[i] < order[j]
	})

	return playlists, order, nil
}

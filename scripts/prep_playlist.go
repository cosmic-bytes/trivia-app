package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

type Playlist struct {
	ID     string  `json:"id"`
	Title  string  `json:"title"`
	Tracks []Track `json:"tracks"`
}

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

type itunesSearchResp struct {
	ResultCount int            `json:"resultCount"`
	Results     []itunesResult `json:"results"`
}

type itunesResult struct {
	TrackID      int64  `json:"trackId"`
	TrackName    string `json:"trackName"`
	ArtistName   string `json:"artistName"`
	PreviewURL   string `json:"previewUrl"`
	ArtworkURL   string `json:"artworkUrl100"`
	ReleaseDate  string `json:"releaseDate"`
	Collection   string `json:"collectionName"`
}

var httpClient = &http.Client{Timeout: 25 * time.Second}

func main() {
	inputPath := flag.String("input", "", "Path to playlist.json")
	force := flag.Bool("force", false, "Re-fetch and overwrite existing audio/art files")
	limit := flag.Int("limit", 10, "Number of iTunes search results to inspect per track")
	flag.Parse()

	if strings.TrimSpace(*inputPath) == "" {
		fmt.Fprintln(os.Stderr, "Usage: go run ./scripts/prep_playlist.go -input playlists/<id>/playlist.json [-force]")
		os.Exit(1)
	}

	raw, err := os.ReadFile(*inputPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Failed to read %s: %v\n", *inputPath, err)
		os.Exit(1)
	}

	var pl Playlist
	if err := json.Unmarshal(raw, &pl); err != nil {
		fmt.Fprintf(os.Stderr, "Invalid JSON in %s: %v\n", *inputPath, err)
		os.Exit(1)
	}

	baseDir := filepath.Dir(*inputPath)
	audioDir := filepath.Join(baseDir, "audio")
	artDir := filepath.Join(baseDir, "art")
	if err := os.MkdirAll(audioDir, 0755); err != nil {
		fmt.Fprintf(os.Stderr, "Failed creating %s: %v\n", audioDir, err)
		os.Exit(1)
	}
	if err := os.MkdirAll(artDir, 0755); err != nil {
		fmt.Fprintf(os.Stderr, "Failed creating %s: %v\n", artDir, err)
		os.Exit(1)
	}

	for i := range pl.Tracks {
		tr := &pl.Tracks[i]
		query := strings.TrimSpace(tr.Artist + " " + tr.Title)

		if !*force && tr.ITunesID != 0 && tr.AudioFile != "" && tr.ArtFile != "" &&
			fileNonEmpty(filepath.Join(baseDir, tr.AudioFile)) &&
			fileNonEmpty(filepath.Join(baseDir, tr.ArtFile)) {
			fmt.Printf("[%d/%d] Skipping cached: %s (id=%d)\n", i+1, len(pl.Tracks), query, tr.ITunesID)
			continue
		}

		fmt.Printf("[%d/%d] Searching iTunes for: %s\n", i+1, len(pl.Tracks), query)

		match, err := searchITunes(tr.Artist, tr.Title, *limit)
		if err != nil {
			fmt.Fprintf(os.Stderr, "  ERROR searching %q: %v\n", query, err)
			os.Exit(1)
		}

		tr.ITunesID = match.TrackID
		tr.AudioFile = fmt.Sprintf("audio/%d.m4a", match.TrackID)
		tr.ArtFile = fmt.Sprintf("art/%d.jpg", match.TrackID)
		if tr.Year == 0 && len(match.ReleaseDate) >= 4 {
			if yr, err := strconv.Atoi(match.ReleaseDate[:4]); err == nil {
				tr.Year = yr
			}
		}

		audioPath := filepath.Join(baseDir, tr.AudioFile)
		if *force || !fileNonEmpty(audioPath) {
			if err := downloadFile(match.PreviewURL, audioPath); err != nil {
				fmt.Fprintf(os.Stderr, "  ERROR downloading audio %s: %v\n", match.PreviewURL, err)
				os.Exit(1)
			}
		}

		artPath := filepath.Join(baseDir, tr.ArtFile)
		if *force || !fileNonEmpty(artPath) {
			hiRes := strings.Replace(match.ArtworkURL, "100x100bb", "600x600bb", 1)
			if err := downloadFile(hiRes, artPath); err != nil {
				if err2 := downloadFile(match.ArtworkURL, artPath); err2 != nil {
					fmt.Fprintf(os.Stderr, "  ERROR downloading art %s: %v\n", match.ArtworkURL, err2)
					os.Exit(1)
				}
			}
		}

		fmt.Printf("  OK -> id=%d (%s - %s) [%s, %s]\n",
			match.TrackID, match.ArtistName, match.TrackName, tr.AudioFile, tr.ArtFile)

		time.Sleep(350 * time.Millisecond)
	}

	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(pl); err != nil {
		fmt.Fprintf(os.Stderr, "Failed encoding JSON: %v\n", err)
		os.Exit(1)
	}
	if err := os.WriteFile(*inputPath, buf.Bytes(), 0644); err != nil {
		fmt.Fprintf(os.Stderr, "Failed writing %s: %v\n", *inputPath, err)
		os.Exit(1)
	}

	fmt.Printf("Done! Updated %s (%d tracks).\n", *inputPath, len(pl.Tracks))
}

func searchITunes(artist, title string, limit int) (*itunesResult, error) {
	if limit < 1 {
		limit = 1
	}
	term := url.QueryEscape(strings.TrimSpace(artist + " " + title))
	apiURL := fmt.Sprintf("https://itunes.apple.com/search?term=%s&media=music&entity=song&limit=%d", term, limit)

	var parsed itunesSearchResp
	var lastErr error
	for attempt := 0; attempt < 4; attempt++ {
		if attempt > 0 {
			backoff := time.Duration(1<<uint(attempt)) * time.Second
			time.Sleep(backoff)
		}
		req, err := http.NewRequest(http.MethodGet, apiURL, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("User-Agent", "music-trivia-prep/1.0")

		resp, err := httpClient.Do(req)
		if err != nil {
			lastErr = err
			continue
		}
		if resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500 {
			lastErr = fmt.Errorf("iTunes API returned HTTP %d", resp.StatusCode)
			_ = resp.Body.Close()
			continue
		}
		if resp.StatusCode != http.StatusOK {
			_ = resp.Body.Close()
			return nil, fmt.Errorf("iTunes API returned HTTP %d", resp.StatusCode)
		}
		decodeErr := json.NewDecoder(resp.Body).Decode(&parsed)
		_ = resp.Body.Close()
		if decodeErr != nil {
			return nil, decodeErr
		}
		lastErr = nil
		break
	}
	if lastErr != nil {
		return nil, lastErr
	}

	var fallback *itunesResult
	artistNorm := normalizeArtist(artist)
	badTokens := []string{"karaoke", "tribute", "lofi", "remix", "flip", "instrumental", "cover", "re-recorded", "rerecorded", "(live", "[live", "live at"}
	for idx := range parsed.Results {
		r := &parsed.Results[idx]
		if r.TrackID == 0 || r.PreviewURL == "" {
			continue
		}
		if fallback == nil {
			fallback = r
		}
		combined := strings.ToLower(r.TrackName + " " + r.ArtistName + " " + r.Collection)
		isVariant := false
		for _, tok := range badTokens {
			if strings.Contains(combined, tok) {
				isVariant = true
				break
			}
		}
		if isVariant {
			continue
		}
		rArtistNorm := normalizeArtist(r.ArtistName)
		if strings.Contains(rArtistNorm, artistNorm) || strings.Contains(artistNorm, rArtistNorm) {
			return r, nil
		}
	}
	if fallback != nil {
		return fallback, nil
	}
	return nil, fmt.Errorf("no iTunes song result with previewUrl found")
}

func normalizeArtist(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	replacer := strings.NewReplacer("\"", "", "'", "", "*", "", ".", "")
	return replacer.Replace(s)
}

func downloadFile(srcURL, destPath string) error {
	req, err := http.NewRequest(http.MethodGet, srcURL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "music-trivia-prep/1.0")

	resp, err := httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("HTTP %d for %s", resp.StatusCode, srcURL)
	}

	tmpPath := destPath + ".tmp"
	f, err := os.Create(tmpPath)
	if err != nil {
		return err
	}
	n, copyErr := io.Copy(f, resp.Body)
	closeErr := f.Close()
	if copyErr != nil {
		_ = os.Remove(tmpPath)
		return copyErr
	}
	if closeErr != nil {
		_ = os.Remove(tmpPath)
		return closeErr
	}
	if n == 0 {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("empty response from %s", srcURL)
	}
	return os.Rename(tmpPath, destPath)
}

func fileNonEmpty(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Size() > 0
}

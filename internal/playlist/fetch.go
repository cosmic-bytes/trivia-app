package playlist

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	defaultLookupURL   = "https://itunes.apple.com/lookup"
	defaultSearchURL   = "https://itunes.apple.com/search"
	defaultConcurrency = 4
	defaultBatchSize   = 100
	defaultBatchDelay  = 250 * time.Millisecond
	defaultUserAgent   = "music-trivia/1.0"
)

// Fetcher downloads preview audio and cover art from Apple's iTunes Lookup/Search APIs.
type Fetcher struct {
	Client      *http.Client
	LookupURL   string
	SearchURL   string
	Concurrency int
	BatchSize   int
	BatchDelay  time.Duration
	UserAgent   string
}

// NewFetcher constructs a Fetcher with production defaults.
func NewFetcher() *Fetcher {
	return &Fetcher{
		Client:      &http.Client{Timeout: 25 * time.Second},
		LookupURL:   defaultLookupURL,
		SearchURL:   defaultSearchURL,
		Concurrency: defaultConcurrency,
		BatchSize:   defaultBatchSize,
		BatchDelay:  defaultBatchDelay,
		UserAgent:   defaultUserAgent,
	}
}

// FetchOptions configures playlist media fetching.
type FetchOptions struct {
	Force bool
}

// TrackProgress reports per-track progress during FetchPlaylist.
type TrackProgress struct {
	PlaylistID    string
	PlaylistTitle string
	TrackTitle    string
	TrackArtist   string
	Status        string // "cached", "downloaded", or "failed"
	TrackIndex    int
	TotalTracks   int
	Err           error
}

// TrackFailure describes a track that failed to download.
type TrackFailure struct {
	PlaylistID  string `json:"playlist_id"`
	TrackTitle  string `json:"track_title"`
	TrackArtist string `json:"track_artist"`
	Reason      string `json:"reason"`
}

// FetchResult summarizes the outcome of FetchPlaylist.
type FetchResult struct {
	PlaylistID    string
	Total         int
	Downloaded    int
	Cached        int
	Failed        int
	Failures      []TrackFailure
	TracksUpdated bool
	UpdatedTracks []Track
}

type itunesSearchResp struct {
	ResultCount int            `json:"resultCount"`
	Results     []itunesResult `json:"results"`
}

type itunesResult struct {
	TrackID     int64  `json:"trackId"`
	TrackName   string `json:"trackName"`
	ArtistName  string `json:"artistName"`
	PreviewURL  string `json:"previewUrl"`
	ArtworkURL  string `json:"artworkUrl100"`
	ReleaseDate string `json:"releaseDate"`
	Collection  string `json:"collectionName"`
}

func (f *Fetcher) client() *http.Client {
	if f != nil && f.Client != nil {
		return f.Client
	}
	return &http.Client{Timeout: 25 * time.Second}
}

func (f *Fetcher) lookupURL() string {
	if f != nil && strings.TrimSpace(f.LookupURL) != "" {
		return strings.TrimRight(strings.TrimSpace(f.LookupURL), "/")
	}
	return defaultLookupURL
}

func (f *Fetcher) searchURL() string {
	if f != nil && strings.TrimSpace(f.SearchURL) != "" {
		return strings.TrimRight(strings.TrimSpace(f.SearchURL), "/")
	}
	return defaultSearchURL
}

func (f *Fetcher) concurrency() int {
	if f != nil && f.Concurrency > 0 {
		return f.Concurrency
	}
	return defaultConcurrency
}

func (f *Fetcher) batchSize() int {
	if f != nil && f.BatchSize > 0 {
		return f.BatchSize
	}
	return defaultBatchSize
}

func (f *Fetcher) batchDelay() time.Duration {
	if f != nil && f.BatchDelay >= 0 {
		return f.BatchDelay
	}
	return defaultBatchDelay
}

func (f *Fetcher) userAgent() string {
	if f != nil && strings.TrimSpace(f.UserAgent) != "" {
		return f.UserAgent
	}
	return defaultUserAgent
}

// FetchPlaylist ensures audio and art files exist locally for all tracks in pl.
// It batches iTunes Lookup requests for known itunes_ids, falls back to search only if
// an ID is 0 or delisted, and downloads media with bounded concurrency.
func (f *Fetcher) FetchPlaylist(ctx context.Context, pl *Playlist, opts FetchOptions, onProgress func(TrackProgress)) FetchResult {
	res := FetchResult{}
	if pl == nil {
		return res
	}
	res.PlaylistID = pl.ID
	if pl.EffectiveKind() != KindMusic {
		return res
	}
	res.Total = len(pl.Tracks)
	tracks := make([]Track, len(pl.Tracks))
	copy(tracks, pl.Tracks)
	res.UpdatedTracks = tracks

	if len(tracks) == 0 {
		return res
	}

	if pl.BaseDir == "" {
		for i, tr := range tracks {
			err := errors.New("playlist base directory is empty")
			res.Failed++
			res.Failures = append(res.Failures, TrackFailure{
				PlaylistID:  pl.ID,
				TrackTitle:  tr.Title,
				TrackArtist: tr.Artist,
				Reason:      err.Error(),
			})
			if onProgress != nil {
				onProgress(TrackProgress{
					PlaylistID:    pl.ID,
					PlaylistTitle: pl.Title,
					TrackTitle:    tr.Title,
					TrackArtist:   tr.Artist,
					Status:        "failed",
					TrackIndex:    i + 1,
					TotalTracks:   len(tracks),
					Err:           err,
				})
			}
		}
		return res
	}

	audioDir := filepath.Join(pl.BaseDir, "audio")
	artDir := filepath.Join(pl.BaseDir, "art")
	if err := os.MkdirAll(audioDir, 0755); err != nil {
		for i, tr := range tracks {
			res.Failed++
			res.Failures = append(res.Failures, TrackFailure{
				PlaylistID:  pl.ID,
				TrackTitle:  tr.Title,
				TrackArtist: tr.Artist,
				Reason:      err.Error(),
			})
			if onProgress != nil {
				onProgress(TrackProgress{
					PlaylistID:    pl.ID,
					PlaylistTitle: pl.Title,
					TrackTitle:    tr.Title,
					TrackArtist:   tr.Artist,
					Status:        "failed",
					TrackIndex:    i + 1,
					TotalTracks:   len(tracks),
					Err:           err,
				})
			}
		}
		return res
	}
	if err := os.MkdirAll(artDir, 0755); err != nil {
		for i, tr := range tracks {
			res.Failed++
			res.Failures = append(res.Failures, TrackFailure{
				PlaylistID:  pl.ID,
				TrackTitle:  tr.Title,
				TrackArtist: tr.Artist,
				Reason:      err.Error(),
			})
			if onProgress != nil {
				onProgress(TrackProgress{
					PlaylistID:    pl.ID,
					PlaylistTitle: pl.Title,
					TrackTitle:    tr.Title,
					TrackArtist:   tr.Artist,
					Status:        "failed",
					TrackIndex:    i + 1,
					TotalTracks:   len(tracks),
					Err:           err,
				})
			}
		}
		return res
	}

	needed := make([]int, 0, len(tracks))
	idSet := make(map[int64]struct{})
	var lookupIDs []int64

	for i := range tracks {
		if ctx.Err() != nil {
			break
		}
		tr := &tracks[i]
		audioRel, artRel := resolveTrackRelPaths(tr)
		if !opts.Force && tr.ITunesID != 0 && audioRel != "" && artRel != "" {
			tmp := *tr
			tmp.AudioFile = audioRel
			tmp.ArtFile = artRel
			if IsTrackReady(pl.BaseDir, tmp) {
				if tr.AudioFile == "" {
					tr.AudioFile = audioRel
					res.TracksUpdated = true
				}
				if tr.ArtFile == "" {
					tr.ArtFile = artRel
					res.TracksUpdated = true
				}
				res.Cached++
				if onProgress != nil {
					onProgress(TrackProgress{
						PlaylistID:    pl.ID,
						PlaylistTitle: pl.Title,
						TrackTitle:    tr.Title,
						TrackArtist:   tr.Artist,
						Status:        "cached",
						TrackIndex:    i + 1,
						TotalTracks:   len(tracks),
					})
				}
				continue
			}
		}
		needed = append(needed, i)
		if tr.ITunesID != 0 {
			if _, ok := idSet[tr.ITunesID]; !ok {
				idSet[tr.ITunesID] = struct{}{}
				lookupIDs = append(lookupIDs, tr.ITunesID)
			}
		}
	}

	lookupMap := make(map[int64]itunesResult, len(lookupIDs))
	if len(lookupIDs) > 0 && ctx.Err() == nil {
		bs := f.batchSize()
		for start := 0; start < len(lookupIDs); start += bs {
			if ctx.Err() != nil {
				break
			}
			if start > 0 && f.batchDelay() > 0 {
				if err := sleepWithContext(ctx, f.batchDelay()); err != nil {
					break
				}
			}
			end := start + bs
			if end > len(lookupIDs) {
				end = len(lookupIDs)
			}
			batchResults, err := f.lookupBatch(ctx, lookupIDs[start:end])
			if err == nil {
				for _, r := range batchResults {
					if r.TrackID != 0 && r.PreviewURL != "" {
						lookupMap[r.TrackID] = r
					}
				}
			}
		}
	}

	if len(needed) > 0 && ctx.Err() == nil {
		sem := make(chan struct{}, f.concurrency())
		var wg sync.WaitGroup
		var mu sync.Mutex

		for _, idx := range needed {
			if ctx.Err() != nil {
				break
			}
			wg.Add(1)
			go func(trackIdx int) {
				defer wg.Done()

				select {
				case sem <- struct{}{}:
				case <-ctx.Done():
					return
				}
				defer func() { <-sem }()

				if ctx.Err() != nil {
					return
				}

				mu.Lock()
				tr := tracks[trackIdx]
				mu.Unlock()

				updatedTrack, changed, err := f.fetchSingleTrack(ctx, pl.BaseDir, tr, lookupMap, opts.Force)

				mu.Lock()
				defer mu.Unlock()
				if err != nil {
					if errors.Is(err, context.Canceled) || ctx.Err() != nil {
						return
					}
					res.Failed++
					res.Failures = append(res.Failures, TrackFailure{
						PlaylistID:  pl.ID,
						TrackTitle:  tr.Title,
						TrackArtist: tr.Artist,
						Reason:      err.Error(),
					})
					if onProgress != nil {
						onProgress(TrackProgress{
							PlaylistID:    pl.ID,
							PlaylistTitle: pl.Title,
							TrackTitle:    tr.Title,
							TrackArtist:   tr.Artist,
							Status:        "failed",
							TrackIndex:    trackIdx + 1,
							TotalTracks:   len(tracks),
							Err:           err,
						})
					}
					return
				}

				tracks[trackIdx] = updatedTrack
				if changed {
					res.TracksUpdated = true
				}
				res.Downloaded++
				if onProgress != nil {
					onProgress(TrackProgress{
						PlaylistID:    pl.ID,
						PlaylistTitle: pl.Title,
						TrackTitle:    updatedTrack.Title,
						TrackArtist:   updatedTrack.Artist,
						Status:        "downloaded",
						TrackIndex:    trackIdx + 1,
						TotalTracks:   len(tracks),
					})
				}
			}(idx)
		}
		wg.Wait()
	}

	res.UpdatedTracks = tracks

	if res.TracksUpdated && pl.JSONPath != "" && ctx.Err() == nil {
		updatedPL := *pl
		updatedPL.Tracks = tracks
		if err := writePlaylistJSON(pl.JSONPath, &updatedPL); err != nil {
			// Non-fatal for already-downloaded media, though worth noting if nothing else failed.
			res.Failures = append(res.Failures, TrackFailure{
				PlaylistID:  pl.ID,
				TrackTitle:  "playlist.json",
				TrackArtist: pl.Title,
				Reason:      fmt.Sprintf("failed updating playlist.json: %v", err),
			})
		}
	}

	return res
}

func resolveTrackRelPaths(tr *Track) (audioRel, artRel string) {
	audioRel = strings.TrimSpace(tr.AudioFile)
	artRel = strings.TrimSpace(tr.ArtFile)
	if audioRel == "" && tr.ITunesID != 0 {
		audioRel = fmt.Sprintf("audio/%d.m4a", tr.ITunesID)
	}
	if artRel == "" && tr.ITunesID != 0 {
		artRel = fmt.Sprintf("art/%d.jpg", tr.ITunesID)
	}
	return audioRel, artRel
}

func (f *Fetcher) fetchSingleTrack(
	ctx context.Context,
	baseDir string,
	tr Track,
	lookupMap map[int64]itunesResult,
	force bool,
) (Track, bool, error) {
	var match itunesResult
	var found bool

	if tr.ITunesID != 0 {
		match, found = lookupMap[tr.ITunesID]
	}
	if !found {
		searched, err := f.searchITunes(ctx, tr.Artist, tr.Title, 10)
		if err != nil {
			return tr, false, err
		}
		match = *searched
	}

	changed := false
	if tr.ITunesID == 0 || strings.TrimSpace(tr.AudioFile) == "" || strings.TrimSpace(tr.ArtFile) == "" {
		if tr.ITunesID == 0 {
			tr.ITunesID = match.TrackID
		}
		if strings.TrimSpace(tr.AudioFile) == "" {
			tr.AudioFile = fmt.Sprintf("audio/%d.m4a", tr.ITunesID)
		}
		if strings.TrimSpace(tr.ArtFile) == "" {
			tr.ArtFile = fmt.Sprintf("art/%d.jpg", tr.ITunesID)
		}
		if tr.Year == 0 && len(match.ReleaseDate) >= 4 {
			if yr, err := strconv.Atoi(match.ReleaseDate[:4]); err == nil {
				tr.Year = yr
			}
		}
		changed = true
	}

	audioPath, artPath := TrackAssetPaths(baseDir, tr)
	if audioPath == "" || artPath == "" {
		return tr, changed, errors.New("missing audio_file or art_file path")
	}

	if force || !FileNonEmpty(audioPath) {
		if err := os.MkdirAll(filepath.Dir(audioPath), 0755); err != nil {
			return tr, changed, err
		}
		if err := f.downloadFile(ctx, match.PreviewURL, audioPath); err != nil {
			return tr, changed, fmt.Errorf("audio download: %w", err)
		}
	}

	if force || !FileNonEmpty(artPath) {
		if strings.TrimSpace(match.ArtworkURL) == "" {
			return tr, changed, errors.New("no artwork URL returned by iTunes")
		}
		if err := os.MkdirAll(filepath.Dir(artPath), 0755); err != nil {
			return tr, changed, err
		}
		hiRes := strings.Replace(match.ArtworkURL, "100x100bb", "600x600bb", 1)
		if err := f.downloadFile(ctx, hiRes, artPath); err != nil {
			if hiRes == match.ArtworkURL {
				return tr, changed, fmt.Errorf("art download: %w", err)
			}
			if err2 := f.downloadFile(ctx, match.ArtworkURL, artPath); err2 != nil {
				return tr, changed, fmt.Errorf("art download: %w", err2)
			}
		}
	}

	return tr, changed, nil
}

func (f *Fetcher) lookupBatch(ctx context.Context, ids []int64) ([]itunesResult, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	parts := make([]string, len(ids))
	for i, id := range ids {
		parts[i] = strconv.FormatInt(id, 10)
	}
	apiURL := fmt.Sprintf("%s?id=%s&entity=song", f.lookupURL(), strings.Join(parts, ","))

	respBody, err := f.getJSONWithRetry(ctx, apiURL)
	if err != nil {
		return nil, err
	}
	var parsed itunesSearchResp
	if err := json.Unmarshal(respBody, &parsed); err != nil {
		return nil, err
	}
	return parsed.Results, nil
}

func (f *Fetcher) searchITunes(ctx context.Context, artist, title string, limit int) (*itunesResult, error) {
	if limit < 1 {
		limit = 1
	}
	term := url.QueryEscape(strings.TrimSpace(artist + " " + title))
	apiURL := fmt.Sprintf("%s?term=%s&media=music&entity=song&limit=%d", f.searchURL(), term, limit)

	respBody, err := f.getJSONWithRetry(ctx, apiURL)
	if err != nil {
		return nil, err
	}
	var parsed itunesSearchResp
	if err := json.Unmarshal(respBody, &parsed); err != nil {
		return nil, err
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
	return nil, errors.New("no iTunes song result with previewUrl found")
}

func (f *Fetcher) getJSONWithRetry(ctx context.Context, apiURL string) ([]byte, error) {
	var lastErr error
	for attempt := 0; attempt < 4; attempt++ {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if attempt > 0 {
			backoff := time.Duration(1<<uint(attempt-1)) * time.Second
			if err := sleepWithContext(ctx, backoff); err != nil {
				return nil, err
			}
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, apiURL, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("User-Agent", f.userAgent())

		resp, err := f.client().Do(req)
		if err != nil {
			lastErr = err
			continue
		}
		body, readErr := io.ReadAll(resp.Body)
		_ = resp.Body.Close()

		if resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500 {
			lastErr = fmt.Errorf("iTunes API returned HTTP %d", resp.StatusCode)
			continue
		}
		if resp.StatusCode != http.StatusOK {
			return nil, fmt.Errorf("iTunes API returned HTTP %d", resp.StatusCode)
		}
		if readErr != nil {
			lastErr = readErr
			continue
		}
		return body, nil
	}
	if lastErr == nil {
		lastErr = errors.New("iTunes API request failed")
	}
	return nil, lastErr
}

func (f *Fetcher) downloadFile(ctx context.Context, srcURL, destPath string) error {
	var lastErr error
	for attempt := 0; attempt < 3; attempt++ {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if attempt > 0 {
			backoff := time.Duration(attempt) * 500 * time.Millisecond
			if err := sleepWithContext(ctx, backoff); err != nil {
				return err
			}
		}

		req, err := http.NewRequestWithContext(ctx, http.MethodGet, srcURL, nil)
		if err != nil {
			return err
		}
		req.Header.Set("User-Agent", f.userAgent())

		resp, err := f.client().Do(req)
		if err != nil {
			lastErr = err
			continue
		}

		if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500 {
			_ = resp.Body.Close()
			lastErr = fmt.Errorf("HTTP %d for %s", resp.StatusCode, srcURL)
			continue
		}
		if resp.StatusCode != http.StatusOK {
			_ = resp.Body.Close()
			return fmt.Errorf("HTTP %d for %s", resp.StatusCode, srcURL)
		}

		tmpFile, err := os.CreateTemp(filepath.Dir(destPath), ".dl-*.tmp")
		if err != nil {
			_ = resp.Body.Close()
			return err
		}
		tmpPath := tmpFile.Name()
		n, copyErr := io.Copy(tmpFile, resp.Body)
		_ = resp.Body.Close()
		closeErr := tmpFile.Close()

		if copyErr != nil {
			_ = os.Remove(tmpPath)
			lastErr = copyErr
			continue
		}
		if closeErr != nil {
			_ = os.Remove(tmpPath)
			return closeErr
		}
		if n == 0 {
			_ = os.Remove(tmpPath)
			lastErr = fmt.Errorf("empty response from %s", srcURL)
			continue
		}
		if err := os.Rename(tmpPath, destPath); err != nil {
			_ = os.Remove(tmpPath)
			return err
		}
		return nil
	}
	if lastErr == nil {
		lastErr = fmt.Errorf("failed downloading %s", srcURL)
	}
	return lastErr
}

func writePlaylistJSON(path string, pl *Playlist) error {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(pl); err != nil {
		return err
	}
	tmpFile, err := os.CreateTemp(filepath.Dir(path), ".playlist-*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmpFile.Name()
	if _, err := tmpFile.Write(buf.Bytes()); err != nil {
		_ = tmpFile.Close()
		_ = os.Remove(tmpPath)
		return err
	}
	if err := tmpFile.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	if err := os.Rename(tmpPath, path); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	return nil
}

func normalizeArtist(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	replacer := strings.NewReplacer("\"", "", "'", "", "*", "", ".", "")
	return replacer.Replace(s)
}

func sleepWithContext(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return ctx.Err()
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

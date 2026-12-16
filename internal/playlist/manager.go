package playlist

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"
)

// ErrDownloadInProgress is returned by DownloadManager.Start when a job is already active.
var ErrDownloadInProgress = errors.New("a playlist download is already in progress")

// DownloadStatus describes the current or most recent playlist download job.
type DownloadStatus struct {
	Active            bool           `json:"active"`
	Status            string         `json:"status"` // "idle", "running", "completed", "cancelled", "failed"
	TargetPlaylistIDs []string       `json:"target_playlist_ids,omitempty"`
	CurrentPlaylistID string         `json:"current_playlist_id,omitempty"`
	CurrentTitle      string         `json:"current_title,omitempty"`
	CurrentTrack      string         `json:"current_track,omitempty"`
	CompletedTracks   int            `json:"completed_tracks"`
	DownloadedTracks  int            `json:"downloaded_tracks"`
	CachedTracks      int            `json:"cached_tracks"`
	FailedTracks      int            `json:"failed_tracks"`
	TotalTracks       int            `json:"total_tracks"`
	Error             string         `json:"error,omitempty"`
	Failures          []TrackFailure `json:"failures,omitempty"`
	UpdatedAt         time.Time      `json:"updated_at"`
}

// DownloadManager coordinates background playlist media downloads for the Host UI.
type DownloadManager struct {
	mu        sync.Mutex
	fetcher   *Fetcher
	onUpdated func(playlistID string, tracks []Track)
	status    DownloadStatus
	cancel    context.CancelFunc
}

// NewDownloadManager creates a DownloadManager using fetcher and optional track update callback.
func NewDownloadManager(fetcher *Fetcher, onUpdated func(string, []Track)) *DownloadManager {
	if fetcher == nil {
		fetcher = NewFetcher()
	}
	return &DownloadManager{
		fetcher:   fetcher,
		onUpdated: onUpdated,
		status: DownloadStatus{
			Status:    "idle",
			UpdatedAt: time.Now(),
		},
	}
}

// Start begins downloading media for the given playlists in the background.
// Callers pass playlists; Start deep-copies them to avoid mutating caller-owned slices.
func (m *DownloadManager) Start(playlists []*Playlist, force bool) (DownloadStatus, error) {
	m.mu.Lock()
	if m.status.Active {
		m.mu.Unlock()
		return DownloadStatus{}, ErrDownloadInProgress
	}

	copies := make([]*Playlist, 0, len(playlists))
	targetIDs := make([]string, 0, len(playlists))
	totalTracks := 0
	for _, pl := range playlists {
		if pl == nil || pl.EffectiveKind() != KindMusic {
			continue
		}
		cp := pl.Clone()
		copies = append(copies, cp)
		targetIDs = append(targetIDs, cp.ID)
		totalTracks += len(cp.Tracks)
	}

	if len(copies) == 0 {
		m.status = DownloadStatus{
			Active:    false,
			Status:    "completed",
			UpdatedAt: time.Now(),
		}
		snap := cloneDownloadStatus(m.status)
		m.mu.Unlock()
		return snap, nil
	}

	ctx, cancel := context.WithCancel(context.Background())
	m.cancel = cancel
	m.status = DownloadStatus{
		Active:            true,
		Status:            "running",
		TargetPlaylistIDs: targetIDs,
		CurrentPlaylistID: copies[0].ID,
		CurrentTitle:      copies[0].Title,
		TotalTracks:       totalTracks,
		UpdatedAt:         time.Now(),
	}
	snap := cloneDownloadStatus(m.status)
	m.mu.Unlock()

	go m.run(ctx, copies, force)
	return snap, nil
}

func (m *DownloadManager) run(ctx context.Context, playlists []*Playlist, force bool) {
	for _, pl := range playlists {
		if ctx.Err() != nil {
			break
		}

		m.mu.Lock()
		m.status.CurrentPlaylistID = pl.ID
		m.status.CurrentTitle = pl.Title
		m.status.CurrentTrack = ""
		m.status.UpdatedAt = time.Now()
		m.mu.Unlock()

		res := m.fetcher.FetchPlaylist(ctx, pl, FetchOptions{Force: force}, func(tp TrackProgress) {
			m.mu.Lock()
			defer m.mu.Unlock()

			m.status.CurrentPlaylistID = tp.PlaylistID
			m.status.CurrentTitle = tp.PlaylistTitle
			if tp.TrackArtist != "" {
				m.status.CurrentTrack = fmt.Sprintf("%s — %s", tp.TrackArtist, tp.TrackTitle)
			} else {
				m.status.CurrentTrack = tp.TrackTitle
			}
			m.status.CompletedTracks++
			switch tp.Status {
			case "downloaded":
				m.status.DownloadedTracks++
			case "cached":
				m.status.CachedTracks++
			case "failed":
				m.status.FailedTracks++
			}
			m.status.UpdatedAt = time.Now()
		})

		if res.TracksUpdated && m.onUpdated != nil {
			m.onUpdated(pl.ID, res.UpdatedTracks)
		}

		if len(res.Failures) > 0 {
			m.mu.Lock()
			m.status.Failures = append(m.status.Failures, res.Failures...)
			m.status.UpdatedAt = time.Now()
			m.mu.Unlock()
		}
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	wasCancelled := ctx.Err() != nil
	if m.cancel != nil {
		m.cancel()
		m.cancel = nil
	}
	m.status.Active = false
	m.status.CurrentTrack = ""
	if wasCancelled {
		m.status.Status = "cancelled"
		m.status.Error = "Download cancelled"
	} else if m.status.DownloadedTracks == 0 && m.status.CachedTracks == 0 && m.status.FailedTracks > 0 {
		m.status.Status = "failed"
		if len(m.status.Failures) > 0 {
			m.status.Error = m.status.Failures[0].Reason
		} else {
			m.status.Error = "All track downloads failed"
		}
	} else {
		m.status.Status = "completed"
		if m.status.FailedTracks > 0 {
			m.status.Error = fmt.Sprintf("%d track(s) failed to download", m.status.FailedTracks)
		}
	}
	m.status.UpdatedAt = time.Now()
}

// Cancel stops an active download job, if any, and returns the current status snapshot.
func (m *DownloadManager) Cancel() DownloadStatus {
	m.mu.Lock()
	cancel := m.cancel
	if cancel != nil && m.status.Active {
		m.status.Status = "cancelled"
		m.status.UpdatedAt = time.Now()
	}
	snap := cloneDownloadStatus(m.status)
	m.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	return snap
}

// Status returns a snapshot of the current download job status.
func (m *DownloadManager) Status() DownloadStatus {
	m.mu.Lock()
	defer m.mu.Unlock()
	return cloneDownloadStatus(m.status)
}

func cloneDownloadStatus(s DownloadStatus) DownloadStatus {
	cp := s
	if len(s.TargetPlaylistIDs) > 0 {
		cp.TargetPlaylistIDs = append([]string(nil), s.TargetPlaylistIDs...)
	}
	if len(s.Failures) > 0 {
		cp.Failures = append([]TrackFailure(nil), s.Failures...)
	}
	return cp
}

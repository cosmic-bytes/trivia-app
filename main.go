package main

import (
	"context"
	"embed"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"music-trivia/internal/game"
	"music-trivia/internal/playlist"
	"music-trivia/internal/server"
)

//go:embed web/*
var webFS embed.FS

func resolveDefaultPlaylistsDir(flagVal string, explicitlySet bool) string {
	if explicitlySet {
		return flagVal
	}
	if _, err := os.Stat(flagVal); err == nil {
		return flagVal
	}
	if exePath, err := os.Executable(); err == nil {
		candidate := filepath.Join(filepath.Dir(exePath), "playlists")
		if _, err := os.Stat(candidate); err == nil {
			return candidate
		}
	}
	return flagVal
}

func main() {
	if len(os.Args) > 1 && os.Args[1] == "fetch" {
		os.Exit(runFetchCLI(os.Args[2:], os.Stdout, os.Stderr))
	}

	port := flag.Int("port", 8080, "HTTP server port")
	playlistsDir := flag.String("playlists", "./playlists", "Path to playlists directory")
	hostOverride := flag.String("host", "", "Override detected LAN IP address")
	hostPIN := flag.String("host-pin", "", "Optional PIN required for /host, host WebSocket, and /api/downloads (or set HOST_PIN env var)")
	noDownloads := flag.Bool("no-downloads", false, "Disable HTTP playlist downloads (/api/downloads)")
	flag.Usage = func() {
		out := flag.CommandLine.Output()
		fmt.Fprintf(out, "Usage: %s [flags]\n", os.Args[0])
		fmt.Fprintf(out, "       %s fetch [-playlists dir] [-force] [-concurrency 4] [-list] [playlist-id ...]\n\n", os.Args[0])
		fmt.Fprintln(out, "Server flags:")
		flag.PrintDefaults()
	}
	flag.Parse()

	playlistsFlagSet := false
	flag.Visit(func(f *flag.Flag) {
		if f.Name == "playlists" {
			playlistsFlagSet = true
		}
	})
	resolvedDir := resolveDefaultPlaylistsDir(*playlistsDir, playlistsFlagSet)

	playlists, order, err := playlist.Load(resolvedDir)
	if err != nil {
		log.Fatalf("Failed to load playlists from %s: %v", resolvedDir, err)
	}

	lanIP := strings.TrimSpace(*hostOverride)
	if lanIP == "" {
		lanIP = server.DetectLANIP()
	}

	hostURL := fmt.Sprintf("http://%s:%d/host", lanIP, *port)
	playURL := fmt.Sprintf("http://%s:%d/play", lanIP, *port)

	effectivePIN := strings.TrimSpace(*hostPIN)
	if effectivePIN == "" {
		effectivePIN = strings.TrimSpace(os.Getenv("HOST_PIN"))
	}

	hub := game.NewHub(playlists, order)
	router := server.NewRouterWithOptions(hub, webFS, resolvedDir, playURL, server.RouterOptions{
		HostPIN:          effectivePIN,
		DisableDownloads: *noDownloads,
	})

	readyPlaylists := 0
	missingPlaylists := 0
	for _, id := range order {
		r := playlist.CheckReadiness(playlists[id])
		if r.Total > 0 && r.Missing == 0 {
			readyPlaylists++
		} else if r.Missing > 0 {
			missingPlaylists++
		}
	}

	fmt.Println("========================================")
	fmt.Println("  Party Trivia (LAN Server)")
	fmt.Println("========================================")
	if len(order) == 0 {
		fmt.Printf("  Packs loaded: 0 (checked %s)\n", resolvedDir)
	} else if missingPlaylists == 0 {
		fmt.Printf("  Packs loaded: %d (all ready)\n", len(order))
	} else {
		fmt.Printf("  Packs loaded: %d (%d ready, %d need download)\n", len(order), readyPlaylists, missingPlaylists)
	}
	for _, id := range order {
		pl := playlists[id]
		r := playlist.CheckReadiness(pl)
		unit := "tracks"
		if pl.EffectiveKind() == playlist.KindTrivia {
			unit = "questions"
		}
		if r.Missing == 0 && r.Total > 0 {
			fmt.Printf("    - %s (%s, %d %s)\n", pl.Title, pl.ID, r.Total, unit)
		} else {
			fmt.Printf("    - %s (%s, %d/%d ready)\n", pl.Title, pl.ID, r.Ready, r.Total)
		}
	}
	if missingPlaylists > 0 {
		fmt.Println("----------------------------------------")
		fmt.Println("  Tip: Download songs & artwork in the Host Lobby")
		fmt.Println("       or run: ./music-trivia fetch")
	}
	fmt.Println("----------------------------------------")
	if effectivePIN != "" {
		fmt.Println("  Host PIN:      enabled")
	}
	if *noDownloads {
		fmt.Println("  HTTP Downloads: disabled (-no-downloads)")
	}
	fmt.Printf("  Host Screen:   %s\n", hostURL)
	fmt.Printf("  Player Join:   %s\n", playURL)
	fmt.Println("========================================")

	addr := fmt.Sprintf(":%d", *port)
	srv := &http.Server{
		Addr:              addr,
		Handler:           router,
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	if err := srv.ListenAndServe(); err != nil {
		log.Fatalf("Server failed: %v", err)
	}
}

func runFetchCLI(args []string, stdout, stderr io.Writer) int {
	return runFetchCLIWithFetcher(args, stdout, stderr, nil)
}

func runFetchCLIWithFetcher(args []string, stdout, stderr io.Writer, customFetcher *playlist.Fetcher) int {
	fs := flag.NewFlagSet("fetch", flag.ContinueOnError)
	fs.SetOutput(stderr)
	playlistsDir := fs.String("playlists", "./playlists", "Path to playlists directory")
	force := fs.Bool("force", false, "Re-download and overwrite existing audio and art files")
	concurrency := fs.Int("concurrency", 4, "Concurrent media downloads")
	listOnly := fs.Bool("list", false, "List playlists and download readiness without fetching")

	fs.Usage = func() {
		fmt.Fprintln(stderr, "Usage: music-trivia fetch [-playlists dir] [-force] [-concurrency 4] [-list] [playlist-id ...]")
		fs.PrintDefaults()
	}

	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}

	playlistsFlagSet := false
	fs.Visit(func(f *flag.Flag) {
		if f.Name == "playlists" {
			playlistsFlagSet = true
		}
	})
	resolvedDir := resolveDefaultPlaylistsDir(*playlistsDir, playlistsFlagSet)

	playlists, order, err := playlist.Load(resolvedDir)
	if err != nil {
		fmt.Fprintf(stderr, "Failed loading playlists from %s: %v\n", resolvedDir, err)
		return 1
	}
	if len(order) == 0 {
		fmt.Fprintf(stderr, "No playlists found in %s.\n", resolvedDir)
		return 1
	}

	if *listOnly {
		fmt.Fprintf(stdout, "Playlists in %s (%d):\n", resolvedDir, len(order))
		for _, id := range order {
			pl := playlists[id]
			r := playlist.CheckReadiness(pl)
			status := "ready"
			if r.Total == 0 {
				status = "empty"
			} else if r.Missing > 0 {
				status = fmt.Sprintf("%d/%d ready", r.Ready, r.Total)
			}
			kindTag := pl.EffectiveKind()
			fmt.Fprintf(stdout, "  %-28s %-34s %-8s [%s]\n", pl.ID, pl.Title, kindTag, status)
		}
		return 0
	}

	reqIDs := fs.Args()
	var targets []*playlist.Playlist
	if len(reqIDs) == 0 || (len(reqIDs) == 1 && reqIDs[0] == "all") {
		targets = make([]*playlist.Playlist, 0, len(order))
		for _, id := range order {
			pl := playlists[id]
			if pl.EffectiveKind() == playlist.KindMusic {
				targets = append(targets, pl)
			}
		}
	} else {
		seen := make(map[string]struct{}, len(reqIDs))
		for _, id := range reqIDs {
			clean := strings.TrimSpace(id)
			if clean == "" {
				continue
			}
			if _, dup := seen[clean]; dup {
				continue
			}
			seen[clean] = struct{}{}
			pl, ok := playlists[clean]
			if !ok {
				fmt.Fprintf(stderr, "Playlist %q not found in %s.\nAvailable IDs: %s\n", clean, resolvedDir, strings.Join(order, ", "))
				return 1
			}
			targets = append(targets, pl)
		}
	}

	if len(targets) == 0 {
		fmt.Fprintln(stderr, "No matching playlists selected.")
		return 1
	}

	fetcher := customFetcher
	if fetcher == nil {
		fetcher = playlist.NewFetcher()
		fetcher.Concurrency = *concurrency
	} else if *concurrency > 0 {
		fetcher.Concurrency = *concurrency
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	var totalDownloaded, totalCached, totalFailed int
	for i, pl := range targets {
		if ctx.Err() != nil {
			break
		}
		fmt.Fprintf(stdout, "[%d/%d] %s (%s, %d tracks)\n", i+1, len(targets), pl.Title, pl.ID, len(pl.Tracks))
		res := fetcher.FetchPlaylist(ctx, pl, playlist.FetchOptions{Force: *force}, func(tp playlist.TrackProgress) {
			switch tp.Status {
			case "downloaded":
				fmt.Fprintf(stdout, "  [ok] %s - %s\n", tp.TrackArtist, tp.TrackTitle)
			case "failed":
				fmt.Fprintf(stderr, "  [fail] %s - %s: %v\n", tp.TrackArtist, tp.TrackTitle, tp.Err)
			}
		})
		totalDownloaded += res.Downloaded
		totalCached += res.Cached
		totalFailed += res.Failed
		fmt.Fprintf(stdout, "  -> downloaded=%d cached=%d failed=%d\n", res.Downloaded, res.Cached, res.Failed)
	}

	fmt.Fprintf(stdout, "Summary: downloaded=%d cached=%d failed=%d\n", totalDownloaded, totalCached, totalFailed)
	if ctx.Err() != nil {
		fmt.Fprintln(stderr, "Fetch cancelled.")
		return 1
	}
	if totalFailed > 0 {
		return 1
	}
	return 0
}

package main

import (
	"embed"
	"flag"
	"fmt"
	"log"
	"net/http"
	"strings"
	"time"

	"music-trivia/internal/game"
	"music-trivia/internal/playlist"
	"music-trivia/internal/server"
)

//go:embed web/*
var webFS embed.FS

func main() {
	port := flag.Int("port", 8080, "HTTP server port")
	playlistsDir := flag.String("playlists", "./playlists", "Path to playlists directory")
	hostOverride := flag.String("host", "", "Override detected LAN IP address")
	flag.Parse()

	playlists, order, err := playlist.Load(*playlistsDir)
	if err != nil {
		log.Fatalf("Failed to load playlists from %s: %v", *playlistsDir, err)
	}

	lanIP := strings.TrimSpace(*hostOverride)
	if lanIP == "" {
		lanIP = server.DetectLANIP()
	}

	hostURL := fmt.Sprintf("http://%s:%d/host", lanIP, *port)
	playURL := fmt.Sprintf("http://%s:%d/play", lanIP, *port)

	hub := game.NewHub(playlists, order)
	router := server.NewRouter(hub, webFS, *playlistsDir, playURL)

	fmt.Println("========================================")
	fmt.Println("  Party Music Trivia (LAN Server)")
	fmt.Println("========================================")
	fmt.Printf("  Playlists loaded: %d\n", len(order))
	for _, id := range order {
		pl := playlists[id]
		fmt.Printf("    - %s (%s, %d tracks)\n", pl.Title, pl.ID, len(pl.Tracks))
	}
	fmt.Println("----------------------------------------")
	fmt.Printf("  Host Screen:   %s\n", hostURL)
	fmt.Printf("  Player Join:   %s\n", playURL)
	fmt.Println("========================================")

	addr := fmt.Sprintf(":%d", *port)
	srv := &http.Server{
		Addr:              addr,
		Handler:           router,
		ReadHeaderTimeout: 10 * time.Second,
	}
	if err := srv.ListenAndServe(); err != nil {
		log.Fatalf("Server failed: %v", err)
	}
}

---
name: add-playlist
description: >-
  Creates, populates, audits, and validates a new offline music trivia playlist
  under ./playlists/<id>/. Use this skill whenever the user asks to add,
  create, or generate a new playlist or track pack in this repository.
---

# Add a New Music Trivia Playlist

Follow these steps to create a new offline trivia pack in `./playlists/<id>/`.

## 1. Gather Inputs

Confirm or infer these details from the user's request. If the user did not specify a theme, ask briefly before generating tracks.

- **Theme / Era / Vibe**: e.g., `"1980s Synthpop & New Wave"`, `"Classic Rock Anthems"`, `"90s R&B"`.
- **Playlist ID (`id`)**: Lowercase kebab-case folder name (e.g., `80s-synthpop`). Check `./playlists/` first so it does not collide with an existing playlist unless intentionally updating one.
- **Display Title (`title`)**: Human-readable title shown in the host lobby dropdown.
- **Track Count**: Default to **25** tracks (matches existing playlists and pairs cleanly with the lobby's `5`, `10`, `15`, `20`, and `All` song-count presets).
- **`artist` Field Convention**:
  - Standard music playlists: recording artist or band (e.g., `"The Killers"`).
  - Soundtrack / media-themed playlists (like `bollywood`, `disney-movies`, `90s-2000s-tv-themes`, or `legend-of-zelda`): the movie, TV show, or video game title so "Guess the Artist / Show / Movie" questions play naturally.

## 2. Draft `./playlists/<id>/playlist.json`

Create `./playlists/<id>/playlist.json` using this exact schema, initializing `itunes_id` to `0` and `audio_file`/`art_file` to `""`:

```json
{
  "id": "<id>",
  "title": "<Human-Readable Title>",
  "tracks": [
    {
      "itunes_id": 0,
      "title": "<Clean Track Title>",
      "artist": "<Artist or Media Title>",
      "year": 1995,
      "audio_file": "",
      "art_file": "",
      "title_distractors": ["<Wrong Title 1>", "<Wrong Title 2>", "<Wrong Title 3>"],
      "artist_distractors": ["<Wrong Artist 1>", "<Wrong Artist 2>", "<Wrong Artist 3>"]
    }
  ]
}
```

### Curation Rules

- Pick iconic, recognizable tracks that are widely available on Apple Music / iTunes.
- Avoid duplicate songs (same track or title+artist pair) within the playlist.
- Keep `title` and `artist` clean for trivia display (avoid `(Remastered)`, `(2011 Mix)`, `[Radio Edit]`, etc.).
- Provide **exactly 3** `title_distractors` and **exactly 3** `artist_distractors` per track:
  - Must be plausible, era- and genre-matched wrong answers.
  - All 3 distractors plus the correct answer must be case-insensitively unique.

## 3. Fetch Audio & Artwork

Run the repository prep script (requires internet access to `itunes.apple.com` and Apple media CDNs):

```bash
go run ./scripts/prep_playlist.go -input playlists/<id>/playlist.json
```

Useful optional flags:
- `-limit 15`: inspect more iTunes search results per track.
- `-force`: re-download and overwrite cached `.m4a` and `.jpg` files.

Note: `playlists/*/audio/` and `playlists/*/art/` are gitignored, while `playlists/<id>/playlist.json` is tracked in git.

## 4. Audit iTunes Matches

`scripts/prep_playlist.go` prints `OK -> id=<trackId> (<artistName> - <trackName>)` for every track. Inspect every line carefully:

- Watch for **karaoke, tribute, cover, remix, live, lofi, or re-recorded** versions (the script filters common tokens, but its fallback picks the first result with a `previewUrl` if no clean artist match is found).
- Watch for **wrong-artist fallbacks** or **duplicate `itunes_id`s** across tracks.
- For **soundtrack / movie / TV / game playlists**, verify the matched `trackName` and album belong to the intended title rather than an unrelated song or cover, since `artist` holds the media title rather than the iTunes `artistName`.

### Fixing a Bad Match

1. Query iTunes directly with a more specific search term (e.g., adding the recording artist, composer, or film name):
   ```text
   https://itunes.apple.com/search?term=<specific+query>&media=music&entity=song&limit=15
   ```
2. Select the genuine `trackId` with a valid `previewUrl` and `artworkUrl100`.
3. Download `previewUrl` to `playlists/<id>/audio/<trackId>.m4a` and `artworkUrl100` (replace `100x100bb` with `600x600bb`, falling back to `artworkUrl100` if needed) to `playlists/<id>/art/<trackId>.jpg`.
4. Update `itunes_id`, `audio_file`, and `art_file` on that track in `playlist.json`, and delete the old mismatched `.m4a`/`.jpg` files.
5. If a track has no clean iTunes preview available, swap it for another iconic pick and re-run `prep_playlist.go`.

## 5. Validate

Run the validation helper [validate_playlist.go](./scripts/validate_playlist.go) to verify schema, metadata, distractors, downloaded asset files, and absence of orphaned files:

```bash
go run ./.agents/skills/add-playlist/scripts/validate_playlist.go -input playlists/<id>/playlist.json
```

Also run the playlist package tests to confirm the app loads playlists cleanly:

```bash
go test ./internal/playlist/...
```

## 6. Report Results

Summarize for the user:
- Playlist file path (`playlists/<id>/playlist.json`), `title`, and final track count.
- Any tracks that were manually fixed or swapped during the iTunes audit.
- Note that restarting `./music-trivia` loads the new playlist automatically, and only `playlists/<id>/playlist.json` needs to be committed (audio and art assets are gitignored).

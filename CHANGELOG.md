# Changelog

All notable changes to ytm-go are documented here. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/) and versions use
[Semantic Versioning](https://semver.org/).

## [Unreleased]

### Added

- Windows PowerShell installer (`scripts/install.ps1`) and uninstaller
  (`scripts/uninstall.ps1`): latest release by default, version and directory
  overrides, SHA-256 verification against `checksums.txt`, per-user install to
  `%LOCALAPPDATA%\Programs\ytm-go`, idempotent user PATH entry, in-place
  upgrades, prerequisite hints for mpv, yt-dlp and deno, and optional
  config/data purge on uninstall.

## [0.2.0] - 2026-12-23

### Added

- Built-in Discord Rich Presence: `[discord] enabled = true` posts the playing
  track (title, artists, album, art, elapsed/remaining) over Discord's local
  IPC socket; blank `client_id` uses the bundled YouTube Music RPC app.
  Connects lazily, so starting Discord after `ytm` works too.
  Verified live on Linux; the Windows named-pipe path compiles but is untested.

## [0.1.0] - 2026-12-22

### Added

- Player core: mpv over JSON IPC, queue, gapless prefetch, repeat/shuffle,
  autoplay/radio, discovery mix, session resume, offline downloads and LRU
  audio cache.
- YouTube Music: InnerTube client, cookie auth (`ytm setup`), search with
  suggestions, library, browse/charts/home, liked songs, recently played.
- TUI: library, search, browse, context, queue, liked, recent, help, track
  page, lyrics pane (synced, transliteration, BiDi), playlist sidebar,
  popups, mouse support, command palette, theme picker, settings.
- Theming: static themes, pywal, matugen, ANSI and file sources, contrast
  guard, transparent mode, live reload.
- Integrations: MPRIS (Linux), macOS Now Playing/media keys, Windows media
  keys, desktop notifications, Last.fm scrobbling, Spotify import.
- CLI/IPC: control a running player (`play`, `pause`, `next`, `prev`, `seek`,
  `like`, `now`, `status`, `queue`, `theme reload`), `history`, `stats`,
  `cache`, `import`, `doctor`, `config`, `changelog`.

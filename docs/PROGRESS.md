# Progress

Last updated: 2026-12-22

## Milestones

| # | Slug | Status | PR | Notes |
|---|---|---|---|---|
| P0 | specs | **approved** 2026-11-16 | [#1](https://github.com/Franciss-prog/go-ytm/pull/1) | all proposed defaults accepted |
| M0 | scaffold | **merged** 2026-11-16 | [#2](https://github.com/Franciss-prog/go-ytm/pull/2) | CLI skeleton, config loader, logging, style, doctor stub |
| M1 | player-core | **merged** 2026-11-16 | [#3](https://github.com/Franciss-prog/go-ytm/pull/3) | mpv launcher, JSON IPC, controller, crash restore, fakempv |
| M2 | ytmusic-auth-search | **merged** 2026-11-16 | [#4](https://github.com/Franciss-prog/go-ytm/pull/4) | InnerTube client, search, setup, auth store, doctor Auth |
| M3 | stream-resolve | **merged** 2026-11-17 | [#5](https://github.com/Franciss-prog/go-ytm/pull/5) | yt-dlp resolver, URL cache, prefetcher, doctor mpv version |
| M4 | tui-shell | **merged** 2026-11-17 | [#6](https://github.com/Franciss-prog/go-ytm/pull/6) | keymap engine, root model, header, bar, toasts, Help, app wiring |
| M4b | dynamic-theme | **merged** 2026-11-17 | [#7](https://github.com/Franciss-prog/go-ytm/pull/7) | sources, contrast, depth, watcher, Patch, Settings, `theme show` |
| M5 | tui-library-search-queue | **merged** 2026-11-17 | [#8](https://github.com/Franciss-prog/go-ytm/pull/8) | queue pkg, ytmusic browse/library/edit calls, TrackTable, playback owner (resolve/gapless/retry), Queue, Library, Context, Search pages, popups, playlist sidebar, mouse |
| M5b | ytkew-look | **merged** 2026-11-17 (spec 09 approved 2026-11-17) | [#9](https://github.com/Franciss-prog/go-ytm/pull/9) | side quest, spec 09: frame, rows, Library columns, track page, cover art, visualizer |
| M6 | browse-liked-history | **merged** 2026-11-22 | [#10](https://github.com/Franciss-prog/go-ytm/pull/10) | ytmusic watch/radio/home/charts/explore/history, radio + autoplay + discovery + history sync, Browse, Liked Songs, Recently Played, country picker |
| M7 | session-cache-offline | **merged** 2026-11-22 | [#11](https://github.com/Franciss-prog/go-ytm/pull/11) | SQLite store (play/search history, cache index), session.json resume, shuffle_prefs.json lock, yt-dlp downloads + LRU audio cache, search history, Download action |
| M8 | lyrics | **merged** 2026-12-21 | [#12](https://github.com/Franciss-prog/go-ytm/pull/12) | YouTube timed/plain lyrics (Android client), LRCLIB fallback, LRC parse, lyrics pane (sync, 5 s pause, click-to-seek), transliteration (`T`, anyascii), BiDi |
| M9 | cli-ipc | **merged** 2026-12-21 | [#13](https://github.com/Franciss-prog/go-ytm/pull/13) (stacked under M10) | `internal/ipc` (protocol, whitelist, server, client, stale-socket and single-instance bind), `ytm history` / `history search`, `cache status` / `cache clear`, `stats`, TUI IPC server + handler, `play pause toggle next prev seek play-index like dislike unlike now status queue [add|clear] theme reload` |
| M10 | mpris-media-keys | **merged** 2026-12-21 | [#13](https://github.com/Franciss-prog/go-ytm/pull/13) | Linux MPRIS2 done: `internal/integrations/mpris` (export, Properties, Methods, `Publish`, `Seeked`), `internal/app/media.go` bridge (latest-wins snapshot, pump goroutine, Handler → `ui.MediaCommandMsg`), `ui/media.go` snapshot + commands, `doctor` Integrations → MPRIS. Desktop notifications done: `internal/integrations/notify` (Linux `org.freedesktop.Notifications`, macOS `osascript`, Windows PowerShell toast, no-op elsewhere), `internal/app/notify.go` bridge (track change → queue → pump, `[notifications]` format/timeout), `app.newMedia` composite. macOS Now Playing + media keys: `internal/integrations/macos` (MediaPlayer via purego/objc: `setNowPlayingInfo`, playback state, remote commands) + `app/media_darwin.go`. Windows media keys: `internal/integrations/windows` (`RegisterHotKey` on a locked thread + message loop) + `app/media_windows.go`; no SMTC metadata. Verified live on Linux (see facts); macOS/Windows paths cross-compile and `go vet` only |
| M11 | integrations | **merged** 2026-12-22 | [#14](https://github.com/Franciss-prog/go-ytm/pull/14) | Last.fm scrobbling: `internal/integrations/lastfm` (signed REST client, `auth.getMobileSession`, `track.updateNowPlaying`, `track.scrobble`, `APIError`), `internal/app/lastfm.go` bridge (now playing on track start, scrobble at `min(0.5*duration, 240s)` with start timestamp, enabled by `[lastfm] enabled`). Spotify import: `internal/integrations/spotify` (`ParseURL`, Web API with `spotify.json` creds + embed `__NEXT_DATA__` scraper fallback, 60/40 fuzzy scoring, 85% auto-accept, `MatchAll` 5 workers, batched private playlist create), CLI `ytm import URL...` (`--name`, `--multi`, `--yes`, `--json`, Bubble Tea progress + picker), TUI `spotify_import` popup (`I`) with Single/Multi modes |
| M11a | discord-rpc | **reopened → implemented** 2026-12-23 (external `music-discord-rpc` path still works) | | Built-in client: `internal/integrations/discord` (framed JSON over Unix socket or Windows named pipe via `go-winio`, handshake v1, `SET_ACTIVITY` with nonce matching, ping/pong, one reconnect on a broken conn), `internal/app/discord.go` bridge on the shared snapshot pump (track pinned `timestamps.start`/`end`, details=title, state=artists, large_image=`mpris:artUrl` thumbnail, large_text=album; `paused`/`stopped` → `Clear`; lazy reconnect with 15 s backoff), enabled by `[discord] enabled`, blank `client_id` = bundled app `1517429270115258490` (same as the original's `DEFAULT_DISCORD_CLIENT_ID`). Unit tests only (fake IPC server + fake client); never run against a real Discord client |
| M12 | polish-release | **merged** 2026-12-22 | [#15](https://github.com/Franciss-prog/go-ytm/pull/15) | 21 static themes (original Textual set from Textual 8.2.8 palettes, contrast-clean), GitHub-releases update check (`internal/update`, 24 h cache in state dir, TUI toast when newer; release builds only), `ytm changelog` (embedded `CHANGELOG.md` via root package, Glamour on TTY, plain when piped), `.goreleaser.yaml` + release workflow, AUR PKGBUILDs (`ytm-go-bin`, `ytm-go-git`); v0.1.0 released (archives, checksums, SBOMs, perf table in notes), Homebrew tap (`Franciss-Prog/homebrew-tap`), Scoop bucket (`Franciss-Prog/scoop-bucket`) |

## Decisions

| Date | Decision | Where |
|---|---|---|
| 2026-11-16 | Module path `github.com/Franciss-Prog/go-ytm` (matches remote); product ytm-go; binary `ytm` | 00 |
| 2026-11-16 | Charm **v2** stack under `charm.land/*/v2` (bubbletea/lipgloss v2.1.1, bubbles v2.2.1, huh v2.0.3, fang v2.0.1, glamour v2.0.1, log v2.0.1) — verified on proxy + `go doc` | 01 |
| 2026-11-16 | No usable Go YT Music client → internal `ytmusic` package porting ytmusicapi (MIT) shapes | 03 |
| 2026-11-16 | Cookie extraction via `yt-dlp --cookies-from-browser` (primary), kooky as fallback; final call in M2 | 03 |
| 2026-11-16 | Comment-preserving config writes via `go-toml/v2/unstable` byte-range splicing (verified `Node.Raw Range`) | 04 |
| 2026-11-16 | IPC on Windows uses named pipes (original used TCP + token) | 06 |
| 2026-11-16 | Config dir `~/.config/ytm-go/` (not shared with the Python app) | 00 |
| 2026-11-16 | Theme tokens are `image/color.Color` (RGB / ANSI index / `lipgloss.NoColor` for terminal default) — no wrapper type | 08 |
| 2026-11-16 | Config validation is tag-driven (`oneof`, `range`) over a reflect walk of the raw TOML map, so every bad key is reported (not just the first) | 04 |
| 2026-11-16 | `doctor` exits 1 on any failed check; `config check` exits 1 on errors only | 06 |
| 2026-11-16 | `--no-color` bridged to `NO_COLOR=1` so fang's help/errors honor it | 06 |
| 2026-11-16 | Background-SGR detection uses a real SGR parser (`style.BackgroundSGRs`), not a regex | 08 |
| 2026-11-16 | `loadfile` via named arguments (portable across mpv's positional change) | 02 |
| 2026-11-16 | Consecutive relative seeks are summed when coalesced, not dropped | 02 |
| 2026-11-16 | Re-resolve on `EndError` belongs to queue/stream (M3); controller only reports | 02 |
| 2026-11-16 | Deps added: `go-winio` v0.6.4 (Windows named pipes, listed in 01), `goleak` v1.3.0 (test-only leak checks, required by 01) | 01 |
| 2026-11-17 | Cookie extraction = `yt-dlp --cookies-from-browser … --cookies FILE` with **no URL** (0.25 s, offline; jar saved on exit). kooky rejected | 03 |
| 2026-11-17 | InnerTube `clientVersion` uses today's UTC date like ytmusicapi (no build constant / CI refresh job) | 03 |
| 2026-11-17 | `hl` fixed to `en`; result types come from page types/browse ids, not labels | 03 |
| 2026-11-17 | Token bucket in-house on `clock.Clock` (no `x/time/rate`); singleflight from `x/sync` (already in graph, now direct) | 03 |
| 2026-11-17 | Deps added: `charm.land/huh/v2` v2.0.3 (setup prompts, listed in 01); `golang.org/x/sync` promoted indirect → direct | 01 |
| 2026-11-17 | `ytm search` with a rejected session falls back to signed-out results + warning (exit 0) | 03 |
| 2026-11-17 | No InnerTube `key` param (yt-dlp omits it on cookie-auth calls; GitGuardian flagged the public web key) | 03 |
| 2026-11-17 | CLI error handler capitalizes only plain first words (fang title-cased `yt-dlp` → `Yt-Dlp`) | 06 |
| 2026-11-17 | Quality format strings copied from ytm-player 2.2.0 (`bestaudio/…` + combined fallback), replacing the draft's opus-first strings | 03 |
| 2026-11-17 | One yt-dlp process per resolve; warm process rejected (startup 0.2 s of ~4 s; `--batch-file -` reads stdin to EOF) | 03 |
| 2026-11-17 | yt-dlp `-O '%(.{fields})j'` instead of `-J` (1.6 KB vs 650 KB output) | 03 |
| 2026-11-17 | Cookie jar copied to a private temp file per resolve (yt-dlp writes `--cookies` back on exit) | 03 |
| 2026-11-17 | Every URL handed to mpv waits for `available_at` (`Cache.Playable`) | 03 |
| 2026-11-17 | Fake yt-dlp = re-executed test binary, not a shell script (Windows CI) | 03 |
| 2026-11-17 | `doctor` warns on mpv < 0.33 (deferred from M1) | 02 |
| 2026-11-17 | Opaque root background via `tea.View.BackgroundColor` (terminal default bg), not SGR fills | 05, 08 |
| 2026-11-17 | Glamour not added: Help is Lip Gloss text from the live keymap | 01, 05 |
| 2026-11-17 | Keymap: user entry replaces an action's defaults; prefix bindings dropped; `5 g g` = row 5 | 04 |
| 2026-11-17 | Timers via ctx-aware Cmd, not `tea.Tick` (its goroutine outlives the program) | 05 |
| 2026-11-17 | `toggle_transparency` is session-only until `config.Patch` lands (M4b) | 05 |
| 2026-11-17 | Root `ytm` without a TTY exits 2 with a hint; `--trace-frames` added (spec 00) | 06 |
| 2026-11-17 | Deps added (test-only): `x/exp/teatest/v2`, `x/exp/golden`; `bubbletea/v2` v2.1.1 promoted to direct | 01 |
| 2026-11-17 | Deps added: `fsnotify` v1.10.1 (listed in 01); `go-colorful` v1.4.1 promoted to direct (has OkLab/OkLch, no in-house OKLCH) | 01 |
| 2026-11-17 | `Dark` = luminance < 0.179 (equal white/black contrast), not 0.5 | 08 |
| 2026-11-17 | Built-in themes are embedded TOML parsed like `theme.toml`; nord/gruvbox from nord.css / gruvbox.vim | 08 |
| 2026-11-17 | `theme show --json` contrast ratios rounded to 2 decimals (full precision differed on macOS arm64) | 06, 08 |
| 2026-11-17 | Track page = centered kew-style card (art above title); up next split dropped, Queue page keeps it (owner) | 09 |
| 2026-11-17 | Hover prefetch: cursor at rest 0.4 s on a track resolves it (`[playback] prefetch_on_hover`, default on). Cold Enter 10.3 s → 1.2 s to `0:01` live (owner) | 03, 04 |
| 2026-11-17 | Broken palette file keeps current colors; Settings → missing source shows fallback; toast once per error | 08 |
| 2026-11-17 | `config.Patch` writes basic strings, refuses keys inside inline tables, re-parses before rename | 04 |
| 2026-11-17 | `ytm theme reload` deferred to M9 (IPC); SIGUSR1 reloads now | 06, 08 |
| 2026-11-17 | OSC 11 queried only at startup in transparent mode; then COLORFGBG; else black | 08 |
| 2026-11-17 | Queue owner lives in the root UI model (`ui/playback.go`); pages send `PlayMsg`/`EnqueueMsg` | 05 |
| 2026-11-17 | Pages stay in package `ui` (a `pages` subpackage would need the root's message types in a third package) | 01, 05 |
| 2026-11-17 | TrackTable filter is fuzzy per field (title, artist, album), not over the joined string (too loose) | 05 |
| 2026-11-17 | `sort_date` = source order (playlist order / playback order); no date-added field in responses | 05 |
| 2026-11-17 | `V` marks from the last toggled row to the cursor; with no anchor it marks the cursor and anchors | 05 |
| 2026-11-17 | Playlist sidebar ported from ytm-player 2.2.0 `playlist_sidebar.py`: pinned nav rows, Liked Music left out, mouse-only pinned rows; enter keeps focus in the sidebar | 05 |
| 2026-11-17 | Sidebar loads its own `LibraryPlaylists` (not shared with the Library page): one extra call at start, simpler ownership | 05 |
| 2026-11-17 | Mouse semantics from ytm-player 2.2.0 `track_table.py` / `progress_bar.py`: click cursor row = select, scrub 3 s/tick, commit after 0.6 s; wheel moves the cursor (not the viewport) | 05 |
| 2026-11-17 | Nerd icons for Recent/Mix = Font Awesome `f017`/`f001` (same codepoints in Nerd Fonts) | 05 |
| 2026-11-17 | ytkew look (spec 09) reimplemented from screenshots only; ytkew is GPL-3.0, no code ported | 09 |
| 2026-11-17 | Cover art as JPEG via `=…-rj` URL suffix (verified live); no WebP dependency | 09 |
| 2026-11-17 | Kitty art via `x/ansi/kitty` Unicode placeholders; `ultraviolet` promoted indirect → direct for `KittyGraphicsEvent` | 09, 01 |
| 2026-11-17 | Visualizer = `pw-cat` sink-monitor capture + in-house FFT (no dependency); Linux only | 09 |

| 2026-11-22 | Radio/autoplay/discovery follow ytm-player `_playback.py` (refill at ≤ 3 left, 5 seeds, 6 discovery sources in rotation) | 03, 05 |
| 2026-11-22 | `Explore` replaces the draft `NewReleases`; `AddHistoryItem` folds in `Song` (player call) | 03 |
| 2026-11-22 | Charts tab = list of chart playlists opening the playlist page (not pills over a table) | 05 |
| 2026-11-22 | Recently Played → Local is in memory until M7's store; no new `start_radio` key (popup + click) | 05 |
| 2026-11-22 | Signed-out 200 pages (history, `VLLM`, `logged_in=0`) trigger silent renewal | 03 |
| 2026-11-22 | History pings send cookies to `https` `*.youtube.com` only | 03 |
| 2026-11-22 | Lyrics order YouTube timed → LRCLIB synced → YouTube plain → LRCLIB plain; fetched only while the pane is shown | 05 |
| 2026-11-22 | Transliteration = `anyascii/go` (ytm-player's library); `bidi_mode = auto` behaves as `reorder` (no BiDi terminal detection) | 05, 01 |
| 2026-11-22 | Click on a synced lyric line seeks (from the original; spec 05 did not list it) | 05 |
| 2026-12-19 | IPC max message 64 KiB → 1 MiB: 200-track `queue` reply with full track fields did not fit (live run); Windows pipe buffers stay 64 KiB | 06 |
| 2026-12-19 | `queue add ID…` carries only IDs: the wire track is `{VideoID, Title: id}` (client has no single-track fetch) | 03, 06 |
| 2026-12-20 | M11a Discord RPC dropped: owner runs `music-discord-rpc` 0.8.0, which reads MPRIS; no own Discord client needed. MPRIS must be metadata-complete | 00, 04 |
| 2026-12-23 | M11a reopened at owner's request: own Discord IPC client (`op 0` handshake, `op 1` frame, `op 3/4` ping/pong; 8-byte LE header). Bundled `client_id` `1517429270115258490` when blank (ports ytm-player `DEFAULT_DISCORD_CLIENT_ID`). Bridge mirrors the original: `details`=title, `state`=artists, `large_image`=art URL, `large_text`=album, `timestamps.start`=now-position, `timestamps.end`=+duration; pause/stop clears. No new dependency (`go-winio` already in `go.mod` for the Windows pipe) | 00, 04 |
| 2026-12-23 | Discord RPC sits behind `presenceClient`; connection is lazy with a 15 s retry window, so `ytm` started before Discord connects when Discord appears (pypresence reconnects the same way) | 01 |
| 2026-12-20 | MPRIS bridge decouples Update from D-Bus: `ui.Media.Publish` stores latest snapshot only, a wg-tracked pump calls `Service.Publish`; MPRIS Handler → `ui.MediaCommandMsg` via `prog.Send` | 01 |
| 2026-12-20 | `mpris:artUrl` = YouTube thumbnail https URL (`art.URL(..., 400)`), no cover file written; `music-discord-rpc` documents YouTube thumbnails for this | 00 |
| 2026-12-20 | MPRIS is Linux-only at runtime (`runtime.GOOS != "linux"` → no-op); macOS/Windows media keys remain M10 work | 00 |
| 2026-12-21 | Desktop notifications: track change only (VideoID changes while not stopped); summary `Now Playing`, body = `[notifications] format` (`{title}` `{artist}` joined by `, `, `{album}`; empty → title), `timeout_seconds` → `expire_timeout`; Linux calls `org.freedesktop.Notifications` via godbus (no notify-send subprocess), macOS `osascript`, Windows PowerShell WinRT toast (`-EncodedCommand`, PowerShell AUMID) | 00, 04 |
| 2026-12-21 | `app.Media` is a composite (`multiMedia`): MPRIS and notifications each get the same `ui.MediaSnapshot`; notify bridge owns its backend close in the pump goroutine; no `doctor` item for notifications (spec 06 lists only MPRIS) | 01, 06 |
| 2026-12-21 | `[mpris] enabled` is the OS media-integration switch on every platform (Linux MPRIS, macOS Now Playing/media keys, Windows media keys); no new config key. `app.platformMedia` is build-tagged per OS; the snapshot pump is shared (`snapshotPump`) | 00, 04 |
| 2026-12-21 | macOS Now Playing uses purego/objc (MediaPlayer framework, no cgo): literal Now Playing dictionary keys (`title`, `artist`, `albumTitle`, `playbackDuration`, `elapsedPlaybackTime`, `playbackRate`), manual alloc/init + release + autorelease pool, remote commands as objc blocks; artwork not published | 01, 00 |
| 2026-12-21 | Windows media keys = `RegisterHotKey` (MOD_NOREPEAT, VK_MEDIA_*) on a `LockOSThread` goroutine with a `GetMessageW` loop, woken with `PostThreadMessageW(WM_QUIT)` via `context.AfterFunc`; SMTC metadata not implemented | 00 |
| 2026-12-21 | Last.fm signature = md5 of sorted `name+value` pairs (`api_key`/`method` included) + secret, excluding `format`/`callback`/`api_sig`; auth uses `session_key` else `auth.getMobileSession` with `authToken = md5(username+password_hash)`; scrobble timestamp = track start | 00, 04 |
| 2026-12-21 | Spotify import tries Web API only when `spotify.json` (`client_id`/`client_secret`) exists in the config dir, falls back to the embed `__NEXT_DATA__` scraper on any error; matching = title 60% + artist 40% difflib-style ratio, auto-accept ≥ 85, `Search` filter songs limit 5; created playlist is private with description `Imported from Spotify: <source>` | 00, 04 |
| 2026-12-21 | TUI Spotify import action `spotify_import` default `I` (unbound in original) | 04, 05 |
| 2026-12-22 | M12 static themes = original's Textual set from Textual 8.2.8 `BUILTIN_THEMES`; tokens baked after `EnforceContrast` so built-ins need no runtime adjustment | 08 |
| 2026-12-22 | Update check hits GitHub `/releases/latest`, caches `update_check.json` in the state dir for 24 h, runs only for non-dev versions; offline failures silent | 00, 04 |
| 2026-12-22 | `ytm changelog` embeds root `CHANGELOG.md` through root package `ytm`; Glamour v2.0.1 renders on TTY, raw markdown when piped | 06, 07 |

## Verified facts (with how)

- YouTube lyrics 2026-11-22 (signed out, live): `ANDROID_MUSIC` 7.21.50 returns `timedLyricsModel`
  with string ms cue starts for both test tracks; the web page puts the source under the shelf's
  `footer` (`TestRecordLyrics`). LRCLIB `/api/get` live: JSON on 200 and 404, `duration` 367 record
  matched by 369 and 370 and by no duration (curl).
- x/text v0.24.0 `bidi.Paragraph.Order()` returns runs in logical order and does not detect an RTL
  paragraph by itself (local probe).
- mpv v0.41.0 JSON IPC reply/event shapes, `loadfile … append-play` → `playlist_entry_id` (local probe).
- Unix socket path > 108 bytes fails (`AF_UNIX path too long`, local probe).
- matugen 4.2.0 template syntax `{{colors.<role>.default|dark|light.hex}}`, `{{mode}}` (rendered locally).
- Owner's `~/.cache/wal/colors.json` is matugen-written, lacks `special`, has empty colorN entries.
- yt-dlp 2026.10.26 has `--cookies-from-browser` and `--cookies FILE`.
- fang v2.0.1 renders help/errors through `colorprofile.NewWriter(w, os.Environ())`: honors NO_COLOR and
  non-TTY, not app flags; it adds `completion` and hidden `man` commands (read source).
- go-toml v2.4.3 `unstable.Parser.Shape(range)` gives 1-based line/col (used for diagnostics).
- mpv 0.41.0: named-arg `loadfile` with `"options":"start=12.500"` works; `set_property pause true`
  before `loadfile` loads paused; `playlist-clear` keeps the current entry; `time-pos` first reports
  with no `data` (null) before a file loads (local probe).
- mpv 0.41.0 + lavfi: reported duration is a growing estimate and seeks land ~0.2 s short — the
  integration test allows ±0.5 s (local run).
- Real-mpv integration (`-tags mpv`): load at offset, pause, absolute/relative seek, volume,
  `kill -9` → relaunch resumes paused at the same position and volume. Passes locally (3/3).
- ytmusicapi pinned at `86fcd17` (2026-11-12): search `params`, continuation query
  (`&ctoken=…&continuation=…&type=next`), SAPISIDHASH from `__Secure-3PAPISID`, account-menu paths (read source).
- InnerTube 2026-11-17 (signed out, live): unfiltered search = `musicCardShelfRenderer` + one
  `itemSectionRenderer` per item, subtitle starts with a type label, **no duration** on rows;
  filtered = one `musicShelfRenderer` with `nextContinuationData`; albums/artists keep the type
  label even when filtered. Fixtures recorded then scrubbed.
- yt-dlp 2026.10.26 browsers: brave, chrome, chromium, edge, firefox, opera, safari, vivaldi, whale
  (no zen/helium); keyrings basictext, gnomekeyring, kwallet, kwallet5, kwallet6 (`--help`).
- yt-dlp with no URL still writes `--cookies` (exit 2); missing profile → `ERROR: could not find
  firefox cookies database` and no file (local probe + `TestRealYtDlpExportsWithoutURL`).
- Signed-out `account/account_menu` has no `activeAccountHeaderRenderer` (live); bogus cookies via
  `ytm setup --manual` exit 3 (live).
- `ytm search` live: unfiltered, all 5 filters, 45/60-result continuation paging, suggestions
  (`YTM_LIVE=1 go test -tags live`).
- yt-dlp 2026.10.26 `-O '%(.{url,…})j'` prints one JSON line; `available_at` present on every
  signed-out resolve; URL `expire` = resolve + 6 h (live, `TestLiveResolve`).
- googlevideo answers **403 until `available_at`** (≈3 s after resolve): mpv fails "loading failed"
  (`HTTP error 403 Forbidden`); after it, 48/48 ranged GETs returned 206 (Python probe). One
  403 in 12 Go GETs after the wait was seen once (not reproduced on rerun).
- Medium and low resolve the same itag (250, ~61 kbit/s) for the test track; high = itag 251 opus 128.
- `--js-runtimes` adds to the default `deno`; the Python API's `js_runtimes` replaces it
  (`yt_dlp/__init__.py` builds the dict from the option list), so we pass `--no-js-runtimes` first.
- yt-dlp error texts: "This video is unavailable" (live), others read from
  `extractor/youtube/_video.py` (`raise_no_formats(reason)`, "sign in" → login hint, rate-limit note).
- Real mpv 0.41.0 plays a resolved googlevideo URL at an offset and advances gaplessly into an
  appended prefetched URL (`TestLiveGapless`, live).
- Bubble Tea v2.1.1 `Key.Keystroke()` names: `space`, `enter`, `esc`, `pgup`/`pgdown`,
  `shift+tab`, `shift+backspace`, `ctrl+a`, `alt+x`; shifted printables arrive as `Text` ("A", "?")
  (probed in a test). `Program.Send` blocks before start and is a no-op after exit (`go doc`).
- `tea.Tick`'s goroutine waits out its full duration after the program exits (goleak in
  `internal/app`), hence the ctx-aware timer.
- matugen 4.2.0 renders every role of `contrib/matugen/ytm-go.toml` (isolated `-c` config, script).
- xterm default 16 colors: `/usr/share/X11/app-defaults/XTerm-color` + X11 `rgb.txt`.
- Terminal opacity keys: kitty `background_opacity` (kitty source), alacritty `[window] opacity`
  (`man 5 alacritty`), foot `[colors-dark] alpha` since 1.26 (foot CHANGELOG), WezTerm
  `window_background_opacity` (wezterm.org).
- go-toml unstable: scalar value `Raw` includes quotes; KeyValue `Raw` = `key = value` without
  trailing comment; Array/InlineTable value and Table `Raw` are empty (probe test).
- Real binary in a PTY (110×30, pywal source): wallpaper rename → recolored 116–118 ms; SIGUSR1 →
  "Theme reloaded"; half-written file keeps colors + toast, recovery toast; Settings save and `C-t`
  wrote `popup_fill`/`transparent` keeping comments.
- Real binary in a PTY (110×30, signed in): sidebar lists the owner's library playlists, `C-w h`,
  `j`, enter opens the playlist page, `C-e` hides the sidebar.
- InnerTube 2026-11-22 (signed out, live, `TestRecordM6`): `next` radio returns 50 panel items with
  `nextRadioContinuationData`; home = carousels of flat song rows + two-row playlists with a
  `sectionListRenderer` continuation; charts first section is the country selector, ~70
  `musicFormBooleanChoice` region tokens in `frameworkUpdates`; explore sections keyed by header
  browse id. Signed-out history/LM answer 200 with `logged_in=0`.
- Real binary in a PTY (120×34, 2026-11-22, owner's account via in-process renewal): Browse For You
  and Charts load, `c` → "united st" → US charts, enter opens "Top 100 Live Performances" (100
  songs); Liked Songs lists the account's 6 likes; Recently Played lists real account plays.
- Real binary in a PTY (110×30): renders, `?`/`j`/`g s`/backspace/`3+`/`q` work, alt screen
  entered and left, OSC 11 sets the root bg, exit 0, `--trace-frames` logs every frame.
- MPRIS live (2026-12-20, real binary in tmux, scratch XDG dirs, signed out): owned
  `org.mpris.MediaPlayer2.ytmgo`; `busctl` GetAll returned title/artists(2)/album/`mpris:length`
  337581000 µs/`mpris:artUrl` (yt3.googleusercontent 400px)/`xesam:url`/`mpris:trackid`; Position
  advanced 6.3→8.3 s; `Pause`→Paused, `Play`→Playing, `Set Volume 0.5`→TUI 50%, `LoopStatus
  Playlist`, `Shuffle true`, `Seek +5 s`→+5.49 s; `Quit` exited the TUI and released the name.
  `music-discord-rpc` logged `=> Set activity [playing]: Daft Punk - Instant Crush (feat. Julian
  Casablancas)`; `--list-players` lists `ytm-go`. `ytm doctor` shows `[ok] MPRIS  session bus
  reachable`. `go test -race ./...` all pass; cross-builds windows/darwin OK.
- Notifications live (2026-12-21): `YTM_LIVE=1 go test -tags live -run Live ./internal/integrations/notify`
  called the owner's session bus `org.freedesktop.Notifications` (swaync) and returned nil; the
  unit test runs a fake daemon on a throwaway `dbus-daemon` and checks app name, summary, body and
  expire ms. `TestNotifyBridgeTrackChange` covers once-per-track, stopped/empty-ID skips and the
  pump/close ordering; `go test -race ./...` green; cross-builds windows/darwin/freebsd OK.
  macOS/Windows backends compile only (never run).
- Discord RPC tests (2026-12-23): `internal/integrations/discord` runs a fake IPC server on a
  temp unix socket and checks the handshake, `SET_ACTIVITY` payload (`details`/`state`/`type=2`/
  `timestamps`/`assets`) and `Clear` (`activity: null`); `internal/app` bridge tests cover pinned
  start timestamps, no resend on position ticks, clear on pause/stop, and the 15 s retry window.
  `make test` (`-race`) green, `make lint` clean, `GOOS=windows`/`GOOS=darwin` build.
  Owner verified live (2026-12-23, Linux, real Discord client): presence shows while `ytm` plays.
  Windows named-pipe path is cross-built only (never run against a real Discord).
- M10 cross-builds (2026-12-21): `GOOS=darwin` (amd64/arm64) and `GOOS=windows` (amd64/arm64)
  build and `go vet` clean with the purego MediaPlayer and RegisterHotKey code; `GOOS=freebsd`
  builds (no-op media); `go test -race ./...` green on Linux.
- Spotify embed probe (live, 2026-12-21, saved `/tmp/opencode/sp.html`, `spalbum.html`): playlist
  and album embed pages carry `__NEXT_DATA__` → `props.pageProps.state.data.entity`
  (`name`/`title`, `trackList` with `title`, `subtitle` artists separated by `,\u00a0`,
  `duration` ms, `uri`); scraper fixture mirrors that shape. Spotify Web API path tested only
  against an `httptest` server (no owner credentials); Last.fm client tested against a fake signed
  endpoint only (no live Last.fm credentials). `go test -race ./...` green; cross-builds
  windows/darwin OK.

- M12 (2026-12-22): `go test -race ./...` green; `go vet ./...` clean; golangci-lint v2 0 issues;
  gofumpt clean; cross-builds darwin/arm64 and windows/amd64 OK. 21 built-in themes pass
  `TestBuiltinsMeetContrast` with zero adjustments. `internal/update` tested against httptest
  release endpoint + fake clock (cache hit, 24 h expiry, non-newer, HTTP error, dev build).
  `ytm changelog` tested plain and styled. Perf re-measured locally (M12 table). RSS with art+lyrics
  open measured live in a 140×40 tmux with a scratch config (owner auth copied, audio `--ao=null`):
  52 MB (max 53 MB, 10 samples). Release v0.1.0: GitHub release workflow green (GoReleaser 2 +
  syft), draft published with tar.gz/zip archives, checksums, SBOMs and perf table in notes.
  `ytm-go-bin` (0.1.0, sha256 checked) and `ytm-go-git` (`r122.c9f3cef`) built with `makepkg`;
  packaged binary reports `ytm 0.1.0`. Homebrew tap and Scoop bucket repos created with formula
  and manifest; not run through `brew`/`scoop` (neither installed locally). AUR not uploaded (no
  AUR account); Nix flake not done.

- Release v0.2.0 (2026-12-23): tag pushed from `e0d80af`; release workflow green (GoReleaser 2 +
  syft); draft published with the Discord Rich Presence highlight and perf table; checksums
  verified against `checksums.txt`. `ytm-go-bin` PKGBUILD bumped to 0.2.0, built with
  `makepkg --nodeps`, packaged binary reports `ytm 0.2.0 · go1.27.5 · linux/amd64 (e0d80af)`;
  Homebrew formula and Scoop manifest updated to 0.2.0 hashes and pushed. CI on the new
  `discord` unit tests failed on Windows (the fake server made a Unix socket, the client dials a
  named pipe there) — fixed by passing `Options.Dial` in tests. Two pre-existing flakes were
  seen on CI while shipping: `internal/player` `TestRestartBackoffAndGiveUp` on
  macos-latest/oldstable and an `internal/ipc` test-cleanup race on windows-latest.

## Measurements (M0, local, Linux amd64, Go 1.27.4)

| What | Result | Budget |
|---|---|---|
| `ytm --version` / `config path` / `config check --json` cold run | 1.7 ms median (30 runs) | 150 ms |
| `ytm doctor --json` | 198 ms median — bounded by `yt-dlp --version` alone (188 ms); probes run in parallel | n/a |
| Binary size (`-s -w`, trimpath) | 12.8 MB | n/a |

## Measurements (M1, local, Linux amd64)

| What | Result |
|---|---|
| `mpvipc` round trip vs fakempv over `net.Pipe` | 9.4 µs/op, 38 allocs |
| mpv event decode | 658 ns/op (105 MB/s) |
| Coverage | player 78 %, mpvipc 88 %, clock 94 % |

## Measurements (M2, local, Linux amd64)

| What | Result |
|---|---|
| `ytm search --json daft punk` (live, signed out) | 527 ms median of 5 |
| `ytm search -f songs -l 60` (3 pages) | 1.5 s median of 3 |
| Parse unfiltered search page | 36.5 µs/op, 127 allocs |
| yt-dlp cookie export (no URL) | 0.25 s |
| Binary size (`-s -w`, trimpath) | 15 MB (was 12.8 MB; + Huh/Bubble Tea) |

## Measurements (M3, local, Linux amd64)

| What | Result |
|---|---|
| yt-dlp resolve, wall (live, signed out) | 3.7–4.9 s typical, one 10.2 s outlier (12 runs) |
| `yt-dlp --version` / import + init | 0.18 s / 0.2 s |
| `-J` vs `-O` field subset output | 668 KB vs 1.6 KB |
| Parse `-O` output | 7.5 µs/op, 15 allocs |
| Cache hit | 497 ns/op, 0 allocs |
| Coverage | stream 93 % |

## Measurements (M4, local, Linux amd64)

| What | Result | Budget |
|---|---|---|
| Cold start → first frame (`ytm` in a PTY, fork to "Nothing playing" on screen) | 23 ms median (15 runs) | 150 ms |
| Keypress → repaint (`j` on Help, 140×40, Update + View) | 0.38 ms/op | 16 ms |
| Playback bar tick (StateChanged + full View, 140×40) | 0.15 ms/op | — |
| Idle CPU (no playback, 10 s) | 0.5 % | 1 % |

## Measurements (M4b, local, Linux amd64)

| What | Result | Budget |
|---|---|---|
| Wallpaper change → recolored (real binary, PTY) | 116–118 ms (3 runs) | 300 ms |
| `ThemeChangedMsg` + full repaint 200×60 | 1.1 ms/op | 50 ms |
| Styles build (256-color downsample) | 45 µs/op | 1 ms |
| `EnforceContrast` (worst-case palette) | 0.23 ms/op | — |

## Measurements (M5, local, Linux amd64)

| What | Result | Budget |
|---|---|---|
| `BenchmarkScroll1000` (TrackTable, 1,000 rows) | 0.13 ms/op, 96 allocs | 16 ms frame |
| `BenchmarkTrackTableView1000` | 0.10 ms/op, 21 allocs | — |
| Keypress → repaint (root model) | 0.41 ms/op | 16 ms |
| Coverage | queue 91 %, ui 87 %, ui/components 75 %, ytmusic 85 % | — |

## Measurements (M5b, local, Linux amd64)

| What | Result | Budget |
|---|---|---|
| Spectrum analysis frame (2048 FFT, 96 bands) | 37 µs/op, 0 allocs (~0.1 % core at 30 fps) | 2 % CPU |
| pw-cat while on the track page (live) | 0.0 % CPU | — |
| `BenchmarkScroll1000` after the row restyle | 0.12 ms/op | 16 ms |

## Measurements (M12, local, Linux amd64)

| What | Result | Budget |
|---|---|---|
| Cold start → first frame (`ytm` in a PTY, 140×40, scratch config, 10 runs) | 40 ms median (35–41 ms) | 150 ms |
| Idle CPU (no playback, 20 s steady state) | 0.75 % (10 s sample: 0.9 %) | 1 % |
| RSS baseline (TUI, no track; 10 runs) | 43 MB (max 45 MB) | — |
| RSS with art + lyrics open (signed in, 140×40, 10 samples) | 52 MB (max 53 MB) | 80 MB |
| Binary size (`-s -w`, trimpath, CGO off) | 28.5 MB | n/a |

## Approved by owner (2026-11-16)

- Keys: `settings = ,`, `toggle_transparency = C-t`, `command_palette = :`, `theme_picker = g t`.
- New config keys: `[theme]` section, `[ui] icons|album_art_mode|mouse`, `[yt_dlp] binary`,
  `[theme] color_depth|ansi_accent`, `[theme.pywal_map]`, `[keys] chord_timeout_ms`.
- CLI prints human output by default, compact JSON with `--json`.
- New commands: `toggle`, `theme reload|show`, `changelog`, `config check|path|defaults`, `completion`.
- mpv launched with `--no-config`; opt-in `[playback] mpv_config` / `mpv_args`.
- Binary `ytm`, config dir `~/.config/ytm-go/`.
- All other per-spec open questions: proposed defaults accepted.

## Open questions (need owner)

- None.

## Known gaps

- macOS Now Playing and Windows SMTC without cgo are unproven (M10 risk).
- M1: Windows named-pipe transport compiles (cross-build) but is not exercised against a real mpv on
  Windows; unit tests run there over `net.Pipe`. Real-mpv CI job is Linux only.
- M1: mpv versions older than 0.41.0 untested (local and CI `mpv-integration` runner both 0.41.0).
- M1: `doctor` does not yet warn on old mpv versions (spec 02 edge case) — deferred to M3.
- M2: **not tested against a real signed-in browser.** Extraction is proven with a throwaway Firefox
  profile; account probing/renewal against fakes and a *synthetic* `account_menu` fixture
  (`testdata/responses/account_synthetic.json`). Needs one owner run of `ytm setup` to confirm, and a
  scrubbed signed-in capture to replace the synthetic fixture.
- M2: brand-account **listing** in setup deferred (needs a signed-in capture); `brand_account_id` is honored.
- M2: Helium path is Linux-only (as in ytm-player); Zen/Helium/keyring retries unverified on real installs.
- M2: no spinner during `ytm search`/`setup` network calls (sub-second typical); revisit with M4's Bubble Tea.
- `golangci-lint` / `staticcheck` not installed locally; Makefile falls back to `go run` (works, ~40 s cold).
- CI green on linux/macOS/windows × stable/oldstable (PR #2). CLI golden files are Linux reference
  output and skip on Windows (host path rules differ); policy, no-ANSI, JSON and exit-code tests run there.
- M3: not tested signed in (`use_session_cookies`, `cookies_file`), with `ca_bundle`,
  `remote_components` or `js_runtimes` against real yt-dlp — args are unit-tested only.
- M3: age-gated / region-blocked / Premium-only classification is from yt-dlp source, not live
  captures (only "This video is unavailable" was observed).
- M3: `Stream.Headers` are parsed but not sent to mpv (ytm-player does not either; URLs play
  without them). Revisit if 403s appear after `available_at`.
- M3: re-resolve-once-then-skip policy and prefetch → `Append` wiring land with the queue owner
  (M4/M5); M3 ships `Cache.Refresh`, `Cache.Playable`, `Prefetcher`.
- M4b: `ytm theme reload` needs IPC (M9); palette "Reload theme" needs the palette (M5).
- M4b: OSC 4 palette queries not implemented (16-color mapping assumes xterm defaults); OSC 11 is
  only asked at startup in transparent mode. tmux passthrough untested.
- M4b: not run against a real `wal -i` (would rewrite the owner's palette); pywal fixtures are
  pywal's own schemes plus the owner's file. Not tested on macOS/Windows terminals.
- M5: playlist writes (add, create, remove, delete, like) only tested against the fake client;
  the ytmusic write bodies were never sent live (see 03).
- M5: picker has no recently-used ordering yet.
- M5: Search page not driven live in a terminal yet; covered by fake-API tests and goldens.
- M5: mouse driven live (tmux SGR events, signed in): sidebar click opens, row click / right-click
  popup / wheel / Back work. **Bar glyph clicks and wheel scrubbing not run live** (nothing was
  playing); fake-player tests only. Ctrl/Shift-click depend on the terminal passing modifiers.
- M5: `sidebar_overflow = "wrap"` only
  tested with goldens/unit tests, not live. The main page keeps drawing its cursor while the
  sidebar has focus (only the sidebar title/cursor show focus).
- `TestRestartBackoffAndGiveUp` (player) failed once under `make test` (its state-after-give-up
  check, `controller_test.go:412`); 20/20 passes on rerun. Timing flake, not investigated yet.
- `TestOversizedLineResets` (mpvipc) failed once inside the full `go test ./...` run (the 5 s
  "connection not reset" wait) and passes 2/2 alone; same family of timing flake, not investigated.
- M6: **radio, autoplay, discovery mix and the history ping were not run live** (they start
  playback and write to the account history); covered by fake-player/fake-API tests only.
  `AddHistoryItem` has never been sent to YouTube.
- M6: history fixture is synthetic; `TestRecordM6` cannot renew a stale session itself, so the
  signed-in capture needs a fresh `ytm setup` first.
- M6: no benchmarks for the new pages (lists of ≤ 200 rows reuse List/TrackTable).
- `popup-confirm-delete` golden scenario renders no popup (the root column has nothing to
  delete); pre-existing, noticed in M6, not fixed.
- M4b: album-art transparency rules wait for album art (no art yet, no exemption registered).
- fang queries the terminal background (OSC 11) when rendering help on a TTY; harmless on real
  terminals, visible as junk only under `script`-style captures.
- M7: driven live once in tmux (2026-11-22, scratch XDG dirs): search logged, a track downloaded
  (1.6 MB webm) and played from disk, session saved on quit and restored, play/pause resumed at
  the saved position. That run found the memoized-URL bug fixed in `fb5e96e`. Not tested: a full
  cache eviction on disk, `[cache] location`, downloads signed in, macOS/Windows paths.
- M7: listen time stored is the time at `history_min_listen_seconds`, not the final one (M9 stats).
- M7: shuffle lock has no keyboard toggle on the playlist page itself (mouse line, or the library
  playlist popup); `shuffle_prefs.json` cap drops arbitrary entries, not LRU.
- M7: `play_pause` with nothing loaded now starts the queue's current track (was a "Nothing to
  play yet" toast); needed for resume, also applies after the queue ends.
- M7: `cache status` / `cache clear` CLI land with M9 (spec 00).
- M8: driven live once in tmux (2026-11-22, scratch XDG dirs, signed out): a Queen live track
  got synced YouTube (Musixmatch) lyrics; the current line advanced and stayed centered,
  `C-w l` + `C-b` paused the follow and it re-centered after 5 s, `T` toasted. **Not run live:**
  the LRCLIB fallback inside the app (client checked with curl and fake-server tests), click-to-seek
  (fake player only), RTL and transliteration on real lyrics (goldens/unit tests only), kitty
  rendering (owner check).
- M8: the pane lists the first artist only for LRCLIB; multi-artist credits may miss a match.
- M8: no lyrics cache across tracks: going back to a track refetches.
- M10: MPRIS and notifications are the only parts run live (Linux). macOS Now Playing/media keys and
  Windows media keys are compile-only (`GOOS=darwin|windows go build/vet`), never executed; the
  macOS package has a darwin-only test (`Open`/`Publish`/`Close`) that runs on macOS CI only.
- M10: Windows exports no SMTC metadata (no system media flyout entry) and only the four
  transport keys; it competes with any other app that already registered them. macOS publishes no
  artwork; `MPRemoteCommandCenter` blocks call into Go from an Apple thread and send
  `ui.MediaCommandMsg` via `prog.Send` (same caveat as MPRIS before program start).
- M10: macOS `Open` dlopens Foundation + MediaPlayer and uses `MPNowPlayingInfoCenter`
  `setPlaybackState:`; the literal dictionary keys are from Apple's documented string values, not
  symbol lookup. Windows has no unit test (no Windows CI runner with a message loop harness).
- M10: notifications fire on track change only (no pause/resume/focus check); macOS `osascript`
  and Windows PowerShell toast backends are compile-checked only, never run. Windows toast relies
  on the PowerShell AUMID and ignores `timeout_seconds`. No doctor check for notifications.
- M10: MPRIS verified only against `busctl` and `music-discord-rpc` 0.8.0; desktop panels
  (GNOME/KDE), playerctl and `mpris-proxy` (Bluetooth) not driven. No D-Bus property-change
  subscriber test beyond the service's own unit tests; introspect unavailable (godbus exports
  no Introspectable).
- M10: MPRIS `Stop` = pause + seek 0 (mpv has no stop command); `CanPlay/CanPause` are true
  whenever a track is loaded; `mpris:artUrl` is a remote thumbnail URL, not `file://`.
- M10: `TestRunQuitsAndShutsDown` etc. inject `noopMedia`; the real bridge runs only in manual
  runs (no app-level D-Bus test on CI).
- M12: Homebrew formula (`Franciss-Prog/homebrew-tap`) and Scoop manifest
  (`Franciss-Prog/scoop-bucket`) are not executed with `brew`/`scoop` (tools absent locally).
- M12: AUR PKGBUILDs built locally with `makepkg --nodeps`, not uploaded to AUR.
- M12: Nix flake (stretch) not done.

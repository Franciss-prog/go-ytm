# Manual test checklist: macOS and Windows

Fill in the result columns only. Leave a cell empty until it has been run on that OS.
Record "pass", "fail: <what happened>", or "n/a" (say why).

| Step | Expected result | macOS result | Windows result |
|---|---|---|---|
| `ytm doctor` | Environment, Paths, Auth, Config, Theme sections render; `mpv` and `yt-dlp` found with install hints matching the OS (`brew` on macOS, `scoop` on Windows); exit 0 when nothing fails | | |
| `ytm setup` with Chrome installed (`--browser chrome`) | Cookies extracted, account slot detected, exit 0 | | |
| `ytm setup` with Firefox installed (`--browser firefox`) | Cookies extracted, account slot detected, exit 0 | | |
| `ytm setup` with Edge installed (`--browser edge`) | Cookies extracted, account slot detected, exit 0 | | |
| `ytm setup` with Brave installed (`--browser brave`) | Cookies extracted, account slot detected, exit 0 | | |
| `ytm setup` with Chromium installed (`--browser chromium`) | Cookies extracted, account slot detected, exit 0 | | |
| `ytm setup` with Vivaldi installed (`--browser vivaldi`) | Cookies extracted, account slot detected, exit 0 | | |
| `ytm setup` with Opera installed (`--browser opera`) | Cookies extracted, account slot detected, exit 0 | | |
| `ytm setup` with Safari installed (`--browser safari`, macOS only) | Cookies extracted, account slot detected, exit 0 | | |
| `ytm search "<known song>"` | Results table renders, no ANSI when piped, `--json` valid | | |
| Play a track from Search | Audio starts; header/bar show title, artist, duration; position advances | | |
| Seek (`←`/`→`, click bar, `ytm seek +10`) | Position jumps to target and keeps playing | | |
| Volume (`+`/`-`, `ytm` bar) | mpv volume changes; value persists after restart | | |
| Download track for offline | File appears under cache dir, indexed; playing it works offline | | |
| Quit (`q`) and restart | Session restored: queue, current track, volume, position; toast offers resume when enabled | | |
| Second terminal: `ytm status`, then `ytm play` | `status` reports the running TUI; `play` resumes/starts playback in the TUI; exit 4 when no TUI runs | | |
| Edit theme.toml, run `ytm theme reload` | Running TUI recolors live without restart | | |
| Album art on track page | Art renders (or documented terminal fallback) with no corruption on resize | | |
| Notifications (track change) | Native notification appears with formatted title/artist | | |
| Media keys (play/pause, next, prev, stop) | Key controls playback; check Control Center / media flyout and `ytm.log` for warnings | | |
| Discord presence (`[discord] enabled`) | Discord shows the playing track (or paused/cleared state) while TUI runs | | |
| Username with a space or non-English letters | Paths, IPC socket/pipe and Discord work; Windows pipe name includes sanitized user, no collision with another user | | |
| Narrow terminal window (40 cols, then resize) | Layout reflows without panic, clipped/ellipsized text, no horizontal overflow | | |

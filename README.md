<p align="center"><img src="docs/icon.png" width="96" alt="pacenotch icon"></p>

# pacenotch

**Claude usage limits with a vertical pace notch.**

[![ci](https://github.com/carlok/pacenotch/actions/workflows/ci.yml/badge.svg)](https://github.com/carlok/pacenotch/actions/workflows/ci.yml)
[![license: MIT](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)

> Unofficial. pacenotch is not affiliated with, or endorsed by, Anthropic.

```text
 7d all models  72% used  pace 63%  (+9)  ▲ slow down         resets in 2d 13h
 █████████████████████████████████████████████████┃██████▏░░░░░░░░░░░░░░░░░░░░░
                                                  │      │
                                                  │      └─ the fill: 72% of the weekly limit used
                                                  └─ the pace notch: 63% of the week has gone by
```

The notch marks where your usage would be if you spread it evenly over the window.
**Fill past the notch:** you are ahead of pace, and at this rate you hit the limit before
the reset. **Fill short of it:** room to spare.

## Why

There are plenty of Claude usage monitors: status line scripts, menu bar apps, web
dashboards. Almost all of them show one number, percent used. That number can't answer
the question you actually have: is 60% on a Thursday fine, or a problem?

It depends on how much of the window is left. 60% of the weekly limit a day before the
reset is comfortable; 60% a day after the reset means you run dry by the weekend.
pacenotch draws the answer on the bar itself, as a thin vertical notch at the elapsed
fraction of the window, so you see at a glance which side of it the fill is on. As far
as I know, no other monitor does this.

What people use it for:

- deciding whether to start a long agentic session now or after the 5-hour reset;
- spreading a heavy week so the 7-day limit doesn't run out on Friday;
- keeping a tray icon that turns red when you burn faster than the week allows.

## Screenshots

The terminal view, and the compact view (automatic below 60 columns):

![pacenotch in the terminal](docs/terminal.svg)

![pacenotch compact view](docs/terminal-compact.svg)

The window, in the Dark appearance (default) and in System with a light OS theme:

<p>
<img src="docs/window-dark.png" width="49%" alt="pacenotch window, dark">
<img src="docs/window-light.png" width="49%" alt="pacenotch window, light">
</p>

The compact window, one line per window:

<p>
<img src="docs/window-compact-dark.png" width="49%" alt="pacenotch compact window, dark">
<img src="docs/settings-dark.png" width="42%" alt="pacenotch settings window">
</p>

The delta charts under the bars (Charts button, tray menu or Settings), in the full and
the compact window; the white line under each bar's notch is "now":

<p>
<img src="docs/window-charts-dark.png" width="49%" alt="pacenotch window with delta charts, dark">
<img src="docs/window-charts-compact-light.png" width="42%" alt="pacenotch compact window with delta charts, light">
</p>

The tray icon, scaled up 4×: 5-hour bar on top, 7-day below, each with its notch. It is
2:1 in the macOS menu bar and square on Windows and Linux; the orange badge means stale
data or a sign-in problem.

<p>
<img src="docs/tray-dark-wide.png" height="64" alt="menu bar icon, dark">&nbsp;
<img src="docs/tray-light-square.png" height="64" alt="tray icon, light">&nbsp;
<img src="docs/tray-dark-stale.png" height="64" alt="menu bar icon with the stale badge">
</p>

## What it shows

For each window (5-hour session (not on Ultra, see below), 7-day all models, and 7-day Sonnet or Opus when your plan
reports them):

- **used**, **pace** (the notch) and the difference, with a status: ▲ *slow down* when
  you are more than the band (default 5 points) ahead, ● *on pace* within the band,
  ▼ *room to spare* below it;
- the time until the window **resets**;
- the **budget**: how much you can spend per hour or per day for the rest of the window,
  next to the flat pace (20.0%/h for 5 hours, 14.3%/day for 7 days);
- a **projection** at the current rate: the percentage at reset, or when you would hit the
  limit and how long before the reset that is.

Windows that haven't started yet, or that reset since the data was fetched, are shown
idle, without a notch.

### Ultra plan: no 5-hour window

Verified **Ultra** accounts (the former Max 20x) no longer have a 5-hour limit, so the usage
endpoint has no 5-hour window for them and pacenotch has nothing to measure a pace against.
It doesn't make one up from the 7-day numbers. The GUI says so instead: the window shows
"no 5-hour limit reported (Ultra plans have none)" above the 7-day bars, and the tray icon is
a single 7-day bar. The terminal output simply lists the windows that exist, as
`claude-pace.sh` does.

<img src="docs/window-ultra-dark.png" width="60%" alt="pacenotch window for an Ultra account: a note instead of the 5h bar">

## Install

Download a build from [Releases](https://github.com/carlok/pacenotch/releases):

| File | What it is |
|---|---|
| `pacenotch_darwin_arm64`, `pacenotch_darwin_amd64`, `pacenotch_linux_amd64`, `pacenotch_windows_amd64.exe` | CLI only, a single static binary |
| `pacenotch-gui_macos_universal.zip` | `pacenotch.app`: menu bar app, no Dock icon |
| `pacenotch-gui_darwin_universal` | macOS CLI plus `pacenotch gui` |
| `pacenotch-gui_linux_amd64` | Linux CLI plus `pacenotch gui` (Ubuntu 22.04 or newer) |
| `pacenotch-gui_windows_amd64.exe` | Windows GUI; use `pacenotch_windows_amd64.exe` in the terminal |

Or build from source with Go 1.27 or newer:

```bash
git clone https://github.com/carlok/pacenotch && cd pacenotch
make build       # CLI-only binaries for every platform in dist/ (no cgo)
make build-gui   # native GUI build for this OS (cgo)
```

On Windows, without `make` or bash, use the PowerShell script instead. The GUI build uses
cgo, so it needs `gcc` in `PATH` (for example MinGW-w64 or MSYS2):

```powershell
.\scripts\build-windows.ps1              # CLI and GUI in dist/
.\scripts\build-windows.ps1 -Target cli  # or -Target gui
```

If PowerShell refuses to run scripts, use
`powershell -ExecutionPolicy Bypass -File scripts\build-windows.ps1`.

On Linux the GUI build needs `libgl1-mesa-dev xorg-dev libxkbcommon-dev libwayland-dev`.
`go install …@latest` does not work, because `go.mod` replaces the systray module with a
patched copy (see [Development](#development)).

pacenotch reads the token of a logged-in Claude Code on the same machine, so you need
Claude Code and a Pro or Max plan.

## Usage

```text
pacenotch                 full view
pacenotch -c              compact: one line per window (automatic below 60 columns)
pacenotch -w [SECS]       watch mode: redraws every SECS (default 60) and on resize
pacenotch gui             tray icon and window (GUI builds)
```

| Flag | Meaning |
|---|---|
| `-c`, `--compact` | one line per window |
| `-w`, `--watch [SECS]` | watch mode; the notch moves with time, so it redraws even without new data |
| `-b`, `--band N` | the "on pace" band in points, default 5 |
| `--ttl SECS` | how long cached data is used before fetching again, default 60 (180 in the GUI) |
| `--width N` | columns, instead of the terminal width |
| `--from FILE` | read JSON from a file (`-` for stdin) instead of the API |
| `--raw` | print the raw JSON and exit |
| `--json` | print every metric as JSON and exit (see [For scripts and agents](#for-scripts-and-agents)) |
| `--color auto\|always\|never`, `--no-color` | colors; `auto` honours `NO_COLOR` |
| `--ascii` | `#`, `-` and `\|` instead of block characters |
| `--refresh-token` | when the token has expired, let Claude Code refresh it (also `PACENOTCH_REFRESH=1`; see [How it works](#how-it-works)) |
| `--version`, `-h` | version, help |

Exit codes in single-shot mode: `0` fine, `1` error, `2` when *7d all models* is ahead of
pace, so scripts can react:

```bash
pacenotch -c; [ $? -eq 2 ] && echo "weekly limit: slow down"
```

`--from -` also accepts the JSON that Claude Code passes to status line commands (the
`rate_limits` object, with epoch or ISO timestamps), so you can reuse it in your own status
line script without another API call.

### GUI

`pacenotch gui [-b N] [-c] [--ttl SECS] [--from FILE] [--no-tray]`, or open `pacenotch.app`, or run
`pacenotch-gui_windows_amd64.exe`. The flags override the settings for that session only.

- The **tray menu** has one line per window, like `7d  72% / pace 63%  ▲ slow down  · resets 2d 13h`,
  then *Open window*, *Refresh now*, *Compact window*, *Settings…*, *About* and *Quit*.
- The **window** shows the full view with bars that stretch with it, or the compact view
  (one line per window: label, bar, `72%/63% +9 ▲`). Closing it leaves the tray running.
- **Settings** (button in the window, tray menu, and pacenotch → Settings… on macOS) apply
  and save right away: the on-pace band, how often data is refreshed, notifications,
  compact window, appearance (Dark or System), *Show in Dock and Cmd-Tab* (macOS),
  *Refresh expired token through Claude Code*, *Start pacenotch when I log in* and
  *Check for a newer release once a day* (on by default for new installs), the
  [local JSON port](#the-local-port) (off by default) and *Show the icon in the menu bar or
  tray*.
- **Delta charts** (the *Charts* button in the window, *Show charts* in the tray menu, or
  Settings; hidden until you turn them on, and also in the compact window): under each
  active bar, how far ahead of or behind the even pace you have been over the current
  window. It is the bar's difference between used and pace, drawn over time: the line in
  the middle is the pace, the faint stripe is the on-pace band, and the area goes up (ahead,
  red) or down (under, green) from it, yellow while within the band. It spans the window
  from its start to its reset, so the white "now" line sits right under the bar's notch,
  and the last point is the number beside the bar. It starts over at each reset. The usage
  endpoint only ever gives the current numbers, so the charts show what pacenotch saw
  while it ran: the history starts the first time you run this version and builds up. It
  is kept in `history.jsonl` next to the usage cache, as window percentages and reset times
  only (about 8 days of it, at most one sample every 4 minutes per window).
  The window is sized to fit its rows, with or without charts; if you make it taller, the
  extra height goes to the charts and nothing else.
- **Update notice:** with the update check on, pacenotch asks GitHub's latest-release API at
  most once a day. When a newer release exists, "Update available" appears in the tray menu
  the main window and the About window; the main action opens the GUI download for your platform when GitHub
  lists one, and *Release notes* opens the release page. Nothing is downloaded or installed
  automatically.
- Everything **redraws every 60 seconds**, so the notch keeps moving; data is fetched only
  when the cache is older than `--ttl`.
- A **notification** appears once each time *7d all models* goes ahead of pace.
- **Quit** is in the window too (button, or Cmd-Q / Ctrl-Q), not only in the tray menu.
- **One at a time:** starting pacenotch again while it runs (from a terminal, a login item or
  the app) shows the running window instead of opening a second copy.
- **macOS, Show in Dock and Cmd-Tab** (Settings): on a MacBook the camera notch can hide
  menu bar icons. With this setting pacenotch behaves like a regular app: Dock icon,
  Cmd-Tab, the app menu with Quit, and a click on the Dock icon reopens the window.
- **Hiding the icon** (Settings → *Show the icon in the menu bar or tray*, or `--no-tray` for
  one session): for people who don't want an icon in the menu bar or tray. It applies the
  next time pacenotch starts, because the toolkit can't remove an icon while the app runs.
  Without the icon, **closing the window quits pacenotch** (nothing would be left to bring
  it back), and on macOS the Dock icon is always on. The update notice and any problem
  with the local port then show in the window. Starting pacenotch again while it runs
  still brings its window up.

## For scripts and agents

`pacenotch --json` prints everything pacenotch knows as one JSON object:

```json
{
  "schema": 1,
  "ok": true,
  "version": "v0.3.0",
  "generated_at": "2026-09-11T11:30:00Z",
  "data": {"source": "api", "age_seconds": 0, "stale": false, "error": null, "auth_error": false, "warning": null},
  "band_points": 5,
  "weekly_ahead": true,
  "windows": {
    "seven_day": {
      "label": "7d all models", "short": "7d", "window_seconds": 604800,
      "status": "ahead", "status_text": "slow down",
      "used_percent": 72, "left_percent": 28,
      "pace_percent": 63.39, "delta_points": 9,
      "resets_at": "2026-09-14T00:59:59Z", "resets_in_seconds": 221399,
      "budget_percent": 10.9, "flat_budget_percent": 14.3, "budget_per": "day",
      "projected_percent_at_reset": 114, "limit_in_seconds": 149100, "limit_before_reset": true
    }
  },
  "extra_usage": {"enabled": false, "utilization_percent": null},
  "raw": {"...": "the response as received"}
}
```

- `windows` is keyed by window name (`five_hour`, `seven_day`, `seven_day_opus`, ...). A
  window the data doesn't have is absent: on Ultra, `.windows.five_hour` is `null`.
- Unknown values are `null`. An idle window (`status` `idle`) has no pace, reset, budget
  or projection. A window is idle when it hasn't started, or when it has reset since the
  data was fetched; in that second case it shows 0 used.
- `status` is `ahead`, `on`, `under` or `idle`. `pace_percent` is where the notch is.
- `data.source` is `api`, `cache` or `file`. When a fetch fails, `data.stale` is `true`
  and the numbers come from the last good response, so check it before acting on them.
- `raw` keeps the fields pacenotch doesn't interpret, including the extra-usage money
  fields. With `--from` it is whatever you passed in. The token is never in it.
- When there is nothing to show, the object is `schema`, `ok: false`, `version`,
  `generated_at`, `error` and `auth_error`.
- The exit code is the same as in the normal view: `0`, `1` (error) or `2` (weekly limit
  ahead of pace). With `set -e` or `pipefail`, allow for `2`.
- **Compatibility:** while `schema` is `1`, fields may be added but are never renamed,
  removed or given another type.

Percent of the weekly limit left:

```bash
pacenotch --json --ttl 180 | jq '.windows.seven_day.left_percent'
```

"Should I slow down?" (exits `0` when yes):

```bash
pacenotch --json --ttl 180 | jq -e '.weekly_ahead and (.data.stale | not)'
```

If `pacenotch` isn't on your `PATH`, call it inside the macOS app:
`/Applications/pacenotch.app/Contents/MacOS/pacenotch --json`.

**Don't poll in a tight loop.** Keep `--ttl` at 180 or more. A one-off run doesn't back off
after HTTP 429, and a failed fetch doesn't refresh the cache, so every further call asks
the endpoint again.

`--raw` prints just the endpoint's response. If that is a stale cached copy, it says so on
stderr.

### The local port

The same JSON is available over HTTP on this computer, at
`http://127.0.0.1:47615/usage`. It is **off** unless you turn it on:

- in the app: **Settings → Local JSON** (and the port number, if 47615 is taken);
- without the app: `pacenotch serve` (`--port N`, plus `-b`, `--ttl`, default 180,
  `--from` and `--refresh-token`). It runs until Ctrl-C. `--port 0` picks a free port and
  prints it.

```bash
curl -s http://127.0.0.1:47615/usage | jq '.windows.seven_day.left_percent'
```

It answers `200` with the report, or `503` with `ok: false` when there is nothing to show
(yet). **A request never causes a fetch:** the answer comes from the last data pacenotch
loaded, with pace, age and reset times worked out at the moment you ask. So it is the better
choice for frequent polling: asking it often costs the usage endpoint nothing.

**Who can read it.** There is no key.

- Any user or program on this computer can read your usage while the port is on, including
  `raw` with the extra-usage money fields. On a shared computer, leave it off.
- It listens on `127.0.0.1` (IPv4) only, so other computers can't connect. Use that
  address, not your machine's name: `localhost` may resolve to `::1` first, and not every
  HTTP client falls back to IPv4.
- Web pages can't read it: a request must name `127.0.0.1` or `localhost` and the port in
  its `Host` header, must not carry an `Origin` header, and no CORS header is sent.
- Only `GET` and `HEAD` on `/usage`. The token is never served.

### Recipes for agents

Paste this into the instructions of an agent (a `CLAUDE.md`, a system prompt):

> Before a long task, read `http://127.0.0.1:47615/usage` (pacenotch). If `ok` is false or
> `data.stale` is true, don't rely on the numbers. If `weekly_ahead` is true, slow down or
> stop and tell me.

A shell check that returns `0` (go on), `1` (slow down) or `2` (no usable answer: pacenotch
isn't running, or its data is stale), so a script can tell "slow down" from "unknown":

```bash
room_left() {
  local j
  j=$(curl -fsS -m 2 http://127.0.0.1:47615/usage) || return 2
  jq -e '.data.stale | not' <<<"$j" >/dev/null || return 2
  jq -e '.weekly_ahead | not' <<<"$j" >/dev/null
}

room_left; case $? in 1) echo "slow down";; 2) echo "pacenotch has no data";; esac
```

One line for a status line, which works on Ultra too (no `five_hour` window):

```bash
curl -fs -m 1 http://127.0.0.1:47615/usage | jq -r '[(.windows.five_hour // empty | "5h \(.left_percent)%"), (.windows.seven_day // empty | "7d \(.left_percent)%")] | join(" · ") + " left"'
```

It prints `5h 88% · 7d 93% left`, or `7d 59% left` without a 5-hour window.

## Platform notes

**macOS.** The builds are signed ad hoc, not notarized, so Gatekeeper blocks them after a
download. Remove the quarantine flag once:

```bash
xattr -d com.apple.quarantine pacenotch.app
```

(or the binary you downloaded). pacenotch reads the token with
`security find-generic-password -s "Claude Code-credentials" -w`; macOS may ask you to allow
it the first time.

**Start at login** writes the OS's own entry, for the copy of pacenotch you enabled it
from (moving the app updates it at the next launch): `~/Library/LaunchAgents/io.github.carlok.pacenotch.plist`
on macOS (listed in System Settings → General → Login Items), `~/.config/autostart/pacenotch.desktop`
on Linux, and the `pacenotch` value under `HKEY_CURRENT_USER\Software\Microsoft\Windows\CurrentVersion\Run`
on Windows. Turning the setting off removes it.

**Ubuntu.** The tray icon uses AppIndicator, which Ubuntu enables by default. On a GNOME
desktop without it, install the *AppIndicator and KStatusNotifierItem Support* extension.

**Windows.** One executable can't cleanly be both a console and a GUI app, so there are
two: `pacenotch_windows_amd64.exe` for the terminal and `pacenotch-gui_windows_amd64.exe`
for the tray. pacenotch turns on virtual-terminal processing for colors. If the bars show
up as boxes or question marks in an old console, use `pacenotch --ascii`.

## How it works

- **Data.** `GET https://api.anthropic.com/api/oauth/usage`, the undocumented endpoint
  behind Claude Code's usage display. It may change without notice and it rate-limits, so
  pacenotch treats every field as optional and caches the answer.
- **Token.** `PACENOTCH_TOKEN` if set; otherwise the macOS keychain; otherwise
  `~/.claude/.credentials.json` (`%USERPROFILE%\.claude\.credentials.json` on Windows).
  pacenotch never writes it, and never prints or logs it (tests check stdout, stderr,
  errors and cache files for a canary token).
- **Expired token.** Claude Code refreshes its token only when it makes a request, and the
  Claude desktop app keeps a separate login, so the token pacenotch reads can expire while
  you work. The GUI (setting *Refresh expired token via Claude Code*, on by default) and
  `pacenotch --refresh-token` then run one tiny headless request,
  `claude -p "Reply with OK." --model haiku --no-session-persistence --restricted`, from an
  empty folder, at most every 10 minutes. Claude Code refreshes its own token as a side
  effect; the request uses a very small amount of your usage. While the token stays
  expired, pacenotch shows the last data as STALE and stops calling the endpoint until the
  credentials change.
- **Cache.** `usage.json` in `pacenotch/` under the user cache directory
  (`~/Library/Caches` on macOS, `~/.cache` on Linux, `%LocalAppData%` on Windows). When a
  fetch fails, the cached data is shown marked **STALE** with its age and the reason.
  After HTTP 429, watch mode and the GUI back off from 5 up to 30 minutes.
- **History.** `history.jsonl` beside it holds one line per window per fetch (when,
  which window, the used percent, the reset time) for the charts, 8 days at most. It is
  written by the GUI app and `pacenotch serve`, never by a one-off terminal run, and only
  readable by you. It never holds the token or any other part of the response.
- **Local port.** Off by default. When on, it listens on `127.0.0.1` only, has no key and
  never serves the token; see [The local port](#the-local-port) for who can read it.
- **Math.** For a window of length W with `left` seconds to the reset:
  `pace = (W − left) / W`, `delta = used − pace`, `budget = (100 − used) / (left in hours or days)`,
  and `projection = used / pace`, computed once 5% of the window has passed.

## Development

```bash
make test         # race-enabled unit tests
make test-gui     # race-enabled tests of the Fyne glue (needs cgo)
make cover        # unit + end-to-end coverage, merged, per package and per function, gated
make cover-html   # coverage.html from the merged profile
make fuzz         # short fuzz runs (CI runs 30 s per target, on Linux)
make golden       # regenerate testdata/golden; review the diff
make screenshots  # README images in docs/
```

See [CONTRIBUTING.md](CONTRIBUTING.md) for the rules a change has to meet, and
[SECURITY.md](SECURITY.md) to report a vulnerability.

CI also runs `govulncheck` on Linux; it fails the build when pacenotch's code reaches a
known vulnerability in Go or in a dependency.

pacenotch began as a bash script, kept in `reference/claude-pace.sh`. The **parity tests**
run a copy patched only to fix the clock (`testdata/reference.sh`) and the Go binary on
every fixture at several widths, and require byte-identical output. Golden files, fuzz
tests for the timestamp and response parsers, and the token-leak tests cover the rest.

**Reading the coverage.** `make cover` ends with a gate table like this one:

```text
internal/pace                       100.0%      100%  ok (98/98 statements)
internal/usage                      100.0%       90%  ok (312/312 statements)
internal/tui                         99.5%       90%  ok (380/382 statements)
internal/gui(model+raster)          100.0%       90%  ok (369/369 statements)
internal/claudecli                  100.0%       90%  ok (82/82 statements)
internal/instance                   100.0%       90%  ok (41/41 statements)
internal/autostart                  100.0%       90%  ok (102/102 statements)
internal/update                     100.0%       90%  ok (62/62 statements)
internal/report                     100.0%       90%  ok (47/47 statements)
internal/serve                       98.1%       90%  ok (53/54 statements)
module(unit+e2e)                     99.8%       85%  ok (1559/1562 statements)
```

The minimums live in `scripts/coverage-thresholds.txt`. The profile merges the unit tests
with end-to-end runs of a `go build -cover` binary, so `main` and flag handling count too.
Open `coverage.html` to see covered code in green and uncovered code in red; CI uploads one
per OS as the `coverage-<OS>` artifact. The Fyne glue (`internal/gui/*_fyne.go`) has its
own tests but no gate: everything it displays comes from the tested view-model and bar
rasterizer.

**Layout.**
- `internal/usage`: credentials, fetch, cache, parsing, and the recovery of an expired token.
- `internal/pace`: the math. Pure functions, gated at 100%.
- `internal/report`: the JSON for `--json` and the local port, built from the pace rows.
- `internal/serve`: the local port (`127.0.0.1`, no key).
- `internal/tui`: the terminal renderer, watch mode, `--json` and `pacenotch serve`.
- `internal/gui`: the view model, the one bar rasterizer shared by window and tray, settings, and the Fyne glue (`*_fyne.go`, behind the `gui` build tag).
- `internal/claudecli`: finds Claude Code and runs the tiny request that refreshes its token.
- `internal/instance`, `internal/autostart`, `internal/update`: one window at a time, start at login, and the daily check for a newer release.
- `e2e`, `cmd/pacenotch`, `cmd/pacenotch-gui`.

**Vendored systray.** Fyne's tray code forces macOS menu bar icons into a 16×16-point
square. `third_party/systray` is `fyne.io/systray` with a two-line patch that keeps the
aspect ratio, so the menu bar icon can be 2:1; see
[`PACENOTCH_PATCH.md`](third_party/systray/PACENOTCH_PATCH.md).

## Credits

Written by Carlo Perassi. Built with [Go](https://go.dev) and [Fyne](https://fyne.io),
including a patched copy of [fyne.io/systray](https://github.com/fyne-io/systray)
(Apache 2.0). Claude is a trademark of Anthropic; this project is unofficial.

## License

[MIT](LICENSE)

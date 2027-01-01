# updater-charm

A flight-deck full-screen terminal updater built with Go and the Charm stack
(Bubble Tea v2, Lip Gloss v2, Bubbles v2, Huh, Glamour, Harmonica, Log): pick sources and
packages, watch live progress and streamed output, then review the summary.
It is a native Windows executable that upgrades globally installed npm packages,
winget packages, Microsoft Store apps, pending Windows updates and
user-defined scripts.

It provides an interactive TUI and a headless CLI mode, with config files and a
structured JSONL diagnostic log.

## Requirements

- Windows 10/11 (the sources use PowerShell, winget and the StoreCLI).
- Optional per source: `npm`, `winget`, `store` (StoreCLI), PowerShell, and any
  executables listed in the config.

## Usage

```
updater-charm [options]
```

| Flag | Meaning |
| --- | --- |
| `-n, --dry-run` | Show what would be upgraded without changing anything. |
| `-y, --yes` | Skip pickers and upgrade everything (shows the TUI when interactive; headless without a TTY). |
| `--json` | Print upgradable items as JSON and exit. |
| `--source <id>` | Only use this source (repeatable). |
| `--log <path>` | Write the diagnostic log here (default `%TEMP%\updater`). |
| `--log-level <l>` | `off | debug | info | warn | error` (default `info`). |
| `--no-log` | Do not write a log at all. |
| `-h, --help`, `-v, --version` | Help / version. |

Interactive mode is used when stdin and stdout are TTYs and `--json` is not
given. `--yes` still shows the TUI when interactive: it pre-selects every
available source and upgrade and starts the scan/apply immediately, skipping
the pickers and the confirm dialog. Without a TTY (or with `--json`) the
headless path is used.

### Exit codes

- `0` success, nothing to do, or nothing picked
- `1` an upgrade failed or a scan errored
- `2` invalid usage or no TTY without `--yes`
- `130` user cancel

### Headless output

```
✔ <name> <version>            # one line per upgraded item
✖ <name>: <error>             # per failed item (stderr)
(N ignored · M pinned by config)
Would upgrade N package(s).   # --dry-run
Done: X upgraded, Y failed.
```

### TUI keys

`↑/↓` or `j/k` move · `space` toggle · `a` all/none · `/` filter (packages) ·
`enter` scan / upgrade (a Huh confirm dialog opens before running) · `esc` back /
cancel · `?` help overlay · `q` quit. On the summary, `o`
(or `tab`) toggles back to the run output, `c` copies the report (OSC 52) with
a short `✓ copied` badge, and `esc`/`enter`/`q` exits.

The header carries the phase and a 4-step indicator (Sources → Packages →
Upgrade → Summary). Package rows show `current → latest`, `pinned` and
`not found` badges; locked rows cannot be selected. The running list and the
summary list show the same `current → latest` transitions (failures first,
`… +N more` when clipped); on short panes the summary's KPI tiles collapse to
a one-line strip to make room for the list.

The TUI uses a fixed light/dark hex palette (gradients and accents) chosen from
the terminal background colour, with dark as the fallback, rather than ANSI
palette slots 0–15.

## Configuration

User config: `%USERPROFILE%\.config\updater\config.json` (falls back to `$HOME`,
then `%APPDATA%\updater\config.json`). It is created on first run with empty
lists. A project-local `updater.config.json` in the working directory overrides
it **per key**.

```json
{
  "ignore": ["winget:Nadeo.ManiaPlanet", "npm:@types/*"],
  "pin": ["npm:typescript"],
  "scripts": [
    { "name": "PowerShell", "path": "scripts\\powershell-update.ps1", "interpreter": "powershell.exe", "args": ["-Elevate"] },
    "scripts\\plain.cmd"
  ]
}
```

- `ignore` hides items; `pin` keeps them visible but locked (ignore wins).
- Rules are `source:pattern` or bare `pattern`; `*` matches anything, `?` one
  character, matching is case-insensitive against the display name, the id with
  and without its `source:` prefix, and the source id itself.
- Script entries accept `path`, optional `name`, `interpreter`, `args`, `cwd`.
  Relative paths resolve against the config file that supplied them; `cwd`
  defaults to the script's directory. With an interpreter the command is
  `<interpreter> <path> <args>`, otherwise `<path> <args>`.
- Scripts whose executable (or interpreter) is missing are listed disabled
  (`not found`). Duplicate names are disambiguated as `custom:<name>#N`.

### Custom scripts report

Scripts are **non-interactive by contract**: they run captured and must not
prompt. They may print one `[updater]` line on stdout (the last one wins,
ANSI is stripped, whitespace/wraps tolerated):

```
[updater] updated
[updater] updated 1.25.0
[updater] updated 1.24.0 -> 1.25.0   (also `→`)
[updater] current
[updater] current 1.25.0
[updater] error download failed
```

A non-zero exit always fails; an `error` marker fails even on exit 0; a success
marker never rescues a non-zero exit; no/invalid marker falls back to the exit
code. Result copy shows `from → to` / version / `updated` / `up to date`;
failure shows the marker message instead of `exit code N`.

## Sources

- **npm** — `npm outdated -g --json` (exit 0 or 1 accepted; exit 1 with a JSON
  `error` object fails); upgrade `npm install -g <name>@latest`.
- **winget** — `winget upgrade --include-unknown --disable-interactivity
  --accept-source-agreements`, fixed-width table sliced at header offsets;
  truncated `…` rows fail later with winget's error.
- **store** — StoreCLI `store.exe`: `store updates`, `store update <key>
  --apply`, `store installed --filter <key>`. Exit codes are not trustworthy;
  results come from output markers, ambiguous non-zero exits are checked with
  `store update <key>` (no `--apply`), in-flight watch probes resolve hand-off
  deployments, `NOT_A_PRODUCT` falls back to the store-managed bulk pipeline,
  and a successful result is refined with the version now installed.
- **windows-update** — PowerShell COM (`Microsoft.Update.Session`) list script;
  installs happen in one elevated batch (`Start-Process -Verb RunAs -Wait`,
  one UAC prompt) with results via a temp JSON file. Scripts are embedded from
  `internal/source/windowsupdate/scripts/*.ps1`.
- **custom** — user scripts from config (see above).

## Diagnostics

The diagnostic log is on by default at `info`: one JSONL file per run in
`%TEMP%\updater\updater-<yyyyMMdd-HHmmss>-<pid>.log`, keeping the newest 10
files / 2 MB total. Fields are clipped at 8 KB and lines at 32 KB. Events cover
`session.start/end`, `config.load`, `discover.*`, `scan.*`, `proc.spawn/
heartbeat/stall/exit/tail`, `console.mode`, `engine.*`, `store.*`, `wu.*`,
`npm.*`, `winget.*`, `custom.*`, `ui.stage`, `ui.upgrade`, `ui.upgrade.end`,
`ui.summary`, `ui.quit` (with `reason`), and `session.end` also records `reason`.
Heartbeats run every 5 s
and stall warnings every 180 s (a warning never kills the child).

Environment overrides: `UPDATER_LOG_DIR`, `UPDATER_LOG_LEVEL`,
`UPDATER_LOG_HEARTBEAT_MS`, `UPDATER_LOG_STALL_MS`, plus the Store source knobs
(`UPDATER_STORE_PROBE_TIMEOUT_MS`, `UPDATER_STORE_PROBE_RETRY_MS`,
`UPDATER_STORE_PROBE_EVERY_MS`, `UPDATER_STORE_PROBE_MS`,
`UPDATER_STORE_TIMEOUT_MS`, `UPDATER_STORE_MANAGED_POLL_MS`,
`UPDATER_STORE_MANAGED_TIMEOUT_MS`).

## Development

```powershell
go test ./...                 # unit + layout tests
go vet ./...
go run ./scripts/build        # dist/updater-charm.exe with version resource + icon
powershell -File scripts/install.ps1 --yes   # stage to %USERPROFILE%\.local\bin
```

Manual real-mode checks live in [`SMOKE.md`](SMOKE.md) — run them by hand, never
from automated tests.

`VERSION` is the single version source: `scripts/build` feeds it to
`--version` (`-X updater-charm/internal/version.Version=...`) and to the exe's
Windows `FileVersion` through a generated `.syso` (goversioninfo). The install
script reads `FileVersion` from both exes, warns when unchanged (prompt then
defaults to no), stages to `.new` + rename, and reports PATH presence.

### Layout

```
cmd/updater-charm/      flags, TTY detection, mode dispatch, log wiring
internal/app/           Bubble Tea model, screens, theme, help/confirm overlays
internal/engine/        discover, scan, applyGroup, groupBySource (UI-agnostic)
internal/source/        registry + npm, winget, store, windowsupdate, custom
internal/headless/      --json/--yes/--dry-run/no-TTY flows
internal/config/        paths, load/merge, script resolution, rule matching
internal/log/           JSONL diagnostic log (backed by charm.land/log v2)
internal/proc/          captured child spawn, shims, line streaming, no-window
internal/console/       Windows console input/output mode snapshot+restore
internal/marker/        [updater] parser + result mapping
internal/state/         pure selection/flow helpers
internal/types/         UpgradeItem, UpgradeResult, Source, UpgradeOptions
internal/version/       VERSION reading/formatting helpers
scripts/                build tool (Go) and install.ps1
```

Design rules:

- Sources are self-contained adapters behind `types.Source` and never import
  `internal/app`; the engine is UI-agnostic and reports progress through
  callbacks; the app bridges those callbacks into Bubble Tea messages.
- No PTY or embedded terminal: every child is captured, with
  `CREATE_NO_WINDOW` so it cannot draw over the TUI; `.cmd`/`.bat` shims go
  through `cmd.exe /d /s /c`. Console modes are snapshotted and restored around
  every child.
- Styling is palette-aware through `lipgloss.LightDark` with a fixed light/dark
  hex palette; the header, cards and overlays use hex-blended gradients (not the
  terminal's ANSI palette slots).

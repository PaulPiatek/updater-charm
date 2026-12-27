# updater-charm — rewrite plan (Go + Bubble Tea)

Status: **milestones 0–6 complete — foundations, all five sources, engine wired
into the TUI, huh/glamour/bubbles polish (incl. `/` package filter), logging on
charm.land/log v2, headless/CLI, golden UI snapshots at 80×24 and 160×50, pty
e2e, packaging (`VERSION`, goversioninfo `.syso` + icon, `scripts/build`,
`scripts/install.ps1`) and README/AGENTS.md. Copy-report (OSC 52 + toast), interactive `--dry-run` wording, and the manual
smoke checklist (`SMOKE.md`) are done. Only the deliberate manual real-mode
smoke tests in `SMOKE.md` remain — never run real upgrades from automated
tests.**
Source app to port: `../updater-tui` (Bun/TypeScript + OpenTUI). Its `AGENTS.md` and
`README.md` are the behavioural spec; the 20 `tests/*.test.ts` suites (plus
`helpers.ts`) are the parity checklist — the old-UI suites listed in §6 are
superseded, not ported.

## 1. Goal

Rewrite `updater-tui` from scratch in **Go** as a new module in this folder, using
Charm's stack, as a single Windows executable with a fresh, "fancy" UI.

Locked decisions:

- **Stack:** Go 1.27.5 + the Charm **v2** line, pinned in `go.mod` (latest as
  of 2026-12-27; v2 modules live under the `charm.land/` vanity path):
  `charm.land/bubbletea/v2 v2.4.1`, `charm.land/lipgloss/v2 v2.1.1`,
  `charm.land/bubbles/v2 v2.2.2`, `charm.land/huh/v2 v2.0.3`,
  `charm.land/glamour/v2 v2.1.0`, `charm.land/log/v2 v2.0.1`,
  `github.com/charmbracelet/harmonica v0.2.0`,
  `github.com/charmbracelet/x/ansi v0.12.2`, `github.com/charmbracelet/x/term v0.2.2`,
  `golang.org/x/sys v0.51.0`. (The old standalone `termenv` pin is dropped:
  lipgloss v2 uses `colorprofile` directly.) Test deps:
  `github.com/charmbracelet/x/exp/teatest/v2 v2.0.0-20261227002145-8a6bb9717ece`,
  `github.com/charmbracelet/x/exp/golden v0.1.0`, `github.com/aymanbagabas/go-pty v0.2.3`.
  Build dep: `github.com/josephspurrier/goversioninfo v1.7.0` (fallback
  `github.com/tc-hib/go-winres v0.3.3`). No v1 imports.
- **New UI, new look.** Current layout (two flex panes + bottom bar) and
  `theme.ts` are **not** ported. Design a layout that suits terminal UI libraries
  natively; colours/typography are chosen fresh (still respect the terminal's
  colour profile — no hardcoded hex that breaks on light schemes).
- **No virtual terminal.** No PTY, no embedded terminal emulator, no
  `EmbeddedTerminalRenderable` equivalent. Custom scripts become
  **non-interactive by contract**; their output is streamed as lines into a pane
  (see §5). `hostProcess`, `runMode: "stream"`, the overlay and the enter-race
  class of bugs disappear.
- **Keep the user-facing contract** so both apps can share one machine config
  and scripts during migration (§2).
- Out of scope: OpenTUI/Bun/TS, reactive bindings, `bunfig.toml`, `--source`
  picker in GUI, in-pane pin/ignore editing.

## 2. Compatibility contract (do not accidentally change)

### CLI
`updater-charm [options]` with the same flags, help text content and exit codes
(the help/interactive-keys text reflects the new flight-deck UI):

| Flag | Meaning |
| --- | --- |
| `-n, --dry-run` | report commands without running them |
| `-y, --yes` | skip pickers, upgrade everything |
| `--json` | print upgradable items as JSON and exit |
| `--source <id>` | filter sources (repeatable) |
| `--log <path>`, `--log-level off\|debug\|info\|warn\|error`, `--no-log` | diagnostic log |
| `-h, --help`, `-v, --version` | as today |

Exit codes: `0` success / nothing to do / nothing picked; `1` an upgrade failed
or a scan errored; `2` invalid usage or no TTY without `--yes`; `130` user
cancel. Interactive only when stdin+stdout are TTYs and not `--json`/`--yes`.
Headless output formats (`✔`, `✖`, `(N ignored · M pinned by config)`,
`Would upgrade N package(s).`, `Done: X upgraded, Y failed.` etc.) stay the same.

### Config (`internal/config`)
- User: `%USERPROFILE%\.config\updater\config.json` (fallback `$HOME`, then
  `%APPDATA%\updater\config.json`), auto-created with
  `{ "ignore": [], "pin": [], "scripts": [] }`.
- Project override: `./updater.config.json`, **per key** (not deep-merged).
- Keys: `ignore`, `pin`, `scripts` (`path`, optional `name`, `interpreter`,
  `args`, `cwd`; shorthand string path allowed; relative paths resolve against
  the config file that supplied them; script `cwd` defaults to script dir).
- Rule syntax: `source:pattern` or bare `pattern`, case-insensitive, matched
  against display name, id with and without its `source:` prefix, and the
  source id itself.

### Custom scripts
- Contract change: **scripts must not prompt** (all real ones already pass
  `--non-interactive`/`-NoConfirm` or print markers only). Document it.
- Executable missing (or interpreter missing) → item shown disabled/locked.
  Duplicate names disambiguate as `custom:<name>#N`.
- `[updater]` stdout marker — parse the **last** one, ANSI-stripped, whitespace
  and wrap tolerant; forms:
  `updated [ver]`, `updated <from> -> <to>` (`→` too), `current [ver]`,
  `error <message>` (capped 300 chars). Verdict rules: non-zero exit always
  fails; final `error` fails even on exit 0; success marker never rescues
  non-zero exit; no/invalid marker = exit-code-only behaviour. Result copy
  shows `from → to` / version / `updated` / `up to date`; failure shows marker
  message instead of `exit code N`. Log `custom.result`.
- `--dry-run` command string identical.

### Sources (behaviour, parsers and quirks arrive as-is)
- **npm**: `npm outdated -g --json` (exit `0` or `1` accepted; other exits fail,
  and exit 1 with an `{"error":…}` object on stdout also fails); upgrade
  `npm install -g <name>@latest`; package names prefixed/scoped parsed as today.
- **winget**: `winget upgrade --include-unknown --disable-interactivity
  --accept-source-agreements`; slices the fixed-width table at header offsets;
  `…` truncated row fails with winget's error; upgrade command args as in
  `winget.ts`.
- **windows-update**: PowerShell COM (`Microsoft.Update.Session`) list script
  (JSON lines + `__list` summary marker `{count}`, compare with `parsed` and
  warn on mismatch); upgrade = one elevated batch: write `.ps1`+result JSON to
  temp, `Start-Process -Verb RunAs -Wait`, one UAC prompt. Port the two PS
  scripts verbatim into `.ps1` files embedded with `//go:embed`.
- **store**: StoreCLI `store.exe`: `store updates [--filter <key>]`,
  `store update <key> --apply`, `store installed --filter <key>` probes.
  Port **all** documented quirks and verdict logic unchanged: untrustworthy exit
  codes, output-marker parsing, ambiguous non-zero + check probe, in-flight
  watch probe every 45 s after first 60 s, timeout backstop + final probe,
  spawn-failure-only probe retries (4×2 s), `NOT_A_PRODUCT` → store-managed
  `updates --filter --apply` + 3 min re-list poll, post-success version
  refinement from `store installed`. `tests/store.test.ts` and
  `tests/store-upgrade.test.ts` fixtures are the spec — do not "fix" these.
  Port its env overrides too (the tests set them):
  `UPDATER_STORE_PROBE_TIMEOUT_MS`, `UPDATER_STORE_PROBE_RETRY_MS`,
  `UPDATER_STORE_PROBE_EVERY_MS`, `UPDATER_STORE_PROBE_MS`,
  `UPDATER_STORE_TIMEOUT_MS`, `UPDATER_STORE_MANAGED_POLL_MS`,
  `UPDATER_STORE_MANAGED_TIMEOUT_MS`.
- **custom**: captured only; interpreter argv
  `<interpreter> <path> <args>`, else `<path> <args>`; output parsed via
  marker; `disabled` when missing.

### Diagnostics (`internal/log`)
Same idea, on by default at `info`, one JSONL file per run in
`%TEMP%\updater-tui\updater-<yyyyMMdd-HHmmss>-<pid>.log`, keep newest 10 / 2 MB,
field caps (8 KB clip; tail-kept for output fields) and line cap (32 KB),
event names matching today where
they still mean the same (`proc.spawn/heartbeat/stall/exit`, `console.mode`,
`store.*`, `wu.*`, `scan.*`, `engine.*`, `ui.result`, `custom.*`,
`discover.*`, `winget.list`, `config.load`). Never throws, never writes to
stdout/stderr. Heartbeats 5 s, stall 180 s (warn, never kills). Env vars
`UPDATER_LOG_DIR`, `UPDATER_LOG_LEVEL`, `UPDATER_LOG_HEARTBEAT_MS`,
`UPDATER_LOG_STALL_MS`. Tests default the log off and opt in with a temp dir
(never delete a path the test did not create — keep the `cleanup()` guard).

## 3. Package layout

```
updater-charm/
├─ go.mod                       module updater-charm
├─ cmd/updater-tui/main.go      flags, TTY detection, mode dispatch, crash handler
├─ internal/
│  ├─ types/                    UpgradeItem, UpgradeResult, Source, UpgradeOptions
│  ├─ console/                  Windows console input/output mode snapshot+restore
│  ├─ proc/                     child spawn: captured streams, shims, no-window, logs
│  ├─ log/                      JSONL diagnostic log (bounded, pruned)
│  ├─ config/                   paths, load, merge, rules matching
│  ├─ marker/                   [updater] parser
│  ├─ state/                    pure selection/flow state helpers (UI-agnostic)
│  ├─ engine/                   discover, scan, applyGroup, events/callbacks
│  ├─ headless/                 --json/--yes/--dry-run/no-TTY flows
│  ├─ source/
│  │  ├─ registry.go            createSources(config)
│  │  ├─ npm/, winget/, store/, windowsupdate/ (+ scripts/*.ps1), custom/
│  └─ app/                      Bubble Tea model, screens, styles, keymap
├─ scripts/                     install (PowerShell or Go), build helper
├─ assets/icon.ico
└─ README.md / AGENTS.md
```

Rules: sources are self-contained adapters behind the `Source` interface and
never import `internal/app`; engine is UI-agnostic and reports progress via
callbacks, the app bridges callbacks to `tea.Msg` via a channel; `state` stays
pure for unit tests.

## 4. Process layer (`internal/proc`, `internal/console`)

- Everything is captured (no pty, no inherit needed for scripts since they are
  non-interactive). Stream stdout+stderr lines to a callback for the live pane
  while accumulating a bounded tail (keep last ~64 KB) for marker/error parsing.
- Spawn with `SysProcAttr.CreationFlags = CREATE_NO_WINDOW` so a captured child
  (and its children) can't draw over the TUI. `.cmd`/`.bat` shims can't be
  spawned directly by Go — route through `cmd.exe /d /s /c` with careful
  quoting (test paths with spaces/`&`).
- **Keep the console-mode hardening:** snapshot `GetConsoleMode` for
  stdin/stdout handles before every child and restore the exact modes after
  (UAC/elevated children and legacy installers still break the mode; Bubble
  Tea's raw mode lives on the same console). Use `golang.org/x/sys/windows`
  instead of FFI. Log `console.mode {before, disturbed, restored}`.
- Heartbeat (5 s) and stall (180 s warn) timers feeding `log`, using the same
  rolling tail/bytes counters.
- Elevation: Windows Update batch and any script that self-elevates
  (`powershell-update.ps1 -Elevate`) open their own console; they cannot be
  captured live — marker/exit-code path only, same as today.
- Don't hand-roll quoting for PowerShell args; reuse the exact argument forms
  from the TS sources.

## 5. UI design (`internal/app`)

Fresh flight-deck layout (no pane split carried over). Alt-screen, responsive
to `WindowSizeMsg`, min-width fallback.

- **Header:** app name/version, animated gradient bar or pulse (lipgloss
  gradients + `tea.Tick`), phase label.
- **Screens (model state machine):**
  1. **Sources** — styled list/table with availability, checkboxes, `a` all/none,
     Enter to scan. (Bubbles `list` or custom `lipgloss/table` rows.)
  2. **Packages** — grouped rows (`lipgloss/list` or table) with checkbox,
     `current → latest` / hint, `pinned` / `not found` badges, `/` filter,
     cursor movement, `space` toggle, `enter` apply, `esc` back.
  3. **Running** — live dashboard: per-item status column (spinner/✔/✖) with
     gradient `bubbles/progress` overall bar, and a scrolling `bubbles/viewport`
     streaming the active child's output tail (ANSI-stripped via `x/ansi` for
     layout; sanitize cursor/control sequences). Esc/Ctrl+C cancellation per
     current semantics.
  4. **Summary** — result counts, failures with marker messages, reboot notice,
     log path, quit prompt.
- **Keymap/help:** `bubbles/key` + `bubbles/help` footer; `?` opens a
  `glamour`-rendered help overlay. `huh` for confirm/options dialogs (e.g.
  "upgrade N items?"), custom lipgloss overlay/`Toast` badge for short notices.
- **Fancy bits:** `harmonica` spring for selection cursor / screen transitions,
  gradient text/progress, spinner styles, toasts, optional mouse click/scroll
  (`tea.WithMouseCellMotion`). Copying: terminal native selection works
  (Shift+drag) — optionally OSC 52 via `termenv` for a "copy output" key, not a
  custom drag-select implementation.
- Styling stays palette-aware: detect profile (`termenv`), prefer terminal
  palette/adaptive colors; no hardcoded hex that collapses on light schemes,
  but the old 0–15-only and `defaultForeground()` rules are not carried over
  unless re-verified in Go's renderer.
- Output pane must be usable at 80×24 and gorgeous at 160×50; snapshot tests
  at both sizes.

## 6. Testing

- **Unit:** port `tests/state.test.ts`, `config`, `log`, `console-mode`
  (`internal/console`), `proc` (fake `.cmd` files in temp dirs, ConPTY-less),
  `custom` (marker matrix + local temp scripts), `npm`, `winget`,
  `windows-update`, `store`/`store-upgrade` (fixtures/real captured output,
  with the `UPDATER_STORE_*` knobs above), `engine`, `headless`. Colocate
  `_test.go`. `tests/build-exe.test.ts` maps to a test of version/syso
  generation (`windowsVersion` normalisation + `--version` agreement).
- **Not ported (old-UI tests, superseded by §5):** `app`, `checklist`, `output`,
  `theme`, `copy-selection`, `enter-race`, `overlay-*` and
  `scripts/fake-prompt.ps1`; `examples/` is left behind unless needed.
- **App:** pure `Update`/`View` tests plus `charmbracelet/x/exp/teatest/v2` and
  golden views (`charmbracelet/x/exp/golden`) at fixed sizes; assert pane
  contents, no-overflow at width.
- **E2E:** one Go harness on a real ConPTY (`aymanbagabas/go-pty v0.2.3`)
  that spawns the built exe from a temp cwd and drives the whole flow with
  marker probes (replaces `scripts/pty-*.ts`, `overlay-*.ts`).
- When a port decision is ambiguous, the TS test is the oracle.

## 7. Build, versioning, install

- `go run ./scripts/build` reads `VERSION`, generates the versioninfo resource
  with `go tool goversioninfo` and runs
  `go build -trimpath -ldflags "-s -w -X updater-charm/internal/version.Version=<v>" -o dist/updater-charm.exe ./cmd/updater-tui`
  (path/name decision in §9).
- **One version source** feeding both `--version` and the exe's Windows file
  version (as today): choose a small generated `.syso` resource (e.g.
  `goversioninfo v1.7.0`, driven by the same constant/file) so the two
  cannot drift. `scripts/install` reads the embedded `FileVersion` from both
  staged and installed exe and warns/defaults-no when unchanged, stages to
  `.new` + rename, confirms on TTY (fails fast without one unless `--yes`),
  copies to `%USERPROFILE%\.local\bin`, reports PATH presence.
- Icon from `assets/icon.ico`.

## 8. Milestones

| # | Deliverable | Done when |
| --- | --- | --- |
| 0 | Install Go 1.27.5 (not on this machine yet), bootstrap `go.mod` with the pinned v2 deps, hello Bubble Tea alt-screen app on Windows Terminal | exe builds and runs; console resize/quit works |
| 1 | Foundations: `types`, `proc`(+shims/no-window), `console`, `log`, `config`, `marker`, `state`, `engine` with a fake source | ported unit tests green; child spawn/console restore verified with a fake `.cmd` |
| 2 | Sources: npm → winget → custom → windows-update → store (hardest last), each with its tests/fixtures/embedded PS scripts | parity tests green; `--dry-run`/`--yes` output matches |
| 3 | CLI + headless: flags/help/version/exit codes, `--json`, logging env/flags | old README behaviours reproduced headlessly |
| 4 | TUI v1: screens 1–4, keymap, streaming viewport, progress, summary | model + golden tests green; manual run upgrades real npm/winget items |
| 5 | Fancy polish: gradients, harmonica motion, huh dialogs, glamour help, toasts, mouse | snapshot suite covers every screen at 80×24 and 160×50 |
| 6 | Packaging: exe resource/version, install script, pty e2e, README + AGENTS.md | fresh machine build+install documented; e2e passes; real UAC WU/store/scripts smoke-tested |

## 9. Open decisions (resolve at the phase noted)

1. ~~Binary name/install location~~ **resolved:** shipped as
   `updater-charm.exe` (dist + `%USERPROFILE%\.local\bin`), sharing
   `~/.config/updater` and `%TEMP%\updater-tui` logs with the old app;
   help/error text uses `updater-charm`.
2. ~~Bubble Tea v1 vs v2~~ **resolved:** v2 line only, pinned in §1.
3. ~~Go toolchain~~ **resolved:** Go 1.27.5, plain `go build`, no CGO — not
   installed on this machine yet; install it first in Phase 0.
4. **Config compatibility of scripts**: there is no `interactive` key today
   (scripts only have `path`, `name`, `interpreter`, `args`, `cwd`), so nothing
   to carry over — just document the non-interactive contract. (Phase 2)
5. Copy UX: native selection only vs add OSC 52 "copy output" key. (Phase 5)
6. Whether to keep `%~dp0`-style path quirks of install script in Go or
   PowerShell. (Phase 6)

## 10. Parity checklist (old → new)

| Old | New |
| --- | --- |
| `src/types.ts` | `internal/types` |
| `src/console-mode.ts` | `internal/console` (x/sys/windows) |
| `src/proc.ts` | `internal/proc` (captured + line streaming, shims, no-window, heartbeat/stall) |
| `src/log.ts` | `internal/log` |
| `src/config.ts` | `internal/config` |
| `src/state.ts` | `internal/state` |
| `src/engine.ts` | `internal/engine` |
| `src/headless.ts` | `internal/headless` |
| `src/index.ts` | `cmd/updater-tui/main.go` |
| `src/sources/{npm,winget,store,windows-update,custom,index}.ts` | `internal/source/*` (+ embedded `.ps1`) |
| `src/ui/{app,checklist,output,theme,toast,overlay-terminal}.ts` | new `internal/app` (no overlay/theme port) |
| `scripts/build-exe.ts`, `install.ts`, `make-icon.ts` | Go/PowerShell build+install scripts; icon asset |
| `tests/*.test.ts` | ported as Go tests (§6); old-UI suites dropped; `helpers.ts`/PTY harness → Go e2e |
| `AGENTS.md`, `README.md` | written fresh for Go repo, carrying the operational gotchas |

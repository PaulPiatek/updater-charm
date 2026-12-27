# AGENTS.md

Guidance for agents working on this Go rewrite of `updater-tui`.

## Goal

Keep the user-facing contract while replacing the old Bun/OpenTUI app: single
Windows executable, the same CLI flags/help/exit codes, the same config paths
and rule syntax, the same source behaviour and quirks, the same diagnostics log
contract. The TUI is new and built with the Charm v2 libraries.

Source of parity: [PaulPiatek/updater-tui](https://github.com/PaulPiatek/updater-tui)
(`AGENTS.md`, `README.md` and the `tests/*.test.ts` suites). When a port
decision is ambiguous, the TS test is the oracle. Notes on quirks in the old
`AGENTS.md` (StoreCLI exit codes, Windows Update COM API, console modes) still
apply.

## Workspace rules (user request)

- **Never write outside this folder** (except install targets when the user
  explicitly asks). Go caches/temp live in `.gopath/`, `.cache/`, `.tmp/`
  inside the repo; run Go with:
  ```
  GOENV=off GOTOOLCHAIN=local GOCACHE=$PWD/.cache/go-build \
  GOPATH=$PWD/.gopath GOMODCACHE=$PWD/.gopath/pkg/mod \
  TMP=$PWD/.tmp TEMP=$PWD/.tmp go ...
  ```
- **Never use recursive deletes** (`rm -rf`, `Remove-Item -Recurse`). Remove
  explicit files/dirs only. Tests use `t.TempDir()`.
- **Before each commit**, bump `VERSION` (patch increment, plain `X.Y.Z`
  with no `-dev` or other suffix, e.g. `0.4.0` → `0.4.1`) so every
  build/install changes the reported version.
- When launching the TUI in a Rex preview pane, set `UPDATER_LOG_DIR` to
  `.tmp/logs` and pass `--demo` so no real package managers/config paths are
  touched. `--demo` is development-only.
- **Never let automated tests or previews start real upgrades.** The
  interactive TUI must forward `--source` into `engine.Discover`; the ConPTY
  e2e test uses `--source custom` with a temp project config and asserts the
  sources screen shows only "Custom scripts" before sending any keys. Tests
  that need flags must pass them to `app.Options` as well as `headless.Options`.

## Build & test

- Go 1.27.5, standard library + pinned `charm.land/*` v2 modules (see `go.mod`).
- Manual real-mode checks are documented in `SMOKE.md`; automated tests must
  stay offline/fake (only the custom source with a temp config, or `--demo`).
- `go test ./...` — unit tests for log/config/marker/console/proc/engine/state/
  headless/version and every source, plus `internal/app` layout/overlay tests.
- `go vet ./...`.
- `./build.ps1` (repo root) runs `test`, `build`, `vet` or `all` using
  repo-local caches; it prompts when no target argument is given.
- `go run ./scripts/build` — builds `dist/updater-charm.exe`; `VERSION` drives
  both `-X updater-charm/internal/version.Version` and the exe `FileVersion`
  via goversioninfo `.syso` (`cmd/updater-charm/resource_windows_amd64.syso`,
  generated, ignored). `scripts/install.ps1` stages to
  `%USERPROFILE%\.local\bin` and supports `--bin-dir`/`--source` for local
  testing.

## Invariants (do not "fix" these)

- **Console modes**: every child runs inside `console.WithRestored`, which
  snapshots and restores stdin/stdout `GetConsoleMode` and logs
  `console.mode`. Bubble Tea raw mode lives on the same console.
- **No PTY / no visible console**: captured children use
  `CREATE_NO_WINDOW`; `.cmd`/`.bat` shims route through
  `cmd.exe /d /s /c` with careful quoting. There is no embedded terminal;
  custom scripts are non-interactive by contract.
- **Store source quirks**: untrustworthy exit codes, output markers, ambiguous
  non-zero + check probe, in-flight watch probe, timeout backstop + final probe,
  spawn-failure-only retries (4×2 s), `NOT_A_PRODUCT` → `store updates --filter
  --apply` + re-list polling, post-success `store installed` version refinement.
  Env knobs `UPDATER_STORE_*` are used by tests. Preserve `internal/source/store`
  behaviour exactly.
- **Windows Update**: two embedded PowerShell scripts under
  `internal/source/windowsupdate/scripts/`; list JSON lines plus the `__list`
  summary marker; one elevated install batch with one UAC prompt.
- **Log contract**: append-only JSONL, never stdout/stderr, never throws,
  bounded (10 files / 2 MB, 8 KB field clip, 32 KB line cap), envelope fields
  (`ts`, `mono`, `seq`, `level`, `event`, `session`, `pid`, `mode`) always win.
  It is implemented on `charm.land/log/v2` with the timestamp/message keys
  renamed to `ts`/`event`; keep that backend and keep tests opting in with a
  temp `UPDATER_LOG_DIR` (default off under `testing.Testing()`).
- **Headless strings and exit codes** must stay identical (`✔`, `✖`,
  `(N ignored · M pinned by config)`, `Would upgrade N package(s).`,
  `Done: X upgraded, Y failed.`, 0/1/2/130).
- **One version source**: `VERSION`; build tool feeds CLI and exe resource.

## Architecture notes

- Sources implement `types.Source` (and optionally `types.BatchSource`), never
  import `internal/app`. Engine is UI-agnostic; `internal/app` consumes engine
  events through a channel (`waitEvent`) and logs stage/summary events.
- Sources accept injectable runners (`NewWithRunner`) for tests; `proc.Run`
  captures output, streams lines, enforces `CREATE_NO_WINDOW` and console
  restore, and holds `ProcLog` timers for heartbeats/stalls.
- UI is Bubble Tea v2 (`View() tea.View`, alt screen, declarative fields).
  Lip Gloss v2 layers/compositor draw the Huh confirm dialog and Glamour help
  overlay; gradient helpers and palette-aware colors live in `internal/app`.
  The Go TUI deliberately uses a fixed light/dark **hex** palette (selected from
  `tea.BackgroundColorMsg`, dark fallback) and hex-blended gradients, not the
  old updater-tui ANSI-slot-only (`0–15`) contract; `internal/app/theme_test.go`
  guards the palette values, source colors, shimmer and light/dark switching.
  `--demo` uses the sample dataset in `internal/app/demo.go` for previews;
  default mode uses `engine.Discover` + async `engine.Scan`/`ApplyGroup`.
- Keep `go:embed` PowerShell scripts in sync when changing Windows Update
  behaviour, and keep the matching Go tests (`internal/source/windowsupdate`).

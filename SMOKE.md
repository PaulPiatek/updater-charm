# Manual smoke-test checklist (real mode)

**Never run these from automated tests.** Real mode spawns package managers and
can open UAC prompts. Work through the list by hand, one source at a time, and
stop at the first surprise.

## 0. Build and version

```powershell
go test ./...
go vet ./...
go run ./scripts/build
.\dist\updater-charm.exe --version
(Get-Item .\dist\updater-charm.exe).VersionInfo.FileVersion
powershell -File scripts/install.ps1 --yes --bin-dir .\.tmp\bin
```

Both version outputs must match `VERSION` (e.g. `0.4.0-dev` / `0.4.0.0`).

## 1. Headless dry run (no changes)

```powershell
.\dist\updater-charm.exe --dry-run --source npm
.\dist\updater-charm.exe --dry-run --source winget
.\dist\updater-charm.exe --dry-run --source store
.\dist\updater-charm.exe --dry-run --source windows-update
```

Check the printed commands look right. `--json --source <id>` should print the
item list and nothing else on stdout.

## 2. Custom source in an isolated project

In a temp directory you create inside this repo (`.tmp\smoke`), add a
`updater.config.json` with one small `.cmd` script that prints `[updater]
updated 1.0 -> 2.0`, then:

```powershell
.\dist\updater-charm.exe --source custom --dry-run
.\dist\updater-charm.exe --source custom --yes
```

Confirm the marker fills `current → latest` on the result line.

## 3. Interactive TUI

```powershell
.\dist\updater-charm.exe --demo        # layout preview, no real commands
.\dist\updater-charm.exe --source custom --dry-run   # real engine, no changes
```

Then, deliberately, with one source at a time and no `--dry-run`:

1. `--source npm` — scan, confirm one small package, watch the live output pane,
   check the summary and `c` (copy report), `q` exits with code 0.
2. `--source winget` — check the UAC-free install path; truncate a row (`…`) to
   see the expected failure message.
3. `--source store` — expect the StoreCLI quirks: self-update ambiguity check,
   in-flight watch probe, `NOT_A_PRODUCT` fallback (needs a store-managed item).
4. `--source windows-update` — expect one UAC prompt for the whole batch and
   results via the temp JSON file; check the reboot notice.
5. `--source custom` — a script without a marker falls back to the exit code.

Cancel behaviour: `esc` during the run stops further work and shows the
cancelled summary (exit 130). Confirm the log in `%TEMP%\updater-tui\` has
`session.start`, `ui.stage`, `engine.result`, `session.end`, and that
`console.mode` warnings only appear when the console actually changed.

## 4. Failure hygiene

- Kill a child mid-run → `proc.stall` warning appears in the log but the app
  keeps waiting (never auto-kills).
- Check the log contains no line that is not valid JSON (`Get-Content <log> |
  ConvertFrom-Json` per line or the unit tests).
- Run `scripts/install.ps1 --yes` twice → the second run warns that the version
  is unchanged and needs `--yes` / an explicit `y`.

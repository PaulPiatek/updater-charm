---
name: release
description: Release a new updater-charm version by bumping VERSION (major, minor, or patch), committing all pending changes in one commit, pushing, building dist/updater-charm.exe, and installing it.
user-invocable: true
---

# Release

Release a new `updater-charm` version in this repository.

## Input

The invocation must name exactly one bump kind: `major`, `minor`, or `patch`.
If it is missing or anything else, stop and show the usage
`release [major|minor|patch]`; do not guess.

## Steps

Run every command from the repository root. Stop at the first failed step and
report what happened; do not continue with a partial release.

1. **Bump `VERSION`.**

   - Read `VERSION`. It must be plain `X.Y.Z` with no suffix.
   - Compute the new version:
     - `major`: `(X+1).0.0`
     - `minor`: `X.(Y+1).0`
     - `patch`: `X.Y.(Z+1)`
   - Write it back with a trailing newline and no `-dev` or other suffix:

     ```sh
     printf '%s\n' "$NEW_VERSION" > VERSION
     ```

   - Leave existing uncommitted changes in place: they ship in the same
     release commit as the version bump.

2. **Validate before committing.**

   ```sh
   ./build.ps1 test
   ```

   If PowerShell is unavailable, use the repo-local Go environment from
   `AGENTS.md`:

   ```sh
   GOENV=off GOTOOLCHAIN=local GOCACHE=$PWD/.cache/go-build \
   GOPATH=$PWD/.gopath GOMODCACHE=$PWD/.gopath/pkg/mod \
   TMP=$PWD/.tmp TEMP=$PWD/.tmp go test ./...
   ```

   Stop if the tests fail.

3. **Commit the release in one commit.**

   Stage every working-tree change together with the version bump, so pending
   work and the bump land in one commit:

   ```sh
   git add -A
   git commit -m "<release message>"
   ```

   Write a message that describes the release and notes the new version
   (for example `release v0.5.0`, or the repo's usual summary plus
   `Bump VERSION to X.Y.Z.`). Do not split the pending changes and the bump
   into separate commits.

   Never add `Assisted-by`, `Co-authored-by`, `Generated with`, or any other
   agent attribution trailer to commits.

4. **Push.**

   ```sh
   git push
   ```

   If the current branch has no upstream, use `git push -u origin HEAD`.

5. **Build.**

   ```sh
   ./build.ps1 build
   ```

   Fallback: run `go run ./scripts/build` with the repo-local Go environment
   from step 2. This writes `dist/updater-charm.exe` with the new CLI version
   and Windows file version.

6. **Install.**

   ```sh
   powershell -NoProfile -ExecutionPolicy Bypass -File scripts/install.ps1 --yes
   ```

   `--yes` is required because agents run non-interactively. Pass
   `--bin-dir DIR` only when the user asked for a custom install directory.
   The default target is `%USERPROFILE%\.local\bin\updater-charm.exe`.

7. **Report.**

   State the old → new version, the commit hash, that it was pushed, and that
   the executable was built and installed. Mention any step that failed and
   stop there.

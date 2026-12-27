# Installs the compiled updater-charm.exe into the user's local bin directory
# (%USERPROFILE%\.local\bin). Asks for confirmation before touching anything;
# pass --yes to skip the prompt. --bin-dir and --source override the defaults
# (used for testing in a temporary directory).

$ErrorActionPreference = 'Stop'
try { [Console]::OutputEncoding = [System.Text.Encoding]::UTF8 } catch { }

$assumeYes = $false
$binDir = ''
$sourcePath = ''
for ($i = 0; $i -lt $args.Count; $i++) {
  $arg = [string]$args[$i]
  if ($arg -eq '--yes' -or $arg -eq '-y') { $assumeYes = $true; continue }
  if ($arg -eq '--bin-dir') { $i++; if ($i -ge $args.Count) { Write-Host 'missing value for --bin-dir'; exit 2 }; $binDir = [string]$args[$i]; continue }
  if ($arg -match '^--bin-dir=(.*)$') { $binDir = $Matches[1]; continue }
  if ($arg -eq '--source') { $i++; if ($i -ge $args.Count) { Write-Host 'missing value for --source'; exit 2 }; $sourcePath = [string]$args[$i]; continue }
  if ($arg -match '^--source=(.*)$') { $sourcePath = $Matches[1]; continue }
  [Console]::Error.WriteLine("✖ Unknown option: $arg")
  exit 2
}

$exeName = 'updater-charm.exe'
$root = Split-Path -Parent $PSScriptRoot
if (-not $sourcePath) { $sourcePath = Join-Path $root "dist\$exeName" }
if (-not $binDir) {
  $homeDir = if ($env:USERPROFILE) { $env:USERPROFILE } elseif ($env:HOME) { $env:HOME } else { '' }
  if (-not $homeDir) { [Console]::Error.WriteLine('✖ Could not determine the home directory.'); exit 1 }
  $binDir = Join-Path $homeDir '.local\bin'
}
$target = Join-Path $binDir $exeName

function Get-ExeVersion([string]$Path) {
  if (-not (Test-Path -LiteralPath $Path)) { return $null }
  try {
    $item = Get-Item -LiteralPath $Path
    $text = [string]$item.VersionInfo.FileVersion
    if ($text -and $text.Trim() -ne '') { return $text.Trim() }
  } catch { }
  return $null
}

function Confirm-Question([string]$Question, [bool]$DefaultYes) {
  if ($assumeYes) { return $true }
  if ([Console]::IsInputRedirected) {
    [Console]::Error.WriteLine('✖ Not an interactive terminal. Re-run with `--yes` to install without confirmation.')
    exit 1
  }
  $answer = (Read-Host -Prompt $Question).Trim().ToLowerInvariant()
  if ($answer -eq '') { return $DefaultYes }
  return ($answer -eq 'y' -or $answer -eq 'yes')
}

if (-not (Test-Path -LiteralPath $sourcePath)) {
  [Console]::Error.WriteLine("✖ $sourcePath not found. Run ``go run ./scripts/build`` first.")
  exit 1
}

$incoming = Get-ExeVersion $sourcePath
$installed = Get-ExeVersion $target
$unchanged = ($null -ne $incoming) -and ($incoming -eq $installed)

if ($unchanged) {
  Write-Host "⚠ Version unchanged: both exes report $incoming."
  Write-Host '  Bump `VERSION` (then `go run ./scripts/build`) if this ships a change.'
} elseif ($null -ne $incoming) {
  $installedLabel = if ($null -eq $installed) { '(not installed)' } else { $installed }
  Write-Host "Version $installedLabel → $incoming"
}

$prompt = if ($unchanged) { "Install anyway (same version $incoming)? [y/N] " } else { "Install $sourcePath to $target? [Y/n] " }
if (-not (Confirm-Question $prompt (-not $unchanged))) {
  Write-Host 'Cancelled.'
  exit 0
}

[System.IO.Directory]::CreateDirectory($binDir) | Out-Null

$staging = "$target.new"
try {
  Copy-Item -LiteralPath $sourcePath -Destination $staging -Force
  try {
    Move-Item -LiteralPath $staging -Destination $target -Force -ErrorAction Stop
  } catch {
    Remove-Item -LiteralPath $target -Force -ErrorAction SilentlyContinue
    Move-Item -LiteralPath $staging -Destination $target -Force -ErrorAction Stop
  }
} catch {
  Remove-Item -LiteralPath $staging -Force -ErrorAction SilentlyContinue
  [Console]::Error.WriteLine("✖ Failed to install: $($_.Exception.Message)")
  [Console]::Error.WriteLine('  If updater-charm is running, close it and retry.')
  exit 1
}

$sizeMB = '{0:F1}' -f ((Get-Item -LiteralPath $sourcePath).Length / 1MB)
Write-Host "✔ Installed $exeName ($sizeMB MB) to $binDir"

$onPath = $false
$normalizedDir = $binDir.TrimEnd('\', '/').ToLowerInvariant()
foreach ($part in ($env:PATH -split ';')) {
  if ($part -and $part.TrimEnd('\', '/').ToLowerInvariant() -eq $normalizedDir) { $onPath = $true; break }
}
if (-not $onPath) {
  Write-Host ''
  Write-Host "⚠ $binDir is not on your PATH. Add it to run ``updater-charm`` from anywhere."
}

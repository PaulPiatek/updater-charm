#!/usr/bin/env pwsh
# Runs test / vet / build using repo-local Go caches (nothing written outside the repo).
param(
    [Parameter(Position = 0)][string]$Target,
    [Parameter(ValueFromRemainingArguments = $true)][string[]]$RemainingArgs
)
$ErrorActionPreference = 'Stop'
$root = $PSScriptRoot
Push-Location $root
try {
    $env:GOENV = 'off'
    $env:GOTOOLCHAIN = 'local'
    $env:GOCACHE = Join-Path $root '.cache\go-build'
    $env:GOPATH = Join-Path $root '.gopath'
    $env:GOMODCACHE = Join-Path $root '.gopath\pkg\mod'
    $env:TMP = Join-Path $root '.tmp'
    $env:TEMP = $env:TMP
    foreach ($dir in @($env:GOCACHE, $env:GOPATH, $env:TMP)) {
        New-Item -ItemType Directory -Force -Path $dir | Out-Null
    }

    if (-not $Target) {
        if ([Console]::IsInputRedirected) {
            [Console]::Error.WriteLine('No target given. Use: vet | fix | test | build | install | all')
            exit 2
        }
        Write-Host 'Select target:'
        Write-Host '  1) vet      go vet ./...'
        Write-Host '  2) fix      go fix ./... then go fmt ./...'
        Write-Host '  3) test     go test ./...'
        Write-Host '  4) build    go run ./scripts/build'
        Write-Host '  5) install  scripts/install.ps1 (pass --yes to skip the prompt)'
        Write-Host '  6) all      vet, fix, test, build, install'
        $Target = Read-Host 'Target [1-6 or vet/fix/test/build/install/all]'
    }

    switch ($Target.Trim().ToLowerInvariant()) {
        { $_ -in 'vet', '1' } {
            go vet ./...
            exit $LASTEXITCODE
        }
        { $_ -in 'fix', 'fmt', '2' } {
            go fix ./...
            if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
            go fmt ./...
            exit $LASTEXITCODE
        }
        { $_ -in 'test', '3' } {
            go test ./...
            exit $LASTEXITCODE
        }
        { $_ -in 'build', '4' } {
            go run ./scripts/build @RemainingArgs
            exit $LASTEXITCODE
        }
        { $_ -in 'install', '5' } {
            $LASTEXITCODE = 0
            & (Join-Path $root 'scripts\install.ps1') @RemainingArgs
            exit $LASTEXITCODE
        }
        { $_ -in 'all', '6' } {
            go vet ./...
            if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
            go fix ./...
            if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
            go fmt ./...
            if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
            go test ./...
            if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
            go run ./scripts/build
            if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
            $LASTEXITCODE = 0
            & (Join-Path $root 'scripts\install.ps1') @RemainingArgs
            exit $LASTEXITCODE
        }
        default {
            [Console]::Error.WriteLine("Unknown target: $Target (use vet | fix | test | build | install | all)")
            exit 2
        }
    }
} finally {
    Pop-Location
}

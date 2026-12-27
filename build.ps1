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
            [Console]::Error.WriteLine('No target given. Use: test | build | vet | all')
            exit 2
        }
        Write-Host 'Select target:'
        Write-Host '  1) test   go test ./...'
        Write-Host '  2) build  go run ./scripts/build'
        Write-Host '  3) vet    go vet ./...'
        Write-Host '  4) all    test, vet, build'
        $Target = Read-Host 'Target [1-4 or test/build/vet/all]'
    }

    switch ($Target.Trim().ToLowerInvariant()) {
        { $_ -in 'test', '1' } {
            go test ./...
            exit $LASTEXITCODE
        }
        { $_ -in 'build', '2' } {
            go run ./scripts/build @RemainingArgs
            exit $LASTEXITCODE
        }
        { $_ -in 'vet', '3' } {
            go vet ./...
            exit $LASTEXITCODE
        }
        { $_ -in 'all', '4' } {
            go test ./...
            if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
            go vet ./...
            if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
            go run ./scripts/build @RemainingArgs
            exit $LASTEXITCODE
        }
        default {
            [Console]::Error.WriteLine("Unknown target: $Target (use test | build | vet | all)")
            exit 2
        }
    }
} finally {
    Pop-Location
}

#requires -Version 7
<#
.SYNOPSIS  Runs vet and tests, then builds static binaries into .\dist for Windows and Linux (amd64).
.EXAMPLE   .\build.ps1 -Version 0.1.0
#>
param([string]$Version = 'dev')

$ErrorActionPreference = 'Stop'
Push-Location $PSScriptRoot
try {
    $env:CGO_ENABLED = '0'
    go vet ./...
    if ($LASTEXITCODE) { throw 'go vet failed' }
    go test ./...
    if ($LASTEXITCODE) { throw 'go test failed' }

    Remove-Item dist -Recurse -Force -ErrorAction SilentlyContinue
    New-Item dist -ItemType Directory | Out-Null
    foreach ($t in @(@('windows', 'girsi.exe'), @('linux', 'girsi'))) {
        $env:GOOS = $t[0]; $env:GOARCH = 'amd64'
        $out = "dist\girsi_$($t[0])_amd64\$($t[1])"
        go build -trimpath -ldflags "-s -w -X main.version=$Version" -o $out ./cmd/girsi
        if ($LASTEXITCODE) { throw "build failed for $($t[0])" }
        Write-Host "built $out"
    }
}
finally {
    Remove-Item Env:GOOS, Env:GOARCH, Env:CGO_ENABLED -ErrorAction SilentlyContinue
    Pop-Location
}

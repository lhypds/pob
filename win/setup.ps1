# Setup script for the Pob Windows shell.
# Checks toolchain dependencies, then builds the Go core and the shell.
# Run from anywhere:  powershell -ExecutionPolicy Bypass -File win\setup.ps1

$ErrorActionPreference = "Stop"
$ScriptDir = Split-Path -Parent $MyInvocation.MyCommand.Path
$RootDir = (Resolve-Path (Join-Path $ScriptDir "..")).Path

Write-Host "==> Setting up Pob (Windows) development environment..."

if (-not (Get-Command go -ErrorAction SilentlyContinue)) {
    Write-Host "[ERROR] Go is not installed. Install it from https://go.dev/dl/ or:  winget install GoLang.Go"
    exit 1
}
Write-Host "[OK] Go found: $(go version)"

if (-not (Get-Command dotnet -ErrorAction SilentlyContinue)) {
    Write-Host "[ERROR] .NET SDK not found. Install it with:  winget install Microsoft.DotNet.SDK.8"
    exit 1
}
$SdkVersion = (dotnet --version)
# Pob.csproj targets net8.0-windows; an older SDK fails with NETSDK1045.
if ([int]($SdkVersion -split "\.")[0] -lt 8) {
    Write-Host "[ERROR] .NET SDK $SdkVersion is too old - Pob needs .NET 8 or later. Install it with:  winget install Microsoft.DotNet.SDK.8"
    exit 1
}
Write-Host "[OK] .NET SDK found: $SdkVersion"

# Initialize settings.json from example when available
if (-not (Test-Path (Join-Path $RootDir "settings.json")) -and
    (Test-Path (Join-Path $RootDir "settings.json.example"))) {
    Copy-Item (Join-Path $RootDir "settings.json.example") (Join-Path $RootDir "settings.json")
    Write-Host "[OK] Created settings.json from settings.json.example"
}

Write-Host "==> Building core (Go)..."
$Version = "dev"
$VersionFile = Join-Path $RootDir "VERSION"
if (Test-Path $VersionFile) { $Version = (Get-Content $VersionFile -Raw).Trim() }
Push-Location (Join-Path $RootDir "core")
try {
    go mod download
    go build -o bin\pob-core.exe .\cmd\pob-core
    if ($LASTEXITCODE -ne 0) { throw "go build failed" }
    go build -ldflags "-X main.version=$Version" -o bin\pob.exe .\cmd\pob
    if ($LASTEXITCODE -ne 0) { throw "go build failed" }
} finally {
    Pop-Location
}
Write-Host "[OK] core build successful (pob-core.exe and the pob CLI)"

Write-Host "==> Building Windows shell (C#/WPF)..."
$env:DOTNET_CLI_UI_LANGUAGE = "en"  # ASCII output: a console font without CJK glyphs shows localized messages as boxes
dotnet build (Join-Path $ScriptDir "Pob.csproj") -c Debug
if ($LASTEXITCODE -ne 0) { exit 1 }
Write-Host "[OK] Windows shell build successful"

Write-Host ""
Write-Host "Done. Start the app with win\launch.ps1 (asks which instance) or win\restart.ps1 (background)."

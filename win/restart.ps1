# Pulls the latest code, rebuilds the Go core + Windows shell and relaunches the app in the background.

$ErrorActionPreference = "Stop"
$ScriptDir = Split-Path -Parent $MyInvocation.MyCommand.Path
$RootDir = (Resolve-Path (Join-Path $ScriptDir "..")).Path

# Pull first, so a restart builds what is on the remote now. A pull that cannot
# go through (offline, diverged, a local edit in the way) is said and stepped
# over: a restart is still wanted on a machine with no network.
if ((Get-Command git -ErrorAction SilentlyContinue) -and (Test-Path (Join-Path $RootDir ".git"))) {
    Write-Host "==> Pulling latest..."
    git -C $RootDir pull --ff-only
    if ($LASTEXITCODE -ne 0) { Write-Host "[WARN] git pull failed - restarting with the code already here." }
}

& (Join-Path $ScriptDir "stop.ps1")

Write-Host "==> Building core (Go)..."
Push-Location (Join-Path $RootDir "core")
try {
    go build -o bin\pob-core.exe .\cmd\pob-core
    if ($LASTEXITCODE -ne 0) { throw "go build failed" }
} finally {
    Pop-Location
}

Write-Host "==> Building Windows shell (C#/WPF)..."
$env:DOTNET_CLI_UI_LANGUAGE = "en"  # ASCII output: a console font without CJK glyphs shows localized messages as boxes
dotnet build (Join-Path $ScriptDir "Pob.csproj") -c Debug
if ($LASTEXITCODE -ne 0) { exit 1 }

& (Join-Path $ScriptDir "stop.ps1") | Out-Null

Write-Host "==> Launching Pob..."
$Exe = Join-Path $ScriptDir "bin\Debug\net8.0-windows\Pob.exe"
Start-Process -FilePath $Exe -WorkingDirectory $RootDir
Write-Host "Pob restarted in background. Logs: $env:USERPROFILE\.pob\app.log"

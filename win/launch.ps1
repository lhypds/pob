# Builds the Go core + Windows shell, then asks which instance(s) to start.
#
# Usage: .\launch.ps1 [instance…] [--fullscreen] [--start]
#   .\launch.ps1                  # pick from the list
#   .\launch.ps1 pb-a703 pb-5b2c  # start these two side by side

$ErrorActionPreference = "Stop"
$ScriptDir = Split-Path -Parent $MyInvocation.MyCommand.Path
$RootDir = (Resolve-Path (Join-Path $ScriptDir "..")).Path

Write-Host "==> Building core (Go)..."
$Version = "dev"
$VersionFile = Join-Path $RootDir "VERSION"
if (Test-Path $VersionFile) { $Version = (Get-Content $VersionFile -Raw).Trim() }
Push-Location (Join-Path $RootDir "core")
try {
    go build -o bin\pob-core.exe .\cmd\pob-core
    if ($LASTEXITCODE -ne 0) { throw "go build failed" }
    go build -ldflags="-X main.version=$Version" -o bin\pob.exe .\cmd\pob
    if ($LASTEXITCODE -ne 0) { throw "go build failed" }
} finally {
    Pop-Location
}

Write-Host "==> Building Windows shell (C#/WPF)..."
$env:DOTNET_CLI_UI_LANGUAGE = "en"  # ASCII output: a console font without CJK glyphs shows localized messages as boxes
dotnet build (Join-Path $ScriptDir "Pob.csproj") -c Debug
if ($LASTEXITCODE -ne 0) { exit 1 }

# Then the freshly built CLI does the launching: it lists the instances and
# asks which to start, starts each with its own ports, and waits for every one
# to come up. Arguments go on to it. It finds the build just made beside it in
# the checkout (see findApp in core\cmd\pob\launch.go).
Set-Location $RootDir
& (Join-Path $RootDir "core\bin\pob.exe") launch @args
exit $LASTEXITCODE

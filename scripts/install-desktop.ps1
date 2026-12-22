<#
.SYNOPSIS
  Install or overwrite-upgrade the FoldFly desktop build into the
  per-user Programs directory. Idempotent: re-running copies the new
  build over the old one in place; user data under
  %APPDATA%\Godot\app_userdata\FoldFly is never touched.

.PARAMETER SourceDir
  Directory containing FoldFly.exe / FoldFly.pck / bridge DLL
  (default: build\desktop next to this script's repo root).

.PARAMETER InstallDir
  Target directory (default: %LOCALAPPDATA%\Programs\FoldFly).
#>
param(
    [string]$SourceDir = "",
    [string]$InstallDir = ""
)
$ErrorActionPreference = "Stop"

$repo = Split-Path -Parent $PSScriptRoot
if (-not $SourceDir) { $SourceDir = Join-Path $repo "build\desktop" }
if (-not $InstallDir) { $InstallDir = Join-Path $env:LOCALAPPDATA "Programs\FoldFly" }

$files = @("FoldFly.exe", "FoldFly.pck", "libfoldfly-windows-amd64.dll")
foreach ($f in $files) {
    $src = Join-Path $SourceDir $f
    if (-not (Test-Path $src)) { throw "missing build artifact: $src (run make godot-export first)" }
}

New-Item -ItemType Directory -Force $InstallDir | Out-Null
foreach ($f in $files) {
    Copy-Item (Join-Path $SourceDir $f) (Join-Path $InstallDir $f) -Force
    $h = (Get-FileHash (Join-Path $InstallDir $f) -Algorithm SHA256).Hash
    Write-Output "installed $f sha256=$h"
}

$desktop = [Environment]::GetFolderPath("Desktop")
$lnk = Join-Path $desktop "FoldFly.lnk"
$ws = New-Object -ComObject WScript.Shell
$sc = $ws.CreateShortcut($lnk)
$sc.TargetPath = Join-Path $InstallDir "FoldFly.exe"
$sc.WorkingDirectory = $InstallDir
$sc.Save()
Write-Output "shortcut=$lnk"
Write-Output "user-data preserved at: $env:APPDATA\Godot\app_userdata\FoldFly"

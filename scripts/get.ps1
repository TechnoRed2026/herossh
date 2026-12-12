# HeroSSH one-line installer / updater (Windows PowerShell)
#
#   install:  irm https://raw.githubusercontent.com/TechnoRed2026/herossh/main/scripts/get.ps1 | iex
#   update:   herossh update        (or run the same line again)
#
# Keeps a clone of the source in %LOCALAPPDATA%\HeroSSH\src and builds from it, so it needs git and Go.
# Environment: HEROSSH_REPO (git url), HEROSSH_SRC (source folder).
function Install-HeroSSH {
  $ErrorActionPreference = 'Stop'
  $repo = if ($env:HEROSSH_REPO) { $env:HEROSSH_REPO } else { 'https://github.com/TechnoRed2026/herossh.git' }
  $src  = if ($env:HEROSSH_SRC)  { $env:HEROSSH_SRC }  else { Join-Path $env:LOCALAPPDATA 'HeroSSH\src' }

  Write-Host "`n  HeroSSH" -ForegroundColor Magenta
  foreach ($t in 'git', 'go') {
    if (-not (Get-Command $t -ErrorAction SilentlyContinue)) {
      Write-Host "  [x] $t not found - install it and run this again (Go: https://go.dev/dl/)" -ForegroundColor Red
      return
    }
  }
  $env:HEROSSH_NOPAUSE = '1'   # the scripts only wait for a key when double-clicked
  if (Test-Path (Join-Path $src 'scripts\update.bat')) {
    Write-Host "  [*] found $src - updating"
    $env:HEROSSH_SRC = $src
    if (Get-Command herossh -ErrorAction SilentlyContinue) { & herossh update } else { & cmd.exe /c "`"$(Join-Path $src 'scripts\update.bat')`"" }
  } else {
    Write-Host "  [*] cloning $repo"
    New-Item -ItemType Directory -Force -Path (Split-Path $src) | Out-Null
    git clone --depth 1 $repo $src
    if ($LASTEXITCODE -ne 0) { Write-Host '  [x] git clone failed' -ForegroundColor Red; return }
    & cmd.exe /c "`"$(Join-Path $src 'scripts\install.bat')`""
  }
}
Install-HeroSSH

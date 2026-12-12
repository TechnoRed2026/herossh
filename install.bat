@echo off
setlocal EnableExtensions
chcp 65001 >nul
cd /d "%~dp0"
title HeroSSH Installer

echo.
echo   ██ HeroSSH installer
echo   ───────────────────────────────
where go >nul 2>&1 || (
  echo   [x] Go not found. Install it from https://go.dev/dl/ and re-run.
  pause & exit /b 1
)
for /f "tokens=3" %%v in ('go version') do echo   [*] %%v

set "INSTALL_DIR=%LOCALAPPDATA%\Programs\HeroSSH"

echo   [*] resolving modules (go mod tidy)...
go mod tidy || goto :fail

echo   [*] building herossh.exe ...
set CGO_ENABLED=0
set GOOS=windows
set GOARCH=amd64
if /i "%PROCESSOR_ARCHITECTURE%"=="ARM64" set GOARCH=arm64
go build -trimpath -ldflags "-s -w" -o herossh.exe . || goto :fail

if not exist "%INSTALL_DIR%" mkdir "%INSTALL_DIR%"
copy /y herossh.exe "%INSTALL_DIR%\herossh.exe" >nul || goto :fail
echo   [+] installed to %INSTALL_DIR%

rem user PATH via PowerShell (setx truncates at 1024 chars)
powershell -NoProfile -ExecutionPolicy Bypass -Command ^
  "$d='%INSTALL_DIR%'; $p=[Environment]::GetEnvironmentVariable('Path','User'); if(-not $p){$p=''};" ^
  "if(($p -split ';') -notcontains $d){[Environment]::SetEnvironmentVariable('Path',(($p.TrimEnd(';')+';'+$d).TrimStart(';')),'User'); Write-Host '  [+] added to user PATH'} else {Write-Host '  [=] already in PATH'}"

echo.
set "FONT=n"
set /p FONT="  [?] install JetBrainsMono Nerd Font (per-user)? [y/N]: "
if /i "%FONT%"=="y" powershell -NoProfile -ExecutionPolicy Bypass -File "%~dp0install-font.ps1"

echo.
echo   [OK] open a NEW terminal (Windows Terminal recommended) and run:  herossh
echo.
pause
exit /b 0

:fail
echo.
echo   [x] build failed.
pause
exit /b 1

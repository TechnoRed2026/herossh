@echo off
setlocal EnableExtensions
chcp 65001 >nul
cd /d "%~dp0"
title HeroSSH Updater

set "INSTALL_DIR=%LOCALAPPDATA%\Programs\HeroSSH"
set "EXE=%INSTALL_DIR%\herossh.exe"

echo.
echo   ██ HeroSSH updater
echo   ───────────────────────────────
where go >nul 2>&1 || goto :nogo

if not exist ".git" goto :skipgit
where git >nul 2>&1 || goto :skipgit
echo   [*] git pull...
git pull --ff-only || goto :fail
:skipgit

if /i not "%~1"=="--deps" goto :skipdeps
echo   [*] upgrading dependencies (go get -u)...
go get -u ./... || goto :fail
:skipdeps

set "OLD=not installed"
if exist "%EXE%" for /f "tokens=2,3" %%a in ('"%EXE%" --version') do set "OLD=%%a %%b"

for /f %%d in ('powershell -NoProfile -Command "Get-Date -Format yyyyMMdd-HHmm"') do set "BUILD=%%d"
for /f %%h in ('git rev-parse --short HEAD 2^>nul') do set "BUILD=%BUILD%-%%h"

echo   [*] go mod tidy...
go mod tidy || goto :fail
echo   [*] building (%BUILD%)...
set CGO_ENABLED=0
set GOOS=windows
set GOARCH=amd64
if /i "%PROCESSOR_ARCHITECTURE%"=="ARM64" set GOARCH=arm64
go build -trimpath -ldflags "-s -w -X main.build=%BUILD%" -o herossh.exe . || goto :fail

if not exist "%INSTALL_DIR%" mkdir "%INSTALL_DIR%"
rem a running .exe can't be overwritten on Windows, but it can be renamed
if exist "%EXE%.old" del /f /q "%EXE%.old" >nul 2>&1
if exist "%EXE%" move /y "%EXE%" "%EXE%.old" >nul || goto :locked
copy /y herossh.exe "%EXE%" >nul || goto :rollback
del /f /q "%EXE%.old" >nul 2>&1

for /f "tokens=2,3" %%a in ('"%EXE%" --version') do set "NEW=%%a %%b"
echo   [+] %OLD%  -^>  %NEW%
echo   [OK] updated: %EXE%
echo.
pause
exit /b 0

:rollback
move /y "%EXE%.old" "%EXE%" >nul
goto :fail
:locked
echo   [x] herossh.exe is locked — close all herossh windows and retry.
goto :fail
:nogo
echo   [x] Go not found. Install it from https://go.dev/dl/
:fail
echo.
echo   [x] update failed.
pause
exit /b 1

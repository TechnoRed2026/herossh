@echo off
setlocal EnableExtensions
chcp 65001 >nul
cd /d "%~dp0.."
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

rem ---- everything below is run from the freshly pulled copy ----
rem The updater itself lives in the program now (herossh update): no more fragile batch logic.
set "HEROSSH_NOPAUSE=1"
go run ./cmd/herossh update --no-pull %*
if errorlevel 1 goto :fail
exit /b 0

:nogo
echo   [x] Go not found. Install it from https://go.dev/dl/
:fail
echo.
echo   [x] update failed.
if not defined HEROSSH_NOPAUSE echo %cmdcmdline% | find /i "%~nx0" >nul && pause
exit /b 1

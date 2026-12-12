@echo off
setlocal EnableExtensions
chcp 65001 >nul
cd /d "%~dp0.."
title HeroSSH Installer

echo.
echo   HeroSSH installer
echo   -------------------------------
where go >nul 2>&1
if errorlevel 1 goto :nogo
for /f "tokens=3" %%v in ('go version') do echo   [*] Go %%v

set "LOG=%TEMP%\herossh-build.log"
set CGO_ENABLED=0
set GOOS=windows
echo   [*] building herossh.exe (the first build downloads modules, this can take a minute)...
go build -trimpath -ldflags "-s -w" -o herossh.exe ./cmd/herossh >"%LOG%" 2>&1
if not errorlevel 1 goto :built
echo   [*] resolving modules...
go mod tidy >"%LOG%" 2>&1
go build -trimpath -ldflags "-s -w" -o herossh.exe ./cmd/herossh >"%LOG%" 2>&1
if errorlevel 1 goto :buildfail

:built
rem copying, PATH and the font check are done by the program itself
herossh.exe install %*
if errorlevel 1 goto :fail
call :maybepause
exit /b 0

:nogo
echo   [x] Go not found. Install it from https://go.dev/dl/ and run this again.
goto :fail
:buildfail
echo   [x] build failed:
type "%LOG%"
:fail
echo.
echo   [x] install failed.
call :maybepause
exit /b 1

:maybepause
rem only wait for a key when the window was opened by double-click
if defined HEROSSH_NOPAUSE exit /b 0
echo %cmdcmdline% | find /i "%~nx0" >nul && pause
exit /b 0

@echo off
setlocal
cd /d "%~dp0"

set "EXE="
for %%F in ("Win7Harness.exe" "WIN7Harness.exe" "WIN7Harness-amd64.exe" "WIN7Harness-386.exe") do (
  if not defined EXE if exist "%%~F" set "EXE=%%~F"
)

if not defined EXE (
  echo [selfcheck] Win7Harness executable not found.
  echo [selfcheck] Put this script in the install or portable package root.
  pause
  exit /b 2
)

rem Prefer a report next to the exe (portable). Fall back to LocalAppData for
rem Program Files installs where the app directory is read-only.
set "OUT=%~dp0selftest-report"
mkdir "%OUT%" 2>nul
if not exist "%OUT%" set "OUT=%LOCALAPPDATA%\Win7Harness\selftest-report"
mkdir "%OUT%" 2>nul

echo [selfcheck] Running offline self-test with %EXE% ...
echo [selfcheck] Report directory: %OUT%
"%EXE%" -selftest --offline -out "%OUT%"
set "CODE=%ERRORLEVEL%"
echo.
if "%CODE%"=="0" (
  echo [selfcheck] PASS. Keep selftest-report for support.
) else (
  echo [selfcheck] FAIL (exit %CODE%). Send selftest-report to the developer.
)
echo.
pause
exit /b %CODE%

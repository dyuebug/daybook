@echo off
setlocal
cd /d "%~dp0"
set "published=0"
if "%published%"=="1" if not exist "manifest.json" goto failed
if exist "manifest.json" (
  powershell.exe -NoProfile -ExecutionPolicy Bypass -File "%~dp0scripts\verify-release.ps1"
  if errorlevel 1 goto failed
)
if not exist "scripts\probe-service.ps1" goto failed
call :ready 8765
if errorlevel 2 goto conflict
if not errorlevel 1 goto open
if exist "daybook-backend.exe" if exist "daybook-frontend.exe" if exist "frontend\index.html" goto split
if not exist "daybook.exe" goto failed
call :ready 8766
if errorlevel 2 goto conflict
if not errorlevel 1 goto failed
start "Daybook - close this window to stop" /min "%~dp0daybook.exe"
goto waitUI

:split
call :ready 8766
if errorlevel 2 goto conflict
if errorlevel 1 (
  start "Daybook API - close to stop reminders" /min "%~dp0daybook-backend.exe"
  call :waitReady 8766
  if errorlevel 1 goto failed
)
call :ready 8765
if errorlevel 2 goto conflict
if not errorlevel 1 goto open
start "Daybook UI - close to stop the site" /min "%~dp0daybook-frontend.exe"

:waitUI
call :waitReady 8765
if errorlevel 1 goto failed
:open
start "" "http://127.0.0.1:8765/"
exit /b 0

:waitReady
for /l %%i in (1,1,5) do (
  call :ready %1
  if not errorlevel 1 exit /b 0
)
exit /b 1

:ready
powershell.exe -NoProfile -ExecutionPolicy Bypass -File "%~dp0scripts\probe-service.ps1" -Port %1
exit /b %errorlevel%

:conflict
echo Port occupied or release mismatch. No running service was stopped.
:failed
echo Daybook could not start. Check build files and ports 8765 and 8766. See README.md.
pause
exit /b 1

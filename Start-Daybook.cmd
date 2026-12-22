@echo off
setlocal
cd /d "%~dp0"
call :ready 8765
if not errorlevel 1 goto open
if exist "daybook-backend.exe" if exist "daybook-frontend.exe" if exist "frontend\index.html" goto split
if not exist "daybook.exe" goto failed
call :ready 8766
if not errorlevel 1 goto failed
start "Daybook - close this window to stop" /min "%~dp0daybook.exe"
goto waitUI

:split
call :ready 8766
if errorlevel 1 (
  start "Daybook API - close to stop reminders" /min "%~dp0daybook-backend.exe"
  call :waitReady 8766
  if errorlevel 1 goto failed
)
call :ready 8765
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
powershell.exe -NoProfile -Command "try { $info=Invoke-RestMethod -Uri 'http://127.0.0.1:%1/api/info' -Headers @{'X-Daybook'='1'} -TimeoutSec 2; if ($info.local -eq $true) { exit 0 } } catch {} exit 1"
exit /b %errorlevel%

:failed
echo Daybook could not start. Check build files and ports 8765 and 8766. See README.md.
pause
exit /b 1

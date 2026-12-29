@echo off
setlocal
powershell.exe -NoProfile -ExecutionPolicy Bypass -File "%~dp0build.ps1" %*
set "buildCode=%errorlevel%"
echo.
if "%buildCode%"=="0" (
    echo [SUCCESS] Verified release in artifacts. Installed files unchanged.
) else (
    echo [FAILED] Build failed with exit code %buildCode%. See details above.
)
if "%~1"=="" pause
exit /b %buildCode%

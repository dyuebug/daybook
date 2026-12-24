@echo off
setlocal
powershell.exe -NoProfile -ExecutionPolicy Bypass -File "%~dp0build.ps1" %*
set "buildCode=%errorlevel%"
echo.
if "%buildCode%"=="0" (
    echo [SUCCESS] Build completed.
) else if "%buildCode%"=="2" (
    echo [BLOCKED] Close the listed programs and run the build again.
) else (
    echo [FAILED] Build failed with exit code %buildCode%. See details above.
)
if "%~1"=="" pause
exit /b %buildCode%

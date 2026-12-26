[CmdletBinding()]
param(
    [ValidateSet('all', 'backend', 'frontend', 'single')]
    [string]$Target = 'all',

    [switch]$DebugBuild,
    [switch]$NoStop
)

$ErrorActionPreference = 'Stop'
$repoRoot = (Resolve-Path (Join-Path $PSScriptRoot '..')).Path

$buildTargets = [ordered]@{
    backend  = @{ Package = './cmd/backend';  Output = 'daybook-backend.exe' }
    frontend = @{ Package = './cmd/frontend'; Output = 'daybook-frontend.exe' }
    single   = @{ Package = '.';              Output = 'daybook.exe' }
}

function Get-RunningTargets {
    param([string[]]$Names)

    $paths = foreach ($name in $Names) {
        $path = Join-Path $repoRoot $buildTargets[$name].Output
        $path
        "$path~"
    }
    Get-Process -Name 'daybook*' | Where-Object { $_.Path -in $paths }
}

function Stop-BuildTargets {
    param([string[]]$Names)

    foreach ($process in (Get-RunningTargets -Names $Names)) {
        if ($process.HasExited) { continue }
        Write-Host "Stopping $($process.ProcessName) (PID $($process.Id))..."
        try {
            Stop-Process -InputObject $process -Force
            if (-not $process.WaitForExit(5000)) {
                Write-Warning "Timed out waiting for PID $($process.Id)."
            }
        }
        catch {
            if (-not $process.HasExited) { Write-Warning $_.Exception.Message }
        }
    }
}

function Move-OldExecutables {
    param([string[]]$Names)

    $archive = $null
    $failed = $false
    foreach ($name in $Names) {
        $backup = Join-Path $repoRoot ($buildTargets[$name].Output + '~')
        if (-not (Test-Path -LiteralPath $backup -PathType Leaf)) { continue }
        if (-not $archive) {
            $archive = New-Item -ItemType Directory -Path (Join-Path $repoRoot "artifacts\old-exe-$([guid]::NewGuid())")
        }
        try {
            Move-Item -LiteralPath $backup -Destination $archive.FullName
            Write-Host "Archived $backup -> $($archive.FullName)"
        }
        catch {
            Write-Warning "Cannot archive $backup. $($_.Exception.Message)"
            $failed = $true
        }
    }
    if ($failed) {
        throw 'Some old files could not be moved. Close programs using them and retry.'
    }
}

function Invoke-GoBuild {
    param(
        [string]$Name,
        [hashtable]$BuildTarget
    )

    $outputPath = Join-Path $stage.FullName $BuildTarget.Output
    $arguments = @('build', '-buildvcs=false')

    if (-not $DebugBuild) {
        $arguments += '-trimpath'
        $arguments += @('-ldflags', '-s -w')
    }

    $arguments += @('-o', $outputPath, $BuildTarget.Package)
    Write-Host "`n>>> Building $Name -> $($BuildTarget.Output)"
    & $goCommand.Source @arguments

    if ($LASTEXITCODE -ne 0) {
        throw "Build failed for $Name with exit code $LASTEXITCODE."
    }

    if (-not (Test-Path -LiteralPath $outputPath -PathType Leaf)) {
        throw "Missing build output: $outputPath"
    }
}

$stage = $null
Push-Location $repoRoot
try {
    Write-Host "Project: $repoRoot"
    $names = if ($Target -eq 'all') { $buildTargets.Keys } else { $Target }
    Move-OldExecutables -Names $names
    $goCommand = Get-Command go -ErrorAction Stop
    Write-Host "Go toolchain: $(& $goCommand.Source version)"
    if ($DebugBuild) {
        Write-Host 'Build mode: Debug (symbols retained)'
    }
    else {
        Write-Host 'Build mode: Release (trimpath, symbols stripped)'
    }

    $stage = New-Item -ItemType Directory -Path (Join-Path $repoRoot "artifacts\build-$([guid]::NewGuid())")
    foreach ($name in $names) {
        Invoke-GoBuild -Name $name -BuildTarget $buildTargets[$name]
    }

    if (-not $NoStop) {
        Stop-BuildTargets -Names $names
    }
    $running = Get-RunningTargets -Names $names
    if ($running) {
        foreach ($process in $running) {
            Write-Warning "$($process.ProcessName) (PID $($process.Id)) is still running."
        }
        Write-Warning 'No executables were replaced.'
        exit 2
    }

    foreach ($name in $names) {
        $fileName = $buildTargets[$name].Output
        $destination = Join-Path $repoRoot $fileName
        Move-Item -LiteralPath (Join-Path $stage.FullName $fileName) -Destination $destination -Force
        Write-Host "Installed $destination"
    }

    if ($Target -eq 'single') {
        Write-Host 'Build complete. Stop the split services before running .\daybook.exe.' -ForegroundColor Green
    }
    else {
        Write-Host 'Build complete. Run .\Start-Daybook.cmd to test the split version.' -ForegroundColor Green
    }
}
finally {
    Pop-Location
    if ($stage) {
        foreach ($name in $names) {
            $tempFile = Join-Path $stage.FullName $buildTargets[$name].Output
            if (Test-Path -LiteralPath $tempFile -PathType Leaf) {
                Remove-Item -LiteralPath $tempFile -ErrorAction Continue
            }
        }
        [System.IO.Directory]::Delete($stage.FullName)
    }
}

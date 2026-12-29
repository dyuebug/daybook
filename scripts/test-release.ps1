[CmdletBinding()]
param([Parameter(Mandatory)][string]$Release)

$ErrorActionPreference = 'Stop'
$artifacts = (Resolve-Path -LiteralPath (Join-Path $PSScriptRoot '..\artifacts')).Path
$Release = (Resolve-Path -LiteralPath $Release).Path
if ((Split-Path $Release -Parent) -ne $artifacts -or (Split-Path $Release -Leaf) -notmatch '^release-[a-f0-9]{32}$') {
    throw 'Use an isolated artifacts/release-<id> directory.'
}
$verify = Join-Path $PSScriptRoot 'verify-release.ps1'
& $verify -Release $Release
$manifest = Get-Content -LiteralPath (Join-Path $Release 'manifest.json') -Encoding UTF8 -Raw | ConvertFrom-Json
if ($manifest.target -ne 'all') { throw 'Build -Target all before running this test.' }
$testDir = (New-Item -ItemType Directory -Path (Join-Path $artifacts ("_smoke-" + [guid]::NewGuid().ToString('N')))).FullName
$processes = [Collections.Generic.List[Diagnostics.Process]]::new()

function Start-DaybookTestService {
    param([string]$FileName, [string]$Label, [string[]]$Options)
    $log = Join-Path $testDir "$Label.log"
    $process = Start-Process -FilePath (Join-Path $Release $FileName) -ArgumentList (@('-port', '0') + $Options) -WorkingDirectory $testDir -WindowStyle Hidden -PassThru -RedirectStandardError $log
    $processes.Add($process)
    for ($i = 0; $i -lt 100; $i++) {
        if ($process.HasExited) { throw "$Label exited unexpectedly." }
        $line = Get-Content -LiteralPath $log -Encoding UTF8 -Raw
        if ($line -match 'http://127\.0\.0\.1:(\d+)') { return [int]$Matches[1] }
        Start-Sleep -Milliseconds 100
    }
    throw "$Label startup timed out."
}

function Test-DaybookVersion {
    param([int]$Port, [string]$Expected, [int]$ProbeCode)
    $base = "http://127.0.0.1:$Port"
    $result = Invoke-RestMethod -Uri "$base/api/system/version" -Headers @{'X-Daybook'='1'} -TimeoutSec 5
    if ($result.buildId -ne $manifest.buildId -or $result.version -ne $manifest.version -or
        $result.resourceVersion -ne $manifest.resourceVersion -or [string]$result.compatibility -ne $Expected) {
        throw "Unexpected version response on $Port ($Expected)"
    }
    & powershell.exe -NoProfile -ExecutionPolicy Bypass -File (Join-Path $Release 'scripts\probe-service.ps1') -Port $Port
    if ($LASTEXITCODE -ne $ProbeCode) { throw "Unexpected probe result on $Port ($LASTEXITCODE)" }
    Write-Host "[OK] $Port /api/system/version $Expected probe=$ProbeCode"
}

function Assert-RejectedRelease {
    param([string]$Reason)
    try { & $verify -Release $testDir }
    catch {
        if ($_.Exception.Message -notlike "*$Reason*") { throw }
        Write-Host "[OK] Rejected: $Reason"
        return
    }
    throw "Verification missed: $Reason"
}

function Assert-ProbeResult {
    param([string]$Script, [int]$Port, [int]$Expected, [string]$Label)
    & powershell.exe -NoProfile -ExecutionPolicy Bypass -File $Script -Port $Port -RequireUI
    if ($LASTEXITCODE -ne $Expected) { throw "$Label probe returned $LASTEXITCODE instead of $Expected" }
    Write-Host "[OK] $Label probe=$Expected"
}

try {
    foreach ($entry in $manifest.executables) {
        $file = Join-Path $Release $entry.file
        $info = & $file -version | ConvertFrom-Json
        if ($LASTEXITCODE -ne 0 -or $info.buildId -ne $manifest.buildId -or $info.resourceVersion -ne $manifest.resourceVersion) {
            throw "Executable version mismatch: $($entry.file)"
        }
        Copy-Item -LiteralPath $file -Destination $testDir
    }
    Copy-Item -LiteralPath (Join-Path $Release 'manifest.json') -Destination $testDir
    if ($manifest.format -eq 2) {
        Copy-Item -LiteralPath (Join-Path $Release 'manifest.sha256') -Destination $testDir
        Copy-Item -LiteralPath (Join-Path $Release 'Start-Daybook.cmd') -Destination $testDir
    }
    Copy-Item -LiteralPath (Join-Path $Release 'scripts') -Destination $testDir -Recurse
    Copy-Item -LiteralPath (Join-Path $Release 'frontend') -Destination $testDir -Recurse
    $single = Start-DaybookTestService 'daybook.exe' 'single' @('-data', 'isolated-single')
    $backend = Start-DaybookTestService 'daybook-backend.exe' 'backend' @('-data', 'isolated-backend')
    $frontend = Start-DaybookTestService 'daybook-frontend.exe' 'frontend' @('-api-port', $backend)
    Test-DaybookVersion $single '' 0
    Test-DaybookVersion $backend '' 0
    Test-DaybookVersion $frontend 'matched' 0
    $probe = Join-Path $PSScriptRoot 'probe-service.ps1'
    Assert-ProbeResult $probe $backend 2 'Source UI on API-only port'
    Assert-ProbeResult $probe $frontend 0 'Source UI on frontend port'
    if ($manifest.format -eq 2) {
        $path = Join-Path $testDir 'manifest.json'
        $raw = [IO.File]::ReadAllText($path)
        $altered = $raw -replace '"builtAt"\s*:\s*"[^"]+"', '"builtAt":"2000-01-01T00:00:00Z"'
        [IO.File]::WriteAllText($path, $altered, [Text.UTF8Encoding]::new($false))
        Assert-ProbeResult (Join-Path $testDir 'scripts\probe-service.ps1') $frontend 2 'Altered build time'
        Assert-RejectedRelease 'Manifest checksum mismatch'
        [IO.File]::WriteAllText($path, $raw, [Text.UTF8Encoding]::new($false))
        $launcher = Join-Path $testDir 'Start-Daybook.cmd'
        [IO.File]::AppendAllText($launcher, 'rem test')
        Assert-RejectedRelease 'Launcher or probe mismatch'
        Copy-Item -LiteralPath (Join-Path $Release 'Start-Daybook.cmd') -Destination $testDir -Force
    }
    foreach ($port in $single, $frontend) {
        $page = Invoke-WebRequest -UseBasicParsing -Uri "http://127.0.0.1:$port/" -TimeoutSec 5
        if ($page.StatusCode -ne 200 -or $page.Content -notmatch '<html') { throw 'UI unavailable' }
    }
    [IO.File]::AppendAllText((Join-Path $testDir 'frontend\index.html'), '<!-- version test -->')
    Assert-RejectedRelease 'Frontend resource mismatch'
    $changed = Start-DaybookTestService 'daybook-frontend.exe' 'changed' @('-api-port', $backend)
    Test-DaybookVersion $changed 'mismatch' 2
    Assert-ProbeResult $probe $changed 2 'Source UI mismatched frontend'
    if ($manifest.format -eq 2) {
        $dev = Start-DaybookTestService 'daybook.exe' 'dev' @('-data', 'isolated-dev', '-dev')
        $current = Invoke-RestMethod -Uri "http://127.0.0.1:$dev/api/system/version" -Headers @{'X-Daybook'='1'} -TimeoutSec 5
        if ($current.resourceVersion -ne (& $verify -Release $testDir -ResourceDigest)) {
            throw 'Development mode does not report actual frontend resources'
        }
        Assert-ProbeResult (Join-Path $testDir 'scripts\probe-service.ps1') $dev 2 'Development assets'
        Write-Host '[OK] Development resources have a runtime digest'
    }
    [IO.File]::AppendAllText((Join-Path $testDir 'daybook-backup.exe'), 'test')
    Assert-RejectedRelease 'Executable mismatch'
}
finally {
    foreach ($process in $processes) {
        if (-not $process.HasExited) { $process.Kill(); $process.WaitForExit() }
        $process.Dispose()
    }
    if ((Split-Path $testDir -Parent) -eq $artifacts -and (Split-Path $testDir -Leaf) -match '^_smoke-[a-f0-9]{32}$') {
        Remove-Item -LiteralPath $testDir -Recurse -Force
    }
}

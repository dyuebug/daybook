# Exercise failure paths only in a disposable copy. No test switches in the real builder.
[CmdletBinding()]
param()

$ErrorActionPreference = 'Stop'
$repo = (Resolve-Path -LiteralPath (Join-Path $PSScriptRoot '..')).Path
$artifacts = Join-Path $repo 'artifacts'
$root = (New-Item -ItemType Directory -Path (Join-Path $artifacts ("_failure-" + [guid]::NewGuid().ToString('N')))).FullName
$output = Join-Path $root 'artifacts'
$builder = Join-Path $root 'scripts\build.ps1'
$verify = Join-Path $root 'scripts\verify-release.ps1'
$oldFile = Join-Path $root 'daybook.exe'
$encoding = [Text.UTF8Encoding]::new($false)

function Invoke-SandboxBuild {
    param([string]$Label, [string]$Expected)
    $log = Join-Path $root "$Label.log"
    $process = Start-Process -FilePath 'powershell.exe' -ArgumentList "-NoProfile -ExecutionPolicy Bypass -File scripts\build.ps1 -Target all" -WorkingDirectory $root -WindowStyle Hidden -PassThru -Wait -RedirectStandardOutput $log -RedirectStandardError "$log.err"
    try {
        $out = [IO.File]::ReadAllText($log) + [IO.File]::ReadAllText("$log.err")
        if (($Expected -and ($process.ExitCode -eq 0 -or $out -notmatch $Expected)) -or
            (-not $Expected -and $process.ExitCode -ne 0)) {
            throw "Unexpected test result for $Label (exit $($process.ExitCode)) : $out"
        }
        if ($out -notmatch '\[BUILD\] ([a-f0-9]{32}) ->') { throw 'Missing build ID' }
        return $Matches[1]
    }
    finally { $process.Dispose() }
}

function Assert-PreviousBatch {
    param([string]$Failed)
    if (Test-Path -LiteralPath (Join-Path $output "release-$Failed")) { throw 'Failed batch published' }
    $releases = @(Get-ChildItem -LiteralPath $output -Directory -Filter 'release-*')
    if ($releases.Count -ne 1 -or $releases[0].FullName -ne $previous) { throw 'Previous batch displaced' }
    if ([IO.File]::ReadAllText((Join-Path $previous 'manifest.json')) -cne $manifestText) { throw 'Previous manifest replaced' }
    & $verify -Release $previous
}

try {
    foreach ($part in 'go.mod', 'go.sum', 'main.go', 'backend', 'cmd', 'internal', 'frontend', 'Start-Daybook.cmd', 'scripts') {
        Copy-Item -LiteralPath (Join-Path $repo $part) -Destination $root -Recurse
    }
    [IO.File]::WriteAllText($oldFile, 'installed sentinel', $encoding)
    $lock = [IO.File]::Open($oldFile, [IO.FileMode]::Open, [IO.FileAccess]::Read, [IO.FileShare]::None)
    try {
        $first = Invoke-SandboxBuild 'with-locked-old-file' ''
        $previous = Join-Path $output "release-$first"
        $manifestText = [IO.File]::ReadAllText((Join-Path $previous 'manifest.json'))
        $info = $manifestText | ConvertFrom-Json
        if ($info.commit -ne 'unknown' -or $null -ne $info.dirty) { throw 'A source copy must not inherit the parent Git revision' }
        if (-not [IO.File]::ReadAllText((Join-Path $previous 'Start-Daybook.cmd')).Contains('set "published=1"')) { throw 'Published launcher must require the manifest' }
        & $verify -Release $previous
        Write-Host '[OK] New release while installed executable held exclusively'

        $bad = Join-Path $root 'cmd\frontend\injected_failure.go'
        [IO.File]::WriteAllText($bad, 'package main; var _ = noSuchTestSymbol', $encoding)
        $failed = Invoke-SandboxBuild 'second-target' 'Build failed for frontend'
        if (-not (Test-Path -LiteralPath (Join-Path $output "staging-$failed\daybook-backend.exe"))) {
            throw 'Expected first target to succeed'
        }
        Assert-PreviousBatch $failed
        Write-Host '[OK] Second target failed, previous release intact'
        Remove-Item -LiteralPath $bad

        # Force the final directory rename to collide with the valid previous batch.
        $original = [IO.File]::ReadAllText($builder)
        $modified = $original.Replace('Join-Path $artifacts "release-$buildId"', 'Join-Path $artifacts "release-' + $first + '"')
        if ($original -ceq $modified) { throw 'Could not inject publish collision' }
        [IO.File]::WriteAllText($builder, $modified, $encoding)
        $failed = Invoke-SandboxBuild 'publish-collision' 'Not published'
        & $verify -Release (Join-Path $output "staging-$failed")
        Assert-PreviousBatch $failed
        Write-Host '[OK] Publish collision rejected, previous release intact'
    }
    finally { $lock.Dispose() }
    if ([IO.File]::ReadAllText($oldFile) -cne 'installed sentinel') { throw 'Installed executable changed' }
}
finally {
    if ((Split-Path $root -Parent) -eq $artifacts -and (Split-Path $root -Leaf) -match '^_failure-[a-f0-9]{32}$') {
        Remove-Item -LiteralPath $root -Recurse -Force
    }
}

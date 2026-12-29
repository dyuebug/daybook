[CmdletBinding()]
param(
    [ValidateSet('all', 'backend', 'frontend', 'single', 'backup')]
    [string]$Target = 'all',
    [switch]$DebugBuild,
    [switch]$NoStop
)

$ErrorActionPreference = 'Stop'
$repoRoot = (Resolve-Path -LiteralPath (Join-Path $PSScriptRoot '..')).Path
$buildTargets = [ordered]@{
    backend  = @{ Package = './cmd/backend'; Output = 'daybook-backend.exe' }
    frontend = @{ Package = './cmd/frontend'; Output = 'daybook-frontend.exe' }
    single   = @{ Package = '.'; Output = 'daybook.exe' }
    backup   = @{ Package = './cmd/daybook-backup'; Output = 'daybook-backup.exe' }
}

function Get-SourceRevision {
    $git = Get-Command git.exe -CommandType Application -ErrorAction SilentlyContinue | Select-Object -First 1
    if ($git -and (Test-Path -LiteralPath (Join-Path $repoRoot '.git'))) {
        try {
            $head = & $git.Source rev-parse --verify HEAD 2>$null
            if ($LASTEXITCODE -eq 0 -and $head -match '^([0-9a-f]{40}|[0-9a-f]{64})$') {
                $changes = & $git.Source status --porcelain --untracked-files=normal 2>$null
                if ($LASTEXITCODE -eq 0) {
                    return @{ commit = $head; dirty = [bool]$changes }
                }
            }
        }
        catch { Write-Warning 'Could not read Git metadata.' }
    }
    Write-Warning 'Git metadata unavailable. Commit and working-tree state are unknown.'
    return @{ commit = 'unknown'; dirty = $null }
}

function Invoke-TargetBuild {
    param([string]$Name)
    $spec = $buildTargets[$Name]
    $path = Join-Path $stage $spec.Output
    $arguments = @('build', '-buildvcs=false')
    if (-not $DebugBuild) { $arguments += '-trimpath' }
    $arguments += @('-ldflags', ($flags -join ' '), '-o', $path, $spec.Package)
    Write-Host "[BUILD] $Name -> $($spec.Output)"
    & $go.Source @arguments
    if ($LASTEXITCODE -ne 0 -or -not (Test-Path -LiteralPath $path -PathType Leaf)) {
        throw "Build failed for $Name ($LASTEXITCODE)"
    }
    $info = & $path -version | ConvertFrom-Json
    # PowerShell 7 parses ISO timestamps into DateTime, Windows PowerShell keeps text.
    if ($info.builtAt -is [datetime]) { $info.builtAt = $info.builtAt.ToUniversalTime().ToString('yyyy-MM-ddTHH:mm:ssZ') }
    if ($LASTEXITCODE -ne 0 -or -not $info.version -or ($manifest.version -and $manifest.version -ne $info.version)) {
        throw "Invalid application version: $Name"
    }
    foreach ($key in 'buildId', 'builtAt', 'commit', 'dirty', 'resourceVersion') {
        if ($manifest[$key] -ne $info.$key) { throw "Version mismatch for $Name / $key" }
    }
    $manifest.version = $info.version
    $hash = & $verify -Release $path -FileDigest
    $manifest.executables += [ordered]@{ file = $spec.Output; sha256 = $hash }
    Write-Host "[OK] $Name SHA256 $hash"
}

$buildId = [guid]::NewGuid().ToString('N')
$artifacts = Join-Path $repoRoot 'artifacts'
$stage = Join-Path $artifacts "staging-$buildId"
$source = Join-Path $artifacts "_source-$buildId"
$release = Join-Path $artifacts "release-$buildId"
$verify = Join-Path $PSScriptRoot 'verify-release.ps1'
$names = if ($Target -eq 'all') { $buildTargets.Keys } else { $Target }
Push-Location $repoRoot
try {
    $go = Get-Command go.exe -CommandType Application | Select-Object -First 1
    Write-Host "Go toolchain: $(& $go.Source version)"
    Write-Host "[BUILD] $buildId -> $stage (no processes stopped or executables replaced)"
    $revision = Get-SourceRevision
    [void](New-Item -ItemType Directory -Path $stage)
    [void](New-Item -ItemType Directory -Path (Join-Path $stage 'scripts'))
    Copy-Item -LiteralPath $verify -Destination (Join-Path $stage 'scripts')

    # Build every target, including the embedded UI, from one private snapshot.
    [void](New-Item -ItemType Directory -Path $source)
    Copy-Item -LiteralPath 'go.mod', 'go.sum', 'main.go', 'backend', 'cmd', 'internal', 'frontend' -Destination $source -Recurse -Force
    $resourceVersion = & $verify -Release $source -ResourceDigest
    $manifest = [ordered]@{
        format = 2
        target = $Target.ToLowerInvariant()
        version = $null
        buildId = $buildId
        builtAt = [DateTime]::UtcNow.ToString('yyyy-MM-ddTHH:mm:ssZ')
        commit = $revision.commit
        dirty = $revision.dirty
        resourceVersion = $resourceVersion
        debug = [bool]$DebugBuild
        executables = @()
    }
    $flags = @()
    if (-not $DebugBuild) { $flags += '-s -w' }
    foreach ($key in 'buildId', 'builtAt', 'commit', 'dirty', 'resourceVersion') {
        $symbol = if ($key -eq 'buildId') { 'buildID' } else { $key }
        $value = $manifest[$key]
        if ($key -eq 'dirty') {
            $value = if ($null -eq $value) { 'unknown' } else { $value.ToString().ToLowerInvariant() }
        }
        $flags += "-X daybook/internal/buildinfo.$symbol=$value"
    }

    Push-Location $source
    try {
        foreach ($name in $names) { Invoke-TargetBuild -Name $name }
    }
    finally { Pop-Location }
    if ('frontend' -in $names) {
        Copy-Item -LiteralPath (Join-Path $source 'frontend') -Destination $stage -Recurse -Force
    }
    if ('single' -in $names) {
        $launcher = [IO.File]::ReadAllText((Join-Path $repoRoot 'Start-Daybook.cmd'))
        [IO.File]::WriteAllText((Join-Path $stage 'Start-Daybook.cmd'), $launcher.Replace('set "published=0"', 'set "published=1"'), [Text.UTF8Encoding]::new($false))
        Copy-Item -LiteralPath 'scripts/probe-service.ps1' -Destination (Join-Path $stage 'scripts')
        $manifest.launcher = & $verify -Release (Join-Path $stage 'Start-Daybook.cmd') -FileDigest
        $manifest.probe = & $verify -Release (Join-Path $stage 'scripts/probe-service.ps1') -FileDigest
    }
    $manifestPath = Join-Path $stage 'manifest.json'
    [IO.File]::WriteAllText($manifestPath, ($manifest | ConvertTo-Json -Depth 4), [Text.UTF8Encoding]::new($false))
    $digest = & $verify -Release $manifestPath -FileDigest
    [IO.File]::WriteAllText((Join-Path $stage 'manifest.sha256'), $digest, [Text.UTF8Encoding]::new($false))
    & $verify -Release $stage
    # An incomplete set must never appear under release-*.
    [IO.Directory]::Move($stage, $release)
    Write-Host "[PUBLISHED] $release" -ForegroundColor Green
}
catch {
    Write-Warning "Not published. Completed targets, if any, remain in $stage. No installed files changed."
    throw
}
finally {
    Pop-Location
    if (Test-Path -LiteralPath $source -PathType Container) {
        $resolved = (Resolve-Path -LiteralPath $source).Path
        if ($resolved -eq (Join-Path $repoRoot "artifacts\_source-$buildId")) {
            Remove-Item -LiteralPath $resolved -Recurse -Force
        }
    }
}

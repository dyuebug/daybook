[CmdletBinding()]
param(
    [string]$Release = (Join-Path $PSScriptRoot '..'),
    [switch]$ResourceDigest,
    [switch]$FileDigest
)

$ErrorActionPreference = 'Stop'
$Release = (Resolve-Path -LiteralPath $Release).Path

function Get-ReleaseHash {
    param([string]$Path)
    $sha = [Security.Cryptography.SHA256]::Create()
    $file = [IO.File]::OpenRead($Path)
    try {
        return [BitConverter]::ToString($sha.ComputeHash($file)).Replace('-', '').ToLowerInvariant()
    }
    finally { $file.Dispose(); $sha.Dispose() }
}

function Get-ResourceVersion {
    param([string]$Root)

    # Hash UTF-8 lines of "<lowercase sha256>  <relative path with forward slashes>\n".
    $lines = [System.Text.StringBuilder]::new()
    $files = @{}
    foreach ($file in Get-ChildItem -LiteralPath $Root -File -Recurse -Force) {
        $path = $file.FullName.Substring($Root.Length + 1).Replace('\', '/')
        if ($path -match '(^|/)[._]' -or $file.Attributes -band [IO.FileAttributes]::ReparsePoint) {
            throw "Unsupported embedded asset: $path"
        }
        $files[$path] = $file.FullName
    }
    if (-not $files.ContainsKey('index.html')) { throw 'Missing frontend/index.html' }
    [string[]]$paths = $files.Keys
    [array]::Sort($paths, [StringComparer]::Ordinal)
    foreach ($path in $paths) {
        $hash = Get-ReleaseHash $files[$path]
        [void]$lines.Append($hash).Append('  ').Append($path).Append([char]10)
    }
    $sha = [Security.Cryptography.SHA256]::Create()
    try {
        $bytes = $sha.ComputeHash([Text.Encoding]::UTF8.GetBytes($lines.ToString()))
        return [BitConverter]::ToString($bytes).Replace('-', '').ToLowerInvariant()
    }
    finally { $sha.Dispose() }
}

if ($ResourceDigest) { return Get-ResourceVersion (Join-Path $Release 'frontend') }
if ($FileDigest) { return Get-ReleaseHash $Release }

$manifestPath = Join-Path $Release 'manifest.json'
$manifest = Get-Content -LiteralPath $manifestPath -Raw -Encoding UTF8 | ConvertFrom-Json
$checksum = Join-Path $Release 'manifest.sha256'
# Legacy releases have no sidecar. Never run binaries to inspect untrusted metadata.
if ($manifest.format -eq 2 -or (Test-Path -LiteralPath $checksum)) {
    if (-not (Test-Path -LiteralPath $checksum -PathType Leaf) -or
        [IO.File]::ReadAllText($checksum).Trim() -ne (Get-ReleaseHash $manifestPath)) {
        throw 'Manifest checksum mismatch'
    }
}
$targets = @{
    single = 'daybook.exe'
    frontend = 'daybook-frontend.exe'
    backend = 'daybook-backend.exe'
    backup = 'daybook-backup.exe'
}
if ($manifest.format -notin 1, 2 -or -not $manifest.version -or $manifest.buildId -notmatch '^[a-f0-9]{32}$' -or
    $manifest.resourceVersion -notmatch '^[a-f0-9]{64}$' -or -not $manifest.builtAt -or
    $manifest.commit -notmatch '^(unknown|[a-f0-9]{40}|[a-f0-9]{64})$') {
    throw 'Invalid release metadata'
}
if ($manifest.target -eq 'all') {
    $names = $targets.Keys
} elseif ($manifest.target -in $targets.Keys) {
    $names = @($manifest.target)
} else { throw 'Invalid release target' }

foreach ($name in $targets.Keys) {
    $file = $targets[$name]
    $path = Join-Path $Release $file
    if ($name -notin $names) {
        if (Test-Path -LiteralPath $path) { throw "Unexpected executable: $file" }
        continue
    }
    $entry = @($manifest.executables | Where-Object { $_.file -eq $file })
    if ($entry.Count -ne 1 -or $entry[0].sha256 -ne (Get-ReleaseHash $path)) {
        throw "Executable mismatch: $file"
    }
}
if (@($manifest.executables).Count -ne $names.Count) { throw 'Unexpected executable entries' }
if ($manifest.format -eq 2 -and 'single' -in $names) {
    if ($manifest.launcher -ne (Get-ReleaseHash (Join-Path $Release 'Start-Daybook.cmd')) -or
        $manifest.probe -ne (Get-ReleaseHash (Join-Path $Release 'scripts/probe-service.ps1'))) {
        throw 'Launcher or probe mismatch'
    }
}
if ('frontend' -in $names -and (Get-ResourceVersion (Join-Path $Release 'frontend')) -ne $manifest.resourceVersion) {
    throw 'Frontend resource mismatch'
}
Write-Host "[VERIFIED] $($manifest.buildId) ($($manifest.target))"

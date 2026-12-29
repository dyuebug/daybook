# Exit 0 = compatible local service, 1 = no listener, 2 = occupied or incompatible.
[CmdletBinding()]
param([Parameter(Mandatory)][ValidateRange(1,65535)][int]$Port)

$ErrorActionPreference = 'Stop'
$client = [Net.Sockets.TcpClient]::new()
try {
    $client.Connect('127.0.0.1', $Port)
}
catch {
    if ($_.Exception.GetBaseException().SocketErrorCode -eq 'ConnectionRefused') { exit 1 }
    exit 2
}
finally { $client.Dispose() }

$base = "http://127.0.0.1:$Port/api"
$argsLocal = @{ Headers = @{ 'X-Daybook' = '1' }; TimeoutSec = 2; MaximumRedirection = 0 }
try {
    $info = Invoke-RestMethod -Uri "$base/info" @argsLocal
    if ($info.local -ne $true) { exit 2 }
    $path = Join-Path $PSScriptRoot '..\manifest.json'
    if (Test-Path -LiteralPath $path) {
        $release = Get-Content -LiteralPath $path -Raw -Encoding UTF8 | ConvertFrom-Json
        $live = Invoke-RestMethod -Uri "$base/system/version" @argsLocal
        if ($live.buildId -ne $release.buildId -or $live.resourceVersion -ne $release.resourceVersion -or
            $live.version -ne $release.version -or $live.commit -ne $release.commit -or $live.compatibility -eq 'mismatch') { exit 2 }
        if ($Port -eq 8765 -and $release.target -eq 'all' -and $live.frontend.buildId -ne $release.buildId) { exit 2 }
        if ($live.frontend -and ($live.frontend.buildId -ne $release.buildId -or $live.frontend.resourceVersion -ne $release.resourceVersion)) { exit 2 }
    }
    exit 0
}
catch { exit 2 }

# Exit 0 = compatible local service, 1 = no listener, 2 = occupied or incompatible.
[CmdletBinding()]
param([Parameter(Mandatory)][ValidateRange(1,65535)][int]$Port, [switch]$RequireUI)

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
    if ($info.local -isnot [bool] -or -not $info.local) { exit 2 }
    if ($RequireUI -or $Port -eq 8765) {
        $page = Invoke-WebRequest -UseBasicParsing -Uri "http://127.0.0.1:$Port/" @argsLocal
        if ($page.StatusCode -ne 200 -or $page.Content -notmatch '<html') { exit 2 }
    }
    $path = Join-Path $PSScriptRoot '..\manifest.json'
    try { $live = Invoke-RestMethod -Uri "$base/system/version" @argsLocal }
    catch {
        # Legacy source trees have no release manifest or version endpoint.
        if (-not (Test-Path -LiteralPath $path) -and [int]$_.Exception.Response.StatusCode -eq 404) { exit 0 }
        exit 2
    }
    if (-not $live.version -or -not $live.buildId -or $live.compatibility -eq 'mismatch') { exit 2 }
    if (Test-Path -LiteralPath $path) {
        $release = Get-Content -LiteralPath $path -Raw -Encoding UTF8 | ConvertFrom-Json
        foreach ($part in $live, $live.frontend) {
            if ($null -eq $part) { continue }
            foreach ($key in 'version', 'buildId', 'builtAt', 'commit', 'dirty', 'resourceVersion') {
                if ($part.$key -cne $release.$key) { exit 2 }
            }
        }
        if (($RequireUI -or $Port -eq 8765) -and $release.target -eq 'all' -and -not $live.frontend) { exit 2 }
    }
    exit 0
}
catch { exit 2 }

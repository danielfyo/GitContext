# Install gctx from GitHub releases on Windows (no administrator rights needed).
# Options: $env:GCTX_VERSION = 'v1.0.0'
$ErrorActionPreference = 'Stop'

$repo = 'https://github.com/danielfyo/GitContext/releases'
$base = if ($env:GCTX_VERSION) { "$repo/download/$env:GCTX_VERSION" } else { "$repo/latest/download" }
$arch = switch ($env:PROCESSOR_ARCHITECTURE) { 'ARM64' { 'arm64' } 'x86' { '386' } default { 'amd64' } }
$file = "gctx_windows_$arch.zip"
$dir = Join-Path $env:LOCALAPPDATA 'Programs\gctx'
$tmp = Join-Path ([IO.Path]::GetTempPath()) ([IO.Path]::GetRandomFileName())
New-Item -ItemType Directory -Path $tmp | Out-Null

try {
    Invoke-WebRequest "$base/$file" -OutFile "$tmp\$file" -UseBasicParsing
    Invoke-WebRequest "$base/checksums.txt" -OutFile "$tmp\checksums.txt" -UseBasicParsing
    $line = Get-Content "$tmp\checksums.txt" | Where-Object { $_ -like "*  $file" }
    if (-not $line -or ($line -split ' ')[0] -ne (Get-FileHash "$tmp\$file" -Algorithm SHA256).Hash) {
        throw "checksum mismatch for $file"
    }
    Expand-Archive "$tmp\$file" -DestinationPath $tmp
    New-Item -ItemType Directory -Force -Path $dir | Out-Null
    Copy-Item "$tmp\gctx.exe" $dir -Force
}
finally {
    Remove-Item $tmp -Recurse -Force
}

$path = [Environment]::GetEnvironmentVariable('Path', 'User')
if (($path -split ';') -notcontains $dir) {
    [Environment]::SetEnvironmentVariable('Path', (@($path, $dir) | Where-Object { $_ }) -join ';', 'User')
}
Write-Host "gctx installed in $dir. Open a new terminal."

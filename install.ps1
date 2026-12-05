[CmdletBinding()]
param([switch] $Main)

$ErrorActionPreference = 'Stop'
$channel = if ($Main) { 'download/cli-main' } else { 'latest/download' }
$url = "https://github.com/vaibe-os/cli/releases/$channel"
$asset = 'vaibe-windows-amd64.zip'
$directory = (New-Item -ItemType Directory -Path (Join-Path ([IO.Path]::GetTempPath()) ([guid]::NewGuid().ToString()))).FullName
try {
    $archive = Join-Path $directory $asset
    $checksums = Join-Path $directory 'SHA256SUMS'
    Invoke-WebRequest -UseBasicParsing "$url/$asset" -OutFile $archive
    Invoke-WebRequest -UseBasicParsing "$url/SHA256SUMS" -OutFile $checksums
    $pattern = '^([0-9a-f]{64})\s+' + [regex]::Escape($asset) + '$'
    $entries = @(Get-Content -LiteralPath $checksums | ForEach-Object {
        $entry = [regex]::Match($_, $pattern)
        if ($entry.Success) { $entry.Groups[1].Value }
    })
    $actual = (Get-FileHash -LiteralPath $archive -Algorithm SHA256).Hash
    if ($entries.Count -ne 1 -or $entries[0] -ne $actual) {
        throw "Checksum verification failed for $asset."
    }

    Expand-Archive -LiteralPath $archive -DestinationPath $directory
    $installer = Join-Path $directory 'install.ps1'
    powershell.exe -NoProfile -ExecutionPolicy Bypass -File $installer
    if ($LASTEXITCODE -ne 0) {
        throw 'vaibe installation failed.'
    }
    Write-Output 'Open a new terminal and run vaibe --version.'
}
finally {
    Remove-Item -LiteralPath $directory -Recurse -Force
}

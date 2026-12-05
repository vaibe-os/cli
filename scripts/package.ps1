[CmdletBinding()]
param(
    [Parameter(Mandatory)][string] $Binary,
    [Parameter(Mandatory)][string] $Output
)

$ErrorActionPreference = 'Stop'
$root = (New-Item -ItemType Directory -Path (Join-Path ([IO.Path]::GetTempPath()) ([guid]::NewGuid().ToString()))).FullName
try {
    Copy-Item -LiteralPath $Binary -Destination (Join-Path $root 'vaibe.exe')
    Copy-Item -LiteralPath (Join-Path $PSScriptRoot 'install.ps1') -Destination $root
    Copy-Item -LiteralPath (Join-Path (Split-Path -Parent $PSScriptRoot) 'LICENSE') -Destination $root
    Compress-Archive -Path (Join-Path $root '*') -DestinationPath $Output -Force
}
finally {
    Remove-Item -LiteralPath $root -Recurse -Force
}

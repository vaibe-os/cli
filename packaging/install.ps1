[CmdletBinding()]
param(
    [string] $InstallDirectory = (Join-Path $env:LOCALAPPDATA 'vAIbe OS\bin'),
    [switch] $SkipPath
)

$ErrorActionPreference = 'Stop'
$directory = [IO.Path]::GetFullPath($InstallDirectory)
$source = Join-Path $PSScriptRoot 'vaibe.exe'
$destination = Join-Path $directory 'vaibe.exe'

if (-not (Test-Path -LiteralPath $source -PathType Leaf)) {
    throw 'Extract install.ps1 and vaibe.exe into the same directory before running the installer.'
}

New-Item -ItemType Directory -Path $directory -Force | Out-Null
if (-not [string]::Equals($source, $destination, [StringComparison]::OrdinalIgnoreCase)) {
    Copy-Item -LiteralPath $source -Destination $destination -Force
}

if (-not $SkipPath) {
    $userPath = [Environment]::GetEnvironmentVariable('Path', 'User')
    $segments = @($userPath -split ';' | Where-Object { $_ })
    if ($segments -notcontains $directory) {
        [Environment]::SetEnvironmentVariable('Path', (($segments + $directory) -join ';'), 'User')
    }
    if (($env:Path -split ';') -notcontains $directory) {
        $env:Path += ";$directory"
    }
}

Write-Output "Installed vaibe at $destination"

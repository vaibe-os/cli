[CmdletBinding()]
param(
    [ValidateNotNullOrEmpty()][string] $Revision,
    [string] $InstallDirectory = (Join-Path $env:LOCALAPPDATA 'vAIbe OS\bin'),
    [switch] $SkipPath
)

$ErrorActionPreference = 'Stop'
$repository = 'vaibe-os/cli'

function Install-VaibeBinary([string] $Source) {
    $directory = [IO.Path]::GetFullPath($InstallDirectory)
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
}

# The same installer is included in the ZIP for offline installation.
if (-not $Revision -and $PSScriptRoot) {
    $bundled = Join-Path $PSScriptRoot 'vaibe.exe'
    if (Test-Path -LiteralPath $bundled -PathType Leaf) {
        Install-VaibeBinary $bundled
        return
    }
}

function Get-BranchSha([string] $Branch) {
    $headers = @{ 'Cache-Control' = 'no-cache' }
    $ref = Invoke-RestMethod -UseBasicParsing -Headers $headers "https://api.github.com/repos/$repository/git/ref/heads/$Branch"
    if ($ref.object.sha -notmatch '^[a-f0-9]{40}$') {
        throw "Could not resolve branch $Branch."
    }
    $ref.object.sha
}

if (-not $Revision) {
    $url = "https://github.com/$repository/releases/latest/download"
}
elseif ($Revision -cmatch '^v[0-9]+\.[0-9]+\.[0-9]+$') {
    $url = "https://github.com/$repository/releases/download/$Revision"
}
else {
    if ($Revision -cmatch '^downloads/|(^|/)\.{1,2}(/|$)|^/|/$|//') {
        throw "Invalid branch name: $Revision"
    }
    $branch = ($Revision.Split('/') | ForEach-Object { [uri]::EscapeDataString($_) }) -join '/'
    $source = Get-BranchSha $branch
    try {
        $snapshot = Get-BranchSha "downloads/$branch"
    }
    catch {
        throw "No installer has been published for branch $Revision yet. Check GitHub Actions."
    }
    $url = "https://raw.githubusercontent.com/$repository/$snapshot"
    $published = (Invoke-WebRequest -UseBasicParsing "$url/SOURCE_REVISION").Content.Trim()
    if ($published -ne $source) {
        throw "No installer is available for the current commit of $Revision ($source). Check GitHub Actions."
    }
}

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
    Install-VaibeBinary (Join-Path $directory 'vaibe.exe')
}
finally {
    Remove-Item -LiteralPath $directory -Recurse -Force
}

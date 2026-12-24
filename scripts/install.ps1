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
    & $destination --version
    $selected = Get-Command vaibe -ErrorAction SilentlyContinue
    if ($selected) { Write-Output "Current PATH selects $($selected.Source)" }
    if ((& $destination --help) -match '^\s+agent\s+') {
        Write-Output 'Optional user setup: vaibe agent install codex claude'
        if (-not $env:CI -and -not [Console]::IsInputRedirected -and -not [Console]::IsOutputRedirected) {
            $choice = Read-Host 'Add startup instructions and a skill for codex, claude or both? [skip]'
            switch ($choice) {
                'both' { & $destination agent install codex claude }
                'codex' { & $destination agent install codex }
                'claude' { & $destination agent install claude }
                default { Write-Output 'User settings unchanged.' }
            }
            if ($LASTEXITCODE -ne 0) { throw 'Check the agent files and retry vaibe agent install.' }
        }
    }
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

function Receive-BranchInstaller([string] $Branch, [string] $Asset, [string] $Destination) {
    $package = 'vaibe-os/cli-installer'
    if ($Branch -cmatch '^downloads/|(^|/)\.{1,2}(/|$)|^/|/$|//') {
        throw "Invalid branch name: $Branch"
    }
    $encoded = ($Branch.Split('/') | ForEach-Object { [uri]::EscapeDataString($_) }) -join '/'
    $source = Get-BranchSha $encoded
    $tag = $Branch
    if ($Branch -cne 'main' -and $Branch -cnotmatch '^dev-v[0-9]+\.[0-9]+\.[0-9]+$') {
        $sha256 = [Security.Cryptography.SHA256]::Create()
        try {
            $hash = $sha256.ComputeHash([Text.Encoding]::UTF8.GetBytes($Branch))
            $tag = 'branch-' + ([BitConverter]::ToString($hash)).Replace('-', '').ToLowerInvariant()
        }
        finally {
            $sha256.Dispose()
        }
    }
    $registry = "https://ghcr.io/v2/$package"
    try {
        $token = (Invoke-RestMethod -UseBasicParsing "https://ghcr.io/token?service=ghcr.io&scope=repository:${package}:pull").token
    }
    catch {
        throw "Could not obtain anonymous access to ghcr.io/$package."
    }
    if ($token -cnotmatch '^[A-Za-z0-9._~+/-]+=*$') {
        throw "Invalid registry token for ghcr.io/$package."
    }
    $headers = @{ Authorization = "Bearer $token" }
    try {
        $manifest = Invoke-RestMethod -UseBasicParsing "$registry/manifests/$tag" -Headers @{
            Authorization = $headers.Authorization
            Accept = 'application/vnd.oci.image.manifest.v1+json'
        }
    }
    catch {
        throw "No installer could be downloaded for branch $Branch. Check GitHub Actions and package visibility."
    }
    if ($manifest.artifactType -cne 'application/vnd.vaibe.cli.installers.v1') {
        throw "Unexpected artifact type for branch $Branch."
    }
    if ($manifest.annotations.'org.opencontainers.image.revision' -cne $source) {
        throw "No installer is available for the current commit of $Branch ($source). Check GitHub Actions."
    }
    $layers = @($manifest.layers | Where-Object { $_.annotations.'org.opencontainers.image.title' -ceq $Asset })
    if ($layers.Count -ne 1 -or $layers[0].digest -cnotmatch '^sha256:[0-9a-f]{64}$') {
        throw "Invalid installer digest for $Asset."
    }
    Invoke-WebRequest -UseBasicParsing "$registry/blobs/$($layers[0].digest)" -Headers $headers -OutFile $Destination
    return $layers[0].digest.Substring(7)
}

function Receive-ReleaseInstaller([string] $Release, [string] $Asset, [string] $Destination, [string] $Directory) {
    $base = "https://github.com/$repository/releases"
    if ($Release) { $url = "$base/download/$Release" }
    else { $url = "$base/latest/download" }
    $checksums = Join-Path $Directory 'SHA256SUMS'
    Invoke-WebRequest -UseBasicParsing "$url/$Asset" -OutFile $Destination
    Invoke-WebRequest -UseBasicParsing "$url/SHA256SUMS" -OutFile $checksums
    $pattern = '^([0-9a-f]{64})\s+' + [regex]::Escape($Asset) + '$'
    $entries = @(Get-Content -LiteralPath $checksums | ForEach-Object {
        $entry = [regex]::Match($_, $pattern)
        if ($entry.Success) { $entry.Groups[1].Value }
    })
    if ($entries.Count -ne 1) { throw "Invalid checksum for $Asset." }
    return $entries[0]
}

$asset = 'vaibe-windows-amd64.zip'
$directory = (New-Item -ItemType Directory -Path (Join-Path ([IO.Path]::GetTempPath()) ([guid]::NewGuid().ToString()))).FullName
try {
    $archive = Join-Path $directory $asset
    if (-not $Revision -or $Revision -cmatch '^v[0-9]+\.[0-9]+\.[0-9]+$') {
        $expected = Receive-ReleaseInstaller $Revision $asset $archive $directory
    }
    else {
        $expected = Receive-BranchInstaller $Revision $asset $archive
    }
    $actual = (Get-FileHash -LiteralPath $archive -Algorithm SHA256).Hash
    if ($expected -ne $actual) {
        throw "Checksum verification failed for $asset."
    }

    Expand-Archive -LiteralPath $archive -DestinationPath $directory
    Install-VaibeBinary (Join-Path $directory 'vaibe.exe')
}
finally {
    Remove-Item -LiteralPath $directory -Recurse -Force
}

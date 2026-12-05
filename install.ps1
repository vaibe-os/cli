[CmdletBinding()]
param([ValidateNotNullOrEmpty()][string] $Revision)

$ErrorActionPreference = 'Stop'
$repository = 'vaibe-os/cli'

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

[CmdletBinding()]
param(
    [string]$Version = $env:ENVLENS_VERSION,
    [string]$InstallDir = $env:ENVLENS_INSTALL_DIR
)

$ErrorActionPreference = 'Stop'

$Repo = 'pandusatrianura/EnvLens'
$Asset = 'envlens_windows_amd64.exe'

if ([string]::IsNullOrWhiteSpace($Version)) {
    $Version = 'latest'
}

if ($Version -notmatch '^(latest|v[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.]+)?)$') {
    throw "Invalid ENVLENS_VERSION '$Version'. Expected 'latest' or semver tag like 'v0.5.0'."
}

$Arch = $env:PROCESSOR_ARCHITECTURE
$Wow64Arch = $env:PROCESSOR_ARCHITEW6432
if ($Arch -ne 'AMD64' -and $Wow64Arch -ne 'AMD64') {
    $ReportedArch = if ($Wow64Arch) { $Wow64Arch } else { $Arch }
    throw "Unsupported Windows architecture '$ReportedArch'. EnvLens Windows releases currently target amd64."
}

if ([string]::IsNullOrWhiteSpace($InstallDir)) {
    if ([string]::IsNullOrWhiteSpace($env:LOCALAPPDATA)) {
        throw 'LOCALAPPDATA is not set. Provide -InstallDir or ENVLENS_INSTALL_DIR explicitly.'
    }
    $InstallDir = Join-Path $env:LOCALAPPDATA 'Programs\EnvLens\bin'
}

if ($Version -eq 'latest') {
    $BaseUrl = "https://github.com/$Repo/releases/latest/download"
} else {
    $BaseUrl = "https://github.com/$Repo/releases/download/$Version"
}

[Net.ServicePointManager]::SecurityProtocol = [Net.ServicePointManager]::SecurityProtocol -bor [Net.SecurityProtocolType]::Tls12

$TempDir = Join-Path ([System.IO.Path]::GetTempPath()) ("envlens-install-" + [Guid]::NewGuid().ToString('N'))
New-Item -ItemType Directory -Path $TempDir -Force | Out-Null

try {
    $AssetPath = Join-Path $TempDir $Asset
    $ChecksumsPath = Join-Path $TempDir 'checksums.txt'

    Write-Host "Downloading $Asset ($Version)..."
    Invoke-WebRequest -UseBasicParsing -Uri "$BaseUrl/$Asset" -OutFile $AssetPath
    Invoke-WebRequest -UseBasicParsing -Uri "$BaseUrl/checksums.txt" -OutFile $ChecksumsPath

    Write-Host 'Verifying SHA-256 checksum...'
    $ExpectedHash = $null
    foreach ($Line in Get-Content -Path $ChecksumsPath) {
        if ($Line -match '^\s*([0-9a-fA-F]{64})\s+\*?(.+?)\s*$') {
            if ($Matches[2] -eq $Asset) {
                $ExpectedHash = $Matches[1].ToLowerInvariant()
                break
            }
        }
    }

    if ([string]::IsNullOrWhiteSpace($ExpectedHash)) {
        throw "Checksum entry for '$Asset' was not found in checksums.txt."
    }

    $ActualHash = (Get-FileHash -Path $AssetPath -Algorithm SHA256).Hash.ToLowerInvariant()
    if ($ActualHash -ne $ExpectedHash) {
        throw "SHA-256 mismatch for $Asset (expected $ExpectedHash, got $ActualHash)."
    }

    New-Item -ItemType Directory -Path $InstallDir -Force | Out-Null
    $FinalPath = Join-Path $InstallDir 'envlens.exe'
    $StagePath = Join-Path $InstallDir ('.envlens.tmp.' + [Guid]::NewGuid().ToString('N') + '.exe')
    Copy-Item -Path $AssetPath -Destination $StagePath -Force
    Move-Item -Path $StagePath -Destination $FinalPath -Force

    Write-Host "Installed envlens to $FinalPath"

    $NormalizedInstallDir = $InstallDir.TrimEnd('\')
    $PathEntries = @()
    if (-not [string]::IsNullOrWhiteSpace($env:PATH)) {
        $PathEntries = $env:PATH -split ';' | ForEach-Object { $_.Trim().TrimEnd('\') }
    }

    if ($PathEntries -notcontains $NormalizedInstallDir) {
        Write-Host ''
        Write-Host "Add $InstallDir to your PATH:"
        Write-Host "  `$env:PATH += `";$InstallDir`""
        Write-Host 'To persist for your user profile:'
        Write-Host "  [Environment]::SetEnvironmentVariable('PATH', ([Environment]::GetEnvironmentVariable('PATH', 'User') + ';$InstallDir').Trim(';'), 'User')"
    }

    Write-Host "Run 'envlens version' to verify the installation."
} finally {
    Remove-Item -Path $TempDir -Recurse -Force -ErrorAction SilentlyContinue
}

# Installer for agent-init on Windows (PowerShell 5.1+ / 7+).
# Usage:
#   irm https://raw.githubusercontent.com/Wather17/Agents/main/install.ps1 | iex

$ErrorActionPreference = 'Stop'

function Test-AgentInitVersion {
  param([string]$Version)
  if ($Version -eq 'latest') {
    return $true
  }
  return $Version -match '^(agent-init/)?v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$'
}

function Get-AgentInitArchitecture {
  $arch = $null
  if ([System.Runtime.InteropServices.RuntimeInformation] -ne $null) {
    $arch = [System.Runtime.InteropServices.RuntimeInformation]::OSArchitecture.ToString()
  }
  if (-not $arch) {
    $arch = $env:PROCESSOR_ARCHITECTURE
  }
  switch ($arch.ToUpperInvariant()) {
    'X64'   { return 'amd64' }
    'AMD64' { return 'amd64' }
    default {
      throw "Unsupported Windows architecture: $arch (only AMD64/X64 is currently published)"
    }
  }
}

function Get-ExpectedSha256 {
  param(
    [string]$ChecksumFile,
    [string]$AssetName
  )
  foreach ($line in Get-Content -LiteralPath $ChecksumFile) {
    $trimmed = $line.Trim()
    if (-not $trimmed) { continue }
    $parts = $trimmed -split '\s+', 2
    if ($parts.Length -lt 2) { continue }
    $name = $parts[1].TrimStart('*')
    if ($name -eq $AssetName) {
      return $parts[0].ToLowerInvariant()
    }
  }
  return $null
}

function Add-ToUserPath {
  param([string]$Dir)
  $normalizedDir = $Dir.TrimEnd('\')
  $current = [Environment]::GetEnvironmentVariable('Path', 'User')
  if ($null -eq $current) { $current = '' }
  $entries = @($current -split ';' | Where-Object { $_ -ne '' })
  foreach ($entry in $entries) {
    if ($entry.TrimEnd('\').Equals($normalizedDir, [System.StringComparison]::OrdinalIgnoreCase)) {
      return $false
    }
  }
  $updated = (@($entries) + @($Dir)) -join ';'
  [Environment]::SetEnvironmentVariable('Path', $updated, 'User')
  if ($env:PATH -notlike "*$Dir*") {
    $env:PATH = "$Dir;$env:PATH"
  }
  return $true
}

function Install-AgentInit {
  try {
    [Net.ServicePointManager]::SecurityProtocol = [Net.ServicePointManager]::SecurityProtocol -bor [Net.SecurityProtocolType]::Tls12
  } catch {
    # Ignore on runtimes where ServicePointManager is restricted or TLS 1.2+ is enforced.
  }

  $version = if ($env:AGENT_INIT_VERSION) { $env:AGENT_INIT_VERSION } else { 'latest' }
  if (-not (Test-AgentInitVersion -Version $version)) {
    throw "Invalid AGENT_INIT_VERSION '$version' (expected latest, vX.Y.Z, or agent-init/vX.Y.Z)"
  }

  $arch = Get-AgentInitArchitecture
  $asset = "agent-init-windows-$arch.exe"

  $baseUrl = if ($env:AGENT_INIT_DOWNLOAD_BASE_URL) { $env:AGENT_INIT_DOWNLOAD_BASE_URL } else { 'https://github.com/Wather17/Agents/releases' }
  $baseUrl = $baseUrl.TrimEnd('/')
  $downloadPrefix = if ($version -eq 'latest') { "$baseUrl/latest/download" } else { "$baseUrl/download/$version" }

  $installDir = if ($env:AGENT_INIT_INSTALL_DIR) {
    $env:AGENT_INIT_INSTALL_DIR
  } else {
    Join-Path $env:LOCALAPPDATA 'Programs\agent-init'
  }

  $tmpDir = Join-Path ([System.IO.Path]::GetTempPath()) ("agent-init-install-" + [System.Guid]::NewGuid().ToString('N'))
  New-Item -ItemType Directory -Path $tmpDir -Force | Out-Null

  try {
    $assetPath = Join-Path $tmpDir $asset
    $checksumPath = Join-Path $tmpDir 'checksums.txt'

    $iwrParams = @{}
    if ($PSVersionTable.PSVersion.Major -lt 6) {
      $iwrParams['UseBasicParsing'] = $true
    }

    Write-Host "Downloading $asset ($version)..."
    Invoke-WebRequest -Uri "$downloadPrefix/$asset" -OutFile $assetPath @iwrParams
    Invoke-WebRequest -Uri "$downloadPrefix/checksums.txt" -OutFile $checksumPath @iwrParams

    $expected = Get-ExpectedSha256 -ChecksumFile $checksumPath -AssetName $asset
    if (-not $expected) {
      throw "Checksum entry for '$asset' not found in checksums.txt"
    }

    $actual = (Get-FileHash -LiteralPath $assetPath -Algorithm SHA256).Hash.ToLowerInvariant()
    if ($actual -ne $expected) {
      throw "Checksum mismatch for '$asset' (expected $expected, got $actual)"
    }

    New-Item -ItemType Directory -Path $installDir -Force | Out-Null
    $dest = Join-Path $installDir 'agent-init.exe'
    $tmpDest = Join-Path $installDir (".agent-init-" + [System.Guid]::NewGuid().ToString('N') + ".exe")
    Copy-Item -LiteralPath $assetPath -Destination $tmpDest -Force
    Move-Item -LiteralPath $tmpDest -Destination $dest -Force

    Write-Host "Installed agent-init to $dest"
    & $dest version

    if ($env:AGENT_INIT_NO_PATH_UPDATE -ne '1') {
      if (Add-ToUserPath -Dir $installDir) {
        Write-Host "Added $installDir to your user PATH. Open a new terminal if 'agent-init' is not found."
      }
    }
  } finally {
    if (Test-Path -LiteralPath $tmpDir) {
      Remove-Item -LiteralPath $tmpDir -Recurse -Force
    }
  }
}

Install-AgentInit

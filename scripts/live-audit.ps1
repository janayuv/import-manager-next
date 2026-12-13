[CmdletBinding()]
param(
    [string]$DataDir = 'D:\Temp\ImportManagerAudit',
    [int]$CdpPort = 0,
    [switch]$SkipBuild,
    [switch]$AllowWrites
)

Set-StrictMode -Version Latest
$ErrorActionPreference = 'Stop'

function Get-CanonicalPath {
    param([Parameter(Mandatory = $true)][string]$Path)
    return [System.IO.Path]::GetFullPath($Path).TrimEnd('\', '/')
}

if ([string]::IsNullOrWhiteSpace($DataDir)) {
    Write-Error 'REFUSED: DataDir cannot be empty.'
    exit 1
}

$repoRoot = Get-CanonicalPath (Split-Path -Parent $PSScriptRoot)
$realAppData = Get-CanonicalPath (Join-Path $env:APPDATA 'ImportManager')
$resolvedDataDir = Get-CanonicalPath $DataDir

if ($resolvedDataDir.Equals($realAppData, [System.StringComparison]::OrdinalIgnoreCase) -or
    $resolvedDataDir.StartsWith($realAppData + '\', [System.StringComparison]::OrdinalIgnoreCase)) {
    Write-Error "REFUSED: IMPORT_MANAGER_DATA_DIR ($resolvedDataDir) points inside real AppData ($realAppData)."
    exit 1
}

if (-not (Test-Path -LiteralPath $resolvedDataDir -PathType Container)) {
    Write-Error "REFUSED: Copy folder does not exist: $resolvedDataDir"
    exit 1
}

$copyDbPath = Join-Path $resolvedDataDir 'import_manager.db'
if (-not (Test-Path -LiteralPath $copyDbPath -PathType Leaf)) {
    Write-Error "REFUSED: Expected copied database not found at $copyDbPath"
    exit 1
}

$registryPath = Join-Path $resolvedDataDir 'companies_registry.json'
if (Test-Path -LiteralPath $registryPath -PathType Leaf) {
    $registry = Get-Content -LiteralPath $registryPath -Raw | ConvertFrom-Json
    foreach ($company in $registry.companies) {
        if (-not [string]::IsNullOrWhiteSpace($company.databasePath)) {
            $compDb = Get-CanonicalPath $company.databasePath
            if ($compDb.Equals($realAppData, [System.StringComparison]::OrdinalIgnoreCase) -or
                $compDb.StartsWith($realAppData + '\', [System.StringComparison]::OrdinalIgnoreCase)) {
                Write-Error "REFUSED: companies_registry.json entry '$($company.id)' points to real AppData: $compDb"
                exit 1
            }
        }
    }
}

$devExe = Join-Path $repoRoot 'bin\import-manager-dev.exe'
if (-not $SkipBuild -or -not (Test-Path -LiteralPath $devExe -PathType Leaf)) {
    Push-Location $repoRoot
    try {
        $binDir = Split-Path -Parent $devExe
        if (-not (Test-Path -LiteralPath $binDir -PathType Container)) {
            New-Item -ItemType Directory -Path $binDir -Force | Out-Null
        }
        $env:CGO_ENABLED = '1'
        Write-Host "Building dev binary -> $devExe"
        & go build -tags 'json1,sqlite_fts5,sqlite_foreign_keys' -o $devExe .
        if ($LASTEXITCODE -ne 0) {
            exit $LASTEXITCODE
        }
    } finally {
        Pop-Location
    }
}

$env:IMPORT_MANAGER_DATA_DIR = $resolvedDataDir
$env:IMPORT_MANAGER_DISABLE_SCHEDULER = '1'
$env:IMPORT_MANAGER_DISABLE_MOBILE_SYNC = '1'
if ($AllowWrites) {
    $env:IMPORT_MANAGER_READ_ONLY = '0'
} else {
    $env:IMPORT_MANAGER_READ_ONLY = '1'
}
if ($CdpPort -gt 0) {
    $env:IMPORT_MANAGER_CDP_PORT = "$CdpPort"
}

$modeLabel = if ($AllowWrites) { 'dev writable audit mode (copy only)' } else { 'dev read-only audit mode' }
Write-Host "Starting Import Manager ($modeLabel)..."
Write-Host "  IMPORT_MANAGER_DATA_DIR           = $env:IMPORT_MANAGER_DATA_DIR"
Write-Host "  IMPORT_MANAGER_DISABLE_SCHEDULER  = $env:IMPORT_MANAGER_DISABLE_SCHEDULER"
Write-Host "  IMPORT_MANAGER_DISABLE_MOBILE_SYNC= $env:IMPORT_MANAGER_DISABLE_MOBILE_SYNC"
Write-Host "  IMPORT_MANAGER_READ_ONLY          = $env:IMPORT_MANAGER_READ_ONLY"
if ($AllowWrites) {
    Write-Host '  NOTE: -AllowWrites is active; writes target ONLY the isolated copy above.' -ForegroundColor Yellow
}
if ($env:IMPORT_MANAGER_CDP_PORT) {
    Write-Host "  IMPORT_MANAGER_CDP_PORT           = $env:IMPORT_MANAGER_CDP_PORT (127.0.0.1 only)"
}

& $devExe
exit $LASTEXITCODE

param(
    [Parameter(Mandatory=$true)][ValidatePattern('^(0|[1-9][0-9]{0,8})\.(0|[1-9][0-9]{0,8})\.(0|[1-9][0-9]{0,8})$')][string]$Version,
    [Parameter(Mandatory=$true)][ValidatePattern('^[A-Fa-f0-9]{40}$')][string]$ExpectedSignerThumbprint,
    [ValidatePattern('^(|[A-Fa-f0-9]{40})$')][string]$ExpectedWorkerSignerThumbprint = ""
)
$ErrorActionPreference = "Stop"
$root = (Resolve-Path (Join-Path $PSScriptRoot "..")).Path
Set-Location $root
& (Join-Path $PSScriptRoot "verify-release.ps1") -PackageVersion $Version -RequireSigned -ExpectedSignerThumbprint $ExpectedSignerThumbprint -ExpectedWorkerSignerThumbprint $ExpectedWorkerSignerThumbprint
if (-not $env:CROCCOC_UPDATE_SIGNING_KEY) { throw "Signing secret is not available." }
& node scripts/sign-update-package.mjs $Version
if ($LASTEXITCODE -ne 0) { throw "Update signing failed." }

<#
.SYNOPSIS
  Creates the key that signs the Android app and stores it for the release workflow.
.NOTES
  Run it once; run it again with the same password if the upload failed. The key stays in your user folder; GitHub gets an encrypted copy in the
  release-signing environment, which needs your approval before every use.
  Back up the key file and remember its password. Without them nobody can publish
  an update for the apps that are already installed.
#>
param([string]$Repository = "KidouNguyen25/CrocCoc")
$ErrorActionPreference = "Stop"
$keyStore = Join-Path $env:USERPROFILE ".croccoc\android-release.p12"
$exists = Test-Path -LiteralPath $keyStore
foreach ($tool in "keytool", "gh") { if (-not (Get-Command $tool -ErrorAction SilentlyContinue)) { throw "$tool is not in PATH." } }

function Read-Password([string]$Prompt) {
    [Net.NetworkCredential]::new("", (Read-Host $Prompt -AsSecureString)).Password
}
if ($exists) { Write-Host "Using the existing key: $keyStore" }
$password = Read-Password $(if ($exists) { "Password of the key" } else { "New password for the key (at least 12 characters)" })
if ($password -cnotmatch '^[\x21-\x7e]{12,}$') { throw "Use at least 12 letters, digits or signs, without spaces and accents." }
if (-not $exists -and $password -cne (Read-Password "Repeat the password")) { throw "The passwords differ." }

New-Item -ItemType Directory -Force -Path (Split-Path $keyStore) | Out-Null
try {
    $env:CROCCOC_KEY_PASSWORD = $password
    if (-not $exists) {
        & keytool -genkeypair -storetype PKCS12 -keystore $keyStore -alias croccoc -keyalg RSA -keysize 4096 -validity 10950 `
            -dname "CN=CrocCoc" -storepass:env CROCCOC_KEY_PASSWORD
        if ($LASTEXITCODE -ne 0) { throw "keytool failed." }
    }
    & keytool -list -keystore $keyStore -alias croccoc -storepass:env CROCCOC_KEY_PASSWORD | Out-Null
    if ($LASTEXITCODE -ne 0) { throw "The password does not open the key." }
} finally {
    Remove-Item Env:CROCCOC_KEY_PASSWORD
}

$secrets = @{
    ANDROID_KEYSTORE          = [Convert]::ToBase64String([IO.File]::ReadAllBytes($keyStore))
    ANDROID_KEYSTORE_PASSWORD = $password
}
foreach ($name in $secrets.Keys) {
    # Written as bytes: a line end or a byte order mark would become part of the secret.
    $bytes = [Text.Encoding]::ASCII.GetBytes($secrets[$name])
    $start = [Diagnostics.ProcessStartInfo]::new("gh", "secret set $name --env release-signing --repo $Repository")
    $start.UseShellExecute = $false
    $start.RedirectStandardInput = $true
    foreach ($attempt in 1..5) {
        $process = [Diagnostics.Process]::Start($start)
        $process.StandardInput.BaseStream.Write($bytes, 0, $bytes.Length)
        $process.StandardInput.BaseStream.Close()
        $process.WaitForExit()
        if ($process.ExitCode -eq 0) { break }
    }
    if ($process.ExitCode -ne 0) { throw "Could not store $name on GitHub. Run this script again with the same password." }
}
Write-Host "Done. Back up this file and keep the password: $keyStore"

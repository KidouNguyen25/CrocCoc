param(
    [string]$ReleaseVersion = "0.2.1",
    [string]$PackageVersion = "0.2.1.0"
)

$ErrorActionPreference = "Stop"
if ($env:OS -ne "Windows_NT") { throw "Microsoft Store MSIX packaging requires Windows." }
if ($PackageVersion -notmatch '^\d{1,5}\.\d{1,5}\.\d{1,5}\.\d{1,5}$') {
    throw "PackageVersion must have four numeric parts, for example 0.2.1.0."
}

$repoRoot = (Resolve-Path (Join-Path $PSScriptRoot "..")).Path
$releaseName = "CrocCoc-$ReleaseVersion-win64"
$releaseStage = Join-Path $repoRoot "release\$releaseName"
if (-not (Test-Path -LiteralPath (Join-Path $releaseStage "CrocCoc.exe") -PathType Leaf)) {
    throw "Missing reviewed release package at $releaseStage. Run scripts/build-release.ps1 first."
}
if (-not (Test-Path -LiteralPath (Join-Path $releaseStage "bin\croccoc-engine.exe") -PathType Leaf)) {
    throw "The pinned Croc worker is missing from the release package."
}

$publisher = "CN=D926380D-3C07-4163-95CE-88C37B154E72"
$expectedPFN = "KidouNguyen.CrocCoc_gdcah4yhjdgdw"
$storeRoot = Join-Path $repoRoot "release\store"
$stage = Join-Path $storeRoot "package"
$assets = Join-Path $stage "Assets"
$msix = Join-Path $storeRoot "CrocCoc-$PackageVersion-x64.msix"
$devMsix = Join-Path $storeRoot "CrocCoc-$PackageVersion-x64-dev-signed.msix"
$unpack = Join-Path $storeRoot "unpacked-validation"
New-Item -ItemType Directory -Path $storeRoot -Force | Out-Null
foreach ($path in @($stage, $unpack)) {
    if (Test-Path -LiteralPath $path) { Remove-Item -LiteralPath $path -Recurse -Force }
}
New-Item -ItemType Directory -Path $stage -Force | Out-Null
Copy-Item -Path (Join-Path $releaseStage "*") -Destination $stage -Recurse -Force
New-Item -ItemType Directory -Path $assets -Force | Out-Null

# Build a small C++/WinRT helper. It reads only the Store license for the
# current package; no Store account identifiers or receipts leave the device.
$vswhere = Join-Path ${env:ProgramFiles(x86)} "Microsoft Visual Studio\Installer\vswhere.exe"
if (-not (Test-Path -LiteralPath $vswhere)) { throw "Visual Studio Installer vswhere.exe was not found." }
$vsCandidates = @()
$vsCandidates += @(& $vswhere -latest -prerelease -property installationPath 2>$null)
$vsCandidates += @(& $vswhere -all -prerelease -property installationPath 2>$null)
$vsPath = $vsCandidates |
    Where-Object { $_ -and (Test-Path -LiteralPath (Join-Path $_ "VC\Auxiliary\Build\vcvars64.bat")) } |
    Select-Object -First 1
if (-not $vsPath) {
    $vcvarsFallback = Get-ChildItem -Path (Join-Path ${env:ProgramFiles} "Microsoft Visual Studio"),(Join-Path ${env:ProgramFiles(x86)} "Microsoft Visual Studio") -Filter "vcvars64.bat" -Recurse -ErrorAction SilentlyContinue |
        Where-Object { $_.FullName -match "\\VC\\Auxiliary\\Build\\vcvars64\.bat$" } |
        Select-Object -First 1
    if ($vcvarsFallback) { $vcvars = $vcvarsFallback.FullName }
}
else {
    $vcvars = Join-Path $vsPath "VC\Auxiliary\Build\vcvars64.bat"
}
if (-not $vcvars -or -not (Test-Path -LiteralPath $vcvars)) {
    throw "Visual Studio C++ Build Tools are required for Store license helper. Install the Desktop development with C++ workload."
}
$helperSource = Join-Path $repoRoot "packaging\msix\StoreLicenseProbe.cpp"
$helperOutput = Join-Path $stage "CrocCoc.StoreLicenseProbe.exe"
$compile = 'call "' + $vcvars + '" >nul && cl.exe /nologo /EHsc /std:c++20 /O2 /MT /DUNICODE /D_UNICODE "' + $helperSource + '" /link windowsapp.lib /OUT:"' + $helperOutput + '"'
& cmd.exe /d /s /c $compile
if ($LASTEXITCODE -ne 0 -or -not (Test-Path -LiteralPath $helperOutput -PathType Leaf)) {
    throw "Could not compile C++/WinRT Store license helper."
}

# Produce Store tile assets from the approved CrocCoc mark.
Add-Type -AssemblyName System.Drawing
$markPath = Join-Path $repoRoot "branding\croccoc-mark.png"
if (-not (Test-Path -LiteralPath $markPath -PathType Leaf)) { throw "Missing CrocCoc brand mark." }
$mark = [System.Drawing.Image]::FromFile($markPath)
function Save-FitPng {
    param([System.Drawing.Image]$Source, [string]$Destination, [int]$Width, [int]$Height)
    $bitmap = New-Object System.Drawing.Bitmap($Width, $Height, [System.Drawing.Imaging.PixelFormat]::Format32bppArgb)
    $graphics = [System.Drawing.Graphics]::FromImage($bitmap)
    try {
        $graphics.Clear([System.Drawing.Color]::White)
        $graphics.InterpolationMode = [System.Drawing.Drawing2D.InterpolationMode]::HighQualityBicubic
        $graphics.SmoothingMode = [System.Drawing.Drawing2D.SmoothingMode]::HighQuality
        $graphics.PixelOffsetMode = [System.Drawing.Drawing2D.PixelOffsetMode]::HighQuality
        $scale = [Math]::Min(($Width * 0.82) / $Source.Width, ($Height * 0.82) / $Source.Height)
        $drawWidth = [Math]::Max(1, [int][Math]::Round($Source.Width * $scale))
        $drawHeight = [Math]::Max(1, [int][Math]::Round($Source.Height * $scale))
        $x = [int](($Width - $drawWidth) / 2)
        $y = [int](($Height - $drawHeight) / 2)
        $graphics.DrawImage($Source, $x, $y, $drawWidth, $drawHeight)
        $bitmap.Save($Destination, [System.Drawing.Imaging.ImageFormat]::Png)
    }
    finally {
        $graphics.Dispose()
        $bitmap.Dispose()
    }
}
try {
    Save-FitPng -Source $mark -Destination (Join-Path $assets "StoreLogo.png") -Width 50 -Height 50
    Save-FitPng -Source $mark -Destination (Join-Path $assets "Square44x44Logo.png") -Width 44 -Height 44
    Save-FitPng -Source $mark -Destination (Join-Path $assets "Square150x150Logo.png") -Width 150 -Height 150
    Save-FitPng -Source $mark -Destination (Join-Path $assets "Square310x310Logo.png") -Width 310 -Height 310
    Save-FitPng -Source $mark -Destination (Join-Path $assets "Wide310x150Logo.png") -Width 310 -Height 150
    Save-FitPng -Source $mark -Destination (Join-Path $assets "SplashScreen.png") -Width 620 -Height 300
}
finally { $mark.Dispose() }

$manifestTemplate = Get-Content -Raw (Join-Path $repoRoot "packaging\msix\AppxManifest.xml")
$manifest = $manifestTemplate.Replace("__PACKAGE_VERSION__", $PackageVersion)
if ($manifest -match "__PACKAGE_VERSION__") { throw "Could not substitute the MSIX version." }
$manifestPath = Join-Path $stage "AppxManifest.xml"
$manifest | Set-Content -LiteralPath $manifestPath -Encoding utf8

# Confirm the package identity values before MakeAppx sees the manifest.
[xml]$manifestXml = Get-Content -Raw $manifestPath
$identity = $manifestXml.Package.Identity
if ($identity.Name -cne "KidouNguyen.CrocCoc" -or $identity.Publisher -cne $publisher -or
    $identity.Version -cne $PackageVersion -or $identity.ProcessorArchitecture -cne "x64") {
    throw "MSIX identity does not match CrocCoc Partner Center product identity."
}

$kitsRoot = Join-Path ${env:ProgramFiles(x86)} "Windows Kits\10\bin"
$makeAppx = Get-ChildItem -Path (Join-Path $kitsRoot "*\x64\MakeAppx.exe") -ErrorAction SilentlyContinue |
    Sort-Object FullName -Descending | Select-Object -First 1
$signTool = Get-ChildItem -Path (Join-Path $kitsRoot "*\x64\SignTool.exe") -ErrorAction SilentlyContinue |
    Sort-Object FullName -Descending | Select-Object -First 1
if (-not $makeAppx -or -not $signTool) { throw "Windows SDK MakeAppx.exe and SignTool.exe are required." }

& $makeAppx.FullName pack /d $stage /p $msix /o
if ($LASTEXITCODE -ne 0 -or -not (Test-Path -LiteralPath $msix -PathType Leaf)) { throw "MakeAppx failed to create the Store package." }
& $makeAppx.FullName unpack /p $msix /d $unpack /o
if ($LASTEXITCODE -ne 0 -or -not (Test-Path -LiteralPath (Join-Path $unpack "AppxManifest.xml") -PathType Leaf)) {
    throw "MakeAppx could not validate/unpack the generated package."
}

# The unsigned MSIX above is the Partner Center upload artifact. A separate
# short-lived self-signed copy is used only for local install/launch smoke.
$certificate = $null
$certificateFile = Join-Path $storeRoot "CrocCoc-Store-Dev.cer"
$pfxFile = Join-Path $storeRoot "CrocCoc-Store-Dev.pfx"
$password = [Guid]::NewGuid().ToString("N")
$installedPackage = $null
try {
    Copy-Item -LiteralPath $msix -Destination $devMsix -Force
    $certificate = New-SelfSignedCertificate -Type Custom -Subject $publisher -CertStoreLocation "Cert:\CurrentUser\My" -KeyAlgorithm RSA -KeyLength 2048 -KeyExportPolicy Exportable -HashAlgorithm SHA256 -KeyUsage DigitalSignature -TextExtension @("2.5.29.37={text}1.3.6.1.5.5.7.3.3", "2.5.29.19={text}") -NotAfter (Get-Date).AddDays(2)
    Export-Certificate -Cert $certificate -FilePath $certificateFile -Force | Out-Null
    Import-Certificate -FilePath $certificateFile -CertStoreLocation "Cert:\LocalMachine\TrustedPeople" | Out-Null
    $securePassword = ConvertTo-SecureString -String $password -AsPlainText -Force
    Export-PfxCertificate -Cert $certificate -FilePath $pfxFile -Password $securePassword -Force | Out-Null
    & $signTool.FullName sign /fd SHA256 /f $pfxFile /p $password $devMsix
    if ($LASTEXITCODE -ne 0) { throw "Could not sign the temporary local smoke-test package." }

    Add-AppxPackage -Path $devMsix -ErrorAction Stop
    $installedCandidates = @(Get-AppxPackage -Name "KidouNguyen.CrocCoc" -ErrorAction Stop)
    $candidateSummary = ($installedCandidates | ForEach-Object { "$($_.PackageFamilyName)@$($_.Version)" }) -join "; "
    Write-Output "Installed CrocCoc package candidates: $candidateSummary"
    $installedPackage = $installedCandidates | Where-Object { $_.Version.ToString() -eq $PackageVersion } | Select-Object -First 1
    if (-not $installedPackage) {
        throw "MSIX was added but no installed CrocCoc package has version $PackageVersion. Candidates: $candidateSummary"
    }
    $actualPFN = [string]$installedPackage.PackageFamilyName
    $actualVersion = $installedPackage.Version.ToString()
    Write-Output "Installed MSIX identity: PFN=$actualPFN; Version=$actualVersion"
    if ($actualPFN -cne $expectedPFN) {
        throw "Installed MSIX PFN mismatch. Actual PFN='$actualPFN'; expected Partner Center PFN='$expectedPFN'."
    }

    Start-Process -FilePath (Join-Path $env:WINDIR "explorer.exe") -ArgumentList "shell:AppsFolder\$expectedPFN!App"
    $deadline = (Get-Date).AddSeconds(25)
    $appProcess = $null
    do {
        Start-Sleep -Seconds 1
        $appProcess = Get-Process -Name "CrocCoc" -ErrorAction SilentlyContinue | Select-Object -First 1
    } until ($appProcess -or (Get-Date) -ge $deadline)
    if (-not $appProcess) { throw "The packaged CrocCoc app did not start during MSIX smoke test." }
    Write-Output "MSIX install/identity/launch smoke: PASS"
    Write-Output "Store license query is expected to be unavailable for a self-signed local package; the app must remain usable."
    Stop-Process -Id $appProcess.Id -Force -ErrorAction SilentlyContinue
}
finally {
    if ($installedPackage) { Remove-AppxPackage -Package $installedPackage.PackageFullName -ErrorAction SilentlyContinue }
    if ($certificate) {
        Remove-Item -LiteralPath ("Cert:\LocalMachine\TrustedPeople\" + $certificate.Thumbprint) -Force -ErrorAction SilentlyContinue
        Remove-Item -LiteralPath ("Cert:\CurrentUser\My\" + $certificate.Thumbprint) -Force -ErrorAction SilentlyContinue
    }
    Remove-Item -LiteralPath $certificateFile,$pfxFile -Force -ErrorAction SilentlyContinue
}

$hash = (Get-FileHash -LiteralPath $msix -Algorithm SHA256).Hash.ToLowerInvariant()
"$hash  $(Split-Path -Leaf $msix)" | Set-Content -LiteralPath (Join-Path $storeRoot "SHA256SUMS.txt") -Encoding ascii
Write-Output "Store upload package: $msix"
Write-Output "Store package SHA-256: $hash"
Write-Output "Expected Package Family Name: $expectedPFN"

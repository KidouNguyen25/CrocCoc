<#
.SYNOPSIS
  Build gói Windows x64 của CrocCoc (CC-07): kiểm thử, build worker đã ghim, build Wails,
  xếp gói, tính SHA-256 và ghi release-manifest.json.
.NOTES
  Chạy tại máy Windows x64 có Go, Node/npm, Wails CLI khớp go.mod, govulncheck và git.
  Bản build chỉ đáng tin khi nguồn sạch; dùng -AllowDirty cho thử nghiệm cục bộ (ghi rõ trong manifest).
#>
param(
    [switch]$AllowDirty,
    [switch]$SkipTests,
    [switch]$AllowWebTrustStable,
    [string]$PackageVersion = ""
)
$ErrorActionPreference = "Stop"

if ($env:OS -ne "Windows_NT") { throw "Script này chỉ chạy trên Windows." }

$repoRoot = (Resolve-Path (Join-Path $PSScriptRoot "..")).Path
Set-Location $repoRoot

function Invoke-Native {
    param([string]$Command, [string[]]$Arguments)
    & $Command @Arguments
    if ($LASTEXITCODE -ne 0) { throw "$Command $($Arguments -join ' ') thất bại, mã thoát $LASTEXITCODE." }
}
function Get-Sha256([string]$Path) { (Get-FileHash -LiteralPath $Path -Algorithm SHA256).Hash }

# 1. Điều kiện vào: nguồn sạch, đúng công cụ.
$gitSha = (& git rev-parse HEAD).Trim()
if ($LASTEXITCODE -ne 0 -or $gitSha -notmatch "^[a-f0-9]{40}$") { throw "Cannot resolve Git HEAD." }
$dirty = (& git status --porcelain)
if ($LASTEXITCODE -ne 0) { throw "Cannot inspect Git status." }
if ($dirty -and -not $AllowDirty) { throw "Cây làm việc chưa sạch. Commit hoặc dùng -AllowDirty (bản này sẽ không được nghiệm thu)." }

$wailsVersionOutput = ((& wails version) -join "`n")
$wailsVersionLine = [regex]::Match($wailsVersionOutput, '(?m)^v[0-9]+\.[0-9]+\.[0-9]+[^\r\n]*$').Value.Trim()
$wailsPin = [regex]::Match((Get-Content -Raw (Join-Path $repoRoot "go.mod")), '(?m)^\s*(?:require\s+)?github\.com/wailsapp/wails/v2\s+(v[0-9]+\.[0-9]+\.[0-9]+)').Groups[1].Value
if (-not $wailsPin -or $wailsVersionLine -cne $wailsPin) {
    throw "Wails CLI cần khớp phiên bản trong go.mod ($wailsPin), đang có: $wailsVersionLine"
}
$goVersion = (& go version)
$nodeVersion = (& node --version)
if ($LASTEXITCODE -ne 0 -or $goVersion -notmatch "^go version go1\.27\.4 windows/amd64$" -or $nodeVersion -cne "v24.21.0") { throw "Release requires Go 1.27.4 Windows amd64 and Node 24.21.0." }
$npmVersion = (& npm --version)
if ($LASTEXITCODE -ne 0) { throw "Cannot resolve npm version." }

$wailsConfig = Get-Content -Raw (Join-Path $repoRoot "wails.json") | ConvertFrom-Json
$appVersion = $wailsConfig.info.productVersion
$frontendVersion = (Get-Content -Raw (Join-Path $repoRoot "frontend/package.json") | ConvertFrom-Json).version
if ($frontendVersion -cne $appVersion) { throw "Frontend and Wails versions differ." }
$releaseVersion = if ($PackageVersion.Trim()) { $PackageVersion.Trim() } else { "$appVersion-rc.1" }
$isStableRelease = $releaseVersion -ceq $appVersion
$isPrerelease = $releaseVersion -match '^\d+\.\d+\.\d+-(rc|mvp|beta)\.[1-9]\d*$'
if (-not $isPrerelease -and -not ($isStableRelease -and $AllowWebTrustStable)) {
    throw "Stable unsigned builds require -AllowWebTrustStable and the signed Vercel release manifest gate."
}
if (-not $isStableRelease -and ($releaseVersion -split '-', 2)[0] -ne $appVersion) { throw "Release version differs from wails.json." }

# 2. Frontend.
Invoke-Native npm @("--prefix", "frontend", "ci")
if (-not $SkipTests) { Invoke-Native npm @("--prefix", "frontend", "test") }
Invoke-Native npm @("--prefix", "frontend", "run", "build")

# 3. Worker Croc đã ghim (build.ps1 tự dừng nếu hash không khớp backend/transfer/worker_hash_windows.go).
& (Join-Path $repoRoot "backend\engine-spike\worker\build.ps1") -SkipVulnScan:$SkipTests
$workerBuilt = Join-Path $repoRoot "backend\engine-spike\worker\croccoc-engine-spike.exe"
if (-not (Test-Path -LiteralPath $workerBuilt)) { throw "Không thấy worker sau khi build." }
$pinText = Get-Content -Raw (Join-Path $repoRoot "backend\transfer\worker_hash_windows.go")
$pin = [regex]::Match($pinText, 'const PinnedWorkerSHA256 = "([A-F0-9]{64})"').Groups[1].Value
if (-not $pin) { throw "Không đọc được hash worker đã ghim." }
if ((Get-Sha256 $workerBuilt) -ne $pin) { throw "Hash worker khác bản ghim." }

# 4. Quality gates cho gói phát hành; thiếu scanner hoặc audit lỗi thì dừng.
# -SkipTests chỉ dành cho ứng viên thử nghiệm, được ghi lại trong manifest.
if (-not $SkipTests) {
    Invoke-Native go @("test", "-count=1", "./...")
    Invoke-Native go @("vet", "./...")
    Invoke-Native govulncheck @("./...")
    Invoke-Native npm @("--prefix", "frontend", "audit", "--audit-level=high")
}

# 5. Build Wails with the repository's branded icon.
$iconDir = Join-Path $repoRoot "build"
New-Item -ItemType Directory -Path $iconDir -Force | Out-Null
Copy-Item -LiteralPath (Join-Path $repoRoot "branding/croccoc-mark.png") -Destination (Join-Path $iconDir "appicon.png") -Force
 $ldflags = "-X main.releaseTrustBuildVersion=$releaseVersion"
Invoke-Native wails @("build", "-platform", "windows/amd64", "-clean", "-ldflags", $ldflags)
$exe = Join-Path $repoRoot "build\bin\CrocCoc.exe"
if (-not (Test-Path -LiteralPath $exe)) { throw "Không thấy build\bin\CrocCoc.exe sau khi build." }
$peVersion = (Get-Item -LiteralPath $exe).VersionInfo
$actualProduct = "$($peVersion.ProductMajorPart).$($peVersion.ProductMinorPart).$($peVersion.ProductBuildPart).$($peVersion.ProductPrivatePart)"
$actualFile = "$($peVersion.FileMajorPart).$($peVersion.FileMinorPart).$($peVersion.FileBuildPart).$($peVersion.FilePrivatePart)"
if ($actualProduct -cne "$appVersion.0" -or $actualFile -cne "$appVersion.0") {
    throw "Built host version mismatch: product=$actualProduct file=$actualFile expected=$appVersion.0"
}
Write-Output "Built host version: product=$actualProduct file=$actualFile"

# 6. Xếp gói: CrocCoc.exe cạnh bin\croccoc-engine.exe (main.go tìm worker ở đúng vị trí này).
$packageName = "CrocCoc-$releaseVersion-win64"
$releaseRoot = Join-Path $repoRoot "release"
$stage = Join-Path $releaseRoot $packageName
if (Test-Path -LiteralPath $stage) { Remove-Item -LiteralPath $stage -Recurse -Force }
New-Item -ItemType Directory -Path (Join-Path $stage "bin") -Force | Out-Null
Copy-Item -LiteralPath $exe -Destination (Join-Path $stage "CrocCoc.exe")
Copy-Item -LiteralPath $workerBuilt -Destination (Join-Path $stage "bin\croccoc-engine.exe")
Copy-Item -LiteralPath (Join-Path $repoRoot "LICENSE") -Destination (Join-Path $stage "LICENSE")
Copy-Item -LiteralPath (Join-Path $repoRoot "THIRD_PARTY_LICENSES.txt") -Destination (Join-Path $stage "THIRD_PARTY_LICENSES.txt")
Copy-Item -LiteralPath (Join-Path $repoRoot "docs\release-readme.txt") -Destination (Join-Path $stage "README.txt")
if ((Get-Sha256 (Join-Path $stage "bin\croccoc-engine.exe")) -ne $pin) { throw "Worker trong gói không khớp hash ghim." }

# SBOM từ chính 2 executable Go đã build và dependency graph frontend.
Invoke-Native node @("scripts/qa/generate-go-sbom.mjs", $stage, $releaseVersion)
$frontendSbom = & npm --prefix frontend sbom --sbom-format=cyclonedx --sbom-type=application
if ($LASTEXITCODE -ne 0 -or -not $frontendSbom) { throw "Không tạo được CycloneDX SBOM frontend." }
$frontendSbomJson = $frontendSbom -join [Environment]::NewLine
try { $frontendSbomDocument = ConvertFrom-Json -InputObject $frontendSbomJson }
catch { throw "Npm SBOM không phải JSON hợp lệ: $_" }
if ($frontendSbomDocument.bomFormat -ne "CycloneDX") { throw "Npm SBOM không đúng chuẩn CycloneDX." }
$frontendSbomJson | Set-Content -Encoding utf8 (Join-Path $stage "sbom-frontend.cdx.json")

# 7. SHA-256 và manifest.
$finalSha = (& git rev-parse HEAD).Trim()
if ($LASTEXITCODE -ne 0 -or $finalSha -cne $gitSha) { throw "Git HEAD changed during build." }
$finalDirty = & git status --porcelain
if ($LASTEXITCODE -ne 0) { throw "Cannot inspect final Git status." }
if ($finalDirty -and -not $AllowDirty) { throw "Build changed the source tree." }
$dirty = [bool]($dirty -or $finalDirty)
$files = Get-ChildItem -LiteralPath $stage -Recurse -File | Sort-Object FullName
$sums = foreach ($f in $files) {
    $rel = $f.FullName.Substring($stage.Length + 1).Replace("\", "/")
    [pscustomobject]@{ path = $rel; sha256 = Get-Sha256 $f.FullName; bytes = $f.Length }
}
$sums | ForEach-Object { "$($_.sha256)  $($_.path)" } | Set-Content -Encoding ascii (Join-Path $stage "SHA256SUMS.txt")
$crocVersion = [regex]::Match((Get-Content -Raw (Join-Path $repoRoot "backend\transfer\contract.go")), 'PinnedCrocVersion\s*=\s*"([^"]+)"').Groups[1].Value
$upstreamCommit = [regex]::Match((Get-Content -Raw (Join-Path $repoRoot "backend\engine-spike\worker\build.ps1")), '\$upstreamCommit\s*=\s*"([0-9a-f]{40})"').Groups[1].Value
if (-not $crocVersion -or -not $upstreamCommit) { throw "Không đọc được pin Croc version/commit." }

[pscustomobject]@{
    package        = $packageName
    appVersion     = $appVersion
    releaseVersion = $releaseVersion
    releaseTrust   = "ed25519-web-manifest"
    gitSha         = $gitSha
    sourceDirty    = [bool]$dirty
    qualityGatesSkipped = [bool]$SkipTests
    builtAtUtc     = (Get-Date).ToUniversalTime().ToString("yyyy-MM-ddTHH:mm:ssZ")
    crocVersion    = $crocVersion
    crocUpstreamCommit = $upstreamCommit
    workerSha256   = $pin
    tools          = [pscustomobject]@{ go = $goVersion; node = $nodeVersion; npm = $npmVersion; wails = $wailsVersionLine }
    artifacts      = $sums
} | ConvertTo-Json -Depth 5 | Set-Content -Encoding utf8 (Join-Path $stage "release-manifest.json")

$zip = Join-Path $releaseRoot "$packageName.zip"
if (Test-Path -LiteralPath $zip) { Remove-Item -LiteralPath $zip -Force }
Compress-Archive -Path (Join-Path $stage "*") -DestinationPath $zip
Write-Output "Gói: $zip"
Write-Output "SHA-256 zip: $(Get-Sha256 $zip)"
Write-Output "Chưa nghiệm thu: cần chạy CC-T-11..16 theo docs/e2e-runbook.md trên máy sạch."

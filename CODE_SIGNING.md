# CrocCoc release trust policy

CrocCoc uses Apache-2.0; its patched Croc worker uses MIT-licensed upstream code. SignPath Foundation declined the initial application. No trusted Authenticode certificate has been obtained. CrocCoc therefore uses a separate, website-backed release verification path; this is not a Windows publisher certificate.

## Official distribution and verification

- The CrocCoc website is the only supported user-facing download entry point. GitHub Releases stores the release bytes behind the website's download links and trust-manifest proxy.
- Every published Windows release is built from reviewed `main` with pinned Go, Node, Wails and Croc inputs, a verified worker SHA-256, quality gates, SBOM, installer smoke test and GitHub Artifact Attestations.
- The GitHub Actions repository secret `CROCCOC_UPDATE_SIGNING_KEY` is referenced only by release jobs gated through the `release-signing` environment. Its Ed25519 public key is pinned in `backend/updater/public-key.hex` and embedded in CrocCoc.
- The release workflow signs a manifest containing the exact SHA-256 of `CrocCoc.exe` and the installer. It uploads `trust.json` to the matching GitHub Release. Vercel proxies it at `/releases/vVERSION/trust.json` without caching.
- The website Verification Center at `/verify` computes SHA-256 locally and verifies the manifest signature. CrocCoc Desktop calls the same endpoint and checks the running installation's executable file. No file, transfer code, account identifier or transfer metadata is uploaded.
- Stable unsigned builds must be explicitly built with `-AllowWebTrustStable` and pass `scripts/verify-release.ps1 -RequireWebTrust`. Prereleases use the same signed web manifest.
- The web-trust signature proves that the exact bytes match a CrocCoc release published through the protected workflow. GitHub attestation adds build provenance. Neither mechanism identifies a Windows publisher or suppresses SmartScreen / Defender reputation warnings.

## Release controls

- Run `.github/workflows/release-candidate.yml` only from reviewed `main`. A stable release additionally requires the explicit `allow_stable_web_trust=true` input.
- Configure the `release-signing` GitHub Actions environment with at least one required reviewer before the first run. Both signing workflows fail closed if that reviewer rule is absent; the environment must pause the signing job for manual approval before the private key is available. Restrict repository write and workflow permissions, require MFA, and review changes to release scripts and workflows.
- Never expose the signing secret to pull-request workflows or arbitrary branches. Never print, export, commit or store private key material in the repository.
- `.github/workflows/sign-release-trust.yml` is the controlled path for a signed revocation or re-signing an existing release. It verifies the release's GitHub attestations and reviewed asset hashes before replacing the trust manifest.
- Preserve the current secret and public-key pin. Do not rotate automatically; key rotation requires a reviewed migration plan and a release signed by both old and new trust roots.

## Authenticode remains a separate future option

If a trusted Authenticode certificate becomes available, sign the host and installer with a trusted timestamp, then verify the exact final bytes. Do not sign the patched worker until its hash pin and build order have been revalidated. Authenticode can be added alongside web trust; it does not replace the website verification center.

## Automatic updates are still gated

The Ed25519 update descriptor is a separate mechanism. Website-backed release verification does not enable silent installation or rollback. Keep `automaticInstallEnabled = false` until the native Windows install, recovery, power-loss, process termination, locked-file, uninstall and two-machine acceptance gates in [Auto Update](docs/auto-update.md) have passed. The existing updater signing workflow still has its own Authenticode requirements.

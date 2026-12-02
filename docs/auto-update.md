# CrocCoc — Auto Update v0.2.0

## Trust and GitHub registration

- Public Ed25519 key: `backend/updater/public-key.hex` (embedded into the host). Private key: repository Actions secret `CROCCOC_UPDATE_SIGNING_KEY` in `KidouNguyen25/CrocCoc`, registered and verified by name. Never print or commit private material. No private-key backup file was created by provisioning; preserve the existing secret and plan a reviewed key rotation before losing access to it.
- `scripts/provision-update-key.mjs` refuses an existing secret or nonempty public pin. It sends the private key directly to the authenticated GitHub CLI over stdin.
- The same Ed25519 key also signs website-backed release trust manifests. Those manifests bind the exact host EXE and installer hashes to a CrocCoc release; the website `/verify` page and desktop Trust Engine verify them locally. This is not Authenticode, does not identify a Windows publisher and does not suppress SmartScreen warnings. See `CODE_SIGNING.md`.
- The website trust manifest is served at `https://croccoc.vercel.app/releases/vVERSION/trust.json`; Vercel proxies the signed asset from the matching GitHub Release with caching disabled. The release workflow runs only from reviewed `main` and requires the `release-signing` environment approval.
- Before production, restrict repository write and workflow permissions and configure the `release-signing` environment with at least one required reviewer. The release and revocation workflows fail closed if that reviewer rule is absent and run only from reviewed `main`. Plan migration to environment-scoped signing keys. Do not grant the private key to pull-request or arbitrary branch workflows.

## Automatic check and staged download

Desktop checks when ready and every six hours; no automatic check in browser/mock. Preferences are local. A manual check shares the request guard. A transfer takes priority over the update download: new transfers cancel an in-progress download and an active native session prevents preparation. Only fixed official HTTPS GitHub URLs are used. The updater verifies signed metadata, exact size and SHA-256 before keeping the archive in a private temporary directory. It does not execute the archive.

Stable tag: `vMAJOR.MINOR.PATCH`. The release assets are:

- `CrocCoc-MAJOR.MINOR.PATCH-win64.zip` (exact verified portable release bytes)
- `CrocCoc-MAJOR.MINOR.PATCH-win64-setup.exe` (manual install)
- `trust.json` (Ed25519 website-verification manifest)
- `update-windows-amd64.json`
- `update-windows-amd64.sig`

Descriptor JSON UTF-8 example (values are illustrative):
```json
{
  "version": "0.2.1",
  "platform": "windows-amd64",
  "filename": "CrocCoc-0.2.1-win64.zip",
  "size": 123456,
  "sha256": "<64 hex characters>"
}
```

The update descriptor remains a separate, stricter gate: `.github/workflows/sign-update.yml` verifies final package hashes plus trusted Authenticode signatures and timestamps before signing the updater descriptor. Website-backed release trust does not satisfy this gate and does not enable automatic installation. Do not sign unsigned update candidates or reuse pre-signature hashes.

## Native installer / restart / rollback

Implementation is behind `automaticInstallEnabled = false` until Windows acceptance. A confirmed update action takes the admission mutex, refuses a live/cleanup-pending native transfer, copies the old host as a private helper and passes only the target version and parent PID. The helper is constrained to the default installed path `%LOCALAPPDATA%\Programs\CrocCoc` and a fixed sibling `CrocCoc.update` directory; it waits for the old process to exit before replacing files.

The helper reverifies the ZIP signature and digest, extracts a bounded exact allowlist (no extra paths, traversal, symlink or duplicate entries), preserves recognized Inno uninstall metadata and refuses installs containing unrelated files. The current folder is renamed to backup and the candidate folder into place. It starts the new host with a one-time nonce; the new host acknowledges only after Wails DOM-ready and a pinned worker is available. A failure to start, early exit or health timeout causes rollback of the old directory and restart of the previous host. Backup is retained after health acknowledgment until a later update. A separate UI confirmation is required; never interrupt a transfer.

The approach does not invoke Inno Setup silently or update its uninstall-registry version metadata. Non-default installs and portable copies must use manual upgrade. The recovery implementation now writes the transaction status via a synced temporary file and same-volume replacement (Windows write-through), serializes helper operations with an exclusive fixed lock file, and registers a per-user RunOnce recovery command before directory replacement. An ordinary launch during an interrupted transaction may also start the retained helper. Recovery verifies that the retained old executable matches the helper, conservatively restores the backup without overwriting or deleting candidate directories, and refuses ambiguous states. This mechanism is still disabled with the auto-install release gate; real sign-in, power-loss, process termination and locked-file tests are required. Do not delete the transaction folder or backup when status is recovery-required. Inspect failures only after all CrocCoc/helper processes have stopped.

## Release activation gates

1. Approved Authenticode provider, reviewed stable artifact and signed descriptor; protected GitHub signing workflow.
2. Test real default install in clean Windows VM: successful upgrade, pinned worker after restart, failure to launch, early exit, timeout, rollback, missing/locked paths, interruption during each rename, power-loss recovery and uninstall behavior. Verify rollback leaves user data and registry metadata safe.
3. Confirm the old app still transfers normally, no concurrent transfer can start during apply, and new app does not acknowledge health before usable startup. Test two-machine transfers and update while a transfer is active.
4. Only then change `automaticInstallEnabled` to true in a reviewed release. Native rollback has not been accepted merely by Linux unit tests or Windows cross-compilation. Keep the old host and signing key trusted.

## Local QA

`npm --prefix frontend test`, `npm --prefix frontend run build`, `go test ./...`, `go vet ./...`, Windows native tests. Unit tests exercise generated test-only keys, signature/digest mismatch, archive allowlisting, directory swap success, failed health rollback and candidate rename failure. No release private key is used in unit tests.
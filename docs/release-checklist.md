# CrocCoc 0.2.1-rc.1 release gate

- **Candidate source:** `develop/v0.2.1`
- **Pull request:** [#1 — Prepare CrocCoc v0.2.1 release](https://github.com/KidouNguyen25/CrocCoc/pull/1)
- **Status:** latest PR checks must remain green on the final head; public release is not published.

## Current evidence

| Evidence | Result |
|---|---|
| Initial Windows QA run [46802956676](https://github.com/KidouNguyen25/CrocCoc/actions/runs/46802956676), source `fb13a9f` | PASS |
| Initial package candidate run [46802956687](https://github.com/KidouNguyen25/CrocCoc/actions/runs/46802956687), source `fb13a9f` | PASS |
| Candidate artifact | Workflow produces `CrocCoc-0.2.1-rc.1-Windows-x64-candidate`; artifacts are retained for 14 days |
| Frontend | 43/43 tests and production build PASS |
| Windows QA | Native tests/vet, transfer race tests and worker IPC acceptance PASS |
| Installer smoke | Hosted Windows install, installed-file hash verification and uninstall PASS |

After release-note changes, use the latest `windows-qa` and `package` checks shown on PR #1 as the authority for the final branch head. Do not publish an artifact built from an earlier commit.

## Release gates

| Gate | Required evidence | State |
|---|---|---|
| RC-01 | Clean source SHA, pinned toolchain, frontend/Go/worker tests, vet, vulnerability/dependency scans, SBOM and licenses | **PASS** — Windows QA and package candidate workflows |
| RC-02 | Portable ZIP, installer, pinned worker, release manifest and SHA-256 | **PASS** — candidate artifact built; hosted installer smoke passed |
| RC-03 | Two Windows PCs, real relay, small/large/multiple files, Unicode/empty directories and SHA-256 comparison | **PARTIAL** — owner confirms real app transfer works; detailed test matrix and exact final-release hashes are not recorded here |
| RC-04 | Consent-before-payload, selective receive, collisions/reparse, cancellation, network failure, process cleanup and reboot/staging recovery | **PARTIAL** — automated worker IPC and backend tests pass; full final-package failure/reboot matrix remains |
| RC-05 | Clipboard history/cloud clipboard on two machines with positive control | **NOT RUN** |
| RC-06 | Native UI, keyboard/screen reader, layout regression and error-state review | **PARTIAL** — owner has manually checked the app; complete accessibility evidence is not recorded |
| RC-07 | Clean Windows 10/11 x64, missing WebView2, install/upgrade/uninstall, Defender/SmartScreen/firewall | **PARTIAL** — hosted install/hash/uninstall smoke passed; clean Win10/11 and missing-runtime matrix remains |
| RC-08 | Trusted Authenticode/timestamp or approved web-trust path and final checksums | **BLOCKED** — no Authenticode certificate; GitHub `release-signing` environment currently returns 404 (not configured). Repository secret `CROCCOC_UPDATE_SIGNING_KEY` exists |
| RC-09 | Re-test the exact final published package and signed trust manifest by SHA-256 | **NOT RUN** — no official v0.2.1 release exists yet |
| RC-10 | GitHub Release, final assets/notes, landing download and support/privacy links | **BLOCKED** — PR #1 is open; release workflow requires reviewed `main` and the protected signing environment |

## Remaining release sequence

1. Review and merge PR #1 into `main`; do not bypass branch protection.
2. In GitHub repository Settings → Environments, create `release-signing` and add at least one required reviewer. Keep the signing secret in GitHub Actions Secrets; never place private key material in the repository.
3. Run `.github/workflows/release-candidate.yml` from reviewed `main` with version `0.2.1-rc.1`. The workflow builds the final bytes, signs `trust.json`, verifies the manifest, runs installer smoke and publishes the GitHub prerelease.
4. Independently review the published ZIP/installer hashes and test the exact release assets. Do not reuse candidate hashes as final release evidence.
5. Update the CrocCoc landing download section to point to the official release only after the release assets and trust endpoint are verified.

**Important:** the web-trust signature authenticates the exact release bytes but is not an Authenticode publisher certificate and does not suppress SmartScreen warnings. See [CODE_SIGNING.md](../CODE_SIGNING.md).

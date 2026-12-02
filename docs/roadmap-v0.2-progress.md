# CrocCoc 0.2.x — implementation status

Branch: develop/v0.2.1 (v0.2.0 baseline). Scope and acceptance criteria remain those in [roadmap-v0.2.md](roadmap-v0.2.md). This record distinguishes implementation from real-device acceptance. Do not use this document as a stable-release signoff.

| ID | Implementation | Remaining acceptance / work |
| --- | --- | --- |
| CC-201 | Wails native drop subscription, bounded provisional source inspection, deduplication and picker fallback. StartSend still acquires native source leases. | Real Explorer -> WebView2 mixed file/folder drop, populated queue, hidden/busy route and unsafe paths. |
| CC-202 | Stable release check, six-hour scheduler, signed Ed25519 ZIP download, verified descriptor, guarded native swap/restart and rollback helper. Vercel-hosted Ed25519 Trust Engine validates exact release hashes; SignPath registration was rejected and no Authenticode publisher is configured. Auto install remains disabled. | Protected release-signing workflow; the updater descriptor still requires trusted Authenticode plus timestamp; clean-VM native upgrade/rollback/uninstall and owner approval. |
| CC-203 | Native Windows notification-area balloon using Shell_NotifyIconW; a terminal session ID is claimed once; generic messages only; user preference and shutdown cleanup. | Native notification display, disabled setting and Focus Assist behavior; no notification failure may alter transfer. |
| CC-204 | Vietnamese error mapping in frontend; existing transfer behavior retained. | Review coverage for newly added bindings and acceptance on actual application. |
| CC-205 | Validated host:port, relay mode selection, Windows Credential Manager storage (generic per-user credential), no password in responses or localStorage. Explicit environment override locks settings. Native admission lock makes update transactional; active session captures its own relay credentials. | Credential Manager roundtrip, custom relay real two-device transfer, invalid/corrupt config, restart, no implicit public fallback. |
| CC-206 | Bounded cancellable relay setup retries with same code, 1s/2s backoff plus up to 25% jitter; only before offer/payload. | Fault injection with real worker; no mid-payload reconnect claim. |
| CC-207 | Windows DPAPI checkpoints, reconnect room, peer binding, block hashing, staging reconciliation and resume UI implemented. Resumed workers may reuse only the host-reconciled staging files; fresh-worker candidate IPC now verifies retained-block skipping. | Local Windows candidate interrupted-resume IPC passes: retained block 0 is not retransmitted, missing blocks 1–3 are restored, and the final payload hash matches. Still requires Windows VM/two-device acceptance for consent, checkpoint tampering, expiry, cleanup and exact payload hash. Pinned worker remains unchanged. |
| CC-208 | Opt-in IPv4 local mDNS PTR discovery, ephemeral random ID, 30s expiry, bounded cache and interfaces, on/off cleanup. Only local private/link-local source addresses on an eligible subnet. UI shows unverified labels, never auto-connects. | Real Windows LAN firewall/multi-interface/device tests; no trusted peer identity or automatic code exchange. |
| CC-209 | Registry with four concurrent sessions, per-session state, resource conflict locks, bounded history/progress, frontend switching and cancellation. Root Windows tests and vet passed. | Native two-endpoint simultaneous transfer, cancellation isolation, conflict rejection, stale events after resume and shutdown cleanup. |
| CC-210 | Deferred by user decision on 30/11/2026. v0.2.0 is Windows-only. | Not a release gate; retain fail-closed unsupported-platform behavior. |

## Latest verification (01/12/2026)

- Go 1.27.4 Windows amd64: `go test -count=1 -timeout=5m ./...`, `go vet ./...`, and `go test -race -count=3 -timeout=8m ./backend/transfer` passed.
- Frontend: `npm ci`, `npm test` (43/43), and production build passed; npm audit reported 0 vulnerabilities.
- Pinned Windows worker candidate build and fresh-worker interrupted-resume IPC passed. The test confirms block 0 (1 MiB) is retained, only missing blocks 1–3 are received, and the final payload matches the source. Candidate SHA-256: `753C86CBBBF021A7070D69A47A233ED879939CED4C31C7C21D2A5D98EE30B5C4`; worker pin was not changed.
- Candidate `govulncheck`: no reachable vulnerabilities; one vulnerability in a required module was not reachable from the candidate binary.
- Wails CLI v2.17.1 was invoked ephemerally via `go run`; the Windows amd64 production build passed and produced `build/bin/CrocCoc.exe` (12,966,400 bytes; SHA-256 `1440F29766D33E1BF0A3DD3811AD3A24D25253F3533A14EDE29208D707D35C22`). Binding generation emitted non-fatal `time.Time` warnings; those fields are represented as `any` in generated TypeScript models. Inno Setup 6 is not installed, so no installer was built. GitHub Actions has not been rerun because the verified changes are not yet pushed.
- Windows VM/two-device acceptance remains mandatory. No VM test or stable-release signoff is claimed without a real guest and recorded evidence.

## Windows-only release gates

1. Re-run GitHub Actions on the reviewed v0.2.1 branch after the verified changes are committed and pushed with approval.
2. Run host ↔ Windows VM or Windows VM ↔ Windows VM acceptance: independent processes, fresh destinations, transfer hashes, suspend/disconnect/restart, four concurrent sessions, per-session cancellation, path conflicts, stale updates and shutdown.
3. Validate drag/drop, private relay, LAN discovery, notifications, share/clipboard, Vercel trust verification, update signing, installer and rollback on a clean Windows VM. Keep automatic installation disabled until native rollback acceptance passes.
4. The `develop/v0.2.1` branch is created and Wails/frontend version metadata is set to 0.2.1. Produce a reviewed release candidate only after Windows VM acceptance and installer/update-signing gates pass. No automatic merge/push or stable release.

CC-210 is out of scope for v0.2.0; no Linux/macOS native build or acceptance required.

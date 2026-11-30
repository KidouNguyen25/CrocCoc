# CrocCoc 0.2.0 — implementation status

Branch: develop/v0.2.0. Scope and acceptance criteria remain those in [roadmap-v0.2.md](roadmap-v0.2.md). This record distinguishes implementation from real-device acceptance. Do not use this document as a stable-release signoff.

| ID | Implementation | Remaining acceptance / work |
| --- | --- | --- |
| CC-201 | Wails native drop subscription, bounded provisional source inspection, deduplication and picker fallback. StartSend still acquires native source leases. | Real Explorer -> WebView2 mixed file/folder drop, populated queue, hidden/busy route and unsafe paths. |
| CC-202 | Stable release check, six-hour scheduler, signed Ed25519 ZIP download, verified descriptor, guarded native swap/restart and rollback helper. GitHub secret provisioned and SignPath application submitted. | Protected release-signing workflow, approved Authenticode publisher, crash-safe recovery after interrupted rename, native signed upgrade and uninstall. Auto install remains disabled. |
| CC-203 | Native Windows notification-area balloon using Shell_NotifyIconW; a terminal session ID is claimed once; generic messages only; user preference and shutdown cleanup. | Native notification display, disabled setting and Focus Assist behavior; no notification failure may alter transfer. |
| CC-204 | Vietnamese error mapping in frontend; existing transfer behavior retained. | Review coverage for newly added bindings and acceptance on actual application. |
| CC-205 | Validated host:port, relay mode selection, Windows Credential Manager storage (generic per-user credential), no password in responses or localStorage. Explicit environment override locks settings. Native admission lock makes update transactional; active session captures its own relay credentials. | Credential Manager roundtrip, custom relay real two-device transfer, invalid/corrupt config, restart, no implicit public fallback. |
| CC-206 | Bounded cancellable relay setup retries with same code, 1s/2s backoff plus up to 25% jitter; only before offer/payload. | Fault injection with real worker; no mid-payload reconnect claim. |
| CC-207 | Windows DPAPI checkpoints, reconnect room, peer binding, block hashing, staging reconciliation and resume UI implemented in part. Worker hooks and pinned upstream source overlay are present. | **BLOCKED:** real Windows candidate interrupted-transfer IPC test times out on the second attempt even after room/PAKE rebind; diagnose reconnect/peer continuity. Native resume must pass, including consent, checkpoint tampering, expiry, cleanup and exact payload hash. Pinned worker remains unchanged. |
| CC-208 | Opt-in IPv4 local mDNS PTR discovery, ephemeral random ID, 30s expiry, bounded cache and interfaces, on/off cleanup. Only local private/link-local source addresses on an eligible subnet. UI shows unverified labels, never auto-connects. | Real Windows LAN firewall/multi-interface/device tests; no trusted peer identity or automatic code exchange. |
| CC-209 | Registry with four concurrent sessions, per-session state, resource conflict locks, bounded history/progress, frontend switching and cancellation. Root Windows tests and vet passed. | Native two-endpoint simultaneous transfer, cancellation isolation, conflict rejection, stale events after resume and shutdown cleanup. |
| CC-210 | Deferred by user decision on 30/11/2026. v0.2.0 is Windows-only. | Not a release gate; retain fail-closed unsupported-platform behavior. |

## Latest verification (30/11/2026)

- Go 1.27.4 available natively. Root Windows `go test ./...`, `go vet ./...`, and `git diff --check` passed before latest worker-overlay changes.
- Native candidate selective IPC and manifest-only loopback passed. Worker unit tests and resume-hook tests passed.
- An earlier candidate binary scan found zero affecting vulnerabilities (one required-module vulnerability not reached by the binary). That scan does not cover subsequent binary changes.
- Latest candidate build failed its mandatory interrupted-resume test: the first checkpoint was recorded, then fresh workers timed out after 75 seconds. Selective IPC passed in the same run. Do not update the worker pin or publish.
- Windows VM acceptance is now mandatory for remaining native cases. No VM test is claimed without a real guest and recorded evidence.

## Windows-only release gates

1. Repair and rerun real interrupted-resume IPC, including unchanged payload verification, then candidate scan and reproducible digest.
2. Run host ↔ Windows VM or Windows VM ↔ Windows VM acceptance: independent processes, fresh destinations, transfer hashes, suspend/disconnect/restart, four concurrent sessions, per-session cancellation, path conflicts, stale updates, shutdown.
3. Validate drag/drop, private relay, LAN discovery, notifications, share/clipboard, update signing, installer and rollback on Windows VM. Keep all security gates.
4. Update version metadata and create reviewed release candidate only after evidence passes; no automatic merge/push or stable release.

CC-210 is out of scope for v0.2.0; no Linux/macOS native build or acceptance required.

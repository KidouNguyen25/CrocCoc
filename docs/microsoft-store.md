# CrocCoc — Microsoft Store MSIX channel

This is a separate distribution channel from the direct-download EXE/ZIP release. Suggested Vietnamese/English Store listing copy and screenshot plan are in [microsoft-store-listing-draft.md](microsoft-store-listing-draft.md).

- Direct download remains the existing Inno Setup EXE + portable ZIP, verified with CrocCoc Ed25519 Web Trust and updated by the direct-download updater.
- Microsoft Store uses a Store-identified x64 MSIX package. Windows validates the package signature and package identity; the app also queries the Store license for the current user.
- The Store package disables the EXE/ZIP self-updater and relies on Microsoft Store automatic updates, so an EXE update can never overwrite a Store-managed MSIX installation.
- A temporary Store-service/network failure is informational and never disables file transfer. The app must remain usable offline after installation.
- Do not upload or distribute the temporary `*-dev-signed.msix`, `.cer`, or `.pfx` files.

## Partner Center identity (must match exactly)

Use **Apps and games → CrocCoc → Product identity** as the source of truth. The currently recorded values are:

| Manifest field | Value |
|---|---|
| Identity Name | `KidouNguyen.CrocCoc` |
| Identity Publisher | `CN=D926380D-3C07-4163-95CE-88C37B154E72` |
| PublisherDisplayName | `Kidou Nguyen` |
| Store ID | `9NQRCVL8CWJ1` |
| Package Family Name | `KidouNguyen.CrocCoc_gdcah4yhjdgdw` |
| Architecture | `x64` |
| Minimum Windows version | Windows 10 22H2 (`10.0.19045.0`) or Windows 11 |
| Package version for this submission | `0.2.1.0` |

If Partner Center displays a different value, stop and update the manifest from Product identity before packaging. Do not guess or manually change the Publisher string.

## Build the upload package

The Store workflow builds the normal CrocCoc Windows package first, then:

1. Builds `CrocCoc.StoreLicenseProbe.exe` with C++/WinRT and the Windows SDK.
2. Adds the exact Store package identity and required capabilities to `AppxManifest.xml`.
3. Generates the MSIX assets from `branding/croccoc-mark.png`.
4. Creates and unpacks the unsigned Store package with Windows SDK MakeAppx to validate its structure.
5. Creates a separate, short-lived self-signed copy for install/launch smoke testing, then removes the test package and certificate.
6. Publishes only the unsigned Partner Center upload package and SHA-256 file as a CI artifact.

Local command (Windows x64 with Go, Node, Wails CLI, MSVC C++ Build Tools, Windows SDK, and the release dependencies):

```powershell
./scripts/build-release.ps1 -PackageVersion 0.2.1 -AllowWebTrustStable
./scripts/build-store-msix.ps1 -ReleaseVersion 0.2.1 -PackageVersion 0.2.1.0
```

Expected upload artifact:

- `release/store/CrocCoc-0.2.1.0-x64.msix`
- `release/store/SHA256SUMS.txt`

The `*-dev-signed.msix` is only for local/CI sideload smoke. It is not the Store upload file.

## How Microsoft Store authentication works

The Store package targets Windows 10 22H2 and Windows 11. CrocCoc uses the Evergreen WebView2 Runtime; Windows 11 includes it, and eligible updated Windows 10 devices receive it. The MSIX does not bundle the 250+ MB Fixed Version runtime. Before testing on a clean device, confirm that Microsoft Edge WebView2 Runtime is installed; if it is missing, install the official Evergreen Runtime before launching CrocCoc. The direct EXE installer continues to bootstrap WebView2 itself.

The packaged app calls Windows `GetCurrentPackageFamilyName` and requires the exact CrocCoc PFN above before querying Store licensing. The C++/WinRT helper then calls:

- `StoreContext::GetDefault()`
- `StoreContext::GetAppLicenseAsync()`
- `StoreAppLicense.IsActive` and `IsTrial`

The UI displays one of these outcomes:

- **Verified:** the CrocCoc package identity matches and the Store license is active.
- **Trial:** the package identity matches and the Store reports a trial license.
- **License inactive:** the package identity matches, but the Store reports no active license.
- **License unavailable:** Store cannot currently return a license. CrocCoc remains usable and can be checked again.
- **Direct download:** no MSIX package identity; continue using Web Trust.
- **Identity mismatch:** the installed package is not the CrocCoc Store package.

A self-signed MSIX used for local smoke testing does not have a retail Store license. It is expected to show **License unavailable**; this must not block launch or file transfer. The real entitlement check can only be confirmed after installing the Store-published package using a test account with access to the product.

## Partner Center submission — owner walkthrough

1. Open [Microsoft Partner Center](https://partner.microsoft.com/dashboard) and sign in with the developer account that owns CrocCoc.
2. Go to **Apps and games → CrocCoc → Product identity**. Compare Name, Publisher, Publisher display name, Store ID and PFN with the table above.
3. Open the product submission flow and complete the required sections:
   - **Pricing and availability:** choose Free (unless the product strategy changes), select markets, and choose whether the first submission is hidden/private or publicly discoverable.
   - **Properties:** choose the appropriate category and declare the app's actual capabilities.
   - **Age ratings:** complete the questionnaire truthfully.
   - **Packages:** upload `CrocCoc-0.2.1.0-x64.msix`. Do not upload the temporary dev-signed package.
   - **Store listing:** add the app description, at least one real screenshot, logo, support contact and privacy policy URL. Microsoft requires a privacy policy URL for Win32/Desktop Bridge apps even if they do not collect personal information. A draft is in [privacy-policy-draft.md](privacy-policy-draft.md); the owner must review and approve it before publishing `https://croccoc.vercel.app/privacy` and entering that URL in Partner Center.
   - **Submission options:** add certification notes if useful.
4. Save the submission and review all package validation warnings. If the package reports an identity/publisher mismatch, do not change the manifest by guesswork; re-open Product identity and correct the source values.
5. Submit for certification when the listing and package are ready. This is the owner's Partner Center action; the build workflow does not submit the app.
6. After Microsoft publishes the submission (it can be hidden from public discovery), install CrocCoc from the Store using the test Microsoft account that has access to the product.
7. Open CrocCoc → **Croc engine** → **Xác thực Microsoft Store** → **Kiểm tra giấy phép Store**. Confirm the package identity matches and the Store license is active.
8. Only after this test succeeds should you switch discoverability to public and complete the Store listing release.

## What you should expect from signing

For MSIX/AppX Store submissions, Microsoft automatically re-signs the package with a Microsoft certificate after certification. You do not need to buy or provide an Authenticode certificate for the Store MSIX. This does not sign the separate direct-download EXE installer; that channel continues to use Web Trust and may still show SmartScreen warnings until it has trusted publisher reputation.

## Important boundaries

- This build does not use Microsoft account passwords, OAuth tokens, Store receipts, or account identifiers inside CrocCoc.
- Do not add the Microsoft Store license as a server-side account identity. It is an installation entitlement for the current Windows user.
- Do not hard-block the free file-transfer feature when Store APIs are temporarily offline.
- Do not submit the package automatically. The owner must review the listing, privacy information, pricing, audience and certification notes in Partner Center.
- A later paid feature/add-on would need its own Store product configuration and entitlement policy; the current check only verifies the base app license.

## Microsoft documentation

- [Get license info for your app and add-ons](https://learn.microsoft.com/en-us/windows/uwp/monetize/get-license-info-for-apps-and-add-ons)
- [In-app purchases and trials — StoreContext in Desktop Bridge apps](https://learn.microsoft.com/en-us/windows/uwp/monetize/in-app-purchases-and-trials)
- [WebView2 runtime distribution](https://learn.microsoft.com/en-us/microsoft-edge/webview2/concepts/distribution)
- [Upload MSIX app packages](https://learn.microsoft.com/en-us/windows/apps/publish/publish-your-app/msix/upload-app-packages)
- [Microsoft Store MSIX signing and certification](https://learn.microsoft.com/en-us/windows/apps/publish/publish-your-app/msix/app-certification-process)

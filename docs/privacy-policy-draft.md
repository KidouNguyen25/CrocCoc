# CrocCoc Privacy Policy — draft for owner review

> **DRAFT — do not submit this URL to Microsoft Store until the owner has reviewed and approved the content.**
>
> Proposed publication date: 2026-12-02. The final page should be published at `https://croccoc.vercel.app/privacy`.

## 1. Scope

This policy describes CrocCoc for Windows, its direct-download and Microsoft Store distribution channels, and the CrocCoc website. CrocCoc is a Windows file-transfer application. It does not require a CrocCoc account.

## 2. Information CrocCoc processes

### Files and transfer details

When a sender and receiver establish a transfer, CrocCoc processes the selected file contents, file names, relative directory structure, transfer size and transfer status so the files can be sent and received. The transfer uses the Croc protocol with end-to-end encryption. The relay forwards encrypted traffic; it is not a CrocCoc cloud-storage account or a persistent file-hosting service.

The default route uses the public Croc relay `croc.schollz.com:9009`. A user or organization may configure a private relay. The relay operator can observe network metadata such as source IP addresses, connection times, traffic volume and relay connection information. The relay should not be able to read the encrypted file contents or file names. CrocCoc does not control third-party relay logging or retention practices.

CrocCoc does not intentionally upload transferred files to CrocCoc-operated cloud storage. Transfer state is held in memory while a session is active; the app does not provide a persistent transfer-history service.

### Local application data

CrocCoc may store application preferences and update preferences locally on the Windows device. Temporary transfer staging data may exist while a receive is in progress and is managed by the app's safe cleanup process. The app does not intentionally store share codes, relay passwords or file contents in an online CrocCoc account.

### Clipboard

If the user chooses **Copy send code**, CrocCoc writes the current connection code to the Windows clipboard. The app sets Windows clipboard privacy markers to request exclusion from Clipboard History and cloud clipboard. The active clipboard is still a Windows resource and may be accessible to the user or other software running on the device. Users should treat a share code as a temporary transfer credential and replace or clear it after use.

### Update and release verification

The desktop app checks official CrocCoc release information from GitHub and verifies signed release metadata served by the CrocCoc website on Vercel. These requests disclose ordinary network information to GitHub and Vercel, such as IP address, request time and user-agent/network metadata. Update checks do not need file contents, share codes, relay passwords or a CrocCoc account.

### Microsoft Store distribution

For the Microsoft Store package, CrocCoc checks the Windows package family identity and asks the Windows Store API for the current user's app-license status (active/trial). Microsoft Store handles the user's Microsoft account and licensing. CrocCoc does not request or receive the user's Microsoft account password or Store authentication token. The app uses the license result only to display Store verification status; a temporary Store-service failure does not disable file transfer.

The direct-download EXE/ZIP channel uses CrocCoc's Ed25519 Web Trust release manifest instead of Microsoft Store licensing.

## 3. Information CrocCoc does not intentionally collect

The desktop app does not require a name, email address, phone number or CrocCoc account. It does not intentionally collect advertising identifiers, run an advertising SDK, or send file contents, share codes or relay passwords to CrocCoc analytics. CrocCoc does not sell personal information.

The CrocCoc website does not intentionally use advertising trackers or third-party analytics scripts. The hosting provider may process ordinary web request logs for delivery, security and operations.

## 4. Third-party services

Depending on how the app is used, the following providers may process information under their own terms and privacy policies:

- **Croc relay operator:** forwards encrypted transfer traffic and may observe connection/network metadata. The default public relay is operated separately from CrocCoc.
- **GitHub:** hosts the public source repository, release assets and release metadata.
- **Vercel:** hosts the CrocCoc website and serves signed release-verification metadata.
- **Microsoft Store / Windows:** distributes the Store package, validates package identity and provides app-license status for the current Windows user.
- **User-configured relay provider:** if a custom relay is configured, its operator may observe connection metadata.

Review each provider's current privacy policy before relying on a third-party relay or hosting service.

## 5. Security

CrocCoc uses the Croc protocol's end-to-end encryption for file transfers, consent-before-receive and local staging/publish protections. Direct-download releases use a signed Ed25519 Web Trust manifest and SHA-256 verification. Microsoft Store packages use the registered package identity and Store licensing APIs. No security method can guarantee absolute security; users should install CrocCoc only from the official GitHub release or Microsoft Store listing.

## 6. Retention

CrocCoc does not operate a persistent cloud file store or a CrocCoc user account. Active transfer state is held locally while a session is running; temporary staging files are subject to the app's cleanup rules. Local preferences remain on the device until changed or removed by the user. Third-party providers determine their own retention periods for network and service logs.

## 7. Children's privacy

CrocCoc is a general-purpose file-transfer utility and is not designed to collect personal information from children.

## 8. Changes to this policy

This policy may be updated when CrocCoc's features, distribution channels or third-party services change. The publication date at the top of the public policy page will be updated when a material change is made.

## 9. Contact

For privacy questions or requests, contact the CrocCoc maintainers through the [official GitHub repository](https://github.com/KidouNguyen25/CrocCoc) or its [Issues page](https://github.com/KidouNguyen25/CrocCoc/issues).

---

## Owner review checklist before publication

- [ ] Confirm whether the public Croc relay operator has a privacy/retention policy that should be linked here.
- [ ] Confirm that no additional telemetry, crash reporting, analytics, cookies or server-side logs have been enabled in the current production build.
- [ ] Confirm local preferences and temporary staging behavior against the final v0.2.1 code.
- [ ] Confirm whether the website hosting plan retains request logs and whether the current statement is accurate for the deployed Vercel configuration.
- [ ] Confirm that GitHub Issues is the preferred public privacy contact, or provide a dedicated support/privacy email.
- [ ] Owner approves the final text and publication date before adding the public URL to Partner Center.

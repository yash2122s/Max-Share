# MAX Share

Offline file and folder transfer for Android phones, Android tablets and Windows PCs. The Android app runs a foreground service. The Windows portable executable runs the same transfer engine and opens its dashboard in the default browser. All interface assets are bundled. No account, analytics, ads, relay or external runtime is needed.

## Install

Download from [GitHub Releases](https://github.com/yash2122s/Max-Share/releases). For Android 11 or newer, open **MAX-Share-Android.apk** and allow installation from the app opening it. The universal APK includes arm64-v8a, armeabi-v7a, x86 and x86_64. The application ID is `share.max.app`.

On Windows 10/11 x64, double-click **MAX-Share-Windows.exe** for portable use or **MAX-Share-Setup.exe** for a per-user installation with Start menu shortcut and uninstaller. Allow the application on your private LAN if Windows Firewall prompts. The executables are unsigned. Compare the downloaded file's SHA-256 against the release's SHA256SUMS.txt. The Android release certificate SHA-256 is `7572ef6122392fde9c36a3ab4f5c15185d2b0c0654ed53380b5762e838bb63ba`.

## First transfer

1. Connect both devices to the same Wi-Fi, Ethernet LAN, or phone hotspot. A router with its internet cable unplugged works. The devices must be able to reach each other.
2. On either device, open **Devices → Show invitation**. Choose the reachable interface if more than one address appears. On Android, scan it with **Scan QR code**. On Windows, scan with a webcam, open a saved QR image, or paste the invitation into **Pairing invitation**. Select **Connect**. The QR or copied invitation is a one-use secret valid for three minutes. Both devices become trusted.
3. On the sender, put files in its **Shared folder**, or change that folder in Settings. On Windows the default is the current user's **MAX Share/Shared** directory. On Android, choose **Settings → Storage access** and grant all-files access to share ordinary folders. Use **Pick shared folder** and **Pick receive folder**, then **Save settings**. Create two separate folders in the system picker if needed. The initial Android folders are in private internal storage.
4. Under **Transfer**, choose the trusted device, select **Send files**, then **Send** beside a file or folder. Use **Browse device → Receive** to pull instead. Trusted peers automatically accept transfers. **Activity** shows progress, decimal MB/s and Mbps, pause/resume and the destination. One MB/s equals eight Mbps.
5. Received files are stored below **Receive folder/Transfer-…/**. Each job gets its own directory to avoid collisions. Folder hierarchy and empty directories are preserved. Files appear under their final names after SHA-256 verification.

## Connections and storage

- LAN discovery uses IPv4 multicast 239.255.43.77:43977/UDP; encrypted transfers use TCP 43976 by default. Pairing by invitation also works when multicast is filtered. Guest Wi-Fi client isolation can block both. The application only authenticates a new address after the device presents its pinned identity.
- On Android, **Local hotspot** displays the offline network name and password. Join from Wi-Fi settings on another phone or Windows. Keep the creating activity alive for the lifetime of that Android hotspot. **Wi-Fi Direct group** creates a group, and **Join Direct peer** opens peer discovery. Availability and user confirmation depend on the Wi-Fi driver and Android permissions. Windows uses its OS network connection, including Ethernet and compatible Android-created hotspot/group networks. Windows has no built-in MAX Share Wi-Fi Direct negotiation panel.
- Android direct access supports OS-mounted shared storage, USB SSDs and SD cards when Android grants filesystem access. Use separate folders on the mounted volume. Android document providers that expose only content URIs, proprietary NTFS drivers, and unreadable volumes are unsupported. Windows accepts writable drive-letter and mounted-folder paths. Keep the destination volume attached. FAT32 has a per-file limit below 4 GiB. MAX Share uses 64-bit offsets and bounded buffers. Available disk space, supported names and filesystem limits still apply.
- Android **Toggle start after reboot** enables or disables server restart after device boot and unlock. The notification keeps the service visible. Stop it with **Stop MAX Share**. Background execution, hotspot lifetime and battery policies depend on the device vendor. Windows continues transferring after you close the dashboard. Reopen the EXE to reconnect or use **Stop MAX Share** to exit.
- **Devices → Forget** revokes new requests and pauses active incoming jobs from that device. Previously downloaded data stays with its recipient. Any trusted peer can browse the configured shared folder and send files. Choose a dedicated shared folder.

## Integrity, recovery and limits

TLS 1.3 requires a client certificate. Pairing pins the peer certificate in both directions. LAN announcements carry only the device name, listening port and fingerprint. Private keys and pairing state stay in the app-private directory or the current user's Windows profile. Local dashboard actions require a random session secret and a loopback-only endpoint. Do not forward these ports to the internet.

The receiver streams 256 KiB to 16 MiB ranges, adapting request length to measured transfer time. Up to three jobs and up to three files per job can run concurrently. One large file uses one sequential range stream. Partial data is scoped to the source path and SHA-256. A paused or interrupted transfer resumes from the bytes on disk and verifies the whole destination before publication. Keep the source file unchanged during transfer. Safe paths and Go's rooted filesystem API constrain remote requests to the shared directory. A removable-volume error can require remounting and selecting Resume.

The initial release uses IPv4 invitations, supports directory nesting to 256 levels, and enumerates selected folder metadata in memory. Windows supports webcam scanning and QR image import. Android uses a native camera scanner. Retry or pair again if IP addresses change across networks that suppress multicast. Device names and discovery alone never establish trust.

## Benchmarks and verification

**Settings → Network download** streams 64 MiB of TLS-protected test data from the selected peer. **Storage write** writes and syncs a 64 MiB temporary file in the receive folder, then removes it. Device caches can affect either measurement. The full transfer also reads the source for hashing, writes and syncs the receiver, and reads back the destination for verification.

A 128 MiB verified local-loopback transfer completed in 0.455 seconds (294.80 MB/s, 2358.42 Mbps) in the Linux development environment. This used a generated zero-filled fixture, two independent TLS identities and the actual receiver. It measures a same-host transfer with warm caches. No phone-to-PC, USB or radio throughput is inferred from this result. The 500–800 Mbps Wi-Fi figure is a target for capable hardware.

## Build and test

Use Go 1.25.5. Run `go test -race -count=1 -v ./...` on Linux. The suite covers mutual trust, replay, wrong pins, revocation, local session authorization, directory escape rejection, reads above the 4 GiB boundary, parallel folder transfers, empty and Unicode entries, partial-file resumption, corruption, reconnect, pause, sender-side history and measured throughput.

On Linux with NSIS, run `bash scripts/windows.sh`. On Windows run it from Git Bash with makensis on PATH. On Linux x86-64 with JDK 21, unzip, zip, Python 3 and curl, run `source scripts/toolchain.sh` then `bash scripts/android.sh`. The toolchain script downloads and checks pinned compiler/SDK/NDK archives for development. Builds use Eclipse ECJ 3.38.0 and ZXing 3.5.3. Releases ship a signed packaging record containing public ZIP headers, metadata and the APK signature. CI verifies every rebuilt member and the final signed SHA-256. Source changes require a new signing record for a release.

To sign a new version, supply MAX_KEYSTORE and MAX_KEYPASS for a private PKCS12 keystore with alias maxshare. After the build, run `python3 scripts/apk_layout.py detach build/android/aligned.apk dist/MAX-Share-Android.apk release/android-signature.json`. Preserve the private signing key offline. Update the manifest version, installer version, release/version and release notes. Only public signature data belongs in Git.

GitHub Actions builds on Linux and Windows, exercises the portable executable and NSIS install/uninstall on Windows, runs the Android APK on an API 35 emulator, and gates release publishing on those jobs. A new version on main publishes both EXEs, the signed APK and SHA-256 checksums.

## Dependencies

The Go QR encoder is github.com/skip2/go-qrcode (MIT). The Android scanner uses ZXing core (Apache-2.0). See THIRD-PARTY.md for upstream notices.
Select a trusted device on the existing LAN and press Send. Keep MAX Share open on both devices and accept Nearby Devices and Wi-Fi prompts. For Android pairs the receiving phone requests a 5 GHz Wi-Fi Direct group. Windows hosts the group in either direction using its Wi-Fi Direct adapter; Windows chooses the band. No internet is required. Existing LAN is available in the connection selector. Joining a new group may interrupt other Wi-Fi use. Physical device and driver support determines success and throughput.

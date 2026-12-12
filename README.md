# MAX Share

Fast, offline, encrypted file & folder sharing between **Android** phones/tablets and **Windows** PCs — no accounts, no ads, no internet required.

![MAX Share Transfer UI](docs/screenshots/transfer-real.jpg)

## Features

- **Simple Send & Receive**: Guided Xender/Quick Share-style workflow — no IP addresses or manual ports needed.
- **High-Speed Parallel Engine**: Multi-stream TLS 1.3 transfers with live `MB/s`, `Mbps`, percentage, and ETA.
- **Full Storage & Zero-Copy Streaming**: Send multiple files and entire folders directly from internal storage, SD cards, USB drives, or SAF without copying into app storage.
- **5 GHz-Preferred Direct Link**: Uses 5 GHz Wi-Fi Direct / Local-Only Hotspot when supported, or existing Wi-Fi / Ethernet LAN.
- **Safe & Verified**: Mutual certificate pinning, receiver Accept/Reject confirmation, Pause/Resume/Cancel, and full SHA-256 verification.

## Download & Install

Grab the latest release from [**GitHub Releases**](https://github.com/yash2122s/Max-Share/releases):

- **Android (Android 11+)**: Install `MAX-Share-Android.apk` (universal APK: `arm64-v8a`, `armeabi-v7a`, `x86`, `x86_64`).
- **Windows (10/11 x64)**: Run `MAX-Share-Windows.exe` (portable) or `MAX-Share-Setup.exe` (installer).

Verify downloads against `SHA256SUMS.txt` included in each release.

## Quick Start

1. Open **MAX Share** on both devices and complete the short first-run permission setup.
2. For phone to phone, tap **Receive** on the destination, then **Send → Scan receiver QR** on the source. No shared Wi-Fi or prior pairing is required. Keep both apps open and approve the Wi-Fi prompt.
3. For phone to PC, open **Receive** on Windows and scan its QR from **Send** on Android. For PC to phone, open **Send** on Windows and **Receive → Scan PC QR** on Android. Windows hosts the link in both directions.
4. Choose files after verification, tap **Send now**, then **Accept** on the receiving device unless automatic acceptance is enabled. Use **Transfers → Disconnect hotspot** when finished.
5. Keep the QR private. It grants device trust and contains hotspot credentials. It expires after three minutes or one pairing. To revoke trust, use Devices → Forget. If hotspot mode is unavailable, connect to a shared LAN and choose **Use LAN** on the receiver and **Use existing Wi-Fi or Ethernet** on the sender.

## Build & Test

- **Go tests**: `go test -race -count=1 ./...`
- **Windows build**: `bash scripts/windows.sh`
- **Android build**: `source scripts/toolchain.sh && bash scripts/android.sh`

See [THIRD-PARTY.md](THIRD-PARTY.md) for open-source notices.

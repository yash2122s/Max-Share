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
2. On the receiving device, tap **Receive** (shows **Ready to receive** + QR code).
3. On the sending device, tap **Send**, select the receiver (or scan QR), pick your files/folders, and tap **Send now**.
4. Tap **Accept** on the receiver to start the transfer.

## Build & Test

- **Go tests**: `go test -race -count=1 ./...`
- **Windows build**: `bash scripts/windows.sh`
- **Android build**: `source scripts/toolchain.sh && bash scripts/android.sh`

See [THIRD-PARTY.md](THIRD-PARTY.md) for open-source notices.

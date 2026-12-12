# MAX Share — Project Map

## Backend (Go 1.25.5)
- `core.go`: TLS 1.3 identity, mutual cert auth, pairing, remote HTTP API, file listing, SHA-256, peer management, `http.Transport` pooling.
- `app.go`: Local dashboard API, UDP multicast discovery (`239.255.43.77:43977`), smart interface/IP selection (`addresses()`), QR invitations, benchmarks, startup.
- `transfer.go`: Transfer queue, adaptive chunks, 4-stream parallel range downloads (`fetchParallel`), pause/resume, SHA-256 verification.
- `outgoing.go`: Sender-side transfer tracking and remote job controls.
- `endpoint.go`: Authenticated peer address verification (`verifyAddress`).
- `direct.go` / `direct_windows.go` / `direct_other.go`: Automatic hotspot negotiation, session coordination, route selection, hidden PowerShell execution on Windows.
- `core_test.go`: Integration and regression tests.

## Android (`android/src/share/max/app/`)
- `Main.java`: Activity, permissions, WebView bridge, folder picker, Wi-Fi controls.
- `Hub.java`: Foreground service, Go binary (`libmaxshare.so`) lifecycle, interface reporting, storage init (`getNoBackupFilesDir()`).
- `DirectLink.java`: Wi-Fi Direct hosting/joining, `ConnectivityManager` network-bound socket proxy (`127.0.0.1:<proxy>`).
- `Scanner.java`: ZXing QR scanner.
- `Boot.java`: Boot receiver.

## Frontend (`web/`)
- `index.html`, `ui.js`, `style.css`: Responsive dashboard UI.

## Build & CI
- `scripts/hotspot.ps1`: Windows Wi-Fi Direct group owner script.
- `scripts/android.sh`, `scripts/windows.sh`, `scripts/toolchain.sh`, `scripts/installer.nsi`, `scripts/apk_layout.py`
- `.github/workflows/verify.yml`, `.github/workflows/interop.yml`

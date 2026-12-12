# MAX Share — Project State

## Current Status
- **Active Release**: `v0.3.0`
- **Completed**: Guided Send/Receive UX, 7-step First-Run Setup Wizard, Android full-storage & SAF zero-copy streaming (`StorageBridge.java`), 5 GHz-preferred Wi-Fi Direct / Hotspot with honest band reporting, receiver Accept/Reject confirmation, job Cancel + SHA-256 Verified state, and preserved 6-worker / 16 MiB high-speed transfer engine.

## Verification
- Automated Go unit/integration suite (`go test -race -count=1 ./...`), Windows portable/installer smoke (`windows-smoke.ps1`), and Android APK build + emulator smoke (`android-smoke.sh`) run via `.github/workflows/verify.yml`.

## Completed Changes
1. **Smart IP Selection (`app.go:addresses`)**:
   - Replaced flat `net.InterfaceAddrs()` iteration with `net.Interfaces()` scoring.
   - Deprioritizes APIPA (`169.254.x.x`), VirtualBox (`192.168.56.x`), and virtual/disconnected adapters (`vEthernet`, `WSL`, `Hyper-V`, `VMware`, `Docker`, etc.).
   - Prioritizes active physical LAN/Wi-Fi interfaces (`192.168.x.x`, `10.x.x.x`, `172.16-31.x.x`).
   - Added `TestAddressesPrioritization` in `core_test.go`.
2. **Windows PowerShell Popup Fix (`direct_windows.go`, `direct_other.go`, `direct.go`)**:
   - Added `hideWindow(cmd)` using `HideWindow: true` and `CREATE_NO_WINDOW` (`0x08000000`) when launching `powershell.exe` for `hotspot.ps1`.
3. **Hotspot Handshake & Stale Route Recovery (`direct.go`)**:
   - `prepareSend` now verifies reusable `directSession` with `/ping` before reusing, clearing stale sessions and falling back to `savedPeer.Addr` (permanent LAN IP) if `/direct/platform` fails on a stale address.
   - Increased Android `/direct/ready` proxy attempt timeout from `3s` to `7s` with `300ms` backoff to accommodate Windows Wi-Fi Direct DHCP/interface startup.
4. **High-Speed Transfer Engine (`transfer.go`, `core.go`)**:
   - Increased `http.Transport` `WriteBufferSize` and `ReadBufferSize` to `1 MiB` and `MaxIdleConnsPerHost` to `16`.
   - Added `fetchParallel` (4 concurrent `8 MiB` range-request streams with `sync.Pool` `1 MiB` buffers and `WriteAt`) for remaining transfers `>= 16 MiB`, with `Truncate(offset)` on error for safe resume.
   - Increased sequential `block` range to `1 MiB – 32 MiB` with `1 MiB` copy buffer.

## Unresolved / Next Actions
- Verify CI (`verify.yml` / `interop.yml`) on GitHub Actions.
- Phase 3: Native direct file selection, multi-file selection, receive location, UI improvements.
- Phase 4: Router-free bootstrap, tablet 24/7 server mode.
- Phase 5: Release packaging (`v0.2.1`) and physical device verification.

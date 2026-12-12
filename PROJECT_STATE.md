# MAX Share — Project State

## Current Status
- **Base Release**: `v0.2.0` (commit `e42c1fa`)
- **Active Work**: Phase 1 (Critical Connection Fixes) & Phase 2 (Transfer Engine Performance)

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

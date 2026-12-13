# Host-role tests for v5.0.5

## Observations before this build

User screenshots show about 17–22 MB/s across the slower K20-hosted receive runs and about 76 MB/s across a Xiaomi-hosted K20 send segment. These are different directions, channels and potentially builds. They cannot establish causation. The 866 Mbps client rate does not prove channel width. Peak write waits were substantial in some samples. Other low-speed samples had negligible receiver queue pressure.

## Instrumentation

Android 11–15 (API 30–35 build target) uses a Wi-Fi Direct group in guided transfers. The group owner reports measured frequency via WifiP2pGroup.getFrequency (API 29+) and derives channel. This interface does not supply negotiated channel width or group Wi-Fi standard. SoftAP callbacks do not describe this group. Client WifiInfo supplies standard and maximum TX/RX from API 30 and TX/RX from API 29 when exposed. Android can omit transport details. WifiManager band and AX flags describe chipset support, not guaranteed AP capability. A held LOW_LATENCY lock is a framework state, not proof of a radio power policy. Compare with screens on and both apps foregrounded.

Sender diagnostics sample the latest source read versus underlying TCP write time per approximately 1 MiB, aggregated by peer. SAF time includes the local bridge. TCP timing includes kernel backpressure, not necessarily airtime. Concurrent files can overlap. Keep one transfer active. The receiver reports elapsed time filling one MiB and queue backpressure. Snapshot delays do not by themselves explain a full transfer.

## Physical test record

No phones attached to build host. All new measurements pending. Use the same signed APK on both phones, forget router networks first, keep distance and orientation constant and screens on. Generate one 3 GiB random file once, copy identical bytes to each phone and check SHA-256. Keep the 5 GHz request on and Wi-Fi lock off. Set complementary Host preferences before pairing. Verify actual roles after switching. Record elapsed wall time, bytes, time to verify, minimum and maximum displayed active rates and diagnostic text for each run. Average MB/s = bytes / elapsed seconds / 1000000. Keep startup and verification times separately.

| Host | Direction or test | Run 1 | Run 2 | Run 3 |
|---|---|---|---|---|
| Xiaomi | K20 → Xiaomi | pending | pending | pending |
| Xiaomi | Xiaomi → K20 | pending | pending | pending |
| K20 | K20 → Xiaomi | pending | pending | pending |
| K20 | Xiaomi → K20 | pending | pending | pending |
| Xiaomi | Raw download on K20 | pending | pending | pending |
| K20 | Raw download on K20 | pending | pending | pending |

Use Test both hosts on the same phone throughout. The reversal requires OS approval and may interrupt connectivity. Reconnect manually if firmware refuses. Each new pair calibration replaces prior readings. Compare the K20 receiver again using periodic Sync every 128 MiB alone, then KEEP_SIZE preallocation alone. Sync can itself stall writes and is not sync_file_range. Allocation must leave EOF unchanged. Final Sync and SHA-256 are mandatory. Repeat changing only the Wi-Fi lock, then only strict band. Check actual frequencies after each change. Optional sustained test uses 10 GB and temperature readings.

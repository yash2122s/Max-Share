"""Transfer a generated fixture in both directions across the emulator's virtual NIC."""
import base64
import hashlib
import json
import os
from pathlib import Path
import subprocess
import tempfile
import time
import urllib.request
from urllib.parse import urlsplit


def adb(*args):
    return subprocess.check_output(["adb", *args], text=True).strip()


def dashboard(session, local_port=None):
    url = urlsplit(session)
    address = f"http://127.0.0.1:{local_port or url.port}/api/"

    def call(command, **data):
        request = urllib.request.Request(address + command, data=json.dumps(data).encode(),
            headers={"Authorization": "Bearer " + url.fragment, "Content-Type": "application/json",
                     "Host": url.netloc})
        with urllib.request.urlopen(request, timeout=40) as response:
            return json.load(response)
    return call


def transfer(call, peer, filename, label, size):
    started = time.monotonic()
    job_id = call("receive", Peer=peer, Path=filename)
    while time.monotonic() - started < 180:
        jobs = call("state")["jobs"]
        job = next(job for job in jobs if job["ID"] == job_id)
        if job["State"] == "Failed":
            raise RuntimeError(job["Detail"])
        if job["State"] == "Complete":
            elapsed = time.monotonic() - started
            rate = size / elapsed / 1e6
            print(f"{label}: {size} verified bytes in {elapsed:.3f} seconds, {rate:.2f} MB/s, {rate*8:.2f} Mbps", flush=True)
            return job["Dest"] + "/" + filename
        time.sleep(.05)
    raise TimeoutError(label)


def main():
    # A disposable userdebug emulator lets QA obtain its loopback dashboard
    # session without exposing a debug endpoint in the distributed application.
    adb("root")
    adb("wait-for-device")
    mobile_session = adb("shell", "cat", "/data/user/0/share.max.app/files/session")
    port = urlsplit(mobile_session).port
    forwarded = int(adb("forward", "tcp:0", f"tcp:{port}"))
    adb("forward", "tcp:43976", "tcp:43976")
    mobile = dashboard(mobile_session, forwarded)
    with tempfile.TemporaryDirectory() as tmp:
        state = Path(tmp, "state")
        process = subprocess.Popen(["build/test-host", "-state", str(state), "-files", tmp+"/files", "-port", "0", "-headless"])
        try:
            for _ in range(100):
                if (state/"session").exists():
                    break
                time.sleep(.1)
            host = dashboard((state/"session").read_text())
            # 10.0.2.2 is the emulator's documented host-loopback alias.
            (state/"interfaces").write_text("10.0.2.2")
            invitation = host("invite", Value="10.0.2.2")["code"]
            mobile("pair", Value=invitation)
            host_id = next(iter(mobile("state")["peers"]))
            phone_id = next(iter(host("state")["peers"]))
            name = "fixture.bin"
            fixture = Path(host("state")["share"], name)
            size = 32 << 20
            fixture.write_bytes(os.urandom(size))
            expected = hashlib.sha256(fixture.read_bytes()).hexdigest()
            received = transfer(mobile, host_id, name, "Linux desktop to Android emulator", size)
            # adb shell joins argv into a remote shell command. Quote generated paths.
            import shlex
            if adb("shell", "sha256sum " + shlex.quote(received)).split()[0] != expected:
                raise ValueError("Android destination digest differs")
            settings = mobile("state")
            mobile("settings", Name=settings["name"], Share=str(Path(received).parent), Inbox=settings["share"])
            received = transfer(host, phone_id, name, "Android emulator to Linux desktop", size)
            if hashlib.sha256(Path(received).read_bytes()).hexdigest() != expected:
                raise ValueError("desktop destination digest differs")
        finally:
            process.terminate()
            process.wait(timeout=10)


if __name__ == "__main__":
    main()

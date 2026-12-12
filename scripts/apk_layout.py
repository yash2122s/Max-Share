"""Build a byte-stable unsigned APK or apply a detached APK signing block.

The release signature can only be reused for the identical unsigned bytes.
Keys stay outside the repository. apksigner verifies the assembled APK.
"""
import argparse
import base64
import hashlib
import io
import json
import pathlib
import struct
import zipfile


def canonical(source, target):
    with zipfile.ZipFile(source) as src, zipfile.ZipFile(target, "w") as dst:
        for name in sorted(src.namelist()):
            if name.endswith("/"):
                continue
            entry = zipfile.ZipInfo(name, (2020, 1, 1, 0, 0, 0))
            entry.create_system = 3
            entry.external_attr = 0o100644 << 16
            # Stored entries avoid host zlib differences; native libraries are extracted.
            dst.writestr(entry, src.read(name))


def detach(unsigned, signed):
    segments = []
    offset = 0
    with zipfile.ZipFile(io.BytesIO(unsigned)) as original, zipfile.ZipFile(io.BytesIO(signed)) as final:
        for item in sorted(final.infolist(), key=lambda entry: entry.header_offset):
            if item.filename not in original.namelist():
                continue
            name_len, extra_len = struct.unpack_from("<HH", signed, item.header_offset + 26)
            start = item.header_offset + 30 + name_len + extra_len
            data = original.read(item.filename)
            if signed[start:start+len(data)] != data:
                raise ValueError("signed member changed: " + item.filename)
            segments.append({"name": item.filename, "sha256": hashlib.sha256(data).hexdigest(),
                             "prefix": base64.b64encode(signed[offset:start]).decode()})
            offset = start + len(data)
    return {"signed_sha256": hashlib.sha256(signed).hexdigest(), "members": segments,
            "suffix": base64.b64encode(signed[offset:]).decode()}


def assemble(src, record):
    result = bytearray()
    with zipfile.ZipFile(src) as archive:
        if set(archive.namelist()) != {entry["name"] for entry in record["members"]}:
            raise ValueError("release members differ")
        for member in record["members"]:
            data = archive.read(member["name"])
            if hashlib.sha256(data).hexdigest() != member["sha256"]:
                raise ValueError("release member differs: " + member["name"])
            result.extend(base64.b64decode(member["prefix"], validate=True))
            result.extend(data)
    result.extend(base64.b64decode(record["suffix"], validate=True))
    return bytes(result)


if __name__ == "__main__":
    parser = argparse.ArgumentParser()
    parser.add_argument("mode", choices=["canonical", "detach", "attach"])
    parser.add_argument("paths", nargs="+", type=pathlib.Path)
    args = parser.parse_args()
    if args.mode == "canonical":
        canonical(*args.paths)
    elif args.mode == "detach":
        src, signed, sig = args.paths
        sig.write_text(json.dumps(detach(src.read_bytes(), signed.read_bytes()), indent=2) + "\n")
    else:
        src, sig, dst = args.paths
        data = src.read_bytes()
        record = json.loads(sig.read_text())
        out = assemble(src, record)
        if hashlib.sha256(out).hexdigest() != record["signed_sha256"]:
            raise ValueError("signed package checksum mismatch")
        dst.write_bytes(out)

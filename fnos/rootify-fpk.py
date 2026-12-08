#!/usr/bin/env python3
"""Rewrite an .fpk's tar headers so every entry is owned by root (uid/gid 0).

fnOS's app center extracts an fpk and runs cmd/* as root; when the entries
carry a non-zero uid it strips the executable bit (install dies with
"fork/exec .../cmd/install_init: permission denied", shown as 10238 in the
web UI). fnpack has no flag for this, so fix the headers after packing.
Keeps entry order, modes, mtimes and content byte-for-byte.
"""
import sys, tarfile, io, os

def rootify(src, dst):
    with tarfile.open(src, "r:gz") as tin, tarfile.open(dst, "w:gz", format=tarfile.USTAR_FORMAT) as tout:
        for m in tin.getmembers():
            m.uid = m.gid = 0
            m.uname = m.gname = "root"
            data = tin.extractfile(m).read() if m.isfile() else None
            tout.addfile(m, io.BytesIO(data) if data is not None else None)

if __name__ == "__main__":
    src, dst = sys.argv[1], sys.argv[2]
    tmp = dst + ".tmp"
    rootify(src, tmp)
    os.replace(tmp, dst)
    # report
    with tarfile.open(dst) as t:
        for m in t.getmembers():
            if m.name.startswith("cmd/"):
                print(f"  {m.name:26s} mode={oct(m.mode)} uid={m.uid} uname={m.uname!r}")

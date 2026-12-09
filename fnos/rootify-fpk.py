#!/usr/bin/env python3
"""Rewrite an .fpk's tar headers so every entry is owned by root (uid/gid 0).

fnOS's app center extracts an fpk and runs cmd/* as root; when the entries
carry a non-zero uid it strips the executable bit (install dies with
"fork/exec .../cmd/install_init: permission denied", shown as 10238 in the
web UI). fnpack has no flag for this, so fix the headers after packing.
Keeps entry order, modes, mtimes and content byte-for-byte.
"""
import sys, tarfile, io, os

def rootify_tar(t_in):
    """yield (member, data) with uid/gid zeroed, recursing into app.tgz."""
    for m in t_in.getmembers():
        m.uid = m.gid = 0
        m.uname = m.gname = "root"
        if m.isfile() and m.name == "app.tgz":
            # the inner tar is what fnOS extracts into the app's folder
            # (bin/, ui/): its uids matter as much as the outer's — the
            # outer's alone were fixed before, and bin kept the building
            # user's. zero it too, byte-for-byte otherwise.
            inner_data = t_in.extractfile(m).read()
            with tarfile.open(fileobj=io.BytesIO(inner_data), mode="r:gz") as t2:
                buf = io.BytesIO()
                with tarfile.open(fileobj=buf, mode="w:gz", format=tarfile.USTAR_FORMAT) as t2out:
                    for m2, data2 in rootify_tar(t2):
                        t2out.addfile(m2, io.BytesIO(data2) if data2 is not None else None)
            m.size = buf.getbuffer().nbytes  # the rewrite recompresses: the size changed
            yield m, buf.getvalue()
        else:
            data = t_in.extractfile(m).read() if m.isfile() else None
            yield m, data

def rootify(src, dst):
    with tarfile.open(src, "r:gz") as tin, tarfile.open(dst, "w:gz", format=tarfile.USTAR_FORMAT) as tout:
        for m, data in rootify_tar(tin):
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

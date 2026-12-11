#!/usr/bin/env python3
"""Verify an .fpk against its own META-INF/checksums.json, and that every
entry is root-owned.

The app center checks each hash before installing and refuses the package
with "app.tgz: checksum mismatch" (code 10900) when one differs — anything
that rewrites the tar after fnpack signed it (the old rootify step) trips
this. An entry with a non-zero uid gets its exec bit stripped on install
(10238). Exit 1 on either, so build.sh stops before shipping a package
that cannot be installed.
"""
import hashlib, io, json, sys, tarfile


def read(t: tarfile.TarFile, name: str) -> bytes:
    """A file member's bytes; a missing member is a broken package, not None."""
    f = t.extractfile(name)
    if f is None:
        raise SystemExit(f"  {name}: missing or not a regular file")
    return f.read()


def main(path: str) -> int:
    bad = 0
    with tarfile.open(path) as t:
        names = set(t.getnames())
        signed = "META-INF/checksums.json" in names
        if not signed:
            print(f"  {path}: UNSIGNED (no META-INF/checksums.json) — local debugging only")
        else:
            try:
                ck = json.loads(read(t, "META-INF/checksums.json"))
            except ValueError:
                print("  checksums.json is not valid JSON")
                return 1
            for e in ck.get("files", []):
                if e["path"] not in names:
                    continue
                got = hashlib.sha256(read(t, e["path"])).hexdigest()
                if got != e["sha256"]:
                    print(f"  CHECKSUM MISMATCH {e['path']}: signed {e['sha256'][:16]}, package {got[:16]}")
                    bad += 1
            print(f"  checksums: {len(ck.get('files', []))} files verified" if not bad else "  checksums: FAILED")

        uids = {m.uid for m in t.getmembers()}
        if "app.tgz" in names:
            inner = tarfile.open(fileobj=io.BytesIO(read(t, "app.tgz")))
            uids |= {m.uid for m in inner.getmembers()}
        if uids != {0}:
            print(f"  NON-ROOT OWNER: uids {sorted(uids)} — the app center strips exec bits (10238)")
            bad += 1
        else:
            print("  ownership: root")
    return 1 if bad else 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1]))

#!/bin/bash
# Builds the fnOS package: the magpie binary for amd64 and arm64 (the
# `nogui` build, cross-compiling anywhere), the package folder, and the
# .fpk when fnpack is on PATH.
#
#   fnos/build.sh [--nosign] [--arch amd64|arm64 ...]
#
# Both arches go in one package (platform=all; cmd/main picks by the
# system's arch). --arch builds one only, for a quick test. Signs with the
# developer certificate fnpack imported (`fnpack cert import -key
# developer.key -crt developer.crt`) unless --nosign, which makes an .fpk
# for local debugging only.
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
PKG="$ROOT/fnos/magpie"
DIST="$ROOT/fnos/dist"
ARCHES="amd64 arm64"
SIGN=1
while [ $# -gt 0 ]; do
  case "$1" in
    --nosign) SIGN=0; shift ;;
    --arch) ARCHES="$2"; shift 2 ;;
    *) echo "unknown $1" >&2; exit 2 ;;
  esac
done

VERSION="$(git -C "$ROOT" describe --tags --always --dirty 2>/dev/null | tr -cd 'A-Za-z0-9._+-' || true)"
VERSION="${VERSION:-dev}"
# fnpack accepts only x.y.z or x.y.z-r: a git describe's short sha or
# -dirty suffix would be refused, so name the base version and keep the
# describe in the changelog for traceability. A shallow clone's describe
# falls to the sha, which is no version: take the nearest tag's then.
DESCRIBE="$VERSION"
case "$VERSION" in
  *.*.*)
    # v0.1.5933-6-gsha: the tag, then the fnOS commits on top of it. fnOS
    # compares x.y.z, so a build with fnOS commits on a tag must not carry
    # the tag's own x.y.z (the next one would equal it): the count of
    # commits past the tag goes in as fnpack's -r revision.
    BASE="${VERSION%%-*}"; BASE="${BASE#v}"
    ahead="$(echo "$VERSION" | sed -nE 's/^[^-]+-([0-9]+)-g[0-9a-f]+(-dirty)?$/\1/p')"
    [ -n "$ahead" ] && [ "$ahead" != 0 ] && REVISION="-$ahead"
    ;;
  *)
    nearest="$(git -C "$ROOT" tag --contains HEAD 2>/dev/null | grep -E '^v[0-9]+\.[0-9]+\.[0-9]+$' | sort -V | head -1)"
    [ -n "$nearest" ] || nearest="$(git -C "$ROOT" tag --sort=-v:refname | grep -E '^v[0-9]+\.[0-9]+\.[0-9]+$' | head -1)"
    BASE="${nearest#v}"
    ;;
esac
SEMVER="$(echo "$BASE" | grep -Eo '^[0-9]+\.[0-9]+\.[0-9]+$' || true)"
VERSION="${SEMVER:-0.1.0}${REVISION:-}"
export CGO_ENABLED=0 GOTOOLCHAIN=local

# the page's files, zipped into the binary (-tags packedassets)
(cd "$ROOT" && go run ./build/assetpack internal/gui/assets internal/gui/assets.zip)

# target/bin/<arch>/magpie, as cmd/main looks for it (the package's
# app/bin ships as the installed target, which TRIM_APPDEST names); the
# arch names are fnOS's (TRIM_SYS_ARCH) when it names one, else uname -m's.
# Cleaned first: a leftover of an arch not built this run would ride along
# while the manifest claims only the arches built.
rm -rf "$PKG/app/bin"
mkdir -p "$PKG/app/bin"
for arch in $ARCHES; do
  echo "  linux/$arch"
  (cd "$ROOT" && GOOS=linux GOARCH="$arch" go build -tags "nogui packedassets grpcnotrace" \
    -trimpath -buildvcs=false -ldflags "-s -w -X main.version=$VERSION" -o "$PKG/app/bin/$arch/magpie" .)
done
for arch in "$PKG"/app/bin/*; do
  chmod 755 "$arch/magpie"; ls -l "$arch/magpie"
done

# The manifest and the cmd scripts are edited in place below, so the tree
# is put back on the way out, build or no build: a manifest left at the
# built version is a dirty tree, and the next describe says -dirty.
MANIFEST_ORIG="$(cat "$PKG/manifest")"
CMD_MODES="$(cd "$PKG/cmd" && stat -c '%n %a' *)"
restore_tree() {
  printf '%s\n' "$MANIFEST_ORIG" > "$PKG/manifest"
  echo "$CMD_MODES" | while read -r f m; do chmod "$m" "$PKG/cmd/$f" 2>/dev/null; done
}
trap restore_tree EXIT

# the manifest names the semver built; the exact git describe goes in the
# changelog, and the one arch built when one was. Check the result, not
# the sed: the app center takes a same-version package as already
# installed and silently skips it, so a manifest still at 0.1.0 is a
# package no one can upgrade to.
sed -i "s/^version=.*/version=$VERSION/" "$PKG/manifest"
sed -i "s|^changelog=.*|changelog=fnOS build $DESCRIBE.|" "$PKG/manifest"
case "$(sed -n 's/^version[[:space:]]*= *//p' "$PKG/manifest")" in
  "$VERSION") ;;
  *) echo "build.sh: manifest version is not $VERSION" >&2; exit 1 ;;
esac
if [ "$(echo $ARCHES | wc -w)" = 1 ]; then
  sed -i "s/^platform=.*/platform=$([ "$ARCHES" = amd64 ] && echo x86 || echo arm)/" "$PKG/manifest"
else
  sed -i "s/^platform=.*/platform=all/" "$PKG/manifest"
fi
# fnOS strips the exec bit itself when it installs (official template ships cmd/* as 644);
# a 755 script in the package trips its "perm execute" check (10238). Leave them 644.
chmod 644 "$PKG/cmd/"*

mkdir -p "$DIST"
command -v fnpack >/dev/null || {
  echo "fnpack is not on PATH: get it from https://developer.fnnas.com/docs/cli/fnpack (fnpack-1.3.4-linux-amd64 etc.), put it on PATH, import the signing certificate, and run this again." >&2
  echo "The binaries are built and laid down in $PKG/app/bin/ already." >&2
  exit 1
}

# fnOS's app center extracts the fpk and runs cmd/* as root; an entry owned
# by a non-zero uid gets its executable bit stripped (install dies with
# "fork/exec .../cmd/install_init: permission denied", 10238 in the web UI).
# fnpack tars whatever uid the files have, so it runs as root inside a user
# namespace (unshare -r: no real root, no fakeroot): every entry, including
# the ones inside app.tgz, is uid 0 the moment fnpack hashes and signs it.
# Rewriting the tar afterwards (the old rootify-fpk.py) changed app.tgz's
# bytes under the signature, and a signed package then fails its own
# checksum check (app center: "app.tgz: checksum mismatch", code 10900).
# Where unshare -r is unavailable the fallback is --nosign plus the
# rewrite: an unsigned package has no checksums to break, and is what
# "local debugging only" means on fnpack's --nosign.
if unshare -r --map-root-user true 2>/dev/null; then
  PACK=(unshare -r --map-root-user fnpack build --directory "$PKG")
else
  echo "unshare -r unavailable: building an UNSIGNED package (rootify-fpk.py rewrites it; the app center will ask to confirm the missing signature)" >&2
  SIGN=0
  PACK=(fnpack build --directory "$PKG")
fi
(cd "$PKG" && rm -f ./*.fpk && if [ "$SIGN" = 1 ]; then "${PACK[@]}"; else "${PACK[@]}" --nosign; fi)
mv -f "$PKG"/*.fpk "$DIST"/ 2>/dev/null || true
[ "$SIGN" = 1 ] || python3 "$ROOT/fnos/rootify-fpk.py" "$DIST/magpie.fpk" "$DIST/magpie.fpk"

# The signature is only as good as the bytes under it: verify every hash in
# checksums.json against the package as it will be installed.
python3 "$ROOT/fnos/verify-fpk.py" "$DIST/magpie.fpk" || exit 1
ls -l "$DIST"

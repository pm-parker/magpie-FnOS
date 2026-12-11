#!/usr/bin/env bash
# Deploy fnos/dist/magpie.fpk to the NAS through the app-center RPC (the web UI's own path).
#
# Why not appcenter-cli: it needs root and it cannot upgrade an installed app
# (it "receives" the package and leaves the old version in place). The RPC path
# below is the one the web UI uses: download/task (register the local file) →
# download/status → update/info (fingerprint of a signed package) → update/task
# → poll until the installed list reports the new version.
#
# Needs: FNOS_PWD in the environment (never written anywhere), python3 with
# websocket-client + cryptography on this machine. The NAS is reached through a
# local port-forward because this machine has no route to 192.168.11.x; the
# forward lives only for the duration of this script.
#
# Usage: scripts/deploy-fnos.sh [path/to/magpie.fpk] [user@nas-host]
set -euo pipefail

FPK="${1:-fnos/dist/magpie.fpk}"
# SSH destination for the NAS; reaches it through $JUMP because a dev machine
# often has no route to the NAS's segment. Override with FNOS_SSH="user@host".
NAS_SSH="${2:-h523034406@192.168.11.147}"
JUMP="${FNOS_JUMP:-pod-left}"
FNOS_LOGIN_USER="${FNOS_LOGIN_USER:-h523034406}"   # web-UI account, for the RPC login
REMOTE_FPK="/tmp/$(basename "$FPK")"
LOCAL_PORT="${FNOS_LOCAL_PORT:-15667}"

: "${FNOS_PWD:?set FNOS_PWD in the environment (not stored anywhere)}"

here="$(cd "$(dirname "$0")" && pwd)"
umask 077
ssh_opts=(-o ConnectTimeout=8 -o BatchMode=yes -o StrictHostKeyChecking=accept-new)
proxy="ssh -o ConnectTimeout=5 -o BatchMode=yes $JUMP -W %h:%p"
tunnel_pid=""
cleanup() { [ -n "$tunnel_pid" ] && kill "$tunnel_pid" 2>/dev/null || true; wait "$tunnel_pid" 2>/dev/null || true; }
trap cleanup EXIT


echo "==> copying $FPK to $NAS_SSH:$REMOTE_FPK"
cat "$FPK" | ssh "${ssh_opts[@]}" -o ProxyCommand="$proxy" "$NAS_SSH" "cat > '$REMOTE_FPK'"
local_md5="$(md5sum "$FPK" | cut -d' ' -f1)"
remote_md5="$(ssh "${ssh_opts[@]}" -o ProxyCommand="$proxy" "$NAS_SSH" "md5sum '$REMOTE_FPK'" | cut -d' ' -f1)"
[ "$local_md5" = "$remote_md5" ] || { echo "md5 mismatch after copy: $local_md5 vs $remote_md5" >&2; exit 1; }
echo "    md5 ok: $local_md5"

echo "==> opening tunnel 127.0.0.1:$LOCAL_PORT -> NAS:5667 via $JUMP"
# The NAS sshd has AllowTcpForwarding no, so `ssh -L` is refused; bridge the
# port over a command's stdio with socat on the NAS instead (fnos-stdio-tunnel).
"$here/fnos-stdio-tunnel" 5667 "$LOCAL_PORT" 3>/tmp/fnos-tunnel-port &
tunnel_pid=$!
for _ in $(seq 1 20); do [ -s /tmp/fnos-tunnel-port ] && break; sleep 0.5; done
LOCAL_PORT="$(cat /tmp/fnos-tunnel-port 2>/dev/null || echo "$LOCAL_PORT")"
echo "    tunnel listening on $LOCAL_PORT (pid $tunnel_pid)"

echo "==> upgrading through app-center RPC"
FNOS_HOST=127.0.0.1 FNOS_PORT="$LOCAL_PORT" FNOS_USER="$FNOS_LOGIN_USER" \
    python3 "$here/fnos_deploy.py" "$REMOTE_FPK"

echo "==> verifying on the NAS"
ssh "${ssh_opts[@]}" -o ProxyCommand="$proxy" "$NAS_SSH" \
    "grep -E '^version' /var/apps/magpie/manifest; pgrep -af 'bin/amd64/magpie' | head -2"

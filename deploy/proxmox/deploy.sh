#!/usr/bin/env bash
# Repeatable one-command deploy of mill to Proxmox LXC (CT 122) via PVE pct push/exec.
# Builds web assets + Linux amd64 binary, installs & restarts mill.service, and verifies the live URL.
set -euo pipefail

REPO_ROOT="$(cd "$(dirname "$0")/../.." && pwd)"
cd "$REPO_ROOT"

PVE_HOST="${MILL_PVE_HOST:-root@100.102.47.7}"
CT_ID="${MILL_CT_ID:-122}"
SSH_KEY="${MILL_SSH_KEY:-$HOME/.ssh/id_proxmox}"
LIVE_URL="${MILL_LIVE_URL:-https://mill.xantu-barb.ts.net}"
REMOTE_DIR="/tmp/mill-deploy"
BIN_PATH="build/mill-linux-amd64"
SSH_OPTS=(-o BatchMode=yes -o StrictHostKeyChecking=accept-new -i "$SSH_KEY")

echo "==> Building embedded Web UI"
npm --prefix web run build

echo "==> Cross-compiling Linux amd64 binary"
mkdir -p build
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -o "$BIN_PATH" ./cmd/mill

echo "==> Uploading binary and install files to PVE (${PVE_HOST}) for CT ${CT_ID}"
ssh "${SSH_OPTS[@]}" "$PVE_HOST" "rm -rf '$REMOTE_DIR' && mkdir -p '$REMOTE_DIR'"
scp "${SSH_OPTS[@]}" "$BIN_PATH" deploy/proxmox/install.sh deploy/proxmox/mill.service deploy/proxmox/mill.env.example "${PVE_HOST}:${REMOTE_DIR}/"

echo "==> Pushing into CT ${CT_ID}, installing, and restarting mill.service"
ssh "${SSH_OPTS[@]}" "$PVE_HOST" "
  set -euo pipefail
  pct exec ${CT_ID} -- rm -rf '${REMOTE_DIR}'
  pct exec ${CT_ID} -- mkdir -p '${REMOTE_DIR}'
  for f in mill-linux-amd64 install.sh mill.service mill.env.example; do
    pct push ${CT_ID} '${REMOTE_DIR}/'\"\$f\" '${REMOTE_DIR}/'\"\$f\"
  done
  pct exec ${CT_ID} -- bash '${REMOTE_DIR}/install.sh' '${REMOTE_DIR}/mill-linux-amd64'
  pct exec ${CT_ID} -- rm -rf '${REMOTE_DIR}'
  rm -rf '${REMOTE_DIR}'
"

echo "==> Verifying live endpoints at ${LIVE_URL}"
for path in "/" "/assets/app.js" "/assets/app.css"; do
  code=$(curl -sS -o /dev/null -w "%{http_code}" "${LIVE_URL}${path}")
  if [ "$code" != "200" ]; then
    echo "FAIL: ${LIVE_URL}${path} returned HTTP ${code}" >&2
    exit 1
  fi
  echo "OK ${code} ${LIVE_URL}${path}"
done

TOKEN=$(ssh "${SSH_OPTS[@]}" "$PVE_HOST" "pct exec ${CT_ID} -- grep '^MILL_API_TOKEN=' /etc/mill/mill.env | cut -d= -f2-")
curl -fsS -H "Authorization: Bearer ${TOKEN}" "${LIVE_URL}/stats" >/dev/null
echo "OK 200 ${LIVE_URL}/stats"
echo "==> Deploy verified"

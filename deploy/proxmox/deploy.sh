#!/usr/bin/env bash
# Repeatable one-command deploy of mill to Proxmox LXC (CT 122).
# Builds web assets + Linux amd64 binary, installs & restarts mill.service, and verifies the live URL.
set -euo pipefail

REPO_ROOT="$(cd "$(dirname "$0")/../.." && pwd)"
cd "$REPO_ROOT"

DEPLOY_HOST="${MILL_DEPLOY_HOST:-root@192.168.0.122}"
LIVE_URL="${MILL_LIVE_URL:-https://mill.xantu-barb.ts.net}"
REMOTE_DIR="/tmp/mill-deploy"
BIN_PATH="build/mill-linux-amd64"

echo "==> Building embedded Web UI"
npm --prefix web run build

echo "==> Cross-compiling Linux amd64 binary"
mkdir -p build
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -o "$BIN_PATH" ./cmd/mill

echo "==> Uploading binary and install files to ${DEPLOY_HOST}"
ssh "$DEPLOY_HOST" "rm -rf '$REMOTE_DIR' && mkdir -p '$REMOTE_DIR'"
scp "$BIN_PATH" deploy/proxmox/install.sh deploy/proxmox/mill.service deploy/proxmox/mill.env.example "${DEPLOY_HOST}:${REMOTE_DIR}/"

echo "==> Installing and restarting mill.service on ${DEPLOY_HOST}"
ssh "$DEPLOY_HOST" "bash '${REMOTE_DIR}/install.sh' '${REMOTE_DIR}/mill-linux-amd64' && rm -rf '${REMOTE_DIR}'"

echo "==> Verifying live endpoints at ${LIVE_URL}"
for path in "/" "/assets/app.js" "/assets/app.css"; do
  code=$(curl -sS -o /dev/null -w "%{http_code}" "${LIVE_URL}${path}")
  if [ "$code" != "200" ]; then
    echo "FAIL: ${LIVE_URL}${path} returned HTTP ${code}" >&2
    exit 1
  fi
  echo "OK ${code} ${LIVE_URL}${path}"
done

TOKEN=$(ssh "$DEPLOY_HOST" "grep '^MILL_API_TOKEN=' /etc/mill/mill.env | cut -d= -f2-")
curl -fsS -H "Authorization: Bearer ${TOKEN}" "${LIVE_URL}/stats" >/dev/null
echo "OK 200 ${LIVE_URL}/stats"
echo "==> Deploy verified"

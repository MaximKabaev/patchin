#!/bin/bash
# Installs or updates the relay on this machine.
#   deploy/deploy.sh          server and operator tool from this checkout
#   deploy/deploy.sh v0.1.0   also the Mac and Windows apps from that release
set -euo pipefail
cd "$(dirname "$0")/.."
release=${1:-}

go build -trimpath -ldflags "-s -w" -o dist/ ./cmd/patchin-server ./cmd/patchin
sudo install -m 755 dist/patchin-server dist/patchin /usr/local/bin/
id patchin >/dev/null 2>&1 || sudo useradd --system --no-create-home --shell /usr/sbin/nologin patchin
sudo test -f /etc/patchin/patchin.env || { echo "create /etc/patchin/patchin.env first, see README" >&2; exit 1; }
sudo install -m 644 deploy/patchin.service /etc/systemd/system/patchin.service
sudo systemctl daemon-reload
sudo systemctl enable --quiet patchin
sudo systemctl restart patchin

if [ -n "$release" ]; then
  tmp=$(mktemp -d); trap 'rm -rf "$tmp"' EXIT
  gh release download "$release" --repo MaximKabaev/patchin --dir "$tmp"
  (cd "$tmp" && sha256sum -c SHA256SUMS)
  sudo install -d -m 700 -o patchin -g patchin /var/lib/patchin/dl
  sudo install -m 600 -o patchin -g patchin "$tmp"/{PatchIn-mac.zip,PatchIn-windows.exe,meta.json} /var/lib/patchin/dl/
fi
sleep 1
systemctl is-active patchin

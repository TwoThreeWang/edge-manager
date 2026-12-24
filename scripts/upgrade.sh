#!/usr/bin/env bash
# Incremental code upgrade. Skips apt, firewall, bouncer and WireGuard changes.
# Use install.sh only when host packages, firewall ports or systemd units change.
set -Eeuo pipefail
[[ $EUID = 0 ]] || { echo 'Please run with sudo.'; exit 1; }
role=${1:-}
[[ $role = server || $role = node ]] || { echo 'Usage: sudo ./scripts/upgrade.sh server|node'; exit 1; }
root=/opt/edge-manager
[[ -f $root/role && $(cat "$root/role") = "$role" ]] || { echo "Host role mismatch under $root/role."; exit 1; }
[[ -f $root/.env && -f $root/compose.yml ]] || { echo 'Run install.sh once before using upgrade.sh.'; exit 1; }
repo=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)

export DOCKER_BUILDKIT=1
docker build -t edge-manager:local "$repo"

# Extract the host helper binary; only replace and restart systemd when bytes changed.
cid=$(docker create edge-manager:local)
tmp_dir=$(mktemp -d)
trap 'docker rm "$cid" >/dev/null 2>&1 || true; rm -rf "$tmp_dir"' EXIT
docker cp "$cid:/usr/local/bin/edge-manager" "$tmp_dir/edge-manager"
if [[ ! -f /usr/local/bin/edge-manager ]] || ! cmp -s "$tmp_dir/edge-manager" /usr/local/bin/edge-manager; then
  install -m 755 "$tmp_dir/edge-manager" /usr/local/bin/edge-manager
  systemctl restart edge-manager-host
fi

cp "$repo/deploy/$role.compose.yml" "$root/compose.yml"
cd "$root"
# On a node, clear the local applied-revision marker while stopped so Render runs
# on startup. Unchanged listeners are not restarted thanks to serversChanged.
if [[ $role = node ]]; then
  docker compose stop manager
  rm -f data/node-applied.json
fi
docker compose up -d
echo "Incremental $role upgrade complete."

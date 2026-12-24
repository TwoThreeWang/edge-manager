#!/usr/bin/env bash
set -Eeuo pipefail
umask 077

[[ $EUID = 0 ]] || { echo 'Please run with sudo.'; exit 1; }
root=/opt/edge-manager
[[ -f $root/.env && -f $root/compose.yml && -f $root/role ]] || { echo 'Edge Manager installation not found.'; exit 1; }
role=$(cat "$root/role")
[[ $role = server || $role = node ]] || { echo 'Unknown Edge Manager role.'; exit 1; }
# Generate a high-entropy password without putting it in the shell history or
# printing it in the deployment logs. Preserve all unrelated .env settings.
python3 - "$root/.env" <<'PY'
import os, secrets, sys, tempfile
path = sys.argv[1]
with open(path) as f:
    lines = f.read().splitlines()
lines = [line for line in lines if not line.startswith("EDGE_PASSWORD=")]
lines.insert(0, "EDGE_PASSWORD=" + secrets.token_hex(18))
fd, tmp = tempfile.mkstemp(prefix=".edge-env-", dir=os.path.dirname(path))
try:
    with os.fdopen(fd, "w") as f:
        f.write("\n".join(lines) + "\n")
        f.flush()
        os.fsync(f.fileno())
    os.replace(tmp, path)
finally:
    if os.path.exists(tmp):
        os.unlink(tmp)
PY
cd "$root"
unset EDGE_PASSWORD
docker compose --env-file "$root/.env" up -d --force-recreate manager
echo 'Password rotated. All previous sessions are invalidated when the manager restarts.'
echo 'Read the new password with: sudo grep "^EDGE_PASSWORD=" /opt/edge-manager/.env'

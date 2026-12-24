#!/usr/bin/env bash
set -Eeuo pipefail
umask 077
usage() { echo 'Usage: sudo ./scripts/install.sh server PUBLIC_HOST:WG_PORT [WG_ADDRESS] | node /secure/path/node-join.json'; }
[[ $EUID = 0 ]] || { echo 'Please run with sudo.'; exit 1; }
role=${1:-}; arg=${2:-}; [[ $role = server || $role = node ]] && [[ -n $arg ]] || { usage; exit 1; }
source /etc/os-release
[[ $ID = debian ]] || { echo 'This installer currently targets Debian.'; exit 1; }
repo=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
root=/opt/edge-manager
if [[ -f $root/role ]] && [[ $(cat "$root/role") != "$role" ]]; then echo 'The host already has a different Edge Manager role.'; exit 1; fi
mkdir -p "$root/data" /run/edge-manager /etc/wireguard
printf '%s\n' "$role" > "$root/role"
apt-get update
apt-get install -y ca-certificates curl python3 wireguard-tools iproute2 iptables openssl
if ! command -v docker >/dev/null || ! docker compose version >/dev/null 2>&1; then
  if apt-cache show docker-compose-v2 >/dev/null 2>&1; then apt-get install -y docker.io docker-compose-v2
  else
    install -m 0755 -d /etc/apt/keyrings
    curl -fsSL https://download.docker.com/linux/debian/gpg -o /etc/apt/keyrings/docker.asc
    chmod a+r /etc/apt/keyrings/docker.asc
    printf 'Types: deb\nURIs: https://download.docker.com/linux/debian\nSuites: %s\nComponents: stable\nArchitectures: %s\nSigned-By: /etc/apt/keyrings/docker.asc\n' "$VERSION_CODENAME" "$(dpkg --print-architecture)" > /etc/apt/sources.list.d/docker-edge-manager.sources
    apt-get update
    if command -v docker >/dev/null; then apt-get install -y docker-compose-plugin; else apt-get install -y docker-ce docker-ce-cli containerd.io docker-compose-plugin; fi
  fi
fi
systemctl enable --now docker
# Install firewalld only after preserving all currently configured sshd ports.
if ! command -v firewall-cmd >/dev/null; then
  systemctl mask --runtime firewalld.service
  if ! apt-get install -y firewalld; then systemctl unmask --runtime firewalld.service; exit 1; fi
  systemctl unmask --runtime firewalld.service
fi
if ! firewall-cmd --state >/dev/null 2>&1; then
  ssh_ports=$(sshd -T 2>/dev/null | awk '$1=="port" {print $2}' || true)
  for p in ${ssh_ports:-22}; do firewall-offline-cmd --zone=public --add-port="$p/tcp"; done
  systemctl enable --now firewalld
fi
if [[ $role = server ]]; then
  endpoint=$arg; wg_address=${3:-10.99.0.1/24}; port=${endpoint##*:}
  [[ $port =~ ^[0-9]+$ && $port -ge 1 && $port -le 65535 ]] || { echo 'Endpoint requires a valid UDP port.'; exit 1; }
  python3 - "$wg_address" <<'PY'
import ipaddress,sys
x=ipaddress.ip_interface(sys.argv[1]); assert x.version==4 and x.network.prefixlen==24 and x.ip.is_private
PY
  if [[ ! -f /etc/wireguard/wg0.conf ]]; then
    # Refuse overlapping network routes on the source for a new interface.
    python3 - "$wg_address" <<'PY'
import ipaddress,json,subprocess,sys
n=ipaddress.ip_interface(sys.argv[1]).network
for x in json.loads(subprocess.check_output(['ip','-j','route','show'])):
 d=x.get('dst','default')
 if d=='default': continue
 try: other=ipaddress.ip_network(d,strict=False)
 except ValueError: continue
 if n.overlaps(other): sys.exit('WireGuard network overlaps existing route: '+d)
PY
    key=$(wg genkey)
    printf '[Interface]\nAddress = %s\nListenPort = %s\nPrivateKey = %s\nMTU = 1420\n' "$wg_address" "$port" "$key" > /etc/wireguard/wg0.conf
    unset key
  fi
  chmod 600 /etc/wireguard/wg0.conf
  systemctl enable --now wg-quick@wg0
  actual_port=$(wg show wg0 listen-port)
  [[ $actual_port = "$port" ]] || { echo 'Endpoint port differs from the active wg0 ListenPort.'; exit 1; }
  wg_ip=$(ip -4 -o addr show dev wg0 | awk 'NR==1 {sub(/\/.*/,"",$4);print $4}')
  wg_address=$(ip -4 -o addr show dev wg0 | awk 'NR==1 {print $4}')
  [[ -n $wg_ip ]] || { echo 'wg0 has no IPv4 address.'; exit 1; }
  firewall-cmd --permanent --zone=public --add-port="$port/udp"
  if [[ $(firewall-cmd --get-zone-of-interface=wg0 2>/dev/null || true) = 'no zone' || -z $(firewall-cmd --get-zone-of-interface=wg0 2>/dev/null || true) ]]; then
    firewall-cmd --permanent --get-zones | grep -qw edge-wg || firewall-cmd --permanent --new-zone=edge-wg
    firewall-cmd --permanent --zone=edge-wg --change-interface=wg0
    wg_zone=edge-wg
  else wg_zone=$(firewall-cmd --get-zone-of-interface=wg0); fi
  firewall-cmd --permanent --zone="$wg_zone" --add-port=18788/tcp
  firewall-cmd --reload
  iptables -S DOCKER-USER >/dev/null || { echo 'Docker iptables DOCKER-USER chain is required for direct container routing.'; exit 1; }
  if [[ $(sysctl -n net.ipv4.ip_forward) != 1 ]]; then printf 'net.ipv4.ip_forward=1\n' > /etc/sysctl.d/92-edge-manager.conf; sysctl -p /etc/sysctl.d/92-edge-manager.conf; fi
  public_key=$(wg show wg0 public-key)
  if [[ ! -f $root/data/state.json ]]; then
    python3 - "$root/data/state.json" "$endpoint" "$wg_address" "$public_key" "$wg_ip" <<'PY'
import json,sys
path,endpoint,address,key,ip=sys.argv[1:]
with open(path,'w') as f: json.dump({'settings':{'endpoint':endpoint,'wg_address':address,'public_key':key,'interface':'wg0','sync_url':f'http://{ip}:18788','timezone':'Asia/Shanghai'},'accounts':[],'sites':[],'nodes':[],'events':[]},f)
PY
  fi
else
  [[ -f $arg ]] || { echo 'Missing join JSON.'; exit 1; }
  if [[ -f /etc/wireguard/wg0.conf ]] && ! grep -q '^# edge-manager node$' /etc/wireguard/wg0.conf; then
    echo 'Existing unmanaged wg0 config found. Use a fresh node for initial installation.'; exit 1
  fi
  # Validate the new package before replacing the installed enrollment. A fresh
  # package for the same unconnected node can replace its previous WireGuard key.
  reconfigure=$(python3 - "$arg" "$root/join.json" /etc/wireguard/wg0.conf <<'PYJOIN'
import json,sys,os,base64,ipaddress,re
source,previous,config=sys.argv[1:]
j=json.load(open(source)); ip=ipaddress.ip_address(j['ip']); server=ipaddress.ip_address(j['server_ip'])
assert ip.version==4 and ip.is_private and server.version==4 and server.is_private
assert re.fullmatch(r'[A-Za-z0-9.-]+:[0-9]{1,5}',j['endpoint'])
assert j['id'] and j['token'] and j['server_url']
assert len(base64.b64decode(j['server_key'],validate=True))==32
if os.path.exists(config):
 if not os.path.exists(previous):
  if j.get('private_key') and 'PrivateKey = '+j['private_key'] in open(config).read().splitlines():
   print('no');sys.exit(0)
  sys.exit('Existing managed interface has no enrollment file; inspect it before rejoining.')
 old=json.load(open(previous))
 if j['id']!=old['id']: sys.exit('Existing managed node has a different identity. Use a fresh node.')
 if j['token']==old['token']:
  print('no');sys.exit(0)
for key in ('private_key','psk'): assert len(base64.b64decode(j[key],validate=True))==32
next_file=config+'.edge-next'
fd=os.open(next_file,os.O_WRONLY|os.O_CREAT|os.O_TRUNC,0o600)
with os.fdopen(fd,'w') as f: f.write(f'# edge-manager node\n[Interface]\nAddress = {ip}/32\nPrivateKey = {j["private_key"]}\nMTU = 1420\n[Peer]\nPublicKey = {j["server_key"]}\nPresharedKey = {j["psk"]}\nEndpoint = {j["endpoint"]}\nAllowedIPs = {server}/32\nPersistentKeepalive = 25\n')
print('yes')
PYJOIN
  )
  wg_ip=$(python3 -c 'import json,sys; print(json.load(open(sys.argv[1]))["ip"])' "$arg")
  if [[ $reconfigure == yes ]]; then
    # Stop while the old config is still present, so wg-quick removes its routes.
    if systemctl is-active --quiet wg-quick@wg0; then systemctl stop wg-quick@wg0; fi
    if [[ -f /etc/wireguard/wg0.conf ]]; then cp /etc/wireguard/wg0.conf /etc/wireguard/wg0.conf.edge-previous; fi
    mv /etc/wireguard/wg0.conf.edge-next /etc/wireguard/wg0.conf
    chmod 600 /etc/wireguard/wg0.conf
    if ! systemctl enable --now wg-quick@wg0; then
      if [[ -f /etc/wireguard/wg0.conf.edge-previous ]]; then mv /etc/wireguard/wg0.conf.edge-previous /etc/wireguard/wg0.conf; systemctl start wg-quick@wg0 || true; else rm -f /etc/wireguard/wg0.conf; fi
      exit 1
    fi
    rm -f /etc/wireguard/wg0.conf.edge-previous
  else
    systemctl enable --now wg-quick@wg0
  fi
  # Persist only non-WireGuard-secret enrollment fields. The original package is
  # never overwritten; a new token can safely be supplied on a later retry.
  python3 - "$arg" "$root/join.json" <<'PYIN'
import json,sys,os
source,path=sys.argv[1:];data=json.load(open(source));data.pop('private_key',None);data.pop('psk',None)
fd=os.open(path+'.tmp',os.O_WRONLY|os.O_CREAT|os.O_TRUNC,0o600)
with os.fdopen(fd,'w') as f: json.dump(data,f)
os.replace(path+'.tmp',path)
PYIN
  firewall-cmd --permanent --zone=public --add-service=http
  firewall-cmd --permanent --zone=public --add-service=https
  firewall-cmd --permanent --get-zones | grep -qw edge-wg || firewall-cmd --permanent --new-zone=edge-wg
  firewall-cmd --permanent --zone=edge-wg --change-interface=wg0
  firewall-cmd --permanent --zone=edge-wg --add-port=18787/tcp
  firewall-cmd --reload
  if ! apt-cache show crowdsec-firewall-bouncer-nftables >/dev/null 2>&1; then
    tmp=$(mktemp); curl -fsSL https://packagecloud.io/install/repositories/crowdsec/crowdsec/script.deb.sh -o "$tmp"; bash "$tmp"; rm -f "$tmp"
  fi
  apt-get install -y crowdsec-firewall-bouncer-nftables
  mkdir -p "$root/pingap_data/conf" "$root/pingap_data/logs" "$root/pingap_data/cache" "$root/crowdsec"
  touch "$root/pingap_data/logs/access.log"
  cat > "$root/crowdsec/acquis.yaml" <<'YAML'
filenames:
  - /var/log/pingap/access.log
labels:
  type: pingap
YAML
  cp "$repo/deploy/pingap-parser.yaml" "$root/crowdsec/pingap-parser.yaml"
fi
# Build the one management image from this checkout, then install its restricted
# host helper binary, so the web containers never access the Docker daemon.
docker build -t edge-manager:local "$repo"
cid=$(docker create edge-manager:local)
trap 'docker rm "$cid" >/dev/null 2>&1 || true' EXIT
docker cp "$cid:/usr/local/bin/edge-manager" /usr/local/bin/edge-manager.new
install -m 755 /usr/local/bin/edge-manager.new /usr/local/bin/edge-manager
rm -f /usr/local/bin/edge-manager.new
install -m 755 "$repo/scripts/reset-password.sh" /usr/local/bin/edge-manager-reset-password
if [[ $role = server ]]; then
  /usr/local/bin/edge-manager -mode init-origin-network
fi
cp "$repo/deploy/$role.compose.yml" "$root/compose.yml"
if [[ ! -f $root/.env ]]; then
  { printf 'EDGE_PASSWORD=%s\nWG_IP=%s\n' "$(openssl rand -hex 18)" "$wg_ip"; printf 'BOUNCER_KEY=%s\n' "$(openssl rand -hex 32)"; } > "$root/.env"
fi
chmod 600 "$root/.env"; source "$root/.env"
cat > /etc/systemd/system/edge-manager-host.service <<UNIT
[Unit]
Description=Edge Manager local host helper
After=docker.service wg-quick@wg0.service firewalld.service
Requires=docker.service
[Service]
ExecStart=/usr/local/bin/edge-manager -mode host -data $root
Restart=on-failure
RuntimeDirectory=edge-manager
RuntimeDirectoryMode=0750
Environment=EDGE_HOST_ROLE=$role
[Install]
WantedBy=multi-user.target
UNIT
systemctl daemon-reload
systemctl enable edge-manager-host; systemctl restart edge-manager-host
cd "$root"
if [[ $role = node ]]; then
  # Separate persistent bouncer credentials and loopback LAPI.
  mkdir -p /etc/crowdsec/bouncers
  cat > /etc/crowdsec/bouncers/crowdsec-firewall-bouncer.yaml <<YAML
mode: nftables
update_frequency: 10s
log_mode: file
log_dir: /var/log/
log_level: info
api_url: http://127.0.0.1:18080/
api_key: $BOUNCER_KEY
disable_ipv6: false
deny_action: DROP
supported_decisions_types: [ban]
nftables:
  ipv4:
    enabled: true
    set-only: false
    table: crowdsec
    chain: crowdsec-chain
    priority: -10
  ipv6:
    enabled: true
    set-only: false
    table: crowdsec6
    chain: crowdsec6-chain
    priority: -10
nftables_hooks: [input]
YAML
  chmod 600 /etc/crowdsec/bouncers/crowdsec-firewall-bouncer.yaml
  if [[ $reconfigure == yes ]]; then
    docker compose up -d crowdsec
    docker compose up -d --force-recreate manager
  else
    docker compose up -d manager crowdsec
  fi
  # LAPI responds before BOUNCER_KEY_firewall registration finishes; wait for the row.
  for attempt in $(seq 1 45); do
    if docker compose exec -T crowdsec cscli bouncers list 2>/dev/null | grep -Eq '^firewall[[:space:]]'; then break; fi
    sleep 2
  done
  docker compose exec -T crowdsec cscli bouncers list
  systemctl enable crowdsec-firewall-bouncer
  systemctl restart crowdsec-firewall-bouncer || { journalctl -u crowdsec-firewall-bouncer -n 30 --no-pager || true; exit 1; }
else
  docker compose up -d manager
fi
echo 'Edge Manager installed. Read the admin password from /opt/edge-manager/.env (root only).'
if [[ $role = server ]]; then echo 'Panel: SSH-forward local 8787 to source 127.0.0.1:18787. Open the cloud firewall UDP port if applicable.'; else echo "Panel: http://$wg_ip:18787 via the WireGuard network."; fi

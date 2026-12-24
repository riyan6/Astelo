#!/usr/bin/env bash
# Real OpenRC + locally built Linux binaries. Build the disposable OS before cutting network access.
set -euo pipefail
if [[ ${1:-} != guest ]]; then
  image=$(docker build -q - <<'IMAGE'
FROM alpine:3.23
RUN apk add --no-cache openrc bash ca-certificates curl jq tar gzip coreutils iproute2-minimal iproute2-ss flock setpriv su-exec openssl python3 && \
    printf 'rc_sys="docker"\nrc_cgroup_mode="none"\nrc_logger="NO"\n' >>/etc/rc.conf
IMAGE
)
  for port in 10001 443; do
    docker run --rm --init --network none --cap-add SYS_PTRACE \
      -v "${RUNNER_TEMP:?}/beta9/astelo-agent:/beta9-agent:ro" -v "$RUNNER_TEMP/beta12/astelo-agent:/beta12-agent:ro" -v "$RUNNER_TEMP/beta13/astelo-agent:/beta13-agent:ro" \
      -v "$RUNNER_TEMP/beta14/astelo-agent:/beta14-agent:ro" \
      -v "$RUNNER_TEMP/beta15/astelo-agent:/beta15-agent:ro" \
      -v "$RUNNER_TEMP/beta16/astelo-agent:/beta16-agent:ro" \
      -v "$RUNNER_TEMP/beta17/astelo-agent:/beta17-agent:ro" \
      -v "$RUNNER_TEMP/beta18/astelo-agent:/beta18-agent:ro" -v "$RUNNER_TEMP/beta19/astelo-agent:/beta19-agent:ro" \
      -v "$PWD/release:/release:ro" -v "$PWD/scripts/test-openrc.sh:/test:ro" "$image" bash /test guest "$port"
  done
  exit 0
fi
[[ $EUID == 0 && -f /etc/alpine-release && ( -f /.dockerenv || -f /run/astelo-test-initramfs ) &&
   ! -e /opt/astelo && ! -e /etc/astelo-agent && ! -e /etc/astelo ]]
port=$2
umask 077
mkdir -p /run/openrc
echo default > /run/openrc/softlevel
openrc default
cd /root
tar xzf /release/astelo-*-linux-amd64.tar.gz
cd astelo-*-linux-amd64
export PATH="/root/bin:$PATH"
mkdir -p /root/bin
# Only the release download is redirected to the local candidate. All enrollment and sync are real TLS.
cat > /root/bin/curl <<'SH'
#!/bin/bash
set -eu
for arg in "$@"; do
  if [[ $arg == https://github.com/riyan6/Astelo/releases/download/* ]]; then
    cp "/release/${arg##*/}" "${!#}"
    exit
  fi
done
exec /usr/bin/curl "$@"
SH
chmod +x /root/bin/curl
echo '127.0.0.1 entry.example' >> /etc/hosts
openssl req -x509 -newkey ec -pkeyopt ec_paramgen_curve:prime256v1 -nodes -days 1 -subj /CN=localhost \
  -addext subjectAltName=IP:127.0.0.1 -keyout /root/local.key -out /root/local.crt 2>/dev/null
cat /root/local.crt >> /etc/ssl/certs/ca-certificates.crt
key=$(./astelo-server keygen /root/approval.key)
jq --arg k "$key" '.publicKey=$k | .database="/root/ci.db" | .publicOrigin="https://127.0.0.1:18443" |
   .staticDir="dist" | .measurementEnabled=false' deploy/examples/server.json > ci.json
openssl rand -hex 16 > /root/password
./astelo-server --config ci.json admin init admin@example.com --password-stdin < /root/password
CREDENTIALS_DIRECTORY=/root ./astelo-server --config ci.json serve &
python3 - <<'PROXY' &
import http.client, http.server, ssl
class Proxy(http.server.BaseHTTPRequestHandler):
    def forward(self):
        c = http.client.HTTPConnection('127.0.0.1', 8080)
        c.request(self.command, self.path, self.rfile.read(int(self.headers.get('Content-Length',0))), dict(self.headers))
        r = c.getresponse()
        payload = r.read()
        self.send_response(r.status)
        self.send_header("Content-Length",str(len(payload)))
        self.end_headers()
        self.wfile.write(payload)
    def log_message(self, *_):
        pass
    do_POST = do_GET = forward
ctx = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER)
ctx.load_cert_chain('/root/local.crt','/root/local.key')
srv = http.server.HTTPServer(('127.0.0.1',18443),Proxy)
srv.socket = ctx.wrap_socket(srv.socket,server_side=True)
srv.serve_forever()
PROXY
curl -fsS --retry 8 --retry-connrefused --retry-delay 1 https://127.0.0.1:18443/readyz >/dev/null
# The short command's fallback tools work without GNU curl/coreutils applets.
busybox wget -qT 90 -O /root/wget-tls-probe https://127.0.0.1:18443/readyz
awk '$2=="agent-setup.sh" {print $1 "  /release/agent-setup.sh"}' /release/SHA256SUMS | busybox sha256sum -c -
python3 - "$port" <<'PANEL'
import hashlib, http.client, json, re, sys
from pathlib import Path
conn=http.client.HTTPConnection("127.0.0.1",8080,timeout=30)
origin="https://127.0.0.1:18443"
headers={"Content-Type":"application/json","Origin":origin}
def req(path,body=None):
    conn.request("POST" if body else "GET","/api/v1/"+path,json.dumps(body) if body else None,headers)
    r=conn.getresponse()
    assert r.status in (200,202), (path,r.status)
    if path=="auth/login":
        headers["Cookie"]=r.getheader("Set-Cookie").split(";",1)[0]
    return json.load(r)
headers["X-CSRF-Token"]=req("auth/login",dict(email="admin@example.com",password=Path("/root/password").read_text().strip()))["csrfToken"]
def write(path,b):
    headers["If-Match"]='"%s"'%req("network")["revision"]
    headers["Idempotency-Key"]="ci-openrc-"+path.split('/')[0]+"-"+b.get("id","cmd")
    return req(path,b)
line=dict(id="L1",name="Alpine",type="VLESS",host="entry.example",region="日本")
if int(sys.argv[1])==443:
    line.update(entryHost="entry.example",entryPort=443,listenPort=443,
                additionalMappings=[dict(entryHost="entry.example",entryPort=28443,listenPort=8443,type="Vless")])
write("lines",line)
write("exits",dict(id="X1",name="Exit",ipType="VLESS",host="exit.example",port=443,protocol="TCP",compatGroup="a",region="日本"))
profile=write("profiles",dict(exitId="X1",host="exit.example",port=443,protocol="Shadowsocks",method="aes-256-gcm",password="fixture"))["ids"][0]
write("rules",dict(id="R1",lineId="L1",exitId="X1",port=int(sys.argv[1]),enabled=True,profileId=profile,profileIds=[profile]))
if int(sys.argv[1])==443:
    write("rules",dict(id="R2",lineId="L1",exitId="X1",port=8443,enabled=True,profileId=profile,profileIds=[profile]))
cmd=write("lines/L1/enrollment",{"action":""})["command"]
ticket=re.search(r"'([A-Za-z0-9_-]{43})'",cmd).group(1)
sha=hashlib.sha256(Path("/release/agent-setup.sh").read_bytes()).hexdigest()
expected=r"""(set -eu; f=$(mktemp); trap 'rm -f "$f"' 0; u=https://github.com/riyan6/Astelo/releases/download/TAG/agent-setup.sh; if command -v curl >/dev/null; then curl -q -fsSL --proto =https --proto-redir =https --max-time 90 "$u" -o "$f"; else wget -qT 90 -O "$f" "$u"; fi; printf '%s  %s\n' 'SHA' "$f" | sha256sum -c -; printf '%s\n' 'TICKET' | sh "$f" join 'https://127.0.0.1:18443')"""
assert cmd==expected.replace("TAG",Path("VERSION").read_text().strip()).replace("SHA",sha).replace("TICKET",ticket)
assert len(cmd) <= 500
Path("/root/join.sh").write_text(cmd+"\n")
PANEL
trap 'echo "OpenRC smoke failed at line $LINENO" >&2; rc-service astelo-agent status || :; tail -n 6 /run/astelo-agent/current.log 2>/dev/null || :' ERR
# An unconfirmed Alpine dependency prompt must not install packages or redeem the ticket.
cat > /root/bin/apk <<'SH'
#!/bin/sh
case "$1" in
  info) exit 1 ;;
  add) touch /root/unexpected-apk-add; exit 1 ;;
esac
exit 1
SH
chmod +x /root/bin/apk
if sh /root/join.sh </dev/null >/root/refused 2>&1; then exit 1; fi
[[ ! -e /root/unexpected-apk-add && ! -e /etc/astelo-agent ]]
grep -q 'apk add' /root/refused
unlink /root/bin/apk
sh /root/join.sh
cfg=/etc/astelo-agent/config.json
identity=$(jq -er '.lineUid,.bindingId' "$cfg" | sha256sum | cut -c1-64)
sha256sum "$cfg" /etc/astelo-agent/agent.token > /root/unchanged
check() {
  local agent_pid mask=0000000000000000
  if ((port<1024)); then mask=0000000000000400; fi
  rc-service astelo-agent status
  [[ -L /etc/runlevels/default/astelo-agent ]]
  agent_pid=$(< /run/astelo-agent/agent.pid)
  [[ $(awk '/^Uid:/{print $3}' "/proc/$agent_pid/status") == "$(id -u astelo-agent)" &&
     $(id -u astelo-agent) != 0 && $(awk '/^CapEff:/{print $2}' "/proc/$agent_pid/status") == "$mask" &&
     $(awk '/^NoNewPrivs:/{print $2}' "/proc/$agent_pid/status") == 1 ]]
  ss -H -ltnp "sport = :$port" | grep -F "pid=$agent_pid," >/dev/null
  if ((port==443)); then
    jq -e '.allowedPorts==[[443,443],[8443,8443]]' "$cfg" >/dev/null
    ss -H -ltnp 'sport = :8443' | grep -F "pid=$agent_pid," >/dev/null
    test -z "$(ss -H -ltn 'sport = :28443')"
  fi
  sha256sum -c /root/unchanged
  grep -q 'initial sync ready$' /run/astelo-agent/current.log
}
check
# Run the published predecessor on this binding, then upgrade it without replacing identity.
if [[ -f /.dockerenv || -f /beta9-agent ]]; then
  test -f /beta9-agent
  rc-service astelo-agent stop
  install -m 0755 /beta9-agent /opt/astelo/astelo-agent
  test "$(/opt/astelo/astelo-agent --version)" = v0.1.0-beta.9
  rc-service astelo-agent start
  for i in {1..30}; do
    if ss -H -ltn "sport = :$port" | grep -q . && grep -q 'initial sync ready$' /run/astelo-agent/current.log; then break; fi
    sleep 1
  done
  check
  bash /release/upgrade-agent.sh
  test "$(/opt/astelo/astelo-agent --version)" = "$(cat VERSION)"
  check
  echo "Verified beta.9 OpenRC Agent upgrade on port $port"
fi
for v in 12 13 14 15 16 17 18 19; do
  if [[ $v == 18 || $v == 19 ]] && [[ -f /.dockerenv ]]; then test -f /beta$v-agent; fi
  [[ -f /beta$v-agent ]] || continue
  rc-service astelo-agent stop
  install -m 0755 "/beta$v-agent" /opt/astelo/astelo-agent
  test "$(/opt/astelo/astelo-agent --version)" = v0.1.0-beta."$v"
  rc-service astelo-agent start
  for i in {1..30}; do
    if ss -H -ltn "sport = :$port" | grep -q . && grep -q 'initial sync ready$' /run/astelo-agent/current.log; then break; fi
    sleep 1
  done
  check
  if [[ $v == 18 ]]; then bash /release/upgrade-agent.sh; else sh /release/agent-setup.sh redeploy "$identity"; fi
  test "$(/opt/astelo/astelo-agent --version)" = "$(cat VERSION)"
  check
  echo "Verified beta.$v OpenRC Agent upgrade/repair on port $port"
done
old=$(< /run/astelo-agent/agent.pid)
bash /release/upgrade-agent.sh
[[ $(< /run/astelo-agent/agent.pid) == "$old" ]]
if bash /release/upgrade-agent.sh uninstall "$(printf '%064d' 0)"; then exit 1; fi
# Stop and replay the default runlevel; OpenRC itself must activate the registered service.
rc-service astelo-agent stop
openrc default
for i in {1..30}; do
  if [[ -f /run/astelo-agent/agent.pid && $(< /run/astelo-agent/agent.pid) != "$old" ]] &&
     grep -q 'initial sync ready$' /run/astelo-agent/current.log; then break; fi
  sleep 1
done
[[ $(< /run/astelo-agent/agent.pid) != "$old" ]]
check
maintain() { sh /release/agent-setup.sh "$1" "$identity"; }
maintain redeploy
check
maintain uninstall
[[ ! -e /opt/astelo/astelo-agent && ! -e /etc/init.d/astelo-agent &&
   ! -L /etc/runlevels/default/astelo-agent && -s /var/lib/astelo-agent/state.json &&
   -z $(ss -H -ltn "sport = :$port") ]]
sha256sum -c /root/unchanged
maintain uninstall
maintain redeploy
check
maintain uninstall
curl -fsS https://127.0.0.1:18443/readyz >/dev/null
echo "Alpine OpenRC verified on port $port"

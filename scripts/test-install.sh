#!/usr/bin/env bash
# Only on a fresh GitHub-hosted VM. Use the just-built assets before publishing.
set -euo pipefail
[[ ${1:-} == github-runner && $EUID == 0 && ! -e /opt/astelo && ! -e /etc/astelo ]] || exit 1
umask 077
export packages="$PWD/release"
curl() {
  if [[ $* == *github.com/riyan6/Astelo/releases/download/* ]]; then
    local dst=${!#}
    cp "$packages/${dst##*/}" "$dst"
  else
    command curl "$@"
  fi
}
export -f curl
origin=https://127.0.0.1:18443
printf '1\n%s\nadmin@example.com\nn\n' "$origin" | bash install.sh
systemctl is-active astelo-server
test "$(stat -c %a /root/astelo-secrets/admin-password)" = 600
if bash install.sh server --yes --domain example.com --email admin@example.com; then exit 1; fi

# Log in with generated credentials and add an empty line using the real API.
python3 - <<'PY'
import http.client, pathlib, json
conn = http.client.HTTPConnection("127.0.0.1", 8080)
headers = {"Content-Type":"application/json","Origin":"https://127.0.0.1:18443"}
password = pathlib.Path("/root/astelo-secrets/admin-password").read_text().strip()
conn.request("POST","/api/v1/auth/login",json.dumps({"email":"admin@example.com","password":password}),headers)
res = conn.getresponse()
assert res.status == 200, res.status
headers["Cookie"] = res.getheader("Set-Cookie").split(";")[0]
headers["X-CSRF-Token"] = json.load(res)["csrfToken"]
headers["Idempotency-Key"] = "ci"
headers["If-Match"] = '"0"'
conn.request("POST","/api/v1/lines",json.dumps({"id":"L1","name":"Test","region":"日本","host":"entry.example"}),headers)
res = conn.getresponse()
assert res.status == 200, res.read()
PY
bash install.sh issue L1
bundle=/root/astelo-secrets/L1.binding.json
test "$(stat -c %a "$bundle")" = 600

# Local TLS proxy with an ephemeral certificate trusted by this test Agent only.
openssl req -x509 -newkey rsa:2048 -nodes -days 1 -subj /CN=localhost \
  -addext subjectAltName=IP:127.0.0.1 -keyout /root/local.key -out /opt/astelo/local.crt 2>/dev/null
chmod 644 /opt/astelo/local.crt
mkdir -p /etc/systemd/system/astelo-agent.service.d
printf '[Service]\nEnvironment=SSL_CERT_FILE=/opt/astelo/local.crt\n' > /etc/systemd/system/astelo-agent.service.d/test.conf
python3 - <<'PY' &
import http.client, http.server, ssl
class Proxy(http.server.BaseHTTPRequestHandler):
    def do_POST(self):
        c = http.client.HTTPConnection('127.0.0.1', 8080)
        c.request('POST', self.path, self.rfile.read(int(self.headers['Content-Length'])), dict(self.headers))
        r = c.getresponse()
        self.send_response(r.status)
        self.end_headers()
        self.wfile.write(r.read())
ctx = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER)
ctx.load_cert_chain('/opt/astelo/local.crt','/root/local.key')
srv = http.server.HTTPServer(('127.0.0.1',18443),Proxy)
srv.socket = ctx.wrap_socket(srv.socket,server_side=True)
srv.serve_forever()
PY
proxy=$!
trap 'kill "$proxy"' EXIT
bash install.sh agent --yes --bundle "$bundle" --listen-ip 127.0.0.1 --deny-ips 127.0.0.1
systemctl is-active astelo-agent
test "$(stat -c %a /etc/astelo-agent/agent.token)" = 600
jq -e '.Current.revision == 0' /var/lib/astelo-agent/state.json

# Use the actual old binaries and stock units over the shared schema. The test
# line for each upgrade has no Agent, so creating rules never opens a listener.
sha256sum /etc/astelo/server.json /root/astelo-secrets/approval.key /etc/astelo-agent/agent.token > /root/unchanged.sha256
agent_pid=$(systemctl show -p MainPID --value astelo-agent)
exercise() {
  python3 - "$1" "$2" <<'PYTEST'
import http.client, pathlib, json, sys
phase, case = sys.argv[1:]
conn = http.client.HTTPConnection("127.0.0.1", 8080, timeout=10)
headers = {"Content-Type":"application/json","Origin":"https://127.0.0.1:18443"}
password = pathlib.Path("/root/astelo-secrets/admin-password").read_text().strip()
conn.request("POST","/api/v1/auth/login",json.dumps({"email":"admin@example.com","password":password}),headers)
res = conn.getresponse()
assert res.status == 200
headers["Cookie"] = res.getheader("Set-Cookie").split(";",1)[0]
headers["X-CSRF-Token"] = json.load(res)["csrfToken"]
def network():
    conn.request("GET", "/api/v1/network", headers=headers)
    response = conn.getresponse()
    assert response.status == 200
    return json.load(response)
def write(path, data):
    rev = network()["revision"]
    h = {**headers, "If-Match": f'"{rev}"', "Idempotency-Key": "ci-" + data["id"]}
    conn.request("POST", "/api/v1/" + path, json.dumps(data), h)
    response = conn.getresponse()
    assert response.status in (200, 202), (response.status, path)
    response.read()
def add_target(target):
    write("exits", {"id":target,"host":target.lower()+".example","region":"日本","name":"test",
                    "port":443,"protocol":"TCP","compatGroup":"test"})
line, old, new = "U"+case, "Old"+case, "New"+case
if phase == "before":
    write("lines", {"id":line,"host":line.lower()+".example","region":"日本","name":"test"})
    add_target(old)
    assert not next(x for x in network()["exits"] if x["id"] == old)["approved"]
else:
    state = network()
    assert "panelApproval" not in state
    assert any(x["id"] == "L1" for x in state["lines"])
    assert all("approved" not in x and "approvalDigest" not in x for x in state["exits"])
    add_target(new)
    for port, target in enumerate((old,new), 10001):
        write("rules", {"id":"R"+target, "lineId":line,"exitId":target, "port":port,
                        "enabled":True,"compatGroup":"test"})
    assert {r["exitId"] for r in network()["rules"] if r["lineId"] == line and r["enabled"]} == {old,new}
PYTEST
}
for fixture in 1 2 3 3signer; do
  v=${fixture:0:1}
  dir=$2/beta$v
  [[ $("$dir/astelo-server" --version) == v0.1.0-beta."$v" ]]
  systemctl stop astelo-server
  # Each independent fixture starts twice within the same systemd rate window.
  systemctl reset-failed astelo-server
  install -m 0755 "$dir/astelo-server" /opt/astelo/astelo-server
  install -m 0644 "$dir/deploy/systemd/astelo-server.service" /etc/systemd/system/
  echo "$fixture fixture" > /opt/astelo/dist/index.html
  if [[ $fixture == 3signer ]]; then
    install -m 0644 "$dir/deploy/systemd/astelo-signer.service" /etc/systemd/system/
    systemctl daemon-reload
    systemctl enable --now astelo-signer
  fi
  systemctl daemon-reload
  systemctl start astelo-server
  curl -fsS --retry 5 --retry-connrefused --retry-delay 1 http://127.0.0.1:8080/readyz
  exercise before "$fixture"
  bash upgrade-server.sh
  sha256sum -c /root/unchanged.sha256
  test "$(systemctl show -p MainPID --value astelo-agent)" = "$agent_pid"
  test ! -e /etc/systemd/system/astelo-signer.service
  test ! -e /run/astelo-signer/approval.sock
  grep -Fxq "$fixture fixture" /opt/astelo/.upgrade.*/backup/dist/index.html
  for backup in /opt/astelo/.upgrade.*/backup; do test -s "$backup/server.db"; done
  exercise after "$fixture"
  echo "Verified beta.$fixture upgrade and immediate use of old and new targets"
done

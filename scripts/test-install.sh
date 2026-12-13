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

# Test a real beta.2 server against the same schema, retaining the line and credentials.
[[ -x ${2:-} && $("$2" --version) == v0.1.0-beta.2 ]]
sha256sum /etc/astelo/server.json /root/astelo-secrets/approval.key /etc/astelo-agent/agent.token > /root/unchanged.sha256
agent_pid=$(systemctl show -p MainPID --value astelo-agent)
systemctl stop astelo-server
install -m 0755 "$2" /opt/astelo/astelo-server
echo "beta2 fixture" > /opt/astelo/dist/index.html
systemctl start astelo-server
curl -fsS --retry 5 --retry-connrefused --retry-delay 1 http://127.0.0.1:8080/readyz
bash upgrade-server.sh --enable-panel-approval
sha256sum -c /root/unchanged.sha256
test "$(systemctl show -p MainPID --value astelo-agent)" = "$agent_pid"
systemctl is-active astelo-signer
test -S /run/astelo-signer/approval.sock
test -s /opt/astelo/.upgrade.*/backup/server.db
test "$(cat /opt/astelo/.upgrade.*/backup/dist/index.html)" = "beta2 fixture"
python3 - <<'PYTEST'
import http.client, pathlib, json
conn = http.client.HTTPConnection("127.0.0.1", 8080)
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
def write(path, data, revision, key):
    h = {**headers, "If-Match": f'"{revision}"', "Idempotency-Key": key}
    conn.request("POST", "/api/v1/" + path, json.dumps(data), h)
    response = conn.getresponse()
    assert response.status in (200, 202), response.status
    response.read()
state = network()
assert state["panelApproval"] is True
assert [line["id"] for line in state["lines"]] == ["L1"]
# No forwarding rule: only confirm the real systemd credential and socket work.
write("exits", {"id":"T1","host":"target.example","region":"test","name":"test",
                "port":443,"protocol":"TCP","compatGroup":"test"},state["revision"],"ci-add")
state = network()
target = state["exits"][0]
assert not target["approved"]
write("exits/T1/approve", {"host":target["host"], "port":target["port"],
                          "endpointRev":target["endpointRev"], "digest":target["approvalDigest"]},
      state["revision"], "ci-approve")
assert network()["exits"][0]["approved"] is True
PYTEST

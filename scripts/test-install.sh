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

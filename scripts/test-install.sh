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

# Local TLS proxy with an ephemeral certificate trusted by this test Agent only.
openssl req -x509 -newkey rsa:2048 -nodes -days 1 -subj /CN=localhost \
  -addext subjectAltName=IP:127.0.0.1 -keyout /root/local.key -out /opt/astelo/local.crt 2>/dev/null
chmod 644 /opt/astelo/local.crt
mkdir -p /etc/systemd/system/astelo-agent.service.d
printf '[Service]\nEnvironment=SSL_CERT_FILE=/opt/astelo/local.crt\n' > /etc/systemd/system/astelo-agent.service.d/test.conf
python3 - <<'PY' &
import http.client, http.server, ssl
class Proxy(http.server.BaseHTTPRequestHandler):
    def forward(self):
        c = http.client.HTTPConnection('127.0.0.1', 8080)
        c.request(self.command, self.path, self.rfile.read(int(self.headers.get('Content-Length',0))), dict(self.headers))
        r = c.getresponse()
        self.send_response(r.status)
        self.end_headers()
        self.wfile.write(r.read())
    do_POST = do_GET = forward
ctx = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER)
ctx.load_cert_chain('/opt/astelo/local.crt','/root/local.key')
srv = http.server.HTTPServer(('127.0.0.1',18443),Proxy)
srv.socket = ctx.wrap_socket(srv.socket,server_side=True)
srv.serve_forever()
PY
proxy=$!
trap 'kill "$proxy"' EXIT
# New installs use schema v2. Each historic version must open a separate v1 DB.
sha256sum /etc/astelo/server.json /root/astelo-secrets/approval.key > /root/unchanged.sha256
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
def write(path, data, method="POST"):
    rev = network()["revision"]
    h = {**headers, "If-Match": f'"{rev}"', "Idempotency-Key": "ci-" + method + "-" + data["id"]}
    conn.request(method, "/api/v1/" + path, json.dumps(data), h)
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
    if case != "4":
        assert not next(x for x in network()["exits"] if x["id"] == old)["approved"]
    else:
        write("rules", {"id":"Existing","lineId":line,"exitId":old,"port":10003,
                        "enabled":True,"compatGroup":"test"})
        write("lines", {"id":"L1","name":"Test","region":"日本","host":"entry.example"})
elif phase == "low":
    write("lines", {"id":"L2","name":"Test","region":"日本","host":"low.example",
                    "entryHost":"external.example","entryPort":34403,"listenPort":981})
    write("rules", {"id":"Low","lineId":"L2","exitId":new,"port":981,
                    "enabled":True,"compatGroup":"test"})
else:
    state = network()
    assert "panelApproval" not in state
    direct = next(x for x in state["lines"] if x["id"] == line)
    assert not direct.get("entryHost") and not direct.get("listenPort")
    if case == "4":
        assert any(r["id"] == "Existing" and r["port"] == 10003 for r in state["rules"])
        write("lines/L1", {"id":"L1","name":"Test","region":"日本","host":"entry.example",
                           "entryHost":"external.example","entryPort":24403,"listenPort":10001}, "PUT")
        write("rules", {"id":"Mapped","lineId":"L1","exitId":old,"port":10001,
                        "enabled":True,"compatGroup":"test"})
    assert all("approved" not in x and "approvalDigest" not in x for x in state["exits"])
    add_target(new)
    for port, target in enumerate((old,new), 10001):
        write("rules", {"id":"R"+target, "lineId":line,"exitId":target, "port":port,
                        "enabled":True,"compatGroup":"test"})
    assert {r["exitId"] for r in network()["rules"] if r["lineId"] == line and r["enabled"]} == {old,new}
PYTEST
}
# Type=simple reports started before exec and privilege dropping have finished.
check_agent() {
  local expected=$1 actual
  for i in {1..10}; do
    agent_pid=$(systemctl show -p MainPID --value astelo-agent)
    if [[ $(readlink "/proc/$agent_pid/exe" || true) == /opt/astelo/astelo-agent ]]; then
      actual=$(awk '/^CapEff:/ {print $2}' "/proc/$agent_pid/status")
      echo "Running Agent pid=$agent_pid CapEff=$actual expected=$expected"
      test "$(awk '/^Uid:/ {print $3}' "/proc/$agent_pid/status")" = "$(id -u astelo-agent)"
      [[ $actual == "$expected" ]]
      return
    fi
    sleep 1
  done
  echo 'Agent did not finish starting' >&2
  exit 1
}
wait_port() {
  for i in {1..35}; do
    if ss -H -ltnp "sport = :$1" | grep -F "127.0.0.1:$1 " | grep -q "pid=$2,"; then return; fi
    sleep 1
  done
  echo "Agent did not listen on $1" >&2
  exit 1
}
install -m 0755 "$2/beta4/astelo-server" /opt/astelo/bootstrap-v1
for fixture in 1 2 3 3signer 4; do
  v=${fixture:0:1}
  dir=$2/beta$v
  [[ $("$dir/astelo-server" --version) == v0.1.0-beta."$v" ]]
  systemctl stop astelo-server
  mkdir "/root/previous-$fixture"
  mv /var/lib/astelo/server.db* "/root/previous-$fixture/"
  runuser -u astelo -- /opt/astelo/bootstrap-v1 migrate
  runuser -u astelo -- /opt/astelo/bootstrap-v1 admin init admin@example.com --password-stdin < /root/astelo-secrets/admin-password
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
  if [[ $fixture == 4 ]]; then
    # Fail once after the offline migration, then verify the old server is ready on v1.
    runuser() {
      command runuser "$@" || return 1
      if [[ ${!#} == migrate ]]; then touch /root/ci-migrated; return 1; fi
    }
    export -f runuser
    if bash upgrade-server.sh; then exit 1; fi
    unset -f runuser
    test -f /root/ci-migrated
    test "$(/opt/astelo/astelo-server --version)" = v0.1.0-beta.4
    curl -fsS http://127.0.0.1:8080/readyz
    bash install.sh issue L1
    bundle=/root/astelo-secrets/L1.binding.json
    test "$(stat -c %a "$bundle")" = 600
    bash install.sh agent --yes --bundle "$bundle" --listen-ip 127.0.0.1 --deny-ips 127.0.0.1
    test ! -e /etc/systemd/system/astelo-agent.service.d/low-port.conf
    test "$(stat -c %a /etc/astelo-agent/agent.token)" = 600
    sha256sum /etc/astelo-agent/agent.token >> /root/unchanged.sha256
    jq -e '.Current.revision == 0' /var/lib/astelo-agent/state.json
    systemctl stop astelo-agent
    install -m 0755 "$dir/astelo-agent" /opt/astelo/astelo-agent
    systemctl start astelo-agent
    check_agent 0000000000000000
    systemctl reset-failed astelo-server
  fi
  bash upgrade-server.sh
  sha256sum -c /root/unchanged.sha256
  test ! -e /etc/systemd/system/astelo-signer.service
  test ! -e /run/astelo-signer/approval.sock
  grep -Fxq "$fixture fixture" /opt/astelo/.upgrade.*/backup/dist/index.html
  for backup in /opt/astelo/.upgrade.*/backup; do test -s "$backup/server.db"; done
  exercise after "$fixture"
  echo "Verified beta.$fixture upgrade and immediate use of old and new targets"
done
# A running beta.4 Agent accepts the new mapping without receiving public metadata.
test "$(systemctl show -p MainPID --value astelo-agent)" = "$agent_pid"
wait_port 10001 "$agent_pid"
test -z "$(ss -H -ltn 'sport = :24403')"
systemctl disable --now astelo-agent
mkdir /root/old-agent
mv /opt/astelo/astelo-agent /root/old-agent/bin
mv /etc/astelo-agent /root/old-agent/etc
mv /var/lib/astelo-agent /root/old-agent/state
mv /etc/systemd/system/astelo-agent.service /root/old-agent/
systemctl daemon-reload
exercise low 4
bash install.sh issue L2
args=(agent --yes --bundle /root/astelo-secrets/L2.binding.json --listen-ip 127.0.0.1 --deny-ips 127.0.0.1)
if bash install.sh "${args[@]}" --ports 981-983; then exit 1; fi
bash install.sh "${args[@]}" --ports 981
check_agent 0000000000000400
wait_port 981 "$agent_pid"
test -z "$(ss -H -ltn 'sport = :34403')"
echo "Verified fresh low port, legacy Agent high port and schema rollback"

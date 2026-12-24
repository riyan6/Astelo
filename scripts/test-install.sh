#!/usr/bin/env bash
# Only on a fresh GitHub-hosted VM. Use the just-built assets before publishing.
set -euo pipefail
[[ ${1:-} == github-runner && $EUID == 0 && ! -e /opt/astelo && ! -e /etc/astelo ]] || exit 1
umask 077
export packages="$PWD/release"
# Both the caller and the POSIX bootstrap must use these local release assets.
export fixture_bin
fixture_bin=$(mktemp -d /root/astelo-fixture-bin.XXXXXXXX)
export fixture_curl=$(command -v curl) fixture_getent=$(command -v getent)
export PATH="$fixture_bin:$PATH"
cat > "$fixture_bin/curl" <<'CURL'
#!/usr/bin/env bash
set -eu
for arg in "$@"; do
  if [[ $arg == https://github.com/riyan6/Astelo/releases/download/* ]]; then
    cp "$packages/${arg##*/}" "${!#}"
    exit
  fi
done
exec "$fixture_curl" "$@"
CURL
chmod +x "$fixture_bin/curl"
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
        payload = r.read()
        self.send_response(r.status)
        self.send_header("Content-Length",str(len(payload)))
        self.end_headers()
        self.wfile.write(payload)
    do_POST = do_GET = forward
ctx = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER)
ctx.load_cert_chain('/opt/astelo/local.crt','/root/local.key')
srv = http.server.HTTPServer(('127.0.0.1',18443),Proxy)
srv.socket = ctx.wrap_socket(srv.socket,server_side=True)
srv.serve_forever()
PY
proxy=$!
trap 'kill "$proxy"' EXIT
# Initialize a separate database for each historical version.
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
    if path == "rules" and (phase in ("after","low","hot") or (phase == "before" and case in ("12","13","14","15","16","17","18","19"))):
        x = next(x for x in network()["exits"] if x["id"] == data["exitId"])
        if not x.get("profiles"):
            write("profiles", dict(exitId=x["id"],host=x["host"],port=x["port"],protocol="Shadowsocks",method="aes-256-gcm",password="fixture"))
            x = next(p for p in network()["exits"] if p["id"] == data["exitId"])
        selected = x["profiles"][0]["id"]
        data.update(profileId=selected, profileIds=[selected])
    rev = network()["revision"]
    h = {**headers, "If-Match": f'"{rev}"', "Idempotency-Key": "ci-" + method + "-" + data.get("id", "profile-" + data.get("exitId", ""))}
    conn.request(method, "/api/v1/" + path, json.dumps(data), h)
    response = conn.getresponse()
    assert response.status in (200, 202), (response.status, path)
    response.read()
def add_target(target):
    write("exits", {"ipType":"VLESS","id":target,"host":target.lower()+".example","region":"日本","name":"test",
                    "port":443,"protocol":"TCP","compatGroup":"test"})
def copy_command(sha, tag, entry):
    return r"""(set -eu; f=$(mktemp); trap 'rm -f "$f"' 0; u=https://github.com/riyan6/Astelo/releases/download/TAG/agent-setup.sh; if command -v curl >/dev/null; then curl -q -fsSL --proto =https --proto-redir =https --max-time 90 "$u" -o "$f"; else wget -qT 90 -O "$f" "$u"; fi; printf '%s  %s\n' 'SHA' "$f" | sha256sum -c -; ENTRY)""".replace("TAG",tag).replace("SHA",sha).replace("ENTRY",entry)
line, old, new = "U"+case, "Old"+case, "New"+case
if phase == "before":
    write("lines", {"type":"VLESS","id":line,"host":line.lower()+".example","region":"日本","name":"test"})
    add_target(old)
    if case not in ("4","5","6","7","8","9","12","13","14","15","16","17","18","19"):
        assert not next(x for x in network()["exits"] if x["id"] == old)["approved"]
    else:
        write("rules", {"id":"Existing","lineId":line,"exitId":old,"port":10003,
                        "enabled":True,"compatGroup":"test"})
        write("lines", {"type":"VLESS","id":"L1","name":"Test","region":"日本","host":"entry.example"})
    if case in ("13","14","15","16","17","18","19"):
        conn.request("GET", "/api/v1/clash", headers=headers)
        view = json.load(conn.getresponse())
        node = view["nodes"][0]["id"]
        library = dict(templates=[dict(id="t",kind="templates",name="T",header="mode: rule")],
                       policies=[dict(id="p",kind="policies",name="P",type="select",all=True,nodes=[])],
                       subscriptions=[dict(id="s",kind="subscriptions",name="S",template="t",nodes=[node],fallback="p")])
        if case in ("14","15","16","17","18","19"):
            # beta.14 saves subscriptions by policy closure with explicit policy members.
            library["subscriptions"][0].pop("nodes")
            library["policies"][0].update(all=False, members=["node:"+node, "REJECT"])
        conn.request("PUT", "/api/v1/clash", json.dumps(dict(revision=view["revision"],library=library)),headers)
        res = conn.getresponse()
        assert res.status == 200, res.status
        res.read()
        conn.request("GET", "/api/v1/clash/links/s", headers=headers)
        links = json.load(conn.getresponse())
        pathlib.Path("/root/ci-clash-url").write_text(links["path"])
        if case in ("16","18","19"):
            import sqlite3
            assert sqlite3.connect("/var/lib/astelo/server.db").execute("PRAGMA user_version").fetchone() == ({"16":8,"18":9,"19":11}[case],)
            for key in ("path", "v2raynPath"):
                conn.request("GET", links[key])
                res = conn.getresponse()
                assert res.status == 200
                payload = res.read()
                assert payload
                pathlib.Path("/root/ci-clash-" + key).write_bytes(payload)
elif phase == "rollback":
    import sqlite3
    assert sqlite3.connect("/var/lib/astelo/server.db").execute("PRAGMA user_version").fetchone() == (8,)
    conn.request("GET", "/api/v1/clash/links/s", headers=headers)
    links = json.load(conn.getresponse())
    assert links["path"] == pathlib.Path("/root/ci-clash-url").read_text()
    assert links["v2raynPath"] == links["path"].removesuffix(".yaml") + ".txt"
    for key in ("path", "v2raynPath"):
        conn.request("GET", links[key])
        res = conn.getresponse()
        assert res.status == 200 and res.read() == pathlib.Path("/root/ci-clash-" + key).read_bytes()
elif phase == "legacy":
    # Construct a fresh v3 fixture; never point an older server at the migrated v4 DB.
    add_target(new)
    write("lines", {"type":"VLESS","id":"L2","name":"Test","region":"日本","host":"127.0.0.1",
                    "entryHost":"external.example","entryPort":34403,"listenPort":981})
    write("rules", {"id":"Low","lineId":"L2","exitId":new,"port":981,
                    "enabled":True,"compatGroup":"test"})
elif phase == "hot":
    write("lines/L2", {"type":"VLESS","id":"L2","name":"Test","region":"日本","host":"low.example",
                       "entryHost":"external.example","entryPort":34403,"listenPort":981,
                       "additionalMappings":[{"entryHost":"external.example","entryPort":34404,"listenPort":8443,"type":"Vless"}]}, "PUT")
    write("rules", {"id":"Second","lineId":"L2","exitId":new,"port":8443,
                    "enabled":True,"compatGroup":"test"})
elif phase == "maintenance":
    import hashlib
    config=json.loads(pathlib.Path("/etc/astelo-agent/config.json").read_text())
    marker=hashlib.sha256((config["lineUid"]+"\n"+config["bindingId"]+"\n").encode()).hexdigest()
    sha=hashlib.sha256(pathlib.Path("release/agent-setup.sh").read_bytes()).hexdigest()
    tag=(next(pathlib.Path("release").glob("astelo-*-linux-amd64"))/"VERSION").read_text().strip()
    for action in ("redeploy","uninstall"):
        h = {**headers, "If-Match": '"%s"' % network()["revision"]}
        opts={"action":action}
        conn.request("POST", "/api/v1/lines/L2/enrollment", json.dumps(opts), h)
        res = conn.getresponse()
        assert res.status == 200, res.status
        command = json.load(res)["command"]
        expected = copy_command(sha, tag, 'sh "$f" '+action+' '+marker)
        assert command == expected and len(command) <= 500
        pathlib.Path("/root/ci-"+action+".sh").write_text(command+"\n")
elif phase == "low":
    write("lines", {"type":"VLESS","id":"L2","name":"Test","region":"日本","host":"low.example",
                    "entryHost":"external.example","entryPort":34403,"listenPort":981})
    write("rules", {"id":"Low","lineId":"L2","exitId":new,"port":981,
                    "enabled":True,"compatGroup":"test"})
    # Verify every byte of the returned shell command before executing it in CI.
    import hashlib, re
    h = {**headers, "If-Match": '"%s"' % network()["revision"]}
    conn.request("POST", "/api/v1/lines/L2/enrollment", "{}", h)
    res = conn.getresponse()
    assert res.status == 200, res.status
    command = json.load(res)["command"]
    code = re.search(r"'([A-Za-z0-9_-]{43})'", command).group(1)
    sha = hashlib.sha256(pathlib.Path("release/agent-setup.sh").read_bytes()).hexdigest()
    tag=(next(pathlib.Path("release").glob("astelo-*-linux-amd64"))/"VERSION").read_text().strip()
    expected=copy_command(sha,tag,r"""printf '%s\n' 'TICKET' | sh "$f" join 'https://127.0.0.1:18443'""".replace("TICKET",code))
    assert command == expected and len(command) <= 500
    pathlib.Path("/root/ci-join.sh").write_text(command+"\n")
else:
    state = network()
    assert "panelApproval" not in state
    direct = next(x for x in state["lines"] if x["id"] == line)
    assert not direct.get("entryHost") and not direct.get("listenPort")
    if case in ("4","5","6","7","8","9","12","13","14","15","16","17","18","19"):
        existing = next(r for r in state["rules"] if r["id"] == "Existing")
        assert existing["port"] == 10003 and existing["enabled"]
        if case in ("12","13","14","15","16","17","18","19"):
            assert existing["name"] == "转发 10003" and existing["profileId"] in existing["profileIds"]
        write("lines/L1", {"type":"VLESS","id":"L1","name":"Test","region":"日本","host":"entry.example",
                           "entryHost":"external.example","entryPort":24403,"listenPort":10001}, "PUT")
        write("rules", {"id":"Mapped","lineId":"L1","exitId":old,"port":10001,
                        "enabled":True,"compatGroup":"test"})
    assert all("approved" not in x and "approvalDigest" not in x for x in state["exits"])
    add_target(new)
    for port, target in enumerate((old,new), 10001):
        write("rules", {"id":"R"+target, "lineId":line,"exitId":target, "port":port,
                        "enabled":True,"compatGroup":"test"})
    assert {r["exitId"] for r in network()["rules"] if r["lineId"] == line and r["enabled"]} == {old,new}
    if case in ("13","14","15","16","17","18","19"):
        # A legacy "all" group or explicit members must not publish the extra forwards created after upgrade.
        path = pathlib.Path("/root/ci-clash-url").read_text()
        conn.request("GET", "/api/v1/clash/links/s", headers=headers)
        links = json.load(conn.getresponse())
        assert links["path"] == path
        conn.request("GET", path)
        res = conn.getresponse()
        assert res.status == 200, res.status
        payload = res.read()
        config = payload.decode()
        assert config.count("server: ") == 1 and f"server: u{case}.example" in config and "port: 10003" in config
        if case in ("14","15","16","17","18","19"):
            assert "REJECT" in config
        if case in ("16","18","19"):
            import sqlite3
            assert sqlite3.connect("/var/lib/astelo/server.db").execute("PRAGMA user_version").fetchone() == (11,)
            assert payload == pathlib.Path("/root/ci-clash-path").read_bytes()
            assert links["v2raynPath"] == path.removesuffix(".yaml") + ".txt"
            conn.request("GET", links["v2raynPath"])
            res = conn.getresponse()
            assert res.status == 200 and res.read() == pathlib.Path("/root/ci-clash-v2raynPath").read_bytes()
            print(f"Verified exact beta.{case} upgrade to schema v11 with both subscription URLs and bytes unchanged")
        if case == "15":
            from base64 import b64decode
            from urllib.parse import urlsplit
            assert links["v2raynPath"] == path.removesuffix(".yaml") + ".txt"
            conn.request("GET", links["v2raynPath"])
            res = conn.getresponse()
            assert res.status == 200 and res.getheader("Content-Type").startswith("text/plain")
            node = b64decode(res.read(), validate=True).decode().splitlines()
            assert len(node) == 1
            share = urlsplit(node[0])
            assert (share.scheme, share.hostname, share.port) == ("ss", "u15.example", 10003)
            profile = next(x for x in state["exits"] if x["id"] == old)["profiles"][0]
            conn.request("POST", "/api/v1/profiles/" + profile["id"] + "/export", "{}", headers)
            res = conn.getresponse()
            assert res.status == 200
            direct = urlsplit(json.load(res)["link"])
            assert (direct.scheme, direct.hostname, direct.port) == ("ss", "old15.example", 443)
            print("Verified exact beta.15 upgrade: same Clash URL/scope, new v2rayN URL and per-profile export")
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
for fixture in 1 2 3 3signer 5 6 7 8 9 12 13 14 15 16 17 18 19 4; do
  v=${fixture%signer}
  dir=$2/beta$v
  [[ $("$dir/astelo-server" --version) == v0.1.0-beta."$v" ]]
  systemctl stop astelo-server
  mkdir "/root/previous-$fixture"
  mv /var/lib/astelo/server.db* "/root/previous-$fixture/"
  if [[ $v == 5 || $v == 6 || $v == 7 || $v == 8 || $v == 9 || $v == 12 || $v == 13 || $v == 14 || $v == 15 || $v == 16 || $v == 17 || $v == 18 || $v == 19 ]]; then
    install -m 0755 "$dir/astelo-server" /opt/astelo/bootstrap-v2
    runuser -u astelo -- /opt/astelo/bootstrap-v2 migrate
    runuser -u astelo -- /opt/astelo/bootstrap-v2 admin init admin@example.com --password-stdin < /root/astelo-secrets/admin-password
  else
    runuser -u astelo -- /opt/astelo/bootstrap-v1 migrate
    runuser -u astelo -- /opt/astelo/bootstrap-v1 admin init admin@example.com --password-stdin < /root/astelo-secrets/admin-password
  fi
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
  if [[ $fixture == 16 ]]; then
    # Refuse the candidate after it migrates v8 to v11, and verify the exact beta.16 server and feeds recover.
    runuser() {
      command runuser "$@" || return 1
      if [[ ${!#} == migrate ]]; then touch /root/ci-v9-migrated; return 1; fi
    }
    export -f runuser
    if bash upgrade-server.sh; then exit 1; fi
    unset -f runuser
    test -f /root/ci-v9-migrated
    test "$(/opt/astelo/astelo-server --version)" = v0.1.0-beta.16
    curl -fsS http://127.0.0.1:8080/readyz
    exercise rollback "$fixture"
    systemctl reset-failed astelo-server
  fi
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
  test "$(/opt/astelo/astelo-server --version)" = "$(cat release/astelo-*-linux-amd64/VERSION)"
  curl -fsS http://127.0.0.1:8080/readyz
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
# Resolve reserved .example names only in this isolated fixture. The real
# downloader validates TLS and never follows a redirect with its ticket.
cat > "$fixture_bin/getent" <<'GETENT'
#!/usr/bin/env bash
set -eu
if [[ $1 == ahosts && ${2:-} == low.example ]]; then
  echo "127.0.0.1 STREAM"
elif [[ $1 == ahosts && ${2:-} == *.example ]]; then
  echo "192.0.2.19 STREAM"
else
  exec "$fixture_getent" "$@"
fi
GETENT
chmod +x "$fixture_bin/getent"
export CURL_CA_BUNDLE=/opt/astelo/local.crt
# The same ticket must remain usable after a failed local preflight.
python3 - <<'PY' &
import socket,time
with socket.socket() as s:
    s.bind(("127.0.0.1",981))
    s.listen()
    time.sleep(90)
PY
busy=$!
for i in {1..20}; do
  if [[ -n $(ss -H -ltn 'sport = :981') ]]; then break; fi
  sleep .1
done
if bash /root/ci-join.sh > /root/preflight.log 2>&1; then exit 1; fi
grep -q 'TCP 981 已被占用' /root/preflight.log || { cat /root/preflight.log; exit 1; }
kill "$busy"
wait "$busy" || true
test ! -e /etc/astelo-agent/config.json
bash /root/ci-join.sh
jq -e '.allowedPorts==[[981,981]] and .listenIp=="127.0.0.1" and .denyIPs==["127.0.0.1","192.0.2.19"]' /etc/astelo-agent/config.json
test "$(stat -c %a /etc/astelo-agent/agent.token)" = 600
sha256sum /etc/astelo-agent/agent.token > /root/ci-token.sha256
if bash /root/ci-join.sh; then exit 1; fi
sha256sum -c /root/ci-token.sha256
check_agent 0000000000000400
wait_port 981 "$agent_pid"
test -z "$(ss -H -ltn 'sport = :34403')"
echo "Verified exact panel command, blocked busy port, non-root low port, existing Agent and schema rollback"

# Upgrade a real beta.6 Agent against a beta.6 controller. Keep the test-only
# certificate in the supported caFile setting, not a custom systemd override.
systemctl stop astelo-agent
systemctl reset-failed astelo-agent astelo-server
unlink /etc/systemd/system/astelo-agent.service.d/test.conf
systemctl daemon-reload
cfg=/etc/astelo-agent/config.json
jq '.caFile="/opt/astelo/local.crt"' "$cfg" > /root/agent-config.json
install -g astelo-agent -m 0640 /root/agent-config.json "$cfg"
# Exercise an actual beta.9 binary on the existing binding before maintaining it.
install -m 0755 "$2/beta9/astelo-agent" /opt/astelo/astelo-agent
sha256sum "$cfg" /etc/astelo-agent/agent.token > /root/ci-v9.sha256
systemctl start astelo-agent
check_agent 0000000000000400
wait_port 981 "$agent_pid"
test "$(/opt/astelo/astelo-agent --version)" = v0.1.0-beta.9
bash upgrade-agent.sh
sha256sum -c /root/ci-v9.sha256
test "$(/opt/astelo/astelo-agent --version)" = "$(cat release/astelo-*-linux-amd64/VERSION)"
systemctl reset-failed astelo-agent
echo 'Verified beta.9 systemd Agent upgrade with unchanged identity'
# Generate both panel commands on the bound line. Neither copy may stop the service.
systemctl start astelo-agent
check_agent 0000000000000400
wait_port 981 "$agent_pid"
exercise hot 4
wait_port 8443 "$agent_pid"
wait_port 981 "$agent_pid"
test -z "$(ss -H -ltn 'sport = :34404')"
sha256sum -c /root/ci-v9.sha256
echo 'Verified second fixed listener in same process with unchanged local policy'
exercise maintenance 4
test "$agent_pid" = "$(systemctl show -p MainPID --value astelo-agent)"
# Repair actual predecessor binaries without re-enrollment.
for v in 12 13 14 15 16 17 18 19; do
  systemctl stop astelo-agent
  systemctl reset-failed astelo-agent
  install -m 0755 "$2/beta$v/astelo-agent" /opt/astelo/astelo-agent
  systemctl start astelo-agent
  check_agent 0000000000000400
  wait_port 981 "$agent_pid"
  wait_port 8443 "$agent_pid"
  test "$(/opt/astelo/astelo-agent --version)" = v0.1.0-beta."$v"
  if [[ $v == 18 ]]; then bash upgrade-agent.sh; else sh /root/ci-redeploy.sh; fi
  check_agent 0000000000000400
  wait_port 981 "$agent_pid"
  wait_port 8443 "$agent_pid"
  sha256sum -c /root/ci-v9.sha256
  test "$(/opt/astelo/astelo-agent --version)" = "$(cat release/astelo-*-linux-amd64/VERSION)"
done
if bash upgrade-agent.sh uninstall "$(printf '%064d' 0)"; then exit 1; fi
test "$agent_pid" = "$(systemctl show -p MainPID --value astelo-agent)"
sha256sum "$cfg" /etc/systemd/system/astelo-agent.service /etc/systemd/system/astelo-agent.service.d/low-port.conf >> /root/ci-token.sha256
bash /root/ci-uninstall.sh
test ! -e /opt/astelo/astelo-agent
test ! -e /etc/systemd/system/astelo-agent.service
test ! -e /etc/systemd/system/astelo-agent.service.d/low-port.conf
test -f /var/lib/astelo-agent/state.json
test -z "$(ss -H -ltn 'sport = :981')"
bash /root/ci-uninstall.sh
bash /root/ci-redeploy.sh
check_agent 0000000000000400
wait_port 981 "$agent_pid"
sha256sum -c /root/ci-token.sha256
systemctl stop astelo-agent
bash /root/ci-redeploy.sh
check_agent 0000000000000400
wait_port 981 "$agent_pid"
sha256sum -c /root/ci-token.sha256
echo 'Verified bound-line commands, wrong-machine guard, uninstall, restore and stopped-service repair'
systemctl stop astelo-agent astelo-server
systemctl reset-failed astelo-agent astelo-server
for role in server agent; do
  install -m 0755 "$2/beta6/astelo-$role" "/opt/astelo/astelo-$role"
done
mkdir /root/ci-schema4
mv /var/lib/astelo/server.db* /root/ci-schema4/
mv /var/lib/astelo-agent/state.json /root/ci-schema4/
runuser -u astelo -- /opt/astelo/astelo-server migrate
runuser -u astelo -- /opt/astelo/astelo-server admin init admin@example.com --password-stdin < /root/astelo-secrets/admin-password
systemctl start astelo-server
curl -fsS --retry 5 --retry-connrefused --retry-delay 1 http://127.0.0.1:8080/readyz
exercise legacy 6
bash install.sh issue L2
bundle=/root/astelo-secrets/L2.binding.json
jq -er '.token' "$bundle" >/root/ci-legacy-token
install -o astelo-agent -g astelo-agent -m 0600 /root/ci-legacy-token /etc/astelo-agent/agent.token
jq --slurpfile b "$bundle" '.lineUid=$b[0].lineUid | .bindingId=$b[0].bindingId' "$cfg" >/root/ci-legacy-config
install -g astelo-agent -m 0640 /root/ci-legacy-config "$cfg"
sha256sum /etc/astelo-agent/agent.token "$cfg" /etc/systemd/system/astelo-agent.service /etc/systemd/system/astelo-agent.service.d/low-port.conf > /root/ci-token.sha256
systemctl start astelo-agent
check_agent 0000000000000400
wait_port 981 "$agent_pid"
# Inject a failure after replacement: old listeners must recover, not re-enroll.
systemctl() {
  if [[ $1 == start && $2 == astelo-agent && ! -e /root/ci-agent-injected ]]; then
    touch /root/ci-agent-injected
    return 1
  fi
  command systemctl "$@"
}
export -f systemctl
if bash upgrade-agent.sh; then exit 1; fi
unset -f systemctl
test -f /root/ci-agent-injected
test "$(/opt/astelo/astelo-agent --version)" = v0.1.0-beta.6
check_agent 0000000000000400
wait_port 981 "$agent_pid"
sha256sum -c /root/ci-token.sha256
systemctl reset-failed astelo-agent
bash upgrade-agent.sh
check_agent 0000000000000400
wait_port 981 "$agent_pid"
sha256sum -c /root/ci-token.sha256
bash upgrade-agent.sh
test "$agent_pid" = "$(systemctl show -p MainPID --value astelo-agent)"
test "$(/opt/astelo/astelo-server --version)" = v0.1.0-beta.6
# A DNS failure for a reserved .example target is still a real scheduled
# sample. Do not issue manual jobs, contact an external target or bypass policy.
python3 - "$(/opt/astelo/astelo-agent --version)" <<'PY'
import sqlite3, sys, time
db = sqlite3.connect('file:/var/lib/astelo/server.db?mode=ro', uri=True)
start = int(time.time()*1000)
for _ in range(80):
    row = db.execute("""select s.status,s.measured_at from samples s join agents a on a.line_uid=s.line_uid
      join lines l on l.uid=s.line_uid where l.id='L2' and a.version=? and a.runtime='ready'
      and s.measured_at>=? and s.minute=cast(s.measured_at/60000 as integer) limit 1""",
      (sys.argv[1],start)).fetchone()
    if row:
        print("Verified periodic sample on beta.6 controller:",row[0],"minute offset ms",row[1]%60000)
        break
    time.sleep(1)
else:
    raise RuntimeError("no periodic sample committed on beta.6")
PY
echo 'Verified Agent rollback, identity, low port, successful sync and idempotent upgrade'

#!/usr/bin/env bash
# Astelo first install. Download and run this file with Bash, as root.
set +x
set -euo pipefail
umask 077
tag=v0.1.0-beta.19
repo=https://github.com/riyan6/Astelo
server=/opt/astelo/astelo-server
secrets=/root/astelo-secrets
die() { printf 'Astelo: %s\n' "$*" >&2; exit 1; }
usage() {
  cat <<'HELP'
bash install.sh                                      交互式安装
bash install.sh server [--domain HOST] [--email EMAIL] [--caddy] [--yes]
bash install.sh issue LINE-01                        手动安装备用。首次部署入口请优先使用面板复制的命令
bash install.sh agent [--bundle FILE] [--listen-ip IP] [--ports 10001-10002] [--deny-ips IP,IP] [--yes]
--ports 默认 10001-10002。低于 1024 仅接受单个端口，并为本机 Agent 授予 CAP_NET_BIND_SERVICE。
--yes 不进行交互。管理端自动生成密码，Agent 读取独立绑定文件。
--caddy 仅用于没有反向代理的全新 Debian / Ubuntu 管理机。
HELP
}

# Never put the ticket in curl arguments, URLs, logs or configuration files.
enroll_request() {
  local status
  status=$(printf 'Authorization: Bearer %s\n' "$ticket" |
    curl -q --proto '=https' --connect-timeout 10 --max-time 30 --max-filesize 1048576 \
      -sS -H @- -H 'Content-Type: application/json' --data '{}' -o "$2" -w '%{http_code}' \
      "$origin/agent/v1/enroll$1") || return 1
  [[ $status == 200 ]]
}

# Match a known address first; never guess among several interfaces behind NAT.
prepare_join() {
  local host ips plan="$tmp/plan.json" port state
  if [[ $init == systemd ]]; then
    state=$(systemctl show -p LoadState --value astelo-agent.service || true)
    [[ $state == not-found ]] || die '检测到现有 Agent 服务，不会覆盖'
  fi
  enroll_request /plan "$plan" || die '无法获取安装计划，请检查管理端 HTTPS 或重新复制命令'
  jq -e --arg origin "$origin" '
    .serverUrl==$origin and (.lineUid|type=="string" and length>0) and
    (.publicKey|type=="string" and length==43) and
    (.ports | type=="array" and length>0 and length<=256 and length==(unique|length) and
      all(.[]; type=="number" and floor==. and .>=1 and .<=65535)) and
    (.ports as $ports | (.udpPorts // []) | type=="array" and length<=256 and length==(unique|length) and
      all(.[]; . as $p | ($ports | index($p))!=null)) and
    (.denyHosts|type=="array" and length>0 and
      all(.[]; type=="string" and test("^[a-zA-Z0-9.:_-]+$") and (startswith("-")|not))) and
    (.host as $h | .denyHosts|index($h)!=null)' "$plan" >/dev/null || die '管理端安装计划无效'
  local own
  own=$(jq -r .host "$plan")
  : > "$tmp/deny"
  while IFS= read -r host; do
    if [[ $host == *:* || $host =~ ^[0-9]+\.[0-9]+\.[0-9]+\.[0-9]+$ ]]; then
      ips=$host
    elif [[ $init == openrc ]]; then
      ips=$("$bin" resolve-host "$host" | sort -u) || die "无法解析 $host，未绑定，请核对面板地址"
    else
      ips=$(getent ahosts "$host" | awk '{print $1}' | sort -u) || die "无法解析 $host，未绑定，请核对面板地址"
    fi
    [[ -n $ips ]] || die "未找到 $host 的 IP"
    printf '%s\n' "$ips" >> "$tmp/deny"
    if [[ $host == "$own" ]]; then printf '%s\n' "$ips" > "$tmp/own"; fi
  done < <(jq -r '.denyHosts | unique[]' "$plan")
  deny=$(sort -u "$tmp/deny" | paste -sd, -)
  listen=$(ip -j addr show up | jq -er --rawfile own "$tmp/own" '
    ($own | split("\n")) as $want |
    [.[].addr_info[] | select(.scope=="global" or .scope=="host") |
      select(.tentative!=true and .deprecated!=true)] as $all |
    [$all[].local | select(. as $ip | $want | index($ip)!=null)] | unique |
    if length==0 then
      [$all[] | select(.scope=="global" and .family=="inet") | .local] | unique |
      select(length==1 and (.[0]|test("^(10[.]|172[.](1[6-9]|2[0-9]|3[01])[.]|192[.]168[.]|100[.](6[4-9]|[78][0-9]|9[0-9]|1[01][0-9]|12[0-7])[.])")))
    else . end |
    if length==1 then .[0] else empty end') || die '无法唯一匹配网卡，请核对「Agent 所在 VPS 地址」或使用手动安装'
  allowed=$(jq -c '.ports|sort|map([.,.])' "$plan")
  first=$(jq -r '.ports|min' "$plan")
  ports=$(jq -r '.ports|sort|join(",")' "$plan")
  echo "安装预检：本机 $listen，允许监听 TCP $ports"
  while IFS= read -r port; do
    sockets=$(ss -H -ltn "sport = :$port")
    [[ -z $sockets ]] || die "TCP $port 已被占用，未绑定，也未停止已有服务"
  done < <(jq -r '.ports[]' "$plan")
  while IFS= read -r port; do
    "$bin" check-udp-listen "$listen" "$port" || die "本机 $listen 的 UDP $port 无法监听，未绑定，也未停止已有服务"
  done < <(jq -r '(.udpPorts // [])[]' "$plan")
}

origin=
role=${1:-}
if [[ $role == -h || $role == --help ]]; then usage; exit; fi
[[ $EUID == 0 && $(uname -s) == Linux ]] || die '需要 Linux 和 root 权限'
init=systemd
if [[ -f /etc/alpine-release ]]; then
  [[ -s /run/openrc/softlevel && ! -d /run/systemd/system ]] && command -v rc-service >/dev/null && command -v rc-update >/dev/null || die '需要运行中的 Alpine OpenRC'
  init=openrc
elif [[ ! -d /run/systemd/system ]]; then
  die '需要 systemd 或 Alpine OpenRC'
fi
if [[ -z $role ]]; then
  read -rp '安装角色 [1 管理端 / 2 Agent] > ' role
else
  shift
fi
case $role in
  1|server) role=server; account=astelo ;;
  2|agent) role=agent; account=astelo-agent ;;
  join)
    [[ $# == 2 && $1 == --server && $2 =~ ^https://([A-Za-z0-9.-]+|\[[0-9A-Fa-f:]+\])(:[1-9][0-9]{0,4})?$ ]] || die '请复制完整的 HTTPS 安装命令'
    origin=$2
    unset ticket
    IFS= read -r ticket && [[ $ticket =~ ^[a-zA-Z0-9_-]{43}$ ]] || die '安装票据不完整'
    role=agent; account=astelo-agent
    shift 2 ;;
  issue)
    [[ $init == systemd ]] || die '管理端仅支持 systemd'
    [[ $# == 1 && $1 =~ ^[A-Za-z0-9_-]{1,64}$ ]] || die '用法: bash install.sh issue LINE-01'
    [[ -x $server ]] || die '请在已安装管理端的主机执行'
    install -d -m 700 "$secrets"
    out="$secrets/$1.binding.json"
    [[ ! -e $out && ! -L $out ]] || die "已存在 $out，不会重新签发"
    set -C
    if ! runuser -u astelo -- "$server" agent bundle "$1" > "$out"; then
      [[ -s $out ]] || unlink "$out"
      die '请检查线路编号及现有绑定'
    fi
    echo "已生成 $out。请通过 SSH 安全传到对应入口，例如 /root/binding.json。不要分享文件内容。"
    exit ;;
  *) usage; exit 2 ;;
esac

[[ $role == agent || $init == systemd ]] || die '管理端仅支持 systemd'
auto=no
caddy=
domain= email= bundle= listen= ports= deny=
while (($#)); do
  case "$role:$1" in
    *:--yes) auto=yes ;;
    server:--domain) domain=${2:?缺少域名}; shift ;;
    server:--email) email=${2:?缺少邮箱}; shift ;;
    server:--caddy) caddy=y ;;
    agent:--bundle) bundle=${2:?缺少绑定文件路径}; shift ;;
    agent:--listen-ip) listen=${2:?缺少本机 IP}; shift ;;
    agent:--ports) ports=${2:?缺少端口范围}; shift ;;
    agent:--deny-ips) deny=${2:?缺少禁止访问的 IP 列表}; shift ;;
    *) die "不支持的选项 $1，请查看 --help" ;;
  esac
  shift
done
ask() {
  local name=$1 prompt=$2 default=${3:-} value=
  [[ -z ${!name} ]] || return 0
  if [[ $auto == no ]]; then
    read -rp "$prompt${default:+ [$default]} > " value
  fi
  printf -v "$name" '%s' "${value:-$default}"
}

case $(uname -m) in
  x86_64|amd64) arch=amd64 ;;
  aarch64|arm64) arch=arm64 ;;
  *) die "不支持的 CPU 架构 $(uname -m)" ;;
esac
service=astelo-$role
for path in "/opt/astelo/$service" "/etc/$account" "/var/lib/$account" "/etc/systemd/system/$service.service"; do
  [[ ! -e $path && ! -L $path ]] || die "$path 已存在，首次安装不会覆盖已有服务"
done
if [[ $role == agent ]]; then
  for path in /etc/init.d/astelo-agent /etc/conf.d/astelo-agent /etc/systemd/system/astelo-agent.service.d/low-port.conf /opt/astelo/.agent-uninstalled; do
    [[ ! -e $path && ! -L $path ]] || die "$path 已存在，请先核对原机"
  done
fi
if [[ $role == server ]]; then
  version=$(systemctl --version | awk 'NR==1 {print $2}')
  [[ $version =~ ^[0-9]+$ && $version -ge 247 ]] || die '管理端需要 systemd 247 或更高版本'
  [[ ! -e $secrets && ! -L $secrets && ! -e /opt/astelo/dist ]] || die '已存在密钥目录或管理端文件，请保留旧配置并检查安装状态'
  ask domain '管理域名（如 panel.example.com）'
  domain=${domain#https://}
  domain=${domain%/}
  [[ $domain =~ ^[a-zA-Z0-9.-]+(:[0-9]{1,5})?$ ]] || die '请提供管理域名，可带端口，不含路径'
  ask email '管理员邮箱'
  [[ $email =~ ^[^[:space:]@]+@[^[:space:]@]+$ ]] || die '请提供有效的管理员邮箱'
  ask caddy '是否在空闲 80/443 端口安装全新 Caddy 并申请 HTTPS？已有反代选 n (y/n)' n
  case $caddy in
    y|Y)
      [[ $domain != *:* && ! -e /etc/caddy && ! -L /etc/caddy ]] || die '自动 HTTPS 仅适用于没有 Caddy 的标准域名'
      command -v apt-get >/dev/null || die '自动 HTTPS 需要 apt-get'
      ! command -v caddy >/dev/null || die '检测到已有 Caddy，请使用现有反向代理'
      caddy=y ;;
    n|N) caddy=n ;;
    *) die '请选择 y 或 n' ;;
  esac
elif [[ -z $origin ]]; then
  ask bundle '管理机签发的绑定文件' /root/binding.json
  [[ -f $bundle && ! -L $bundle && $(stat -c %u "$bundle") == 0 ]] || die '绑定文件必须归 root 所有且不是符号链接'
  [[ $(stat -c %a "$bundle") == 600 || $(stat -c %a "$bundle") == 400 ]] || die '请将绑定文件权限设为 600'
fi

missing=()
needed=(curl jq tar gzip sha256sum ip ss flock)
if [[ $init == openrc ]]; then
  needed+=(setpriv su-exec install)
else
  needed+=(runuser useradd getent)
fi
for cmd in "${needed[@]}"; do
  command -v "$cmd" >/dev/null || missing+=("$cmd")
done
if ((${#missing[@]})); then
  [[ $init == systemd ]] || die "请先安装 Alpine 依赖：${missing[*]}"
  command -v apt-get >/dev/null || die "请先安装缺少的命令: ${missing[*]}"
  apt-get update
  DEBIAN_FRONTEND=noninteractive apt-get install -y ca-certificates curl jq tar gzip coreutils util-linux iproute2 passwd
fi
tmp=$(mktemp -d /root/astelo-install.XXXXXXXX)
recover=no
cleanup() {
  if [[ $recover == yes ]]; then
    echo "凭证已兑换，未能完成安装。请勿重复签发；在管理端核对绑定并妥善保管 $tmp/enrolled.json，修复后删除此临时目录。" >&2
  else
    rm -rf -- "$tmp"
  fi
}
trap cleanup EXIT
name="astelo-$tag-linux-$arch"
url="$repo/releases/download/$tag"
echo "正在下载 Astelo $tag (linux/$arch) …"
for file in SHA256SUMS "$name.tar.gz"; do
  curl -q --proto '=https' --proto-redir '=https' --retry 3 --connect-timeout 15 --max-time 180 -fsSL "$url/$file" -o "$tmp/$file"
done
(
  cd "$tmp"
  awk -v f="$name.tar.gz" '$2==f {print}' SHA256SUMS | sha256sum -c -
  tar xzf "$name.tar.gz"
)
dir="$tmp/$name"
bin="$dir/$service"
[[ $("$bin" --version) == "$tag" ]] || die '发布版本不匹配'
if [[ $role == server ]]; then
  sockets=$(ss -H -ltn 'sport = :8080')
  [[ -z $sockets ]] || die '本机 8080 已占用，请使用手动安装并调整 listen'
  if [[ $caddy == y ]]; then
    sockets=$(ss -H -ltn 'sport = :80 or sport = :443')
    [[ -z $sockets ]] || die '80 或 443 已被占用，请使用已有反向代理'
    apt-get update
    DEBIAN_FRONTEND=noninteractive apt-get install -y caddy
  fi
else
  exec 9>/run/astelo-install-agent.lock
  flock -n 9 || die '已有安装正在进行'
  if [[ -n $origin ]]; then
    prepare_join
  else
    suggested=$(ip -o -4 addr show scope global | awk 'NR==1 {split($4,a,"/"); print a[1]}')
    ask listen '入口机网卡 IP' "$suggested"
    [[ -n $listen ]] && ip -o addr show | awk -v ip="$listen" '{split($4,a,"/");if(a[1]==ip) found=1} END{exit !found}' || die '请用 --listen-ip 指定本机已有的网卡地址'
    ask ports '允许监听的端口或连续范围（低于 1024 仅限单个端口，授予 CAP_NET_BIND_SERVICE）' 10001-10002
    [[ $ports =~ ^[1-9][0-9]{0,4}(-[1-9][0-9]{0,4})?$ ]] || die '端口示例 10001 或 10001-10002'
    first=${ports%-*}
    last=${ports#*-}
    ((first<=last && last<=65535)) || die '端口范围应在 1–65535 内'
    ask deny '禁止访问的管理机及其他入口 IP，多个用英文逗号分隔'
    [[ -n $deny ]] || die '请通过 --deny-ips 提供管理机及其他入口的实际 IP'
    allowed="[[$first,$last]]"
  fi
  if ((first<1024)); then
    [[ -n $origin || $ports == "$first" ]] || die '低于 1024 时请明确指定单个监听端口'
    drop=/etc/systemd/system/astelo-agent.service.d
    [[ ! -L $drop && ! -e $drop/low-port.conf && ! -L $drop/low-port.conf ]] || die '请检查已有 Agent 覆盖配置'
    if [[ -z $origin ]]; then
      sockets=$(ss -H -ltn "sport = :$first")
      [[ -z $sockets ]] || die "本机 TCP $first 已有监听，未改动原服务，请核对地址和端口"
    fi
    echo "低端口需要本机服务单独支持；本机允许端口 $ports（UDP 仅按规则启用）"
  fi
fi

if [[ $role == server ]]; then
  "$bin" keygen "$tmp/approval.key" > "$tmp/public.key"
  jq --arg origin "https://$domain" --arg key "$(cat "$tmp/public.key")" \
    '.publicOrigin=$origin | .publicKey=$key' "$dir/deploy/examples/server.json" > "$tmp/config.json"
else
  if [[ $init == openrc ]]; then
    source "$dir/deploy/openrc/agent.sh"
    openrc_preflight "$dir" "$first"
  fi
  if [[ -n $origin ]]; then
    bundle=$tmp/enrolled.json
    echo '下载和预检通过，正在兑换一次性凭证…'
    enroll_request "" "$bundle" || die '兑换未确认，请先核对面板绑定状态，不要重复安装'
    unset ticket
    recover=yes
    jq -e --slurpfile p "$tmp/plan.json" '
      .lineUid==$p[0].lineUid and .serverUrl==$p[0].serverUrl and .publicKey==$p[0].publicKey and
      (.bindingId|type=="string" and length>0) and (.token|type=="string" and test("^[A-Za-z0-9_-]{43}$"))' \
      "$bundle" >/dev/null || die '返回的绑定与安装计划不一致，已停止，请核对面板'
  fi
  jq -er '.token | select(type=="string" and length==43)' "$bundle" > "$tmp/agent.token"
  jq -e --slurpfile b "$bundle" --arg ip "$listen" --arg deny "$deny" \
    --argjson allowed "$allowed" --arg token "$tmp/agent.token" \
    '.serverUrl=$b[0].serverUrl | .publicKey=$b[0].publicKey | .lineUid=$b[0].lineUid |
     .bindingId=$b[0].bindingId | .listenIp=$ip | .allowedPorts=$allowed |
     .denyIPs=($deny|split(",")|map(gsub(" "; ""))) | .tokenFile=$token' \
    "$dir/deploy/examples/agent.json" > "$tmp/config.json"
fi
"$bin" --config "$tmp/config.json" check-config
echo "准备安装 $service，保留已有服务和防火墙设置"
if [[ $init == openrc ]]; then
  jq '.tokenFile="/etc/astelo-agent/agent.token"' "$tmp/config.json" > "$tmp/final.json"
  openrc_install "$dir" "$first" "$tmp/final.json" "$tmp/agent.token"
  recover=no
  exit 0
fi
bash "$dir/deploy/install.sh" "$role"
if [[ $role == server ]]; then
  install -d -m 700 "$secrets"
  install -m 600 "$tmp/approval.key" "$tmp/public.key" "$secrets/"
  install -g astelo -m 640 "$tmp/config.json" /etc/astelo/server.json
  runuser -u astelo -- "$server" migrate
  head -c 24 /dev/urandom | base64 > "$secrets/admin-password"
  runuser -u astelo -- "$server" admin init "$email" --password-stdin < "$secrets/admin-password"
  echo "初始密码保存在 $secrets/admin-password（仅 root 可读），请妥善保存并移除该明文副本"
else
  install -o astelo-agent -g astelo-agent -m 600 "$tmp/agent.token" /etc/astelo-agent/agent.token
  jq '.tokenFile="/etc/astelo-agent/agent.token"' "$tmp/config.json" > "$tmp/final.json"
  install -g astelo-agent -m 640 "$tmp/final.json" /etc/astelo-agent/config.json
  runuser -u astelo-agent -- /opt/astelo/astelo-agent check-config
  recover=no
  if ((first<1024)); then
    mkdir -p -m 0755 "$drop"
    install -m 0644 "$dir/deploy/low-port.conf" "$drop/low-port.conf"
    systemctl daemon-reload
  fi
fi
systemctl enable --now "$service"
if [[ $role == server ]]; then
  curl -fsS --retry 5 --retry-connrefused --retry-delay 1 --max-time 5 http://127.0.0.1:8080/readyz >/dev/null
  echo "管理端已就绪。地址 https://$domain  账号 $email"
  if [[ $caddy == y ]]; then
    printf '%s {\n    reverse_proxy 127.0.0.1:8080\n}\n' "$domain" > "$tmp/Caddyfile"
    caddy validate --config "$tmp/Caddyfile"
    cp -p /etc/caddy/Caddyfile "$secrets/Caddyfile.default"
    install -m 644 "$tmp/Caddyfile" /etc/caddy/Caddyfile
    systemctl enable --now caddy
    systemctl reload caddy
    echo "已配置 Caddy。请等证书签发后检查 https://$domain/readyz"
  else
    echo "请将 https://$domain 的所有路径反代到 http://127.0.0.1:8080"
  fi
  echo '在面板创建线路，复制安装命令到对应的入口机执行'
else
  for i in {1..10}; do
    if jq -e '.Current != null' /var/lib/astelo-agent/state.json >/dev/null 2>&1; then
      echo 'Agent 已收到并提交首份配置，请在面板确认在线状态'
      exit 0
    fi
    sleep 1
  done
  systemctl is-active --quiet "$service" || die 'Agent 启动失败，请查看 journalctl -u astelo-agent'
  echo 'Agent 服务已启动，尚未确认同步。请检查管理端 HTTPS、凭据及 journalctl -u astelo-agent。' >&2
  exit 2
fi

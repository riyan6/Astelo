#!/usr/bin/env bash
# Astelo first install. Download and run this file with Bash, as root.
set -euo pipefail
umask 077
tag=v0.1.0-beta.5
repo=https://github.com/riyan6/Astelo
server=/opt/astelo/astelo-server
secrets=/root/astelo-secrets
die() { printf 'Astelo: %s\n' "$*" >&2; exit 1; }
usage() {
  cat <<'HELP'
bash install.sh                                      交互式安装
bash install.sh server [--domain HOST] [--email EMAIL] [--caddy] [--yes]
bash install.sh issue LINE-01                        在管理机签发绑定文件
bash install.sh agent [--bundle FILE] [--listen-ip IP] [--ports 10001-10002] [--deny-ips IP,IP] [--yes]
--ports 默认 10001-10002。低于 1024 仅接受单个端口，并为本机 Agent 授予 CAP_NET_BIND_SERVICE。
--yes 不进行交互。管理端自动生成密码，Agent 读取独立绑定文件。
--caddy 仅用于没有反向代理的全新 Debian / Ubuntu 管理机。
HELP
}

role=${1:-}
if [[ $role == -h || $role == --help ]]; then usage; exit; fi
[[ $EUID == 0 && $(uname -s) == Linux && -d /run/systemd/system ]] || die '需要 Linux、systemd 和 root 权限'
if [[ -z $role ]]; then
  read -rp '安装角色 [1 管理端 / 2 Agent] > ' role
else
  shift
fi
case $role in
  1|server) role=server; account=astelo ;;
  2|agent) role=agent; account=astelo-agent ;;
  issue)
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
else
  ask bundle '管理机签发的绑定文件' /root/binding.json
  [[ -f $bundle && ! -L $bundle && $(stat -c %u "$bundle") == 0 ]] || die '绑定文件必须归 root 所有且不是符号链接'
  [[ $(stat -c %a "$bundle") == 600 || $(stat -c %a "$bundle") == 400 ]] || die '请将绑定文件权限设为 600'
fi

missing=()
for cmd in curl jq tar gzip sha256sum runuser useradd ip ss; do
  command -v "$cmd" >/dev/null || missing+=("$cmd")
done
if ((${#missing[@]})); then
  command -v apt-get >/dev/null || die "请先安装缺少的命令: ${missing[*]}"
  apt-get update
  DEBIAN_FRONTEND=noninteractive apt-get install -y ca-certificates curl jq tar gzip coreutils util-linux iproute2 passwd
fi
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
  suggested=$(ip -o -4 addr show scope global | awk 'NR==1 {split($4,a,"/"); print a[1]}')
  ask listen '入口机网卡 IP' "$suggested"
  [[ -n $listen ]] && ip -o addr show | awk -v ip="$listen" '{split($4,a,"/");if(a[1]==ip) found=1} END{exit !found}' || die '请用 --listen-ip 指定本机已有的网卡地址'
  ask ports '允许监听的端口或连续范围（低于 1024 仅限单个端口，授予 CAP_NET_BIND_SERVICE）' 10001-10002
  [[ $ports =~ ^[1-9][0-9]{0,4}(-[1-9][0-9]{0,4})?$ ]] || die '端口示例 10001 或 10001-10002'
  first=${ports%-*}
  last=${ports#*-}
  ((first<=last && last<=65535)) || die '端口范围应在 1–65535 内'
  if ((first<1024)); then
    [[ $ports == "$first" ]] || die '低于 1024 时请明确指定单个监听端口'
    drop=/etc/systemd/system/astelo-agent.service.d
    [[ ! -L $drop && ! -e $drop/low-port.conf && ! -L $drop/low-port.conf ]] || die '请检查已有 Agent 覆盖配置'
    sockets=$(ss -H -ltn "sport = :$first")
    [[ -z $sockets ]] || die "本机 TCP $first 已有监听，未改动原服务，请核对地址和端口"
    echo "仅为 astelo-agent.service 开启 CAP_NET_BIND_SERVICE；本地白名单限 TCP $first"
  fi
  ask deny '禁止访问的管理机及其他入口 IP，多个用英文逗号分隔'
  [[ -n $deny ]] || die '请通过 --deny-ips 提供管理机及其他入口的实际 IP'
fi

name="astelo-$tag-linux-$arch"
url="$repo/releases/download/$tag"
tmp=$(mktemp -d)
trap 'rm -rf -- "$tmp"' EXIT
echo "正在下载 Astelo $tag (linux/$arch) …"
for file in SHA256SUMS "$name.tar.gz"; do
  curl --proto '=https' --retry 3 --connect-timeout 15 --max-time 180 -fsSL "$url/$file" -o "$tmp/$file"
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
  "$bin" keygen "$tmp/approval.key" > "$tmp/public.key"
  jq --arg origin "https://$domain" --arg key "$(cat "$tmp/public.key")" \
    '.publicOrigin=$origin | .publicKey=$key' "$dir/deploy/examples/server.json" > "$tmp/config.json"
else
  jq -er '.token | select(type=="string" and length==43)' "$bundle" > "$tmp/agent.token"
  jq -e --slurpfile b "$bundle" --arg ip "$listen" --arg deny "$deny" \
    --argjson lo "$first" --argjson hi "$last" --arg token "$tmp/agent.token" \
    '.serverUrl=$b[0].serverUrl | .publicKey=$b[0].publicKey | .lineUid=$b[0].lineUid |
     .bindingId=$b[0].bindingId | .listenIp=$ip | .allowedPorts=[[$lo,$hi]] |
     .denyIPs=($deny|split(",")|map(gsub(" "; ""))) | .tokenFile=$token' \
    "$dir/deploy/examples/agent.json" > "$tmp/config.json"
fi
"$bin" --config "$tmp/config.json" check-config
echo "准备安装 $service，保留已有服务和防火墙设置"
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
  echo '网页创建线路后执行 bash install.sh issue LINE-01，将示例编号替换成实际编号'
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

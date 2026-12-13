#!/usr/bin/env bash
# Only the entry Agent, never its credentials, systemd settings or replay state.
set -euo pipefail
umask 077
tag=v0.1.0-beta.7
base=/opt/astelo
service=astelo-agent
config=/etc/astelo-agent/config.json
token=/etc/astelo-agent/agent.token
state=/var/lib/astelo-agent/state.json
unit=/etc/systemd/system/astelo-agent.service
drop=$unit.d/low-port.conf
die() { echo "Astelo: $*" >&2; exit 1; }
[[ $# == 0 && $EUID == 0 && $(uname -s) == Linux ]] || die '请在入口机用 root 执行 bash upgrade-agent.sh'
case $(uname -m) in
  x86_64|amd64) arch=amd64 ;;
  aarch64|arm64) arch=arm64 ;;
  *) die '不支持当前 CPU 架构' ;;
esac
for cmd in curl jq tar sha256sum runuser systemctl journalctl flock ss; do
  command -v "$cmd" >/dev/null || die "缺少 $cmd"
done
cd "$base"
exec 9< .
flock -n 9 || die '另一个升级正在进行'
for path in "$base" /etc/astelo-agent /var/lib/astelo-agent "$service" "$config" "$token" "$state" "$unit"; do
  [[ -e $path && ! -L $path ]] || die "需要原版安装路径：$path"
done
[[ -x $service && $(stat -c '%u:%a' "$service") == 0:755 && $(stat -c %a "$token") =~ ^(400|600)$ ]] || die '请核对 Agent 安装及凭据权限'
jq -e --arg t "$token" '.tokenFile==$t and .stateDir=="/var/lib/astelo-agent" and (.serverUrl|startswith("https://"))' "$config" >/dev/null || die '非默认路径，请手动升级'
info() { systemctl show --value -p "$1" "$service"; }
fingerprint() { sha256sum "$1" | cut -d' ' -f1; }
stock() {
  local overrides
  [[ $(info FragmentPath) == "$unit" && $(info NeedDaemonReload) == no &&
     $(fingerprint "$unit") == 214abd9419b5c55c4ecb8459b4cb69e7aeaead5d86169780fc148e7f4cbd3894 ]] || return 1
  overrides=$(info DropInPaths) || return 1
  if [[ -n $overrides || -e $drop || -L $drop ]]; then
    [[ $overrides == "$drop" && ! -L $drop && $(fingerprint "$drop") == c3a8e0992a2d4bb9c58f8d9b34f1e71db319c7275b0ffb61f4e7c20bb990697c ]] || return 1
  fi
}
running() {
  local pid=$1
  [[ $pid =~ ^[1-9][0-9]*$ && $(info MainPID) == "$pid" && /proc/$pid/exe -ef $service &&
     $(stat -c %U "/proc/$pid") == astelo-agent ]] && systemctl is-active --quiet "$service"
}
listeners() {
  local ports sockets port
  ports=$(jq -er --slurpfile cfg "$config" '
    select(.Binding==$cfg[0].bindingId and .Current!=null and .Rejected==null and
           .Snapshot.lineUid==$cfg[0].lineUid and .Snapshot.revision==.Current.revision) |
    .Snapshot.listeners | map(.port) | join(" ")' "$state") || return 1
  sockets=$(ss -H -ltnp) || return 1
  for port in $ports; do
    awk -v port="$port" -v pid="$1" '$4 ~ ":" port "$" && index($0, "pid=" pid ",") {found=1} END{exit !found}' <<< "$sockets" || return 1
  done
}
stock || die '非默认服务单元或有未重载的修改，请先检查'
pid=$(info MainPID)
running "$pid" && listeners "$pid" || die '原 Agent 未正常运行或存在未应用的配置，请先排查'
old=$(runuser -u astelo-agent -- "$base/$service" --version)
case $old in
  "$tag") echo "已是 $tag，未重启"; exit 0 ;;
  v0.1.0-beta.[1-6]) ;;
  *) die "不支持从 $old 升级，请手动核对版本" ;;
esac
stamp=$(sha256sum "$config" "$token" "$unit" "$service")
name="astelo-$tag-linux-$arch"
work=$(mktemp -d "$base/.agent-upgrade.XXXXXXXX")
chmod 0711 "$work"
repo=https://github.com/riyan6/Astelo/releases/download/$tag
echo "正在校验 $name，稍后重启入口会中断现有连接。"
(
  cd "$work"
  for file in SHA256SUMS "$name.tar.gz"; do
    curl -q -fsSL --proto '=https' --proto-redir '=https' --retry 3 --connect-timeout 15 --max-time 180 "$repo/$file" -o "$file"
  done
  awk -v f="$name.tar.gz" '$2==f {print}' SHA256SUMS | sha256sum -c -
  tar xOf "$name.tar.gz" "$name/$service" > new
  chmod 0755 new
  [[ $(runuser -u astelo-agent -- "$work/new" --version) == "$tag" ]] || die '版本不符'
  runuser -u astelo-agent -- "$work/new" --config "$config" check-config
  unlink "$name.tar.gz"
)
origin=$(jq -er '.serverUrl' "$config")
ca=$(jq -r '.caFile // empty' "$config")
args=()
if [[ -n $ca ]]; then args=(--cacert "$ca"); fi
[[ $(curl -q -sS --proto '=https' "${args[@]}" --max-time 8 -o /dev/null -w '%{http_code}' "$origin/readyz") == 200 ]] || die '管理端未就绪，未重启'
stock && running "$pid" && listeners "$pid" && [[ $(sha256sum "$config" "$token" "$unit" "$service") == "$stamp" ]] || die '预检期间原服务发生变化，未重启'
cp -p "$service" "$work/previous"
rollback() {
  trap - EXIT HUP INT TERM
  echo "升级未确认，正在恢复 $old。原程序：$work/previous" >&2
  systemctl stop "$service" || die '无法停止服务，请人工检查'
  cp -p "$work/previous" "$work/restore"
  mv -T "$work/restore" "$service"
  systemctl reset-failed "$service"
  systemctl start "$service"
  for i in {1..12}; do
    p=$(info MainPID)
    if running "$p" && listeners "$p"; then
      echo "旧版进程和监听已恢复，请在面板确认在线状态。" >&2
      exit 1
    fi
    sleep 1
  done
  die '已恢复旧文件，但未确认服务就绪，请查看 journalctl -u astelo-agent'
}
trap rollback EXIT
trap 'exit 1' HUP INT TERM
systemctl stop "$service"
mv -T "$work/new" "$service"
systemctl start "$service"
invocation=$(info InvocationID)
[[ $invocation =~ ^[a-f0-9]{32}$ ]] || die '无法识别服务启动实例'
for i in {1..25}; do
  p=$(info MainPID)
  if running "$p" && listeners "$p" &&
      journalctl -q -o cat --no-pager "_SYSTEMD_INVOCATION_ID=$invocation" | grep -E '(^| )initial sync ready$' >/dev/null &&
      [[ $(info InvocationID) == "$invocation" ]]; then
    trap - EXIT HUP INT TERM
    echo "入口 $old → $tag，已确认本次同步和监听。原程序：$work/previous"
    exit 0
  fi
  sleep 1
done
die '未确认新进程的首次同步及监听'

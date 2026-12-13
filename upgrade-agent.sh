#!/usr/bin/env bash
# Only the entry Agent. Never replace credentials or replay state.
set -euo pipefail
umask 077
tag=v0.1.0-beta.9
base=/opt/astelo
service=astelo-agent
config=/etc/astelo-agent/config.json
token=/etc/astelo-agent/agent.token
state=/var/lib/astelo-agent/state.json
unit=/etc/systemd/system/astelo-agent.service
drop=$unit.d/low-port.conf
die() { echo "Astelo: $*" >&2; exit 1; }
action=upgrade
if [[ ${1:-} == authorize-local ]]; then
  [[ $# == 4 && $2 =~ ^[0-9a-f]{64}$ && $3 =~ ^[a-z0-9.:_-]+$ && $4 =~ ^[1-9][0-9]{0,4}$ ]] || die '请从面板复制完整的同机授权命令'
  action=$1
  local_host=$3
  local_port=$4
  (( local_port <= 65535 && local_port != 22 && local_port != 8080 )) || die '不能授权此端口'
elif (( $# )); then
  [[ $# == 2 && ( $1 == redeploy || $1 == uninstall ) && $2 =~ ^[0-9a-f]{64}$ ]] || die '请从面板重新复制完整命令'
  action=$1
fi
[[ $EUID == 0 && $(uname -s) == Linux ]] || die '请在入口机用 root 执行 bash upgrade-agent.sh'
case $(uname -m) in
  x86_64|amd64) arch=amd64 ;;
  aarch64|arm64) arch=arm64 ;;
  *) die '不支持当前 CPU 架构' ;;
esac
init=systemd
needed=(curl jq tar sha256sum flock ss timeout)
if [[ -f /etc/alpine-release ]]; then
  [[ -s /run/openrc/softlevel && ! -d /run/systemd/system ]] || die '需要运行中的 Alpine OpenRC'
  init=openrc
  needed+=(rc-service rc-update setpriv su-exec)
  [[ ! -e $unit && ! -L $unit && ! -e $drop && ! -L $drop ]] || die '不能跨服务管理器执行维护'
else
  [[ -d /run/systemd/system && ! -e /etc/init.d/astelo-agent && ! -L /etc/init.d/astelo-agent ]] || die '需要原机 systemd 服务'
  needed+=(runuser systemctl journalctl)
fi
for cmd in "${needed[@]}"; do
  command -v "$cmd" >/dev/null || die "缺少 $cmd"
done
[[ -d $base && ! -L $base && $(stat -c '%u:%a' "$base") == 0:755 ]] || die '找不到原机安装目录，请在原入口执行'
cd "$base"
exec 9< .
flock -n 9 || die '另一个升级正在进行'
for path in "$base" /etc/astelo-agent /var/lib/astelo-agent "$config" "$token" "$state"; do
  [[ -e $path && ! -L $path ]] || die "需要原版安装路径：$path"
done
[[ $(stat -c %a "$token") =~ ^(400|600)$ ]] || die '请核对 Agent 安装及凭据权限'
jq -e --arg t "$token" '.tokenFile==$t and .stateDir=="/var/lib/astelo-agent" and (.serverUrl|startswith("https://"))' "$config" >/dev/null || die '非默认路径，请手动升级'
[[ $(stat -c %u "$config") == 0 ]] || die '请核对本机配置所有者'
if [[ $action != upgrade ]]; then
  identity=$(jq -er '.lineUid,.bindingId' "$config" | sha256sum | cut -d' ' -f1)
  [[ $identity == "$2" ]] || die '本机绑定与命令不符，请核对原入口机和线路；不会覆盖凭据'
fi
# Only the operator at this terminal may grant one existing loopback service.
# Stage in the same filesystem as config.json so both replacement and rollback are atomic.
local_stage=
local_changed=no
finish_local() {
  if [[ -n $local_stage ]]; then
    rm -rf -- "$local_stage"
    local_stage=
  fi
}
prepare_local() {
  [[ $action == authorize-local ]] || return 0
  local program=$1 answer sockets
  [[ ! -e /etc/astelo/server.json && ! -e /opt/astelo/astelo-server ]] || die '管理机和入口机须独立部署'
  jq -e --argjson p "$local_port" 'all(.allowedPorts[]; $p < .[0] or $p > .[1])' "$config" >/dev/null || die '该端口属于 Agent 本机监听范围，未授权'
  if jq -e --arg host "$local_host" --argjson port "$local_port" 'any(.localServices[]?; .host==$host and .port==$port)' "$config" >/dev/null; then
    echo '本机已授权此服务；如同步异常，请使用原机修复命令。'
    exit 0
  fi
  printf '仅授权本入口的 %s:%s → 127.0.0.1:%s。请确认它是你的代理服务，不是管理端口。重启会中断连接。\n' "$local_host" "$local_port" "$local_port" >&2
  printf '输入服务端口 %s 确认，其他输入取消：' "$local_port" >&2
  IFS= read -r answer </dev/tty && [[ $answer == "$local_port" ]] || die '未确认，不更改配置'
  sockets=$(ss -H -ltnp "sport = :$local_port")
  [[ -n $sockets && $sockets != *'"sshd"'* && $sockets != *'"dropbear"'* && $sockets != *'"astelo-'* ]] || die '请检查本机监听；拒绝管理服务、Agent 或未监听的端口'
  local_stage=$(mktemp -d /etc/astelo-agent/.local.XXXXXXXX)
  chmod 0710 "$local_stage"
  chgrp astelo-agent "$local_stage"
  cp -p "$config" "$local_stage/original"
  jq -e --arg host "$local_host" --argjson port "$local_port" '
    .localServices = ((.localServices // []) + [{host:$host,port:$port}]) |
    select(.localServices|length<=16)' "$config" > "$local_stage/new" || { finish_local; die '本机授权上限为 16 个服务'; }
  chgrp astelo-agent "$local_stage/new"
  chmod 0640 "$local_stage/new"
  local as_agent=(runuser -u astelo-agent --)
  if [[ $init == openrc ]]; then as_agent=(su-exec astelo-agent:astelo-agent); fi
  "${as_agent[@]}" "$program" --config "$local_stage/new" check-config || { finish_local; die '配置核验失败，未重启'; }
  "${as_agent[@]}" timeout 3 bash -c 'exec 3<>/dev/tcp/127.0.0.1/"$1"' check-local "$local_port" || { finish_local; die '无法连接本机回环服务，未重启'; }
}
apply_local() {
  [[ $action == authorize-local ]] || return 0
  [[ -n $local_stage ]] && cmp -s "$local_stage/original" "$config" || die '本机配置已改变，停止授权'
  local_changed=yes
  mv -T "$local_stage/new" "$config"
}
rollback_local() {
  if [[ $local_changed == yes ]]; then
    mv -T "$local_stage/original" "$config" || die "未能回退，请检查 $local_stage/original"
    local_changed=no
  fi
  finish_local
}
name="astelo-$tag-linux-$arch"
repo=https://github.com/riyan6/Astelo/releases/download/$tag
fetch_package() {
  local file
  for file in SHA256SUMS "$name.tar.gz"; do
    curl -q -fsSL --proto '=https' --proto-redir '=https' --retry 3 --connect-timeout 15 --max-time 180 "$repo/$file" -o "$file"
  done
  awk -v f="$name.tar.gz" '$2==f {print}' SHA256SUMS | sha256sum -c -
}
if [[ $init == openrc ]]; then
  package_dir=$(mktemp -d "$base/.openrc-package.XXXXXXXX")
  trap 'rm -rf -- "$package_dir"' EXIT
  (
    cd "$package_dir"
    fetch_package
    tar xzf "$name.tar.gz" --no-same-owner "$name/astelo-agent" "$name/deploy/openrc" "$name/VERSION"
  )
  dir="$package_dir/$name"
  chmod 0711 "$package_dir"
  chmod 0755 "$dir" "$dir/astelo-agent"
  [[ $(su-exec astelo-agent:astelo-agent "$dir/astelo-agent" --version) == "$tag" ]] || die 'Agent 版本不符'
  source "$dir/deploy/openrc/agent.sh"
  openrc_maintain "$dir" "$action"
  exit 0
fi
marker=$base/.agent-uninstalled
unitsha=214abd9419b5c55c4ecb8459b4cb69e7aeaead5d86169780fc148e7f4cbd3894
dropsha=c3a8e0992a2d4bb9c58f8d9b34f1e71db319c7275b0ffb61f4e7c20bb990697c
info() { systemctl show --value -p "$1" "$service"; }
fingerprint() { sha256sum "$1" | cut -d' ' -f1; }
stock() {
  local overrides
  [[ $(info FragmentPath) == "$unit" && $(info NeedDaemonReload) == no &&
     $(fingerprint "$unit") == "$unitsha" ]] || return 1
  overrides=$(info DropInPaths) || return 1
  if [[ -n $overrides || -e $drop || -L $drop ]]; then
    [[ $overrides == "$drop" && ! -L $drop && $(fingerprint "$drop") == "$dropsha" ]] || return 1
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
# Only a verified removal marker may authorize recreating a missing unit.
removed=no
active=no
low=no
absent() {
  [[ ! -e $service && ! -L $service && ! -e $unit && ! -L $unit && ! -e $drop && ! -L $drop &&
     $(info LoadState || true) == not-found && -z $(info DropInPaths || true) ]]
}
if [[ -e $marker || -L $marker ]]; then
  [[ $action == redeploy || $action == uninstall ]] || die '请从面板复制原机部署命令'
  [[ -f $marker && ! -L $marker && $(stat -c '%u:%a' "$marker") == 0:600 ]] || die '卸载记录不是 root 所有的 0600 普通文件'
  absent || die '请检查是否存在其他 Agent 服务或覆盖文件，未执行重装'
  read -r saved low < "$marker"
  [[ $saved == "$identity" && ( $low == yes || $low == no ) ]] || die '卸载记录与原机身份不符'
  if [[ $action == uninstall ]]; then echo '已经卸载，保留原机身份'; exit 0; fi
  removed=yes
  stamp=$(sha256sum "$config" "$token" "$marker")
else
  [[ -f $unit && ! -L $unit && -f $service && ! -L $service && $(stat -c '%u:%a' "$service") == 0:755 ]] && stock || die '非默认安装、服务有未重载修改或缺少卸载记录'
  [[ ! -e $drop ]] || low=yes
  pid=$(info MainPID)
  if running "$pid"; then
    active=yes
  elif [[ $action == upgrade || $action == authorize-local || $pid != 0 || ! $(info ActiveState) =~ ^(inactive|failed)$ ]]; then
    die 'Agent 状态异常，请先排查'
  fi
  if [[ $action == upgrade ]]; then listeners "$pid" || die '原 Agent 未正常监听或存在未应用配置，请先排查'; fi
  old=$(runuser -u astelo-agent -- "$base/$service" --version)
  case $old in
    "$tag") if [[ $action == upgrade ]]; then echo "已是 $tag，未重启"; exit 0; fi ;;
    v0.1.0-beta.[1-8]) ;;
    *) die "不支持从 $old 操作，请手动核对版本" ;;
  esac
  stamp=$(sha256sum "$config" "$token" "$unit" "$service")
fi
if [[ $action == uninstall ]]; then
  # Never remove user-supplied overrides, state or secrets.
  enabled=$(info UnitFileState)
  [[ $enabled == enabled || $enabled == disabled ]] || die '请先检查服务自启动设置'
  echo '正在卸载本机 Agent，现有连接将断开。'
  recovery=$(mktemp -d "$base/.agent-removal.XXXXXXXX")
  cp -p "$unit" "$recovery/unit"
  if [[ $low == yes ]]; then cp -p "$drop" "$recovery/drop"; fi
  undo_remove() {
    trap - EXIT HUP INT TERM
    echo "卸载未完成，正在恢复。备份：$recovery" >&2
    if [[ -f $recovery/program ]]; then mv -T "$recovery/program" "$service"; fi
    cp -p "$recovery/unit" "$unit"
    if [[ $low == yes ]]; then cp -p "$recovery/drop" "$drop"; fi
    if [[ -f $marker ]]; then unlink "$marker"; fi
    systemctl daemon-reload
    if [[ $enabled == enabled ]]; then systemctl enable "$service"; fi
    if [[ $active == yes ]]; then systemctl start "$service"; fi
    exit 1
  }
  trap undo_remove EXIT
  trap 'exit 1' HUP INT TERM
  systemctl disable --now "$service"
  [[ $(info MainPID) == 0 ]]
  if [[ $low == yes ]]; then unlink "$drop"; fi
  unlink "$unit"
  mv -T "$service" "$recovery/program"
  systemctl daemon-reload
  absent || die '检测到其他 Agent 单元，请人工检查'
  # Default ACLs on /opt can override umask. Pin the marker permissions explicitly.
  printf '%s %s\n' "$identity" "$low" > "$recovery/marker"
  install -m 0600 "$recovery/marker" "$marker"
  unlink "$recovery/marker"
  [[ $(stat -c '%u:%a' "$marker") == 0:600 ]] || die '无法验证卸载记录权限'
  trap - EXIT HUP INT TERM
  unlink "$recovery/program"
  unlink "$recovery/unit"
  if [[ $low == yes ]]; then unlink "$recovery/drop"; fi
  rmdir "$recovery"
  echo '已卸载 Agent，保留原机配置、凭据和状态。面板仍保留绑定，稍后显示离线；在原机运行部署命令可恢复。'
  exit 0
fi
work=$(mktemp -d "$base/.agent-upgrade.XXXXXXXX")
chmod 0711 "$work"
echo "正在校验 $name，稍后重启入口会中断现有连接。"
(
  cd "$work"
  fetch_package
  tar xOf "$name.tar.gz" "$name/$service" > new
  chmod 0755 new
  [[ $(runuser -u astelo-agent -- "$work/new" --version) == "$tag" ]] || die '版本不符'
  runuser -u astelo-agent -- "$work/new" --config "$config" check-config
  if [[ $removed == yes ]]; then
    tar xOf "$name.tar.gz" "$name/deploy/systemd/$service.service" > unit
    [[ $(fingerprint unit) == "$unitsha" ]]
    if [[ $low == yes ]]; then
      tar xOf "$name.tar.gz" "$name/deploy/low-port.conf" > drop
      [[ $(fingerprint drop) == "$dropsha" ]]
    fi
  fi
  unlink "$name.tar.gz"
)
origin=$(jq -er '.serverUrl' "$config")
ca=$(jq -r '.caFile // empty' "$config")
args=()
if [[ -n $ca ]]; then args=(--cacert "$ca"); fi
[[ $(curl -q -sS --proto '=https' "${args[@]}" --max-time 8 -o /dev/null -w '%{http_code}' "$origin/readyz") == 200 ]] || die '管理端未就绪，未重启'
if [[ $removed == yes ]]; then
  absent && [[ $(sha256sum "$config" "$token" "$marker") == "$stamp" ]] || die '预检期间卸载状态发生变化'
else
  stock && [[ $(info MainPID) == "$pid" && $(sha256sum "$config" "$token" "$unit" "$service") == "$stamp" ]] || die '预检期间原服务发生变化，未重启'
  if [[ $active == yes ]]; then running "$pid" || die '原服务发生变化'; fi
  if [[ $action == upgrade ]]; then listeners "$pid" || die '监听发生变化，未重启'; fi
  cp -p "$service" "$work/previous"
fi
rollback() {
  trap - EXIT HUP INT TERM
  if [[ $removed == yes ]]; then
    echo '本次重装未确认，保留本机身份并恢复卸载状态。' >&2
    if [[ -f $unit ]]; then
      systemctl daemon-reload
      systemctl disable --now "$service" || die '无法停止重装服务，请人工检查'
      unlink "$unit"
    fi
    if [[ $low == yes && -f $drop ]]; then unlink "$drop"; fi
    if [[ -f $service ]]; then unlink "$service"; fi
    systemctl daemon-reload
    exit 1
  fi
  echo "升级未确认，正在恢复 $old。原程序：$work/previous" >&2
  systemctl stop "$service" || die '无法停止服务，请人工检查'
  rollback_local
  cp -p "$work/previous" "$work/restore"
  mv -T "$work/restore" "$service"
  if [[ $active != yes ]]; then echo "已恢复旧文件，保持停止状态"; exit 1; fi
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
trap 'finish_local' EXIT
prepare_local "$work/new"
if [[ $action == authorize-local ]]; then
  stock && running "$pid" && [[ $(sha256sum "$config" "$token" "$unit" "$service") == "$stamp" ]] || die '确认期间服务或配置已变化，未重启'
fi
trap rollback EXIT
trap 'exit 1' HUP INT TERM
if [[ $removed == no ]]; then systemctl stop "$service"; fi
apply_local
mv -T "$work/new" "$service"
if [[ $removed == yes ]]; then
  install -m 0644 "$work/unit" "$unit"
  if [[ $low == yes ]]; then
    mkdir -p -m 0755 "$unit.d"
    install -m 0644 "$work/drop" "$drop"
  fi
  systemctl daemon-reload
  stock || die '不能加载原机服务'
  systemctl enable "$service"
fi
systemctl start "$service"
invocation=$(info InvocationID)
[[ $invocation =~ ^[a-f0-9]{32}$ ]] || die '无法识别服务启动实例'
for i in {1..25}; do
  p=$(info MainPID)
  if running "$p" && listeners "$p" &&
      journalctl -q -o cat --no-pager "_SYSTEMD_INVOCATION_ID=$invocation" | grep -E '(^| )initial sync ready$' >/dev/null &&
      [[ $(info InvocationID) == "$invocation" ]]; then
    if [[ $removed == yes ]]; then
      unlink "$marker"
      trap - EXIT HUP INT TERM
      echo "入口 $tag 已恢复，已确认本次同步和监听。"
      exit 0
    fi
    trap - EXIT HUP INT TERM
    finish_local
    echo "入口 $old → $tag，已确认本次同步和监听。原程序：$work/previous"
    exit 0
  fi
  sleep 1
done
die '未确认新进程的首次同步及监听'

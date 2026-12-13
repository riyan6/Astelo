#!/usr/bin/env bash
# Sourced only from the verified release by install.sh or upgrade-agent.sh.
or_run=/run/astelo-agent
or_service=/etc/init.d/astelo-agent
or_program=/opt/astelo/astelo-agent
or_launch=/opt/astelo/astelo-agent-launch
or_marker=/opt/astelo/.agent-uninstalled
or_link=/etc/runlevels/default/astelo-agent
or_cfg=/etc/astelo-agent/config.json
or_db=/var/lib/astelo-agent/state.json

or_absent() { [[ ! -e $1 && ! -L $1 ]]; }
or_owned() { [[ -f $1 && ! -L $1 && $(stat -c '%u:%a' "$1") == "0:$2" ]]; }
or_rc() { rc-service astelo-agent "$@" 9<&-; }
or_guard() {
  local path
  [[ -s /run/openrc/softlevel && -x /sbin/openrc-run && -x /sbin/supervise-daemon ]] || die '需要运行中的 Alpine OpenRC 和 supervise-daemon'
  for path in /opt /opt/astelo "$or_run"; do
    if ! or_absent "$path"; then
      [[ -d $path && ! -L $path && $(stat -c %u "$path") == 0 && $(stat -c %a "$path") =~ ^[57][0154][0154]$ ]] || die "不安全的目录：$path"
    fi
  done
  for path in /etc/conf.d/astelo-agent /etc/conf.d/astelo-agent.* /etc/runlevels/*/astelo-agent; do
    [[ $path == "$or_link" ]] || or_absent "$path" || die "请人工核对自定义 OpenRC 设置：$path"
  done
}
or_no_files() {
  local path
  for path in "$or_link" "$or_service" "$or_program" "$or_launch"; do
    or_absent "$path" || die "$path 已存在，未覆盖"
  done
}
or_caps() {
  local caps=-all expect=0000000000000000
  if (( $1 < 1024 )); then caps+=,+net_bind_service; expect=0000000000000400; fi
  # Validate the exact privilege transition before redeeming a one-time ticket.
  setpriv --reuid=nobody --regid=nobody --clear-groups --no-new-privs \
    --bounding-set="$caps" --inh-caps="$caps" --ambient-caps="$caps" --reset-env \
    awk -v mask="$expect" '
      /^Cap(Eff|Bnd|Amb):/ && "c"$2=="c"mask {n++}
      /^NoNewPrivs:/ && $2==1 {ok=1}
      END{exit !(ok&&n==3)}' /proc/self/status ||
      die '当前系统不能安全降权或授予所需的低端口权限，拒绝以 root 运行 Agent'
}
openrc_preflight() {
  or_guard
  or_no_files
  or_absent "$or_marker" || die '发现卸载记录，请从面板复制原机部署命令'
  [[ -f $1/deploy/openrc/astelo-agent && -f $1/deploy/openrc/launch ]] || die '发布包中缺少 OpenRC 服务'
  if id astelo-agent >/dev/null 2>&1 || grep -q '^astelo-agent:' /etc/group; then
    die '已存在 astelo-agent 用户或组，首次安装不会复用其他账户'
  fi
  or_caps "$2"
}

or_running() {
  local p=$1 parent
  [[ $p =~ ^[1-9][0-9]*$ && -s $or_run/supervisor.pid && -s $or_run/agent.pid &&
     $(<"$or_run/agent.pid") == "$p" && /proc/$p/exe -ef $or_program ]] || return 1
  parent=$(<"$or_run/supervisor.pid")
  [[ $parent =~ ^[1-9][0-9]*$ && /proc/$parent/exe -ef /sbin/supervise-daemon ]] || return 1
  awk -v u="$(id -u astelo-agent)" -v parent="$parent" -v cap="$or_mask" '
    /^PPid:/ && $2==parent {ok++}
    /^Uid:/ && $2==u && $3==u && u!=0 {ok++}
    /^NoNewPrivs:/ && $2==1 {ok++}
    /^Cap(Eff|Bnd|Amb):/ && "c"$2=="c"cap {ok++}
    END{exit ok!=6}' "/proc/$p/status" && or_rc status >/dev/null 2>&1
}
or_listeners() {
  local ports port sockets
  [[ -f $or_db && ! -L $or_db ]] || return 1
  ports=$(jq -er --slurpfile cfg "$or_cfg" '
    select(.Binding==$cfg[0].bindingId and .Current!=null and .Rejected==null and
           .Snapshot.lineUid==$cfg[0].lineUid and .Snapshot.revision==.Current.revision) |
    .Snapshot.listeners | map(.port) | join(" ")' "$or_db") || return 1
  sockets=$(ss -H -ltnp) || return 1
  for port in $ports; do
    awk -v port="$port" -v pid="$1" '$4~":" port "$" && index($0,"pid=" pid ","){ok=1} END{exit !ok}' <<< "$sockets" || return 1
  done
}
or_ready() {
  local i p
  for i in {1..25}; do
    if [[ -s $or_run/agent.pid ]]; then
      p=$(<"$or_run/agent.pid")
      if or_running "$p" && [[ /proc/$p/fd/2 -ef $or_run/current.log ]] &&
          grep -Eq '(^| )initial sync ready$' "$or_run/current.log" && or_listeners "$p" && or_running "$p"; then return 0; fi
    fi
    sleep 1
  done
  echo '未确认本次进程的同步和监听，请检查 rc-service astelo-agent status 和 /run/astelo-agent/current.log' >&2
  return 1
}
or_load_caps() {
  or_mask=0000000000000000
  local first_port
  first_port=$(jq -er '[.allowedPorts[][0]] | min' "$or_cfg")
  if (( first_port < 1024 )); then or_mask=0000000000000400; fi
}
or_unit_files() {
  install -m 0755 "$1/deploy/openrc/launch" "$or_launch"
  install -m 0755 "$1/deploy/openrc/astelo-agent" "$or_service"
}
openrc_install() {
  or_no_files
  addgroup -S astelo-agent
  adduser -S -D -H -h /var/lib/astelo-agent -s /sbin/nologin -G astelo-agent astelo-agent
  install -d -m 0755 /opt/astelo
  install -d -m 0750 -g astelo-agent /etc/astelo-agent
  install -d -m 0700 -o astelo-agent -g astelo-agent /var/lib/astelo-agent
  install -m 0755 "$1/astelo-agent" "$or_program"
  install -m 0600 -o astelo-agent -g astelo-agent "$4" /etc/astelo-agent/agent.token
  install -m 0640 -g astelo-agent "$3" "$or_cfg"
  su-exec astelo-agent:astelo-agent "$or_program" --config "$or_cfg" check-config
  or_unit_files "$1"
  or_load_caps
  rc-update add astelo-agent default
  or_rc start
  or_ready || exit 2
  echo 'OpenRC 已启用自启动，Agent 已确认首次同步和监听。'
}

or_stock() {
  or_owned "$or_service" 755 && or_owned "$or_program" 755 && or_owned "$or_launch" 755 &&
    cmp -s "$or_service" "$1/deploy/openrc/astelo-agent" && cmp -s "$or_launch" "$1/deploy/openrc/launch"
}
or_inactive() {
  local rc=0
  or_rc status >/dev/null 2>&1 || rc=$?
  [[ $rc == 3 && ! -s $or_run/supervisor.pid ]] || return 1
  if [[ -s $or_run/agent.pid ]]; then
    local p
    p=$(<"$or_run/agent.pid")
    [[ $p =~ ^[1-9][0-9]*$ && ! /proc/$p/exe -ef $or_program ]] || return 1
  fi
}
or_stop() {
  if ! or_inactive; then or_rc stop || return 1; fi
  or_inactive
}
or_disable() {
  if [[ -L $or_link ]]; then rc-update del astelo-agent default || return 1; fi
  or_absent "$or_link"
}
or_undo() {
  trap - EXIT HUP INT TERM
  echo "未能完成操作，正在恢复原机状态。备份：$or_backup" >&2
  if [[ -f $or_service ]]; then
    or_stop || die '无法停止服务，请人工核对'
    if [[ $or_enabled == no ]]; then or_disable || die '未能恢复开机设置'; fi
  fi
  rollback_local
  if [[ $or_removed == yes ]]; then
    rm -f -- "$or_program" "$or_launch" "$or_service"
    echo '已恢复卸载状态，配置和凭据保留。' >&2
  else
    install -m 0755 "$or_backup/program" "$or_program"
    install -m 0755 "$or_backup/launch" "$or_launch"
    install -m 0755 "$or_backup/service" "$or_service"
    if [[ $or_enabled == yes && ! -L $or_link ]]; then rc-update add astelo-agent default; fi
    if [[ $or_action == uninstall && -f $or_marker ]]; then unlink "$or_marker"; fi
    if [[ $or_active == yes ]]; then
      or_rc start || die '已恢复旧文件，启动失败，请人工检查'
      or_ready || die '已恢复旧文件，尚未确认同步，请检查管理端连接'
    fi
    echo '已恢复原服务。' >&2
  fi
  exit 1
}

# Run the transaction in a subshell; the caller owns the download cleanup and flock.
openrc_maintain() (
  set -euo pipefail
  or_dir=$1
  or_action=$2
  or_guard
  or_load_caps
  or_removed=no or_active=no or_enabled=no
  or_stamp=$(sha256sum "$config" "$token")
  if ! or_absent "$or_marker"; then
    or_no_files
    or_owned "$or_marker" 600 || die '无效的 OpenRC 卸载记录'
    [[ $or_action == redeploy || $or_action == uninstall ]] || die '请从面板复制原机部署命令'
    [[ $(<"$or_marker") == "openrc $identity $or_mask" ]] || die '原机绑定或端口权限不匹配'
    if [[ $or_action == uninstall ]]; then echo '已经卸载，保留原机身份'; exit 0; fi
    or_removed=yes
  else
    or_stock "$or_dir" || die 'OpenRC 服务已有自定义修改，未覆盖'
    if ! or_absent "$or_link"; then
      [[ -L $or_link && $or_link -ef $or_service ]] || die '自启动项与原安装不符'
      or_enabled=yes
    fi
    if [[ -s $or_run/agent.pid ]] && or_running "$(<"$or_run/agent.pid")"; then
      or_active=yes
      or_pid=$(<"$or_run/agent.pid")
    elif ! or_inactive || [[ $or_action == upgrade || $or_action == authorize-local ]]; then
      die 'Agent 状态异常，请检查 rc-service astelo-agent status'
    fi
    if [[ $or_action == upgrade ]]; then or_listeners "$or_pid" || die '当前监听未就绪'; fi
    or_old=$(su-exec astelo-agent:astelo-agent "$or_program" --version)
    case "$or_old" in
      "$tag") if [[ $or_action == upgrade ]]; then echo "已是 $tag，未重启"; exit 0; fi ;;
      *) die "非受支持的 OpenRC 版本：$or_old" ;;
    esac
    or_bin_stamp=$(sha256sum "$or_program")
  fi

  if [[ $or_action != uninstall ]]; then
    su-exec astelo-agent:astelo-agent "$or_dir/astelo-agent" --config "$config" check-config
    or_origin=$(jq -er '.serverUrl' "$config")
    or_ca=$(jq -r '.caFile // empty' "$config")
    or_args=()
    if [[ -n $or_ca ]]; then or_args=(--cacert "$or_ca"); fi
    [[ $(curl -q -sS --proto '=https' "${or_args[@]}" --max-time 8 -o /dev/null -w '%{http_code}' "$or_origin/readyz") == 200 ]] || die '管理端未就绪，未重启'
    prepare_local "$or_dir/astelo-agent"
    trap 'finish_local' EXIT
  fi
  [[ $(sha256sum "$config" "$token") == "$or_stamp" ]] || die '本机配置已变化，未重启'
  or_guard
  or_backup=$(mktemp -d "$base/.openrc-backup.XXXXXXXX")
  chmod 0700 "$or_backup"
  if [[ $or_removed == yes ]]; then
    or_no_files
    [[ $(<"$or_marker") == "openrc $identity $or_mask" ]] || die '卸载记录已改变'
  else
    or_stock "$or_dir" && [[ $(sha256sum "$or_program") == "$or_bin_stamp" ]] || die '原机程序已变化'
    if [[ $or_active == yes ]]; then or_running "$or_pid" || die 'Agent 已发生变化'; else or_inactive || die 'Agent 已启动'; fi
    cp -p "$or_program" "$or_backup/program"
    cp -p "$or_launch" "$or_backup/launch"
    cp -p "$or_service" "$or_backup/service"
  fi
  trap or_undo EXIT
  trap 'exit 1' HUP INT TERM
  if [[ $or_active == yes ]]; then or_stop || die '原进程未正常停止'; fi
  if [[ $or_action == uninstall ]]; then
    or_disable || die '无法移除自启动'
    unlink "$or_service"
    unlink "$or_program"
    unlink "$or_launch"
    printf 'openrc %s %s\n' "$identity" "$or_mask" > "$or_backup/marker"
    install -m 0600 "$or_backup/marker" "$or_marker"
    or_owned "$or_marker" 600 || die '无法核对卸载记录'
    trap - EXIT HUP INT TERM
    rm -rf -- "$or_backup"
    echo '已卸载 OpenRC Agent，保留原机配置、绑定及状态。'
    exit 0
  fi
  apply_local
  install -m 0755 "$or_dir/astelo-agent" "$or_backup/new"
  mv -T "$or_backup/new" "$or_program"
  if [[ $or_removed == yes ]]; then
    or_unit_files "$or_dir"
    rc-update add astelo-agent default
  fi
  or_rc start
  or_ready || die '新进程未就绪'
  if [[ $or_removed == yes ]]; then unlink "$or_marker"; fi
  trap - EXIT HUP INT TERM
  finish_local
  rm -rf -- "$or_backup"
  echo "入口 $tag 已启动，确认本次同步和监听。"
)

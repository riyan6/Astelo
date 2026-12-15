#!/bin/sh
# The release builder appends the exact install and maintenance scripts.
set +x
set -eu
umask 077

die() { printf 'Astelo: %s\n' "$*" >&2; exit 1; }

confirm_dependencies() {
  printf '需要安装依赖：%s。输入 y 继续：' "$*" >&2
  # 首次安装票据占用 stdin，依赖确认只从实际终端读，不会吞掉票据。
  IFS= read -r answer </dev/tty && [ "$answer" = y ] ||
    die '未安装依赖，没有改动 Agent'
}

check_platform() {
  [ "$(id -u)" = 0 ] && [ "$(uname -s)" = Linux ] || die '请在入口机用 root 运行'
  case $(uname -m) in
    x86_64|amd64|aarch64|arm64) ;;
    *) die '仅支持 Linux amd64 和 arm64' ;;
  esac
  if [ -f /etc/alpine-release ]; then
    [ -s /run/openrc/softlevel ] && [ ! -d /run/systemd/system ] &&
      command -v rc-service >/dev/null && command -v rc-update >/dev/null || die '需要运行中的 Alpine OpenRC'
    platform=openrc
  else
    [ -d /run/systemd/system ] && command -v systemctl >/dev/null || die '需要运行中的 systemd'
    platform=systemd
  fi
}

check_action() {
  [ "$#" -eq 2 ] || die '请从面板复制完整命令'
  case $1 in
    join)
      case $2 in https://?*) ;; *) die '请使用管理端 HTTPS 地址' ;; esac
      for p in /opt/astelo/astelo-agent /opt/astelo/.agent-uninstalled /etc/astelo-agent /var/lib/astelo-agent /etc/init.d/astelo-agent /etc/systemd/system/astelo-agent.service; do
        [ ! -e "$p" ] && [ ! -L "$p" ] || die '本机已有 Agent 或保留的绑定，请使用原线路的部署命令，不会覆盖'
      done
      ;;
    redeploy|uninstall)
      [ "${#2}" -eq 64 ] || die '请从面板复制完整命令'
      case $2 in *[!0-9a-f]*) die '请从面板复制完整命令' ;; esac
      [ -f /etc/astelo-agent/config.json ] && [ ! -L /etc/astelo-agent/config.json ] ||
        die '找不到原机绑定，请在对应入口执行；首次安装请用未绑定线路的部署命令'
      ;;
    *) die '请从面板复制部署或卸载命令' ;;
  esac
}

check_dependencies() {
  missing=
  if [ "$platform" = openrc ]; then
    for pkg in bash ca-certificates curl jq tar gzip coreutils iproute2-minimal iproute2-ss flock setpriv su-exec; do
      apk info -e "$pkg" >/dev/null 2>&1 || missing="$missing $pkg"
    done
    if [ -n "$missing" ]; then
      confirm_dependencies "apk add --no-cache$missing"
      # shellcheck disable=SC2086
      apk add --no-cache $missing
    fi
  elif [ "$1" = join ]; then
    for cmd in bash curl jq tar gzip sha256sum ip ss flock runuser useradd getent; do
      command -v "$cmd" >/dev/null || missing="$missing $cmd"
    done
    if [ -n "$missing" ]; then
      command -v apt-get >/dev/null || die "缺少依赖：$missing"
      packages='bash ca-certificates curl jq tar gzip coreutils util-linux iproute2 passwd libc-bin'
      confirm_dependencies "apt-get install $packages"
      apt-get update
      # shellcheck disable=SC2086
      DEBIAN_FRONTEND=noninteractive apt-get install -y $packages
      for cmd in bash curl jq tar gzip sha256sum ip ss flock runuser useradd getent; do
        command -v "$cmd" >/dev/null || die "依赖安装后仍找不到 $cmd"
      done
    fi
  fi
}

main() {
  check_platform
  check_action "$@"
  check_dependencies "$1" </dev/null
  tmpdir=$(mktemp -d)
  trap 'rm -rf -- "$tmpdir"' 0
  trap 'exit 1' HUP INT TERM
  if [ "$1" = join ]; then
    astelo_install_payload > "$tmpdir/install.sh"
    bash "$tmpdir/install.sh" join --server "$2"
  else
    # 维护脚本已根据本机运行/停止/已卸载状态选择处理方式，并校验原绑定。
    astelo_maintenance_payload > "$tmpdir/upgrade-agent.sh"
    bash "$tmpdir/upgrade-agent.sh" "$@"
  fi
}

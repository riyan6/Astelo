#!/usr/bin/env bash
# Install files only. Configuration and service activation are explicit steps.
set -euo pipefail
cd "$(dirname "$0")/.."
[[ $EUID == 0 && $(uname -s) == Linux ]] || { echo '请在 Linux 上以 root 执行' >&2; exit 1; }
case "${1:-}" in
  server) account=astelo; config=server.json; test -s dist/index.html ;;
  agent) account=astelo-agent; config=config.json ;;
  *) echo '用法: bash deploy/install.sh server|agent' >&2; exit 2 ;;
esac
role=$1
service=astelo-$role
base=/opt/astelo
etc=/etc/$account
state=/var/lib/$account
for cmd in systemctl getent useradd runuser install; do command -v "$cmd" >/dev/null; done
test -d /run/systemd/system
if [[ $role == server ]]; then
  version=$(systemctl --version | awk 'NR==1 {print $2}')
  [[ $version =~ ^[0-9]+$ && $version -ge 247 ]] || { echo '管理端需要 systemd 247 或更高版本' >&2; exit 1; }
fi
test -s VERSION && test "$(./"$service" --version)" = "$(cat VERSION)" || { echo '请使用对应架构的 Release 解压目录' >&2; exit 1; }
for path in "$base/$service" "$etc" "$state" "/etc/systemd/system/$service.service"; do
  if [[ -e $path || -L $path ]]; then
    echo "已有 $path。为避免覆盖，已停止。升级请参阅 deployment.md。" >&2
    exit 1
  fi
done
if [[ $role == server && ( -e $base/dist || -L $base/dist ) ]]; then
  echo '已有静态目录，停止安装。' >&2
  exit 1
fi
if ! getent passwd "$account" >/dev/null; then
  useradd --system --user-group --no-create-home --home-dir "$state" --shell /usr/sbin/nologin "$account"
fi
[[ $(id -gn "$account") == "$account" && $(id -u "$account") != 0 ]]
install -d -m 0755 "$base"
install -d -m 0750 -g "$account" "$etc"
install -d -m 0700 -o "$account" -g "$account" "$state"
install -m 0755 "$service" "$base/$service"
install -m 0640 -g "$account" "deploy/examples/$role.json" "$etc/$config"
install -m 0644 "deploy/systemd/$service.service" /etc/systemd/system/
if [[ $role == server ]]; then
  cp -R dist "$base/"
  chown -R root:root "$base/dist"
  chmod -R u=rwX,go=rX "$base/dist"
fi
systemctl daemon-reload
echo "已安装 $service。请按 deployment.md 完成 $etc/$config 的配置后启动服务。"

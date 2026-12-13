#!/usr/bin/env bash
# Default systemd Server only. Run manually as root during a maintenance window.
set -euo pipefail
umask 077
tag=v0.1.0-beta.3
base=/opt/astelo
config=/etc/astelo/server.json
db=/var/lib/astelo/server.db
unit=/etc/systemd/system/astelo-server.service
service=astelo-server
url=http://127.0.0.1:8080
die() { echo "Astelo: $*" >&2; exit 1; }
panel=no
if [[ $# == 1 && $1 == --enable-panel-approval ]]; then panel=yes; shift; fi
[[ $# == 0 && $EUID == 0 && $(uname -s) == Linux ]] || die '请在管理机使用 root 执行 bash upgrade-server.sh [--enable-panel-approval]'
case $(uname -m) in
  x86_64|amd64) arch=amd64 ;;
  aarch64|arm64) arch=arm64 ;;
  *) die '不支持当前 CPU 架构' ;;
esac
for cmd in curl jq tar sha256sum runuser systemctl flock cmp; do
  command -v "$cmd" >/dev/null || die "缺少 $cmd"
done
cd "$base"
exec 9< .
flock -n 9 || die '另一个升级正在进行'
for path in "$base" "$service" dist "$config" "$db" "$unit"; do
  [[ -e $path && ! -L $path ]] || die "需要默认安装路径：$path"
done
[[ -s dist/index.html && -s $db && -x $service ]] || die '安装不完整'
jq -e '.listen=="127.0.0.1:8080" and .database=="/var/lib/astelo/server.db" and .staticDir=="/opt/astelo/dist"' "$config" >/dev/null || die '自定义配置请手动升级'
[[ $(systemctl show -p FragmentPath --value "$service") == "$unit" ]] || die '非默认 systemd unit'
old=$(./"$service" --version)
case $old in
  "$tag")
    [[ $panel == no ]] || die '已经升级。请按 docs/panel-approval.md 单独启用网页审核。'
    echo "已是 $tag"; exit 0 ;;
  v0.1.0-beta.1|v0.1.0-beta.2) ;;
  *) die "不支持从 $old 升级，请查阅对应版本说明" ;;
esac
signer=astelo-signer.service
signerUnit=/etc/systemd/system/$signer
socket=/run/astelo-signer/approval.sock
if [[ $panel == yes ]]; then
  key=/root/astelo-secrets/approval.key
  [[ -f $key && ! -L $key && $(stat -c '%u:%a:%s' "$key") =~ ^0:(400|600):64$ ]] || die '请检查原始管理机签名私钥、归属和权限'
  version=$(systemctl --version | awk 'NR==1 {print $2}')
  [[ $version =~ ^[0-9]+$ && $version -ge 247 ]] || die '网页审核需要 systemd 247 或更高版本'
  [[ ! -e $signerUnit && ! -L $signerUnit && ! -e $socket && $(systemctl show -p LoadState --value "$signer") == not-found ]] || die '已存在签名服务，请手动检查'
fi
ready() {
  systemctl is-active --quiet "$service" &&
    [[ $(curl --noproxy '*' -sS --max-time 3 -o /dev/null -w '%{http_code}' "$url/readyz") == 200 ]] &&
    curl --noproxy '*' -fsS --max-time 5 "$url/" | cmp -s - dist/index.html
}
ready || die '原服务或页面未就绪，请先排查'
work=$(mktemp -d "$base/.upgrade.XXXXXXXX")
name="astelo-$tag-linux-$arch"
repo="https://github.com/riyan6/Astelo/releases/download/$tag"
echo "下载并校验 $name，备份目录：$work"
(
  cd "$work"
  for file in SHA256SUMS "$name.tar.gz"; do
    curl -fsSL --proto '=https' --proto-redir '=https' --retry 3 --connect-timeout 15 --max-time 180 "$repo/$file" -o "$file"
  done
  awk -v f="$name.tar.gz" '$2==f {print}' SHA256SUMS | sha256sum -c -
  tar xzf "$name.tar.gz" --no-same-owner "$name/$service" "$name/dist" "$name/deploy/systemd/$service.service" "$name/deploy/systemd/$signer"
  [[ -s $name/dist/index.html && -x $name/$service && $("$name/$service" --version) == "$tag" ]] || die '发布包不完整或版本不符'
  cmp -s "$unit" "$name/deploy/systemd/$service.service" || die '服务单元不同，请手动升级'
  chmod 0755 "$name/$service"
  chmod -R u=rwX,go=rX "$name/dist"
  mkdir backup
  cp -p "$config" "$unit" backup/
)
backup=$work/backup
# 只在同一文件系统中移动程序和页面。回滚绝不覆盖数据库或签名密钥。
rollback() {
  trap - EXIT HUP INT TERM
  echo "升级未完成，正在恢复原版；备份：$backup" >&2
  systemctl stop "$service" || die '无法停止服务，请手动检查'
  for item in "$service" dist; do
    if [[ -e $backup/$item ]]; then
      if [[ -e $item ]]; then mv -T "$item" "$work/failed-$item"; fi
      mv -T "$backup/$item" "$item"
    fi
  done
  systemctl start "$service"
  exit 1
}
trap rollback EXIT
trap 'exit 1' HUP INT TERM
systemctl stop "$service"
# 停服后复制 SQLite 主库与可能仍存在的 WAL；升级期间勿运行其他写库命令。
cp -p "$db" "$backup/"
if [[ -e $db-wal ]]; then cp -p "$db-wal" "$backup/"; fi
for item in "$service" dist; do
  mv -T "$item" "$backup/$item"
  mv -T "$work/$name/$item" "$item"
done
runuser -u astelo -- "$base/$service" --config "$config" check-config
systemctl start "$service"
for _attempt in {1..15}; do
  if ready && [[ $(./"$service" --version) == "$tag" ]]; then
    trap - EXIT HUP INT TERM
    echo "管理端 $old → $tag，页面与 /readyz 正常。请强制刷新浏览器。备份：$backup"
    break
  fi
  if [[ $_attempt == 15 ]]; then die '新版本验证失败'; fi
  sleep 1
done

[[ $panel == yes ]] || exit 0
# 到此管理端升级已成功。可选签名服务独立安装，失败时只撤销本次启用。
cleanup_signer() {
  trap - EXIT HUP INT TERM
  echo "管理端已升级到 $tag，但网页审核启用失败，正在撤销签名服务。" >&2
  systemctl disable --now "$signer" || systemctl stop "$signer" || die '请立即检查签名服务状态'
  unlink "$signerUnit"
  systemctl daemon-reload
  exit 1
}
install -m 0644 "$work/$name/deploy/systemd/$signer" "$signerUnit"
trap cleanup_signer EXIT
trap 'exit 1' HUP INT TERM
systemctl daemon-reload
systemctl enable --now "$signer"
for _ in {1..10}; do
  if systemctl is-active --quiet "$signer" && [[ -S $socket ]] && runuser -u astelo -- test -w "$socket"; then
    trap - EXIT HUP INT TERM
    echo '签名服务已就绪，请在面板核对待审核目标后再确认。'
    exit 0
  fi
  sleep 1
done
die '签名服务未就绪'

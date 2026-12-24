#!/usr/bin/env bash
# Default systemd Server only. Run manually as root during a maintenance window.
set -euo pipefail
umask 077
tag=v0.1.0-beta.20
base=/opt/astelo
config=/etc/astelo/server.json
db=/var/lib/astelo/server.db
unit=/etc/systemd/system/astelo-server.service
service=astelo-server
url=http://127.0.0.1:8080
die() { echo "Astelo: $*" >&2; exit 1; }
# 验证同一发布系列的较早版本，数字比较；每次发版无需手工更新旧版本名单。
supported_beta_source() {
  local from=$1 to=$2 minimum=$3 previous
  [[ $from =~ ^v0\.1\.0-beta\.([1-9][0-9]{0,5})$ ]] || return 1
  previous=${BASH_REMATCH[1]}
  [[ $to =~ ^v0\.1\.0-beta\.([1-9][0-9]{0,5})$ ]] || return 1
  (( previous >= minimum && previous < BASH_REMATCH[1] ))
}
[[ $# == 0 && $EUID == 0 && $(uname -s) == Linux ]] || die '请在管理机使用 root 执行 bash upgrade-server.sh'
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
if [[ $old == "$tag" ]]; then
  echo "已是 $tag"; exit 0
fi
supported_beta_source "$old" "$tag" 1 || die "不支持从 $old 升级，请查阅对应版本说明"
key=/root/astelo-secrets/approval.key
[[ -f $key && ! -L $key && $(stat -c '%u:%a:%s' "$key") =~ ^0:(400|600):64$ ]] || die '请检查原始管理机签名私钥、归属和权限，勿重新生成'
version=$(systemctl --version | awk 'NR==1 {print $2}')
[[ $version =~ ^[0-9]+$ && $version -ge 247 ]] || die '管理端需要 systemd 247 或更高版本'
# 仅迁移原版服务单元。自定义 unit、覆盖文件和密钥路径由管理员手动迁移。
stock_unit() {
  [[ -f $1 && ! -L $1 && $(sha256sum "$1" | awk '{print $1}') == "$2" &&
     -z $(systemctl show -p DropInPaths --value "${1##*/}") ]] || die "非默认单元：$1"
}
case $old in
  v0.1.0-beta.1|v0.1.0-beta.2|v0.1.0-beta.3)
    stock_unit "$unit" 3f75da428824cdd104cc607784f40c4cdfaa494c19a58381fc6432fd8b0f49f1 ;;
  *)
    stock_unit "$unit" 60b0df8fb925ceccb6e0e1d1907ead17143b8ab4c20f1c38f720ac0577d14ca8 ;;
esac
signer=astelo-signer.service
signerUnit=/etc/systemd/system/$signer
had_signer=no
was_active=no
was_enabled=no
if [[ -e $signerUnit || -L $signerUnit ]]; then
  stock_unit "$signerUnit" 965a03bfb44f5347e7693f7026f183b726e7d0fd39934a1ada1500d7a4b2b1e7
  had_signer=yes
  if systemctl is-active --quiet "$signer"; then was_active=yes; fi
  case $(systemctl is-enabled "$signer" || true) in
    enabled) was_enabled=yes ;;
    disabled) ;;
    *) die '签名服务状态不受支持，请手动升级' ;;
  esac
elif [[ $(systemctl show -p LoadState --value "$signer") != not-found ]]; then
  die '检测到非默认签名服务，请手动升级'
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
  tar xzf "$name.tar.gz" --no-same-owner "$name/$service" "$name/dist" "$name/deploy/systemd/$service.service"
  [[ -s $name/dist/index.html && -x $name/$service && $("$name/$service" --version) == "$tag" ]] || die '发布包不完整或版本不符'
  grep -Fxq "LoadCredential=approval.key:$key" "$name/deploy/systemd/$service.service" || die '服务单元缺少原密钥路径'
  chmod 0755 "$name/$service"
  chmod -R u=rwX,go=rX "$name/dist"
  mkdir backup
  cp -p "$config" "$unit" backup/
  if [[ $had_signer == yes ]]; then cp -p "$signerUnit" backup/; fi
)
backup=$work/backup
# 旧版不能打开新版数据库；仅在停服备份完整、开始迁移后才恢复原库。
migrating=no
started=no
db_stamp() {
  local files=("$db")
  if [[ -s $db-wal ]]; then files+=("$db-wal"); fi
  if [[ -s $db-journal ]]; then files+=("$db-journal"); fi
  sha256sum "${files[@]}"
}
rollback() {
  trap - EXIT HUP INT TERM
  echo "升级未完成，正在检查回退条件；备份：$backup" >&2
  systemctl stop "$service" || die '无法停止服务，请手动检查'
  if [[ $started == yes ]]; then
    actual=$(db_stamp) || die '无法核实新库，服务已停止，保留现状，请手动检查'
    [[ $actual == "$migrated" ]] || die '新服务启动后数据库发生变化，已停止服务并保留新库，未自动降级；请核对新写入后手动处理'
  fi
  if [[ $migrating == yes ]]; then
    # 隔离故障库及其日志，禁止将新 WAL 混入原库。
    failed=$(mktemp -d /var/lib/astelo/.failed.XXXXXXXX)
    for file in "$db" "$db-wal" "$db-shm" "$db-journal"; do
      if [[ -e $file || -L $file ]]; then mv -T "$file" "$failed/${file##*/}"; fi
    done
    cp -p "$backup/server.db" "$db"
    if [[ -e $backup/server.db-wal ]]; then cp -p "$backup/server.db-wal" "$db-wal"; fi
    echo "已恢复停服备份；故障库：$failed" >&2
  fi
  for item in "$service" dist; do
    if [[ -e $backup/$item ]]; then
      if [[ -e $item ]]; then mv -T "$item" "$work/failed-$item"; fi
      mv -T "$backup/$item" "$item"
    fi
  done
  install -m 0644 "$backup/$service.service" "$unit"
  if [[ $had_signer == yes ]]; then install -m 0644 "$backup/$signer" "$signerUnit"; fi
  systemctl daemon-reload
  if [[ $was_enabled == yes ]]; then systemctl enable "$signer"; fi
  if [[ $was_active == yes ]]; then systemctl start "$signer"; fi
  systemctl reset-failed "$service"
  systemctl start "$service"
  for _attempt in {1..15}; do
    if ready; then echo "已回退到 $old，原服务已就绪" >&2; exit 1; fi
    sleep 1
  done
  die '回退后未就绪，请检查服务日志和备份'
}
trap rollback EXIT
trap 'exit 1' HUP INT TERM
systemctl stop "$service"
if [[ $had_signer == yes ]]; then
  systemctl disable --now "$signer"
  unlink "$signerUnit"
fi
# 停服后复制 SQLite 主库与可能仍存在的 WAL；升级期间勿运行其他写库命令。
[[ ! -L $db-wal && ! -L $db-shm && ! -e $db-journal ]] || die '请检查 SQLite 日志文件'
cp -p "$db" "$backup/"
if [[ -e $db-wal ]]; then cp -p "$db-wal" "$backup/"; fi
for item in "$service" dist; do
  mv -T "$item" "$backup/$item"
  mv -T "$work/$name/$item" "$item"
done
install -m 0644 "$work/$name/deploy/systemd/$service.service" "$unit"
systemctl daemon-reload
runuser -u astelo -- "$base/$service" --config "$config" check-config
migrating=yes
runuser -u astelo -- "$base/$service" --config "$config" migrate
migrated=$(db_stamp)
started=yes
systemctl start "$service"
for _attempt in {1..15}; do
  if ready && [[ $(./"$service" --version) == "$tag" ]]; then
    trap - EXIT HUP INT TERM
    echo "管理端 $old → $tag，页面与 /readyz 正常。请强制刷新浏览器。备份：$backup"
    exit 0
  fi
  sleep 1
done
die '新版本验证失败，请检查密钥匹配及服务日志'

# Astelo · VPS 安装与验证

本指南适用于 `v0.1.0-beta.3` 的 Linux AMD64 和 ARM64 发布包。以 Debian / Ubuntu、systemd、root 身份和 Bash 为例。先准备管理域名、可信 HTTPS 证书和一台单独的入口机器。落地使用已有的、你有权管理的 TCP 服务。

**测试前**　保留原转发程序，选两个未占用的高端口。管理机只需对外提供 HTTPS，示例用 Caddy 反代本机 8080。入口只向已授权客户端开放所需 TCP 端口，允许向管理域名出站 HTTPS。禁止将数据库、绑定信息和签名密钥放到静态目录或提交到 Git。

## 快速安装和 AI 无人值守部署

**先读这里**。一键安装与下方第 1–4 节手动安装二选一。脚本成功后不需要再次生成密钥或初始化管理员。脚本适用于全新 Linux systemd 主机，支持 AMD64 和 ARM64。Debian / Ubuntu 会通过 apt 补齐缺少的依赖，其他系统需预装 Bash、curl、jq、tar、gzip、coreutils、util-linux、iproute2 和 useradd。

在管理机和每台入口机的 root 终端分别下载。手动操作时直接运行第二行，按提示选择角色。AI 部署时只下载脚本，然后用下面的参数代替第二行。

```bash
curl -fsSL https://github.com/riyan6/Astelo/releases/download/v0.1.0-beta.3/install.sh -o /root/install.sh
bash /root/install.sh
```

### 管理机

```bash
bash /root/install.sh server --yes --domain panel.example.com --email admin@example.org
```

- 替换管理域名和邮箱。已有反代时默认保留原配置，按第 3 节转发至 127.0.0.1:8080。空机如需自动签发 HTTPS，在命令末尾加 `--caddy`。仅用于域名已经解析到本机、80/443 空闲且对外可达、apt 源提供 Caddy 的环境。脚本不会改防火墙，已有 Caddy 时请自行添加站点。
- 首次安装自动创建签名密钥、SQLite 和管理员。随机密码保存在 `/root/astelo-secrets/admin-password`。由管理员通过私密终端读取并保存到密码管理器，随后移除明文副本。禁止把初始密码、签名私钥、绑定文件内容输出到部署日志或 AI 对话。
- 确认 `https://你的域名/readyz` 返回 200。登录网页并新建入口。每条线路只执行一次 issue，下面用 LINE-01 举例。签发文件包含管理地址、公钥、线路身份与独立 token，必须经可信通道传给对应主机。旧版 agent issue 生成的三字段文件只能用于下方手动安装。

```bash
bash /root/install.sh issue LINE-01
scp /root/astelo-secrets/LINE-01.binding.json root@entry.example.com:/root/binding.json
```

### 入口机

```bash
chmod 600 /root/binding.json
bash /root/install.sh agent --yes --bundle /root/binding.json   --listen-ip 192.0.2.10 --ports 10001-10002 --deny-ips 192.0.2.1,192.0.2.11
```

- 将示例地址改成实际值。`--listen-ip` 使用本机真实网卡地址，多网卡请显式指定。`--ports` 接受单个端口或一段连续范围，默认 10001–10002。`--deny-ips` 必填，列出管理机及其他入口的 IP，英文逗号分隔。绑定文件须归 root 所有，权限 600 或 400。
- 正常退出表示本地已提交首份配置。在网页核对入口在线和确认版本。退出码 2 表示 Agent 服务已启动，但 10 秒内尚未确认同步。请先检查管理域名、HTTPS 和 `journalctl -u astelo-agent -n 50`。脚本拒绝覆盖已有文件，不要通过删除状态目录强制重装。同步成功后移除两端临时绑定文件，保留 /etc 下的 token。
- 网页录入落地，按下方第 3 节的 review 和 approve 命令集中审核。不要自动批准未经核对的地址。之后直接跳到第 5 节验证平滑与强制切换。

## 手动安装（备用）

## 1. 在管理机和入口分别下载

按各自机器架构选择，使用新建的私有目录。以下步骤打印校验成功后才解压。若已通过浏览器下载，手动上传同版的压缩包和 SHA256SUMS 即可。

```bash
apt-get update
apt-get install -y ca-certificates curl jq tar gzip coreutils util-linux iproute2
umask 077
mkdir -p /root/astelo-test
cd /root/astelo-test
(
  set -eu
  tag=v0.1.0-beta.3
  case "$(uname -m)" in
    x86_64) arch=amd64 ;;
    aarch64|arm64) arch=arm64 ;;
    *) echo '不支持当前架构'; exit 1 ;;
  esac
  base="https://github.com/riyan6/Astelo/releases/download/$tag"
  name="astelo-$tag-linux-$arch"
  test ! -e "$name"
  curl -fLSs --retry 3 -O "$base/$name.tar.gz"
  curl -fLSs --retry 3 -O "$base/SHA256SUMS"
  awk -v f="$name.tar.gz" '$2==f {print}' SHA256SUMS | sha256sum -c -
  tar -xzf "$name.tar.gz"
  echo "已解压 $name"
)
```

进入解压目录，下文以 x86_64 为例。ARM64 将末尾改为 `arm64`。任何命令报错先排查，不要跳过失败步骤。

```bash
cd /root/astelo-test/astelo-v0.1.0-beta.3-linux-amd64
```

`deploy/install.sh` 只用于首次安装。它创建系统账户、数据目录、配置模板并复制程序和服务单元；不会自动启动、修改防火墙或覆盖已有安装。若脚本已完成而后续配置失败，直接修正配置继续，勿重跑初始化。

## 2. 管理机 · 初始化

在管理机的解压目录执行。用自己的域名和邮箱替换示例。`publicOrigin` 必须与浏览器地址栏的 HTTPS 源完全一致，无路径和末尾斜杠，非标准端口需写明。

```bash
bash deploy/install.sh server
SERVER=/opt/astelo/astelo-server
ORIGIN=https://panel.example.com
install -d -m 700 /root/astelo-secrets
(
  set -euo pipefail
  umask 077
  cd /root/astelo-secrets
  test ! -e approval.key && test ! -e public.key || exit 1
  "$SERVER" keygen approval.key > public.key
)
```

私钥只生成一次，保留在 root 目录并加密备份。若已有密钥请直接使用原配对公钥。下面用解压包里的模板生成服务端配置，再通过交互终端设置管理员密码（12–512 字节）。

```bash
jq --arg origin "$ORIGIN" --arg key "$(cat /root/astelo-secrets/public.key)" \
  '.publicOrigin=$origin | .publicKey=$key' deploy/examples/server.json > server.local.json &&
  install -o root -g astelo -m 0640 server.local.json /etc/astelo/server.json
runuser -u astelo -- "$SERVER" check-config
runuser -u astelo -- "$SERVER" migrate
runuser -u astelo -- "$SERVER" admin init admin@example.org
systemctl enable --now astelo-server
curl -fsS -o /dev/null -w '%{http_code}\n' http://127.0.0.1:8080/readyz
```

应返回 200。登录页面的静态文件位于 `/opt/astelo/dist`，数据库位于 `/var/lib/astelo/server.db`。以后操作数据库的 CLI 都用 astelo 身份运行。若重新登录 SSH，先重新设置 `SERVER=/opt/astelo/astelo-server`。重置密码用 `admin reset 原邮箱`，会注销现有会话。

## 3. 管理机 · HTTPS 与授权

已有反代可直接转发所有路径至 `127.0.0.1:8080`。保留 Origin、Authorization、Cookie 和 Set-Cookie，不缓存 API，不记录敏感头或请求正文，允许 5 MiB 上传。若用 Caddy，把下方站点块合并到现有配置中。确保域名解析正确、证书签发所需端口可达。

```text
panel.example.com {
    reverse_proxy 127.0.0.1:8080
}
```

```bash
caddy validate --config /etc/caddy/Caddyfile && systemctl reload caddy
curl -fsS -o /dev/null -w '%{http_code}\n' "$ORIGIN/healthz"
curl -fsS -o /dev/null -w '%{http_code}\n' "$ORIGIN/readyz"
```

若反代未安装，先完成你选择的 HTTPS 服务配置。两条检查都应返回 200。通过 HTTPS 登录网页，新建一条入口（示例编号 LINE-01），再添加两个配置兼容的 TCP 落地，选相同兼容组。不要直接将示例 IP 当真实目标。

**每次新增落地或改地址后集中审核一次**。先检查全部待审地址和端口。输出 targets 为空或 null 时无需批准。任何一项有误都要先修改再 review。

```bash
runuser -u astelo -- "$SERVER" review | jq .
```

核对无误后，复制本次输出的 digest 到下方交互提示。私钥由 root 打开，仅通过标准输入交给这一次 CLI。

```bash
read -r -p '已核对的 digest > ' digest
runuser -u astelo -- "$SERVER" approve - "$digest" < /root/astelo-secrets/approval.key
```

**每台入口单独签发一次**。保存输出至仅 root 能读取的新文件。不要把 token 发到聊天、工单或命令行参数里。换成自己的线路编号，示例文件名也应同步修改。

```bash
( umask 077; set -C; runuser -u astelo -- "$SERVER" agent issue LINE-01 > /root/astelo-secrets/LINE-01.json )
jq -e 'has("lineUid") and has("bindingId") and has("token")' /root/astelo-secrets/LINE-01.json
```

用已验证的 SSH/SFTP 通道把 `LINE-01.json` 和 `public.key` 传到对应入口的 `/root/`。只传这两个文件。若使用 scp，替换目标主机名并核对主机指纹。

```bash
scp /root/astelo-secrets/{LINE-01.json,public.key} root@entry.example.com:/root/
```

## 4. 入口机 · 安装 Agent

在入口的解压目录执行。先核对网卡和空闲端口。listenIp 必须是本机可绑定的具体地址；若 VPS 经 NAT 映射，使用网卡实际地址。denyIPs 填管理机与其他入口的 IPv4 和 IPv6 数值地址，网络变化后及时更新。不允许填 URL 或 CIDR。示例只允许监听 10001、10002，实际范围须在 1024–65535 内且不可重叠。

```bash
bash deploy/install.sh agent
ip -br addr
ss -lnt
ORIGIN=https://panel.example.com
LISTEN_IP=192.0.2.10
DENY_IPS='["192.0.2.1","192.0.2.11"]'
chmod 600 /root/LINE-01.json
(
  set -euo pipefail
  umask 077
  jq -er '.token | select(type=="string" and length==43)' /root/LINE-01.json > /etc/astelo-agent/agent.token
  chown astelo-agent:astelo-agent /etc/astelo-agent/agent.token
  chmod 0600 /etc/astelo-agent/agent.token
  jq --arg origin "$ORIGIN" --arg ip "$LISTEN_IP" --argjson deny "$DENY_IPS" \
    --arg key "$(cat /root/public.key)" --slurpfile bind /root/LINE-01.json \
    '.serverUrl=$origin | .listenIp=$ip | .denyIPs=$deny | .allowedPorts=[[10001,10002]] |
     .publicKey=$key | .lineUid=$bind[0].lineUid | .bindingId=$bind[0].bindingId' \
    deploy/examples/agent.json > agent.local.json
  install -o root -g astelo-agent -m 0640 agent.local.json /etc/astelo-agent/config.json
  runuser -u astelo-agent -- /opt/astelo/astelo-agent check-config
)
systemctl enable --now astelo-agent
systemctl status astelo-agent --no-pager
```

check-config 通过仅说明本地配置可读取。等待网页显示入口在线、已确认版本，再建立转发。清理两台机器上用于交接的临时绑定 JSON，保留 Agent 自己的 token 和状态目录。自签 CA 可设置 caFile 指向服务账户可读的 PEM 文件，不能关闭证书校验。

## 5. 试运行检查表

| 操作 | 应看到的结果 |
|---|---|
| 创建 10001 → A，10002 → A | 入口确认后两个端口均正常监听，实际客户端均可用 |
| 保持旧连接，平滑切换 10001 → B | 原连接仍走 A，新建连接走 B，10002 不变 |
| 强制切回 A | 10001 旧连接断开，重连走 A，10002 不受影响 |
| 刷新延迟矩阵 | 已授权目标有读数或明确失败原因，TCP 成功不代表业务认证成功 |
| 在独立测试环境暂停管理服务 | 入口显示最后已提交的行为，恢复后台后继续同步。离线时管理端不能立即止流 |

先确认测试客户端确实建立了新连接。正式迁移前还要验证实际 SS TCP、VLESS 客户端及线路带宽。重启 Agent 会断开存量连接。

## 6. 常见问题

| 现象 | 检查 |
|---|---|
| 面板不可访问、登录 403 | 域名、证书、反代、publicOrigin、服务状态、静态目录和系统时钟 |
| 未安装、离线 | 凭据对应线路、管理域名、HTTPS 信任链、Agent 日志、token 权限 |
| TARGET_DENIED | 审核是否成功、公钥是否一致、denyIPs 和解析结果。仅允许合规公网目标 |
| LISTEN_DENIED、PORT_IN_USE | allowedPorts、listenIp、`ss -lntp`。不要自动结束占用进程 |
| STATE_WRITE_FAILED | 确认 /var/lib/astelo-agent 归服务用户且权限 0700，磁盘可写 |
| STALE_REPORT、REPORT_MISMATCH | 排查旧副本、重复启动和版本倒退，勿删除状态文件强行复位 |
| 无法选择落地 | 检查兼容分组、TCP 协议和审核状态。修改在用地址会触发重新审核，推荐先新增并批准替代端点 |

查日志用 `journalctl -u astelo-server -n 80 --no-pager` 或 `journalctl -u astelo-agent -n 80 --no-pager`。分享日志前清除敏感信息。管理端显示已应用只证明监听和路由已确认。

## 7. 备份、升级及恢复

<a id="upgrade-server"></a>
### 已有管理机：从 beta.1 / beta.2 升至 beta.3

仅适用于默认路径、原 systemd 单元、监听 `127.0.0.1:8080` 且运行正常的管理端。自定义部署请按下方手动步骤更新。**不要重跑首次安装、初始化、密钥生成或入口签发命令。** 此版本不变更数据库结构，已有 beta.1 / beta.2 入口不必重装。未安装入口时，升级管理端不会替你安装 Agent，仍需按本文入口机步骤单独部署。

先加密备份配置和密钥，安排短暂管理端维护窗口，暂停其他写库操作。管理机 root Bash 执行以下命令，只下载并校验脚本：

```bash
(
  set -eu
  umask 077
  cd /root
  url=https://github.com/riyan6/Astelo/releases/download/v0.1.0-beta.3
  dir=$(mktemp -d)
  curl -fsSL --retry 3 "$url/upgrade-server.sh" -o "$dir/upgrade-server.sh"
  curl -fsSL --retry 3 "$url/SHA256SUMS" -o "$dir/SHA256SUMS"
  (cd "$dir" && awk '$2=="upgrade-server.sh"' SHA256SUMS | sha256sum -c -)
  install -m 0700 "$dir/upgrade-server.sh" /root/astelo-upgrade-beta3.sh
)
```

校验成功后，以下命令**二选一**：

- 保留默认命令行审核：`bash /root/astelo-upgrade-beta3.sh`。
- 需要在网页确认落地：先阅读[在线签名的权限与风险](panel-approval.md)，再执行 `bash /root/astelo-upgrade-beta3.sh --enable-panel-approval`。该选项会单独安装并启用签名服务，要求支持 systemd 凭据且原签名私钥位于默认路径。网页管理员能确认目标，不再强制每次通过 SSH 复核。

脚本按架构下载并校验发布包。停服后在 `/opt/astelo/.upgrade.*/backup` 保留原程序、页面、配置、服务单元、SQLite 主库及存在的 WAL；不会替换已有配置、数据库、密钥、反代或入口。请妥善保管含敏感信息的备份。管理服务验证失败会尝试恢复旧程序和页面并重新启动，不会自动回写旧库。若只有可选签名服务失败，管理端保留已验证的新版本，请检查脚本提示和服务日志。

成功后在浏览器强制刷新，核对原账号、入口与规则，检查域名下的 `/readyz` 返回 200。使用 `/opt/astelo/astelo-server --version` 核对版本，使用 `systemctl is-active astelo-signer` 核对是否启用网页审核。回滚已启用网页审核的管理端前，先按[网页审核说明](panel-approval.md)停用签名服务。

### 手动备份与升级

业务 JSON 导出不含签名、登录信息、Agent 凭据和测量历史。只可向空配置恢复，恢复后重新审核。完整备份需安装 sqlite3 并加密保存以下文件，切勿只复制运行中的数据库主文件。

```bash
install -d -m 0700 -o astelo -g astelo /var/lib/astelo/backups
BACKUP="/var/lib/astelo/backups/astelo-$(date +%F-%H%M%S).db"
runuser -u astelo -- sqlite3 /var/lib/astelo/server.db ".backup '$BACKUP'"
runuser -u astelo -- sqlite3 "$BACKUP" 'PRAGMA integrity_check; PRAGMA foreign_key_check;'
```

预期只有 ok。另行加密备份 `/root/astelo-secrets/approval.key`、`public.key` 和 `/etc/astelo/server.json`。

- **升级**　核对新版本迁移说明和协议兼容性，先备份。保留旧程序、dist、配置和服务单元。在维护窗口停止对应服务，先更新管理机的程序与整个 dist，再逐台更新入口。核对配置后执行 check-config，必要时以 astelo 身份执行 migrate。若 unit 变化执行 systemctl daemon-reload。启动后检查版本、健康端点、回执和实际连接。不要覆盖 token、状态目录或重复签发凭据。
- **回退**　兼容时停服务并换回旧程序及配套静态文件。数据库不兼容时先隔离入口与管理端，保留故障库，在独立目录恢复并验证备份，核对所有已应用版本。禁止用旧库自动覆盖正在运行的高版本入口。
- **换机**　先停用规则并确认空快照，停止旧入口并禁用自启。管理机执行 `runuser -u astelo -- /opt/astelo/astelo-server agent revoke LINE-01`。验证旧机器已隔离后再用同一命令将 revoke 换为 confirm-retired，随后重新 issue，使用全新状态目录。令牌泄露时先撤销再隔离。撤销只阻止后续管理同步。

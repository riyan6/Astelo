# Astelo · VPS 安装与验证

本指南适用于 `v0.1.0-beta.22` 的 Linux AMD64 和 ARM64 发布包。以 Debian / Ubuntu、systemd、root 身份和 Bash 为例。管理端要求 systemd 247 或更高版本。先准备管理域名、可信 HTTPS 证书和一台单独的入口机器。落地使用已有的、你有权管理的 TCP 服务。

**测试前**　保留原转发程序，选两个未占用的高端口。管理机只需对外提供 HTTPS，示例用 Caddy 反代本机 8080。入口只向已授权客户端开放所需 TCP 端口，允许向管理域名出站 HTTPS。禁止将数据库、绑定信息和签名密钥放到静态目录或提交到 Git。

## 一键安装入口

沿用原端口的普通远端转发无需更新 Agent。使用新增固定端口需要 beta.11 或更高版本的面板 Agent。若希望面板提供原机重装与卸载命令，请按[管理端升级说明](#upgrade-server)升到本版。使用官方发行版和可信 HTTPS，反代应完整转发 `/agent/` 路径及 Authorization 头，不记录请求头和响应正文。

1. 面板保存线路，核对 **Agent 所在 VPS 地址**。在未绑定线路上点 **更多 → 复制 Agent 部署命令**。固定映射沿用本地监听端口，直连线路取已有规则端口；直连且还没有规则时，在面板填一个监听端口。
2. 在对应入口机 root 终端粘贴执行，能访问 GitHub Releases 和管理域名；首段支持 sh / Bash 和 curl 或 wget，校验过的发行脚本会识别架构、systemd 或 [Alpine + OpenRC](#alpine)。**不必先运行 install.sh、issue 或传文件。** 命令含 10 分钟有效的单次票据，可能进入终端历史；勿发给别人。重新生成会使本线路旧票失效。
3. 等待网页显示入口在线、已确认版本，再检查实际转发。无规则时不会凭空开启监听。后续加端口见[多端口说明](#multi-entry)。

安装器按当前版本核对安装脚本和架构包，预检允许端口、网卡和管理端及所有入口的地址，确认后才兑换长期凭证。高端口使用普通服务用户；systemd 入口低端口仅在明确的单端口列表内允许，并对 Agent 服务配置 CAP_NET_BIND_SERVICE。不会更改 SSH、防火墙或其他服务。优先匹配 VPS 地址，无法匹配且仅有一个私网 IPv4 时按 NAT 处理；多网卡有歧义、DNS 解析失败或端口占用时停止，请核对线路。若管理域名在 CDN 后，请在本地 denyIPs 补充真实源站 IP；自动解析的地址是安装时快照，网络变化后要更新。

兑换前的预检失败可解决后在有效期内重试；提示兑换未确认时先看面板绑定状态。已有绑定不要重复签发，保留原 token 和状态；若提示有恢复文件，保管好该 root 私有目录，排障后安全移除。检查 `systemctl status astelo-agent` 和 `journalctl -u astelo-agent -n 50`。确实丢失凭证时，先隔离并确认旧入口已下线，再按第 7 节换绑。

<a id="alpine"></a>
### Alpine 入口

Alpine 3.23 的入口机需要已运行 OpenRC；不适用于没有服务管理器的精简容器。管理机仍需 systemd 247+。在 root 的 ash 终端粘贴面板命令：如有缺失，会显示将通过 apk 安装的依赖，输入 y 才继续。依赖范围仅为 bash、ca-certificates、curl、jq、tar、gzip、coreutils、iproute2-minimal、iproute2-ss、flock、setpriv、su-exec。不会替换系统 init；已装的包不会随 Agent 卸载。低端口需逐个指定，非 root Agent 仅获得 CAP_NET_BIND_SERVICE；系统不支持安全降权时会在绑定前拒绝安装。先用空闲高端口验证。安装后用 `rc-service astelo-agent status` 查看状态，`rc-update show default` 检查自启，最近一次启动的日志位于 `/run/astelo-agent/current.log`；原机重装和卸载仍从线路的“更多”复制同样简短的一行，脚本按本机状态处理，不需要再次绑定。下方 systemctl 手动操作不适用于 OpenRC。

<a id="local-service"></a>
### 入口与落地在同一台 VPS

1. 升级管理端并刷新页面。需要使用同机落地的线路，升级该入口 Agent 一次即可；无需重新绑定。普通远端转发继续兼容旧入口。升级 Agent 时已有连接会断开。
2. 在落地管理新增 TCP 落地，填与唯一一条线路的 **VPS 地址** 一致的地址和服务端口，选与线路相同的协议。服务必须能通过 Agent 所在网卡的实际公网监听地址访问；如填域名，解析结果必须全部指向该唯一地址。不要填 IEPL 外部入口或回环地址，也不要使用管理服务、22、8080、Agent 允许监听的端口或其他入口。先将真正的代理服务配置好；本功能不更改防火墙。
3. 保存后即可在该线路选择这个落地，无需额外复制命令或确认端口。若已有远端落地被规则引用，请另建本机落地再切换，避免改变原有规则。
4. NAT 映射的公网 IP 不在本机网卡上，或服务仅监听 127.0.0.1，不能用新模式自动直连。beta.9 已有精确 `localServices` 配置沿用原回环行为，升级不修改配置。账号、token 和本机身份也保持不变。

## 快速安装管理机和备用手动部署

**先读这里**。一键安装与下方第 1–4 节手动安装二选一。脚本成功后不需要再次生成密钥或初始化管理员。脚本适用于全新 Linux systemd 主机，支持 AMD64 和 ARM64。Debian / Ubuntu 会通过 apt 补齐缺少的依赖，其他系统需预装 Bash、curl、jq、tar、gzip、coreutils、util-linux、iproute2 和 useradd。

新装管理机在 root 终端下载。手动操作时直接运行第二行，按提示选择角色。AI 部署时只下载脚本，然后用下面的参数代替第二行。

```bash
curl -fsSL https://github.com/riyan6/Astelo/releases/download/v0.1.0-beta.22/install.sh -o /root/install.sh
bash /root/install.sh
```

### 管理机

```bash
bash /root/install.sh server --yes --domain panel.example.com --email admin@example.org
```

- 替换管理域名和邮箱。已有反代时默认保留原配置，按第 3 节转发至 127.0.0.1:8080。空机如需自动签发 HTTPS，在命令末尾加 `--caddy`。仅用于域名已经解析到本机、80/443 空闲且对外可达、apt 源提供 Caddy 的环境。脚本不会改防火墙，已有 Caddy 时请自行添加站点。
- 首次安装自动创建签名密钥、SQLite 和管理员。随机密码保存在 `/root/astelo-secrets/admin-password`。由管理员通过私密终端读取并保存到密码管理器，随后移除明文副本。禁止把初始密码、签名私钥、绑定文件内容输出到部署日志或 AI 对话。
- 确认 `https://你的域名/readyz` 返回 200。登录网页并新建入口。优先按上方「一键安装入口」操作，到这里停止。

### 备用：手动签发绑定文件

仅在不使用面板命令时，在两台机器分别下载本版 install.sh。每条线路只执行一次 issue，下面用 LINE-01 举例。签发文件包含管理地址、公钥、线路身份与独立 token，必须经可信通道传给对应主机。旧版 agent issue 生成的三字段文件只能用于下方手动安装。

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
- 在网页保存 TCP 落地，录入匹配的协议并创建转发。直接跳到第 5 节验证切换与重连。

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
  tag=v0.1.0-beta.22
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
cd /root/astelo-test/astelo-v0.1.0-beta.22-linux-amd64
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

私钥只生成一次，保留在 `/root/astelo-secrets/approval.key` 并加密备份。不要移走此文件；systemd 启动时通过 LoadCredential 将密钥提供给管理服务。若已有密钥请直接使用原配对公钥。下面用解压包里的模板生成服务端配置，再通过交互终端设置管理员密码（12–512 字节）。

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

若反代未安装，先完成你选择的 HTTPS 服务配置。两条检查都应返回 200。通过 HTTPS 登录网页，新建一条入口（示例编号 LINE-01），再添加两个配置兼容的 TCP 落地，分别录入协议配置。不要直接将示例 IP 当真实目标。

保存 TCP 落地及协议后可在新增转发中选择。只有创建或启用规则并收到相应入口回执后，转发才会生效。请保护好管理账号和 HTTPS 服务；拥有管理权限的人可以直接变更目标地址。

**每台入口单独签发一次**。保存输出至仅 root 能读取的新文件。不要把 token 发到聊天、工单或命令行参数里。换成自己的线路编号，示例文件名也应同步修改。

```bash
( umask 077; set -C; runuser -u astelo -- "$SERVER" agent issue LINE-01 > /root/astelo-secrets/LINE-01.json )
jq -e 'has("lineUid") and has("bindingId") and has("token")' /root/astelo-secrets/LINE-01.json
```

用已验证的 SSH/SFTP 通道把 `LINE-01.json` 和 `public.key` 传到对应入口的 `/root/`。只传这两个文件。若使用 scp，替换目标主机名并核对主机指纹。

```bash
scp /root/astelo-secrets/{LINE-01.json,public.key} root@entry.example.com:/root/
```

<a id="profiles"></a>
### 配置落地协议与固定候选

1. 进入 **落地管理 → 协议**，手动添加或粘贴一条 `ss://` 或 `vless://` 分享链接。浏览器本地解析，核对后才提交。不拉取订阅网址。只支持 Shadowsocks 和 Vless（TCP、REALITY、xtls-rprx-vision），不部署或转换代理协议。
2. 新增或编辑转发，选入口与至少一个落地协议。首条默认当前，选中后只显示匹配项，清空恢复全部。Shadowsocks 的加密方式和密码须一致；Vless 的 SNI、UUID、Short ID 须一致。公钥不同会提示原客户端可能无法连接。地址和服务端口可不同。
3. 拓扑和线路抽屉只在该转发已选候选中切换。旧转发升级后原样运行；首次编辑或切换前补录并勾选候选，不自动猜测凭据。变更已引用协议的地址、端口或认证参数请新增配置替换，再移除旧配置。延迟由入口 Agent 测量当前实际落地协议的 TCP 端口；只有同地址同端口才复用已有节点读数。

管理端用原始签名密钥按用途派生独立密钥，以 AES-256-GCM 随机 nonce 加密配置，绑定配置编号、归属和服务端点。密码和 UUID 不回显、不下发 Agent；列表可看到配置名称、地址、公开参数及匹配关系。不要把秘密填入名称或备注。备份时按下方“手动备份与升级”同时保留 SQLite 一致性备份、原密钥与配置并分开加密保管。修改管理员登录密码不影响协议数据。**不要更换或重新生成签名密钥**：没有原密钥不能恢复，密钥不匹配会拒绝服务启动，本版不提供在线换钥。回退 beta.11 需连同旧程序恢复对应 v5 备份，先保存并核对升级后的写入。

## 4. 入口机 · 安装 Agent

<a id="multi-entry"></a>
### 一台入口机监听多个端口

1. **线路管理 → 编辑 → 添加端口映射**。例如同一外部地址分别填 443 → 443、8443 → 8443；左边是客户端端口，右边是本机监听端口。每组协议由转发的首选落地协议决定，实际协议由落地服务处理。供应商做端口转换时两边可以不同。
2. 新机先录完所有映射，再复制一次部署命令。低于 beta.11 的原面板入口先升级管理端、刷新页面，再在原机[升级 Agent](#upgrade-agent)一次，保留身份和状态。不能用第二份 Agent 覆盖第一份。
3. **规则 → 选择空闲端口 → 配置转发**。选择该端口的落地后保存并启用。另一个端口可选择完全独立的落地协议候选；切换只作用于选中的转发。确认 Agent 已应用后再测试。线路没有启用规则的端口不会监听，已停用的规则仍占用映射位置。删除映射前先移除对应规则。

通过面板安装的标准入口升级到本版后，可以热加固定映射的普通高端口，例如原有 443，再添加 8443。不接受管理地址的显式端口、8080、本机服务端口和冲突监听；占用时保留上一份已生效配置，释放后重试。面板不会配置上游、云安全组或防火墙。

**反过来先有 8443，再加 443**：远程签名不扩展 1024 以下端口权限。已有 Agent 必须原本就允许 443，且具备系统所需绑定能力；普通升级保留原权限。新机应在安装前把低端口一并登记。手动签发、缺少面板绑定记录、非标准本地配置或显式设置 `managedMappings: false` 的 Agent 默认沿用本地 `allowedPorts` 限制。直连仍按静态端口范围运行。已使用动态端口的入口需先撤下相应规则并等待确认，才能关闭该选项。不要用旧版 Agent 直接读取含动态端口证明的状态文件。

**固定映射示例**：客户端连 `entry.example.com:24403`，上游已固定转到 VPS 的 `10001`。在线路填写 VPS 地址，另填入口地址 `entry.example.com`、入口端口 `24403`、监听端口 `10001`。入口机安装时用本机网卡地址和 `--ports 10001`，不要填上游地址或端口。保存转发后切换已选候选即可。系统不会创建上游映射或改动防火墙。三项都不填时保留原来的直连多端口方式。

**低端口（1–1023）**：以实际监听端口为准，与对外端口无关。首次安装脚本仅在明确指定单个低端口时为该服务安装 `deploy/low-port.conf`，不以 root 运行。能力 CAP_NET_BIND_SERVICE 由内核授予进程，具体允许端口仍由 Agent 配置限制。已有监听时不要抢占或停止原服务。旧 Agent 不接受低端口；需要时先在维护窗口按第 7 节更换为新版 Agent，保留原 token、绑定、状态和现有端口白名单，再在 `/etc/astelo-agent/config.json` 的 `allowedPorts` 中加入精确端口，例如 `[[10001,10002],[981,981]]`。从解压目录执行：

```bash
runuser -u astelo-agent -- /opt/astelo/astelo-agent check-config &&
install -D -m 0644 deploy/low-port.conf /etc/systemd/system/astelo-agent.service.d/low-port.conf &&
systemctl daemon-reload && systemctl restart astelo-agent
```

重启入口会中断现有连接。仅使用高端口时无需上述授权；取消低端口时应先停用相关规则并确认已应用，再移除对应授权和此覆盖文件、重载并重启。

在入口的解压目录执行。先核对网卡和空闲端口。listenIp 必须是本机可绑定的具体地址；若 VPS 经 NAT 映射，使用网卡实际地址。denyIPs 填管理机与其他入口的 IPv4 和 IPv6 数值地址，网络变化后及时更新。不允许填 URL 或 CIDR。示例只允许监听 10001、10002，连续范围须在 1024–65535 内且不可重叠。低端口须单独指定。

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
| 将 10001 切换至不同主机或端口 B | 旧连接断开，客户端重连走 B，10002 不变 |
| 切换至同一实际主机和端口 | 已有连接不需要断开 |
| 刷新延迟矩阵 | 已授权目标有读数或明确失败原因，TCP 成功不代表业务认证成功 |
| 在独立测试环境暂停管理服务 | 入口显示最后已提交的行为，恢复后台后继续同步。离线时管理端不能立即止流 |

先确认测试客户端确实建立了新连接。正式迁移前还要验证实际 SS TCP、VLESS 客户端及线路带宽。重启 Agent 会断开存量连接。

## 6. 常见问题

| 现象 | 检查 |
|---|---|
| 面板不可访问、登录 403 | 域名、证书、反代、publicOrigin、服务状态、静态目录和系统时钟 |
| 未安装、离线 | 凭据对应线路、管理域名、HTTPS 信任链、Agent 日志、token 权限 |
| LOCAL_ADDRESS_DENIED | 检查本机网卡是否持有监听公网地址、域名是否只解析至此 IP，以及是否与管理端或监听端口冲突 |
| LOCAL_SERVICE_UNREACHABLE | 确认代理服务正在入口公网地址或通配地址上监听该 TCP 端口，而非只监听回环；失败时上次已生效的路由保留 |
| TARGET_DENIED | 公钥是否一致、denyIPs 和解析结果。仅允许合规公网目标 |
| LISTEN_DENIED、PORT_IN_USE | allowedPorts、listenIp、`ss -lntp`。不要自动结束占用进程 |
| STATE_WRITE_FAILED | 确认 /var/lib/astelo-agent 归服务用户且权限 0700，磁盘可写 |
| STALE_REPORT、REPORT_MISMATCH | 排查旧副本、重复启动和版本倒退，勿删除状态文件强行复位 |
| 无法选择落地 | 检查是否已在 TCP 落地录入协议，且各候选的协议配置匹配。推荐先新增替代端点再切换 |

查日志用 `journalctl -u astelo-server -n 80 --no-pager` 或 `journalctl -u astelo-agent -n 80 --no-pager`。分享日志前清除敏感信息。管理端显示已应用只证明监听和路由已确认。

## 7. 备份、升级及恢复

<a id="agent-actions"></a>
### 已绑定线路：在原机维护 Agent

进入**线路管理 → 更多**。复制只生成命令，不会在 VPS 上执行，也不会撤销绑定。维护命令不包含令牌，执行前会校验脚本摘要和本机绑定指纹。请在原入口机上用 root 终端执行（Alpine 可用 ash）；操作会中断该机转发，建议选维护窗口。

- **复制 Agent 部署命令**：重装面板对应版本，可修复已停止的原版服务，也可恢复下述卸载操作。保留原配置、监听权限、凭据和同步状态；验证本次管理端同步和本地监听，失败尝试回退。不支持降级或迁移身份。
- **复制 Agent 卸载命令**：停止并移除 Agent 服务、原版低端口授权和运行程序。不删除配置目录、令牌、状态、用户或历史备份。面板保留绑定，心跳过期后显示离线。保留 `/opt/astelo/.agent-uninstalled` 以便在原机重装。
- 仅支持本项目默认 systemd 或 Alpine OpenRC 布局，不跨服务管理器。缺少原机身份、状态文件或存在自定义服务覆盖时停止，不自动签发新令牌。转让、回收主机或凭据泄露时，保留身份的卸载不能替代撤销凭据和安全擦除。

<a id="upgrade-agent"></a>
### 已有入口：仅更换 Agent

需要更新的每台入口机各执行一次。适用于默认路径、原版 systemd 单元（允许原版 low-port.conf）或 beta.9 至 beta.20 原版 Alpine OpenRC 服务，且 Agent 正在运行、已同步并应用配置。**重启期间暂停接收新连接，已有连接最多等待 30 秒后断开**。请选择维护窗口；无需重新签发、重装或删除状态。beta.6 管理端可接收新版 Agent 的采样，较旧面板复制的首次安装命令下载与该面板同版本的 Agent。

也可以在已升级的管理端选择**线路管理 → 更多 → 复制 Agent 部署命令**，到原入口粘贴执行，保留绑定。下方命令是独立的版本升级方式，二选一即可。

入口机 root Bash：

```bash
(
  set -euo pipefail
  umask 077
  cd "$(mktemp -d /root/astelo-upgrade.XXXXXXXX)"
  url=https://github.com/riyan6/Astelo/releases/download/v0.1.0-beta.22
  curl -q -fsSL --proto '=https' --proto-redir '=https' --retry 3 "$url/upgrade-agent.sh" -o upgrade-agent.sh
  curl -q -fsSL --proto '=https' --proto-redir '=https' --retry 3 "$url/SHA256SUMS" -o SHA256SUMS
  awk '$2=="upgrade-agent.sh"' SHA256SUMS | sha256sum -c -
  bash upgrade-agent.sh
)
```

脚本先核对版本、架构、下载包摘要、新程序读取现有配置的能力、旧服务进程/监听和管理端 HTTPS `/readyz`。预检未通过不会重启；如果已是本版也不会重启。只替换 `/opt/astelo/astelo-agent`，不覆盖配置、token、单元或状态目录。

- systemd：保留旧程序至 `/opt/astelo/.agent-upgrade.*/previous`。新版必须在约 25 秒内有本次 systemd 启动实例的管理端同步确认日志，并恢复配置中的监听，否则尝试回退原程序。依赖 journald；升级时不要并发修改配置或切换目标。失败时查看 `journalctl -u astelo-agent -n 50`。
- Alpine OpenRC：同样会确认本次进程已同步、监听正常，失败则尝试恢复。查看 `rc-service astelo-agent status` 和 `/run/astelo-agent/current.log`。成功后自动清理临时升级备份。

不要回写旧 state.json，防止同步序号倒退。最后在面板确认在线，并用真实客户端建立新连接。

正常空闲时收到管理端响应后等 5 秒并加 0–199 毫秒抖动。首次上线、应用结果仍可立即同步，异常有退避。正常在线时每分钟发起一轮延迟采样；管理端关闭探测、时钟偏差、网络中断或长任务都可能导致缺测。

<a id="upgrade-server"></a>
### 已有管理机：从 beta.1 至 beta.17 升至 beta.18

适用于原版 systemd 单元、默认路径、监听 `127.0.0.1:8080` 且运行正常的管理端。需要 systemd 247+ 和原始 `/root/astelo-secrets/approval.key`（root 所有，权限 600 或 400，必须与配置中的公钥匹配）。如私钥已离线存放，请从自己的加密备份恢复原文件。**不要重新生成密钥、初始化管理员、重新签发入口或运行首次安装脚本。**

管理端现直接完成目标签名。登录管理员可直接设置转发目标；管理进程也能使用签名密钥，务必保护管理机和管理员会话。旧版单独的签名服务不再需要。升级不会批量启用之前未使用的目标，旧未签名记录会在首次明确保存启用的转发时处理。入口仍校验签名、目标与本机策略。

先加密备份配置与密钥，暂停其他写库操作，安排短暂管理端维护窗口。管理机 root Bash 执行：

```bash
(
  set -euo pipefail
  umask 077
  cd "$(mktemp -d /root/astelo-upgrade.XXXXXXXX)"
  url=https://github.com/riyan6/Astelo/releases/download/v0.1.0-beta.22
  curl -fsSL --retry 3 "$url/upgrade-server.sh" -o upgrade-server.sh
  curl -fsSL --retry 3 "$url/SHA256SUMS" -o SHA256SUMS
  awk '$2=="upgrade-server.sh"' SHA256SUMS | sha256sum -c -
  bash upgrade-server.sh
)
```

脚本按架构下载、校验发布包，在 `/opt/astelo/.upgrade.*/backup` 保留旧程序、页面、配置、服务单元、停服后的 SQLite 主库及存在的 WAL。请妥善保管备份。脚本会更新管理端程序、静态页面和 systemd 单元，停用并移除原版 beta.3 的独立签名单元（如有）。会离线检查 SQLite 并在需要时迁移到版本 12（beta.17/18 原库版本 9，beta.19/20 原库版本 11），保留既有线路、映射、规则、Agent 身份与订阅；不改配置、密钥、反代或入口。若迁移、启动或验证失败，会停服隔离故障库及日志至 /var/lib/astelo/.failed.*，尝试恢复停服备份的原库和 WAL、程序、页面、单元及原签名服务状态。维护期间不要进行其他写操作。新版启动后若数据库与迁移完成时不同（包括 Agent 回报），或无法核对，则停服保留新库，拒绝自动降级，需先核对新写入。beta.20 及更早版本不能直接打开版本 12 的数据库；如需回退，使用同一份升级前数据库备份和原签名密钥，并先停用 UDP、确认入口应用兼容配置。beta.14 的订阅新增了成员和排序字段，若回退到 beta.13，请恢复升级前的配套备份。

beta.17/18 用户如只需要候选协议编辑和资源排序，更新管理端并刷新页面即可；数据库迁移至 12，TCP-only 入口无需更新 Agent 或变更订阅链接。启用 UDP 时另外升级对应 Agent。beta.15 或 beta.16 用户只需更新管理端并刷新页面。原 Clash 和 v2rayN 链接及原节点范围不变，不用更新入口 Agent。若已有反代只放行了 .yaml，需同时允许 /clash/ 下的 .txt。

beta.14 用户只需更新管理端并强制刷新页面。不需要更新 Agent 或重新配置转发。

beta.13 用户只需更新管理端，刷新面板和客户端订阅即可，不需要重装 Agent 或重新复制链接。

beta.12 用户只需更新管理端；原入口 Agent 仍使用同样的同步格式。新版本在目录中补测已启用规则的实际落地协议端口，首次读数等下一轮采样，也可在延迟页点刷新。

beta.21 用户只需升级管理端并刷新页面，数据库保持版本 12。

beta.19/20 用户可直接升级管理端至 beta.22，数据库从版本 11 自动迁移到 12。刷新页面即可使用加速订阅域名和合并后的拓扑，无需升级 Agent。

升级成功后，核对 `/opt/astelo/astelo-server --version` 和管理域名的 `/readyz`（200），浏览器强制刷新并检查原账号、入口与规则。原入口不会因管理端升级而更新同步间隔。需要低端口时见第 4 节。若只有管理端，仍需在入口机单独首次安装 Agent 后才能实际转发。

### 编辑备用协议与资源排序

- 在「落地管理 → 协议」直接编辑未生效的备用协议地址和端口，无需先从所有候选列表移除。若它正作为启用转发的当前目标，先切换到其他落地并等待应用确认，再编辑原协议；同一候选组的认证配置仍须一致。
- 线路管理、落地管理、转发管理和节点管理的表格左侧可拖动排序，或按空格、方向键操作。排序实时保存，刷新或重新登录后仍保留。筛选时只调整命中行的相对顺序，未显示行保持位置。转发管理的新顺序同步首页拓扑。
- 展示顺序不改变 Agent 监听、当前落地、候选优先级、策略组或订阅输出。新增资源追加在列表末尾。

### Clash 订阅

无需经入口转发的 Shadowsocks 或 Vless REALITY Vision，可在「资源管理 → 节点管理」手动添加完整节点，也可粘贴单节点链接、核对后保存。它不出现在拓扑、不需要 Agent；在规则目标、策略组成员或订阅兜底里可直接选择「节点 · 名称」，与「转发 · 名称」并列。只有被订阅实际引用的独立节点才进入 Clash 与 v2rayN；「全部可用转发」不会自动加上独立节点。保留原订阅 URL，不需要重新分发。

1. 在「策略管理」选择具体的转发、DIRECT、REJECT 或其他策略组，可拖动调整成员顺序。若选择「使用全部可用转发」，该组会包含后续新增的可用转发。不能直接或间接引用自身。
2. 到「规则管理」配置目标策略，拖动手柄调整匹配顺序，先匹配的规则放前面。「策略管理」的顺序决定默认的组展示顺序。
3. 在「订阅管理」选择模板、分流规则和兜底策略。面板自动带入启用规则及 MATCH 引用的所有组、嵌套成员和节点；订阅内拖动组可单独指定顺序。停用或未选中的规则不会引入凭据。模板只填写 YAML 开头。节点使用转发名称，重名用序号区分，实际入口端口单独写入 port。
4. beta.13 旧订阅保留原先选中的节点范围和附加策略组（即使策略组为“全部”也不会扩大范围）。如需切换，在编辑订阅中点「改用策略组节点」，核对数量后保存，此时不再保留旧的额外组和节点限制。

如需备用域名，在「系统设置 → 加速订阅域名」填写自己控制的域名（如 `aa.com`）。先配置 DNS、HTTPS 和到同一管理端的 `/clash/` 反代，关闭该路径的缓存和访问日志。保存后可在「订阅管理 → 更多」单独复制 Clash 或 v2rayN 加速订阅链接。清空域名只影响后续复制，已发出的链接仍使用同一令牌。此设置随管理端数据库迁移至版本 12，Agent 无需更新。

保存后在「订阅管理 → 更多」选择「复制 Clash 订阅链接」或「复制 v2rayN 订阅链接」，按 URL 导入客户端。Clash 获取完整 YAML，v2rayN 获取同一批节点（每行一个分享链接，整体 Base64 编码）。反代须将 `/clash/` 下的 `.yaml` 和 `.txt` 原样转发到管理端。客户端刷新不需要登录，链接本身包含访问凭据，请不要公开。停用或重置会同时使两种旧链接失效。

如需直接连接落地，在「落地管理 → 协议」点该条配置旁的「导出协议链接」。复制的是使用实际服务地址和端口的 `ss://` 或 `vless://`，不是入口订阅 URL。链接含凭据，不会随订阅更新或失效。

### 手动备份与升级

含落地协议、独立节点或 Clash 订阅配置时不允许业务 JSON 导出，以免泄露凭据或遗漏配置。普通业务 JSON 导出不含签名、登录信息、Agent 凭据和测量历史。只可向空配置恢复。完整备份需安装 sqlite3 并加密保存以下文件，切勿只复制运行中的数据库主文件。

```bash
install -d -m 0700 -o astelo -g astelo /var/lib/astelo/backups
BACKUP="/var/lib/astelo/backups/astelo-$(date +%F-%H%M%S).db"
runuser -u astelo -- sqlite3 /var/lib/astelo/server.db ".backup '$BACKUP'"
runuser -u astelo -- sqlite3 "$BACKUP" 'PRAGMA integrity_check; PRAGMA foreign_key_check;'
```

预期只有 ok。另行加密备份 `/root/astelo-secrets/approval.key`、`public.key` 和 `/etc/astelo/server.json`。

- **升级**　核对新版本迁移说明和协议兼容性，先备份。保留旧程序、dist、配置和服务单元。在维护窗口停止对应服务，本版管理机须同时更新程序、整个 dist 和 `deploy/systemd/astelo-server.service`，保留必要的本机配置并核对 LoadCredential 路径。旧版独立的 `astelo-signer.service` 要先停用并备份，不要套用到新版。核对配置后执行 check-config，必要时以 astelo 身份执行 migrate。若 unit 变化执行 systemctl daemon-reload。启动后检查版本、健康端点、回执和实际连接。不要覆盖 token、状态目录或重复签发凭据。
- **回退**　兼容时停服务并换回旧程序、配套静态文件和原服务单元，再执行 `systemctl daemon-reload`，按原状态启动。数据库不兼容时先隔离入口与管理端，保留故障库，在独立目录恢复并验证备份，核对所有已应用版本。禁止用旧库自动覆盖正在运行的高版本入口。
- **换机**　先停用规则并确认空快照，停止旧入口并禁用自启。管理机执行 `runuser -u astelo -- /opt/astelo/astelo-server agent revoke LINE-01`。验证旧机器已隔离后再用同一命令将 revoke 换为 confirm-retired，随后重新 issue，使用全新状态目录。令牌泄露时先撤销再隔离。撤销只阻止后续管理同步。

<a id="udp-forward"></a>
### 同端口 TCP + UDP 转发

- 默认仅 TCP。需要 UDP 的线路先升级主控，再用该线路「更多」里的原机部署/升级命令升级 Agent。已有绑定和其他线路无需重建。主控升级会把数据库从版本 9 迁移到 12，请保留升级前完整备份；Agent 升级会短暂中断其现有连接。
- 在「转发管理 → 编辑 → 转发传输」选择「TCP + UDP（同端口）」。例：监听 443，落地端口 8443，则 TCP/443 → TCP/8443，UDP/443 → UDP/8443。无需建第二条规则、部署第二个 Agent 或改用不同端口。
- 云防火墙、主机防火墙以及 IEPL/NAT 入口映射都要放行同一端口的 UDP，落地端的服务也要实际支持该端口的 UDP。面板不会自动更改防火墙。Vless REALITY Vision 使用 TCP 承载的流量仍按 TCP 转发，本选项不会替落地开启原生 UDP。延迟读数仍是 TCP 建连耗时，不证明 UDP 可达。
- UDP 按监听端口和客户端源地址/端口分别关联固定落地，保持数据报边界。双向均空闲 2 分钟后回收；UDP 与 TCP 各有独立的全局及单端口配额，默认各为 1024 / 512。切换到不同目标会关闭该规则原有 UDP 关联，新包直接去新目标；其他端口不重建。只关闭 UDP 不断开 TCP。
- 首次面板安装会在兑换绑定前预检所有已启用规则的 UDP 端口；仅 TCP 的规则不检查 UDP。UDP 端口已被其他程序占用时，运行中拒绝整版变更、继续使用原配置；释放端口后在面板重试。带已保存配置冷启动时，仍启动可用的 TCP 和其他端口，显示降级；UDP 端口释放后会重试。
- TCP-only 线路可保留旧 Agent。混合版本期间，旧 Agent 不接收含 UDP 的整版快照：先升级其 Agent 或把该线路的所有规则改回「仅 TCP」。主动回退 Agent 前，先关闭其线路所有 UDP 并等面板显示已应用，让磁盘上最后快照恢复为旧格式。不要将旧版主控直接指向版本 11 数据库，须按升级脚本恢复相应的升级前备份。

# Astelo

在一个网页管理多个转发入口。每条规则可选「仅 TCP」或「TCP + UDP」同端口。客户端保留原来的域名和端口，管理员在拓扑图中选择新的落地，入口 Agent 应用配置并回报结果。

**[下载 Linux 测试版](https://github.com/riyan6/Astelo/releases) · [VPS 安装指南](docs/deployment.md) · [已验证范围](docs/test-report.md) · [已知限制](docs/review-handoff.md)**

## 工作方式

```text
浏览器 ── HTTPS ── 管理服务 + SQLite
                         ↑
                   主动同步与回执
                         │
客户端 ── 固定地址 ── 入口 Agent ── 落地 A 或 B 上已有的服务（TCP，或同端口 TCP + UDP）
```

- 每台入口运行一个 Agent，可独立配置多个端口。管理服务不经过业务流量，落地端无需安装 Astelo。
- [一台 VPS 多个入口](docs/deployment.md#multi-entry)：每台只建一条线路、安装一个 Agent。可重复同一入口地址，按端口分别设置协议、落地和切换范围。外部入口和实际监听端口可以不同。不填则沿用直连模式。
- 更换实际目标主机或端口后，已启用规则的已有连接断开，客户端需重连。其他规则不受影响，同端点无需断开。
- 落地管理 → 协议：手动录入或粘贴单条 `ss://`、`vless://` 分享链接。每个 TCP 落地可保存多个协议，管理端加密存储密码和 UUID，不在列表回显，也不下发给 Agent。
- 每个入口固定一组可切换的落地协议。首选后仅显示匹配候选，允许不同服务端口。入口继续验证管理机签名。页面区分期望配置、上次确认结果和离线状态。
- 入口实测 TCP 建连耗时，按 1 小时、24 小时和 7 天查看趋势。TCP 连接失败率与网络丢包率含义不同。

## 升级现有部署

- **beta.22**：首页拓扑在转发名称下显示线路标签，转发管理调整列顺序并简化操作按钮。从 beta.21 升级只需更新管理端并刷新页面。
- **beta.21**：系统设置可指定加速订阅域名，订阅管理保留原链接并提供 Clash 和 v2rayN 加速链接。首页拓扑按落地合并协议，地区按落地数量计数。升级管理端前备份数据库和原签名密钥，数据库自动迁移到版本 12，无需更新 Agent。
- **beta.18/19 → beta.20**：修复升级脚本误漏 beta.18/19 的问题，管理端与 systemd/Alpine Agent 可直接升级；自动读取旧程序版本，无需输入版本号。beta.19 已迁移到版本 11 的库不再迁移。
- **beta.18 → beta.19（亦包含于 beta.20）**：升级管理端并刷新页面，数据库从 9 自动迁移至 11（先备份数据库和原签名密钥）。修正备用落地协议不能编辑的问题；线路、落地、转发和节点管理支持持久拖动排序，转发顺序同步首页拓扑。TCP-only 原 Agent 无需升级，旧订阅链接不变。
- **同端口 TCP + UDP（beta.19）**：旧规则不会自动开启 UDP。主控和对应 Agent 均升级后，在 **转发管理 → 编辑 → 转发传输** 选择「TCP + UDP（同端口）」。[网络要求和回退顺序](docs/deployment.md#udp-forward)。
- **beta.17 → beta.18**：只升级管理端并刷新页面。新增全局一体化加载遮罩，精简延迟分析、转发管理、线路/落地表单及拓扑视图，支持新增线路自动生成编号。数据库保持版本 9，无需更新 Agent。
- **beta.16 → beta.17**：只升级管理端并刷新页面。新增独立节点及规则直接选节点，旧订阅 URL 不变，无需更新 Agent。
- **beta.15 → beta.16**：只升级管理端并刷新页面。订阅管理的「更多」提供 Clash 和 v2rayN 链接，原 Clash URL 与节点范围不变；落地管理可按条导出协议链接。
- **beta.14 → beta.15**：只升级管理端并刷新页面。落地管理和首页拓扑不再显示「本机」标记，不改变已有线路、落地或协议。
- **beta.13 → beta.14**：只升级管理端并刷新页面即可。新订阅由分流规则和兜底策略自动带入嵌套策略组和节点，规则和策略组支持拖动排序。旧订阅链接及原节点范围不变。
- **beta.12 → beta.13**：只需升级管理端并强制刷新页面，已有 Agent 与转发无需重装。已有规则自动获得默认名称，可在转发管理中修改。订阅可复制到 Clash / Mihomo；含协议或订阅的库请使用[数据库与密钥备份](docs/deployment.md#profiles)，不可只存 JSON。

- **已安装入口改为 5 秒同步**：在入口机执行[入口升级脚本](docs/deployment.md#upgrade-agent)，不用重绑。重启会中断现有连接，建议安排维护窗口。延迟仍按分钟采样，与 24 小时图的 15 分钟汇总不同。
- **管理机**：普通远端转发可继续使用旧入口。要使用[本机落地](docs/deployment.md#local-service)，请先升级管理机，再升级对应入口 Agent 一次。无需逐个端口运行命令。默认安装的 beta.1 至 beta.11 请使用[管理端升级脚本](docs/deployment.md#upgrade-server)，不要重跑安装、初始化或签发命令。升级保留现有账号和配置，不会安装或重启入口 Agent。

线路管理 → **更多** 支持复制 [Agent 部署与卸载命令](docs/deployment.md#agent-actions)。已绑定的线路可在原机重装，卸载保留身份和配置。复制不会执行命令。

## 一键安装

Linux + systemd（管理端需 247+），以下命令仅用于首次安装管理机。使用 Bash 和 curl，支持 x86_64 / ARM64。脚本会下载匹配版本的发布包、校验 SHA-256、初始化配置并启动服务。只处理首次安装，不覆盖原有部署。管理服务使用 systemd 提供的密钥签名，请保留原始密钥并保护好管理机和管理员账号。

```bash
curl -fsSL https://github.com/riyan6/Astelo/releases/download/v0.1.0-beta.23/install.sh -o /root/install.sh && bash /root/install.sh
```

1. **管理机选 1**。输入管理域名和邮箱。新机器可选自动安装 Caddy，已有反代则将 HTTPS 转到 `127.0.0.1:8080`。初始密码只写入 `/root/astelo-secrets/admin-password`。
2. **入口机只需粘贴一次**。在面板添加线路，点「复制 Agent 部署命令」，10 分钟内粘贴到该 VPS 的 root 终端执行。命令只有一行，自动识别 systemd 或 Alpine OpenRC；可用 sh / Bash，缺依赖才提示安装。不要再手动签发、复制文件或拼参数。固定映射一次登记所有本机监听端口，直连且暂无规则时在面板填一个端口。
3. 确认入口在线后，在网页保存落地并创建转发。落地无需安装。已有绑定的部署命令只用于原机重装或升级，不会重新绑定。

[一键绑定、手动安装与升级](docs/deployment.md)。测试时先用空闲端口，保留原转发程序。

## 从源码构建

前端位于仓库根目录，使用 Node.js 24 和 pnpm 11.10.0。后端所需 Go 版本见 [go.mod](go.mod)。

```bash
pnpm install --frozen-lockfile
pnpm lint && pnpm build
go test ./... && go test -race ./... && go vet ./...
go build -o bin/astelo-server ./cmd/server
go build -o bin/astelo-agent ./cmd/agent
```

开发构建显示 `dev`。本地执行 `bash scripts/package.sh v0.1.0-beta.23` 可生成双架构归档和 SHA-256 清单。[发布工作流](.github/workflows/release.yml) 在 `candidate/v*` 上测试并打包；将 `main` 和同版 `release/v*` 推进到完全相同的绿色提交后，会校验并直接发布该候选工件，不重复构建。直接推版本标签仍执行全套构建测试。

### 本地前端连接已部署的管理端

在仓库根目录把 `.env.dev.example` 复制为 `.env.dev`，在里面写自己的管理端 HTTPS 地址（只写域名和可选端口，不加 `/api/v1`）：

```dotenv
BASE_URL=https://panel.example.com
```

运行 `pnpm install --frozen-lockfile`、`pnpm dev`，打开终端显示的 `http://localhost:5173`（端口以实际输出为准），用原管理端账号重新登录。浏览器只向 localhost 的 `/api/v1/` 发管理请求，由 Vite 转发到 `BASE_URL`；不需要启动本地后端、修改公网 CORS 或更新 Agent。**本地页面的修改会写入所选管理端**，复制的订阅链接仍指向公网。不要用 `--host` 对外开放。

`.env.dev` 已被 Git 忽略，改完后重启 `pnpm dev`。留空 `BASE_URL` 即关闭远端代理；此字段只用作本地开发代理的目标，不改变前端资源路径。生产构建和 `pnpm preview` 不读取该文件。

已有的 `.env.development.local`（`ASTELO_DEV_API_ORIGIN`）仍可用；存在 `.env.dev` 时只以新文件为准。

## 开发资料

[运行架构](docs/architecture.md) · [管理接口](docs/api.md) · [OpenAPI](docs/openapi.yaml) · [Agent 协议](docs/agent-protocol.md) · [性能基线](docs/benchmark.md)

最初的 Astral Eclipse 设计稿只供追溯。以现有程序、[正式迁移](migrations/001_init.sql) 和部署指南为准。

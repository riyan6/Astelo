# Astelo

在一个网页管理多个 TCP 入口。客户端保留原来的域名和端口，管理员在拓扑图中选择新的落地，入口 Agent 应用配置并回报结果。

**[下载 Linux 测试版](https://github.com/riyan6/Astelo/releases) · [VPS 安装指南](docs/deployment.md) · [已验证范围](docs/test-report.md) · [已知限制](docs/review-handoff.md)**

## 工作方式

```text
浏览器 ── HTTPS ── 管理服务 + SQLite
                         ↑
                   主动同步与回执
                         │
客户端 ── 固定地址 ── 入口 Agent ── 落地 A 或 B 上已有的 TCP 服务
```

- 每台入口运行一个 Agent，可独立配置多个端口。管理服务不经过业务流量，落地端无需安装 Astelo。
- 平滑切换只影响新连接。强制切换会断开对应规则的已有连接，客户端需要自行重连。
- 按地区筛选，按兼容组限制落地选择。兼容关系由管理员核对，平台不保存业务协议密钥。
- 管理机通过命令行集中审核并签名目标地址，入口用公钥验证。页面区分期望配置、上次确认结果和离线状态。
- 入口实测 TCP 建连耗时，按 1 小时、24 小时和 7 天查看趋势。TCP 连接失败率与网络丢包率含义不同。

## 第一次部署

建议先用一台管理机、一台入口、两个已获授权的测试目标和空闲端口。测试期间保留原来的转发服务。

1. 按每台机器的架构下载对应的 `.tar.gz` 和 `SHA256SUMS`。包内包含两个程序、前端 `dist/`、systemd 单元、安装脚本及配置模板。无需在 VPS 安装 Go 或 Node。
2. 在管理机安装 Server，配置 HTTPS、初始化管理员、创建线路和落地。审核落地并签发该线路的 Agent 凭据。
3. 在入口安装 Agent，填写管理地址、公钥、凭据和本机允许监听的范围。确认上线后再启用测试规则。

[完整命令、检查点和回退步骤](docs/deployment.md)。仅支持 TCP 转发，未实现 UDP。管理机失联期间旧转发可能继续运行，紧急停用需直接控制入口。当前版本用于预发布测试。

## 从源码构建

前端位于仓库根目录，使用 Node.js 24 和 pnpm 11.10.0。后端所需 Go 版本见 [go.mod](go.mod)。

```bash
pnpm install --frozen-lockfile
pnpm lint && pnpm build
go test ./... && go test -race ./... && go vet ./...
go build -o bin/astelo-server ./cmd/server
go build -o bin/astelo-agent ./cmd/agent
```

开发构建显示 `dev`。本地执行 `bash scripts/package.sh v0.1.0-beta.1` 可生成双架构归档和 SHA-256 清单。推送版本标签后，[发布工作流](.github/workflows/release.yml) 在 Linux 上测试、打包并发布附件，含预发布后缀的标签标记为 Pre-release。

## 开发资料

[运行架构](docs/architecture.md) · [管理接口](docs/api.md) · [OpenAPI](docs/openapi.yaml) · [Agent 协议](docs/agent-protocol.md) · [性能基线](docs/benchmark.md)

最初的 Astral Eclipse 设计稿只供追溯。以现有程序、[正式迁移](migrations/001_init.sql) 和部署指南为准。

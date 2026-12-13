首个 VPS 测试版。可从网页管理多入口转发，验证平滑与强制切换、兼容组、集中签名授权、离线恢复及入口到落地的 TCP 延迟。

**[按步骤安装及验证](https://github.com/riyan6/Astelo/blob/v0.1.0-beta.1/docs/deployment.md)**

- `uname -m` 为 `x86_64` 选 linux-amd64，`aarch64` 或 `arm64` 选 linux-arm64。另下载 SHA256SUMS 校验。
- 两种包都含 Server、Agent、前端、systemd 服务和配置样例。只需在对应机器安装所需角色。GitHub 自动附带的 Source code 是源码。
- 先在空闲测试端口验证。需要 HTTPS 管理域名、systemd 及独立 Agent 凭据。仅支持 TCP。
- 已运行的连接平滑切换后仍可继续走旧落地。强制切换会断开该规则的会话。修改已有落地地址需要重新审核，推荐先新增并审核替代端点。
- 真实 VPS、实际业务客户端、Realm 同环境性能对比与长期稳定性仍待验证。请勿直接覆盖正在使用的转发服务。

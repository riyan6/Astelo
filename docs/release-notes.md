**每个入口固定一组落地协议。** 已运行 beta.11 的入口 Agent 无需重装；[升级管理端](https://github.com/riyan6/Astelo/blob/v0.1.0-beta.12/docs/deployment.md#upgrade-server)后强制刷新页面。

- 落地管理 → 协议：每个 TCP 落地可手动录入或粘贴多条单节点链接（逐条导入）。支持 Shadowsocks 和 Vless REALITY Vision。
- 转发管理 → 编辑：选择入口与一个或多个匹配协议，清空可重新选择。不同服务端口可共用，首页拓扑与线路抽屉仅在已选范围切换。旧转发继续运行，不自动绑定候选；首次编辑或切换前请补录配置。
- 管理端加密保存凭据，不发送给 Agent。含协议的库请[备份数据库与原密钥](https://github.com/riyan6/Astelo/blob/v0.1.0-beta.12/docs/deployment.md#profiles)，不支持 JSON 导出。SQLite 自动迁移至 v6，回退必须恢复升级前配套备份。

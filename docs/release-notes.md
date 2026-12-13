**同一台入口 VPS，一个 Agent 管多个固定端口。** [先升级管理端](https://github.com/riyan6/Astelo/blob/v0.1.0-beta.11/docs/deployment.md#upgrade-server)并刷新，再[在原机升级 Agent](https://github.com/riyan6/Astelo/blob/v0.1.0-beta.11/docs/deployment.md#upgrade-agent)一次。保留绑定和已有规则，升级重启会中断连接。

- 线路管理 → 编辑 → 添加端口映射，入口地址允许重复，按端口分别选择 Shadowsocks 或 Vless。点「规则」为每组配置落地，独立切换。
- 新机一次登记所有端口；标准面板入口已运行 443 时可热加 8443。反向加 443 需要原机具备低端口权限并允许该端口，升级不静默提权。详见[多端口说明](https://github.com/riyan6/Astelo/blob/v0.1.0-beta.11/docs/deployment.md#multi-entry)。
- 主控 SQLite 自动升级至 v5。回退必须恢复升级前配套备份，不能直接用旧版打开新库。

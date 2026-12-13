**同机落地改为直接保存使用。** [先升级管理端](https://github.com/riyan6/Astelo/blob/v0.1.0-beta.10/docs/deployment.md#upgrade-server)并刷新，再[升级需要同机落地的入口 Agent](https://github.com/riyan6/Astelo/blob/v0.1.0-beta.10/docs/deployment.md#upgrade-agent)一次。旧绑定和配置不变，Agent 重启会中断连接。普通远端入口无需更新。

- 在落地管理填写唯一线路的 VPS 地址及代理服务端口，保存后直接建规则或切换，不再为每个端口运行命令。
- 新模式只连接该入口实际持有的公网监听地址，不自动使用 NAT 映射或仅监听回环的服务。beta.9 原有精确回环配置保留。详见[同机落地说明](https://github.com/riyan6/Astelo/blob/v0.1.0-beta.10/docs/deployment.md#local-service)。
- 支持原版 systemd 及 Alpine OpenRC 入口升级。主控 SQLite 仍为 v4。

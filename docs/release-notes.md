入口 Agent 空闲时改为每 5 秒左右同步一次。正常在线时仍每分钟采样一次 TCP 延迟；24 小时图上的 15 分钟是汇总粒度。首次连接和配置结果无需等到下一轮。

**已安装入口**：在入口 VPS 执行 [upgrade-agent.sh](https://github.com/riyan6/Astelo/blob/v0.1.0-beta.7/docs/deployment.md#upgrade-agent)，不重绑、不覆盖配置或凭据。重启会中断现有连接，请安排维护窗口。

**已有 beta.6 管理端**：不需要为了改变已有入口的同步间隔升级。若希望面板为新入口生成本版安装命令，可单独[升级管理端](https://github.com/riyan6/Astelo/blob/v0.1.0-beta.7/docs/deployment.md#upgrade-server)。

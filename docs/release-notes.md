保存 TCP 落地后即可在同一兼容组创建转发，无需另一次确认或选择模式。旧版未签名的落地可直接选择，首次保存启用的规则时处理，不在升级时批量启用。入口仍会校验签名和本机访问策略。

**已有 beta.1 至 beta.3 管理端**：按[升级说明](https://github.com/riyan6/Astelo/blob/v0.1.0-beta.4/docs/deployment.md#upgrade-server) 运行 `bash upgrade-server.sh`，无需额外参数。要求 systemd 247+ 和原管理机签名密钥。脚本保留原账号、配置、数据库和密钥，迁移原版 systemd 单元。不需要重装入口或重新签发。升级后请强制刷新网页。

管理进程现可直接使用签名密钥，需保护管理端及管理员会话。原 beta.3 的独立签名服务不再需要。若只安装了管理端，仍需按[入口安装指南](https://github.com/riyan6/Astelo/blob/v0.1.0-beta.4/docs/deployment.md) 单独部署入口 Agent 才能实际转发。

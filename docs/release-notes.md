管理端可选在网页核对并确认落地，不必每次登录服务器。默认仍用命令行审核；在线签名需单独启用，入口继续用原公钥验证。转发页补充了落地选择提示。

**已有 beta.1 / beta.2 管理端**：使用 [升级说明](https://github.com/riyan6/Astelo/blob/v0.1.0-beta.3/docs/deployment.md#upgrade-server) 中的 `upgrade-server.sh`，不要重装或重新签发。默认保留原审核方式。要在网页确认落地，先阅读[权限变化](https://github.com/riyan6/Astelo/blob/v0.1.0-beta.3/docs/panel-approval.md)，然后在升级命令后加 `--enable-panel-approval`。本版无需数据库迁移或入口升级。

**首次安装**：按 [管理机与入口安装指南](https://github.com/riyan6/Astelo/blob/v0.1.0-beta.3/docs/deployment.md) 分别安装。支持 Linux AMD64 / ARM64、systemd，只支持 TCP。实际线路与长时间运行仍需在自有环境验证。

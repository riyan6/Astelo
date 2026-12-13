支持固定上游入口：客户端使用入口地址和入口端口，Agent 仅监听本机指定端口。平常只需切换落地。已有线路仍按直连多端口工作。

**已有 beta.1 至 beta.4 管理机**：按[升级说明](https://github.com/riyan6/Astelo/blob/v0.1.0-beta.5/docs/deployment.md#upgrade-server) 执行 `bash upgrade-server.sh`。升级前安排维护窗口，脚本停服备份后将 SQLite 迁移至版本 2。旧程序不能打开新库。升级后强制刷新浏览器。

管理端不会操作上游或更新入口。已有 Agent 本机白名单允许的高端口可继续使用。实际监听端口低于 1024 时需新版 Agent、明确的单端口授权及服务权限，详见[安装指南第 4 节](https://github.com/riyan6/Astelo/blob/v0.1.0-beta.5/docs/deployment.md)。不要抢占已有服务端口。

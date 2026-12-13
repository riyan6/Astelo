**[先升级管理端](https://github.com/riyan6/Astelo/blob/v0.1.0-beta.9/docs/deployment.md#upgrade-server)**，刷新面板。原有普通远端转发无需重装入口。管理端数据库升级至 v4，勿直接换回旧二进制。

- [同机落地](https://github.com/riyan6/Astelo/blob/v0.1.0-beta.9/docs/deployment.md#local-service)：保存与线路 VPS 同地址的 TCP 落地，从落地管理复制命令，到所属入口核对并确认服务端口。命令同时升级 Agent，不需重新绑定；重启会中断连接。仅此入口可经回环使用已确认的服务。
- [Alpine + OpenRC 入口](https://github.com/riyan6/Astelo/blob/v0.1.0-beta.9/docs/deployment.md#alpine)：从线路管理复制命令，直接在 root 的 ash 终端粘贴。只在确认后补装缺失的依赖，支持开机启动、原机维护和保留身份的卸载。管理端仍使用 systemd。

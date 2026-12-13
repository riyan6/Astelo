**入口机不再需要拼命令、手动签发或传绑定文件。** 在未绑定线路点击「复制安装命令」，10 分钟内粘贴到对应 VPS 的 root Bash 执行。命令含一次性票据，请勿转发。固定映射沿用本机监听端口。

[已有管理机升级](https://github.com/riyan6/Astelo/blob/v0.1.0-beta.6/docs/deployment.md#upgrade-server)：默认安装的 beta.1 至 beta.5 使用本版 upgrade-server.sh，停服备份并迁移数据库至版本 3，升级后强制刷新网页。已绑定入口无需重新安装，旧程序不能直接打开新库。

[安装说明与排障](https://github.com/riyan6/Astelo/blob/v0.1.0-beta.6/docs/deployment.md)。既有绑定、已占用端口、解析失败或网卡地址不明确时不会直接覆盖安装。

- **订阅管理 → 更多**：分别复制 Clash 和 v2rayN 订阅链接。v2rayN 刷新得到 Base64 编码的节点列表，每行一条 Shadowsocks 或 Vless 分享链接。已有 Clash 订阅地址和原节点范围不变，重置或停用同时作用于两种格式。
- **落地管理 → 协议**：在编辑、删除旁按条导出 `ss://` 或 `vless://`，使用协议自己的服务地址和端口；移除抽屉顶部的说明文字。
- 侧边栏菜单项增加 4 px 间距，选中背景与悬停背景不再贴在一起。

**从 beta.15 只需[升级管理端](https://github.com/riyan6/Astelo/blob/v0.1.0-beta.16/docs/deployment.md#upgrade-server)并刷新页面。** 不用升级入口 Agent，也不用重新绑入口或重录配置。若反代仅放行旧的 `.yaml` 路径，请同时放行 `/clash/` 下的 `.txt` 路径。

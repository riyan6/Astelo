本版简化 Server 和 Agent 首次部署。支持交互式安装与 AI 无人值守参数，自动识别 Linux AMD64 / ARM64、下载发布包并校验 SHA-256。

```bash
curl -fsSL https://github.com/riyan6/Astelo/releases/download/v0.1.0-beta.2/install.sh -o /root/install.sh && bash /root/install.sh
```

管理机自动初始化数据库、签名密钥和管理员，空机可选配置 Caddy。网页新建入口后，在管理机运行 `bash /root/install.sh issue LINE-01`，将生成的私密绑定文件安全传至对应入口。Agent 安装时无需手写 JSON。

[安装命令与 AI 部署参数](https://github.com/riyan6/Astelo/blob/v0.1.0-beta.2/docs/deployment.md)

仅用于首次安装，不覆盖已有部署。已有测试版请按升级说明操作。只支持 TCP，真实业务兼容性、线路性能和长时间运行仍待 VPS 验证。

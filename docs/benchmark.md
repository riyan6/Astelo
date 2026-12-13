# 性能基线与待验收项

## 已执行的控制面实验

2026-12-13，darwin/arm64，Go 1.27.0，临时 SQLite，HTTPS 回环。运行以下命令可复现。

```sh
ASTRAL_SCALE=1 go test -count=1 -v ./internal/agent -run TestScale
```

4 条线路、14 个落地，临时库用 SQL 构造 564480 条测试记录，只有一条线路启动 Agent。100 次串行交替切换，每次并行读取一条路径的七天历史。每次主动调用两次同步处理，再读取操作结果。一次运行的 P50 为 16.863583 ms，P95 为 18.210083 ms，记录到 0 次失败。各轮末采样的整个 Go 测试进程 HeapAlloc 最大值为 130668064 字节，含测试客户端、SQLite、认证和服务端，不是单独 Agent 的 RSS。未测点击至确认 P95，此处没有常规轮询等待。

TestDuplexDuringSwitch 在真实回环 TCP 上校验了两个方向各 4 MiB 字节，并执行 100 次路由变更。它检查字节和清理，无吞吐结论。

## Realm 对照尚未执行

固定 [Realm v2.9.6](https://github.com/zhboner/realm/tree/7e9f44c4b6414079fdd7ed27eea155066df80dd9)，realm_io 0.5.4。核对 [构建选项](https://github.com/zhboner/realm/blob/v2.9.6/Cargo.toml)、[普通 TCP](https://github.com/zhboner/realm/blob/v2.9.6/realm_core/src/tcp/plain.rs)、[半关闭](https://github.com/zhboner/realm/blob/v2.9.6/realm_io/src/bidi_copy.rs) 和 [Go splice](https://go.dev/src/net/splice_linux.go)。Realm 默认启用 brutal-shutdown，另外构建仅启用 multi-thread 的版本对齐半关闭语义。

仅在授权隔离 Linux 环境对比直连、固定 Realm 构建和本项目。记录二进制摘要、内核、虚拟化、CPU 配额、可用内存、网络参数、FD 限制、端点与测量负载。各组预热后至少五轮，循环顺序交替。基准轮和跟踪系统调用的诊断轮分开。保留原始失败和异常断开。

待测单连接、多连接、100/1000/资源允许时 5000 并发、空闲长连、频繁短连、双向、单向、异常重连、负载下切换、24/72 小时运行。大并发前调整双方会话和 FD 上限。记录吞吐、成功建连数、端到端 P50/P95/P99、同吞吐 CPU、RSS、FD、内核网络内存、Go 协程和 GC、失败率、切换与无关端口断连数。Realm 无 Go 协程指标。

目标为吞吐达到 Realm 的 95%、同吞吐 CPU 不超过 120%、P99 无明显恶化、平滑切换和无关端口异常断开为零。未验证 Linux splice 实际命中、VPS 带宽利用率和长期资源趋势。当前没有性能数据支持引入第二套引擎。

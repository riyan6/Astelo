# 独立审阅交接

## 交付范围

Go 单模块的管理服务和入口 Agent、SQLite 初始迁移、已有 React 页面真实接入、保存落地时签名、TCP 平滑与强制切换、运行回执、操作日志、配置备份恢复、入口 TCP 延迟与手动刷新。未部署公网。请先读 [架构](architecture.md)、[测试记录](test-report.md) 与 [部署](deployment.md)。

|位置|重点|
|---|---|
|[migrations](../migrations/001_init.sql)|组合外键、历史保留、约束、运行版本和时间|
|[store.go](../internal/server/store.go)、[http.go](../internal/server/http.go)|事务回滚边界、Argon2id、会话与访问控制|
|[write.go](../internal/server/write.go)、[network.go](../internal/server/network.go)|幂等优先于版本检查、停用引用、保留端口、整批快照|
|[target.go](../internal/server/target.go)、[sync.go](../internal/server/sync.go)|端点策略、逐端点签名、绑定退役、过期上报、终态不逆转|
|[agent.go](../internal/agent/agent.go)|目录独占、序号预留、持久化和异常恢复、DNS 策略|
|[engine.go](../internal/forward/engine.go)|会话登记、在途拨号取消、强制切换提交点、半关闭及退出|
|[measure.go](../internal/agent/measure.go)、[latency.go](../internal/server/latency.go)|真实拨号路径、样本幂等和原始值汇总|
|[network.ts](../src/lib/network.ts)、[line-status.tsx](../src/components/line-status.tsx)|异步写入、状态缓存、回执和旧确认展示|
|[DashboardPage](../src/pages/DashboardPage.tsx)、[ExitPicker](../src/components/exit-picker.tsx)|双向拓扑选择、分组过滤、强制切换|

## 相对设计稿的决策

- 前端写入保留既有页面设计和主题。没有新增分组菜单。备份 schemaVersion 为 2，缺失分组需人工补齐。无可用连接数与速率时使用横线。
- 原始 SQL 属于设计稿，正式迁移见 migrations。单连接串行事务，未引入 ORM、消息队列、Realm 进程。初始 schema 仅支持空库和本实现创建的库。
- 保存合规 TCP 落地后即可选用，目标签名随快照及测量目录分发。新增 applying。强制切换使用持久 epoch，重试或收到相同快照不会重复断开。
- 全双工健康空闲连接默认保留，半关闭后最长 30 分钟。默认整机 1024、每端口 512。冷启动局部恢复，运行期整批提交。域名拨号预算包含 DNS。

## 已知限制及优先审查项

1. 信任域为共享公钥的全部入口。管理服务可通过 systemd 凭据读取签名私钥；管理员账号或管理服务失陷可能导致新增恶意端点。旧签名无独立撤销机制。控制面与其他入口地址需部署时维护 denyIPs 和网络限制。域名解析结果可变化。
2. 旧库未签名的落地不在启动时批量激活，保存启用的规则时按落地补签。共享落地的端点变更或补签影响所有引用它的启用规则。需要逐条切换时应新增替代端点。
3. 已确认只代表监听和路由。系统不检查真实代理认证，不自动重新拨已有连接。可复用连接会保留旧落地。半关闭后仍持续发送超过 30 分钟的场景存在截断风险。未验证长期 FD、协程和内核内存趋势。
4. 追踪事务失败、目录同步异常、旧绑定重放、失败版本被替代和重新绑定。重启缺端口按 degraded 报告，失联机器无法由管理端保证停止。没有跨机器原子提交。
5. SQLite 查询与同步串行。会话限速在进程内，默认按直接对端 IP 统计，反代后的用户共享该 IP 限额。历史快照和审计暂无自动裁剪。批量和预检仍可能只返回第一个错误。日志页面只展示最近 200 项，服务端提供游标。
6. 上线前补齐 [测试记录](test-report.md) 中未完成项。重点包括 Linux systemd、真实受管线路、目录故障、回退、多入口故障和 [Realm 对照](benchmark.md)。当前证据不足以声称生产性能或长期无泄漏。

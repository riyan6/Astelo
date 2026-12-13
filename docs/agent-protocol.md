# Agent 协议 v1

权威字段定义见 [wire.go](../internal/protocol/wire.go)。全部请求使用 HTTPS、Authorization Bearer 和线路独立令牌，POST 为 JSON。后端根据令牌反推绑定。每次有效同步令 lastSeen 更新，15 秒未同步判离线。令牌撤销只禁止以后访问管理端。

## 集中审核

默认使用下述管理机 CLI；也可显式启用[面板单项审核](panel-approval.md)。后者在独立进程使用相同签名格式，不更改 Agent 协议。

管理机 CLI 对全部待审 TCP 端点按 ID 排序，计算紧凑 JSON 数组的 SHA-256。approve 在事务内重算并比对审核摘要，清单变化需要重新审核。对每个 Target 单独签名，Agent 首次部署时固定同一 Ed25519 公钥。签名消息由 ASCII 前缀、换行和如下顺序的 Go JSON 组成。

```text
astral-target-v1
{"exitUid":"u","exitId":"A","endpointRev":1,"host":"a.example","targetPort":443,"signature":""}
```

公钥和签名使用无填充标准 Base64。签名绑定资产 UID、ID、端点版本、规范化主机和端口，作用域为持同一公钥的所有入口。新建、变更地址、端口或传输层协议必须重新审核。当前实现修改运行中目标会先产生无有效签名的快照，Agent 拒绝它并保留旧监听，审核后自动发布更高版本。为避免等待审核期间同线路其他更改被整批拒绝，推荐先添加新端点、审核后再切换。

批准域名意味着允许其以后解析到的合规地址。每次实际拨号重新验证全部解析结果，混入禁止地址则整组拒绝，只连接本次检查的数值 IP。本机策略还限制监听范围和 denyIPs。签名没有自动过期或独立撤销列表。若管理机被完全控制，旧签名仍可能被重放，紧急阻断需在本机防火墙隔离或轮换信任。日常移除先撤下规则并确认，再删资产。

## 同步

POST /agent/v1/sync 的首次请求如下。seq 必须为正且高于此前接受的值。

```json
{"bindingId":"b","seq":1,"version":"1.0.0","runtime":"unknown","issues":[],"applied":null,"rejected":null,"applying":null}
```

响应包含 serverTime、bindingId、lineUid、desiredRev、catalogRev、measurementEnabled、refreshJobId、snapshot 和 sha256。无待领配置时 snapshot 为 null，sha256 为空字符串。快照 schema 为 1，内容包括 lineUid、revision、listeners。监听项包含 ruleId、port、epoch 和上述 Target 的全部字段。按原始快照字节验 SHA-256。rev 0 表示真实空快照。

- 每次同步携带当前实际运行状态 unknown、ready 或 degraded，issues 列出缺失端口。applied、applying、rejected 各自使用 revision 和 sha256，rejected 还携带 code。只有 ready 能推进确认。
- 接收后对非零版本发送 applying 进度，如已被更高版本替代则重新获取。整批应用完成后立即发送新 seq。HTTP 200 只表示报告已处理。拒绝后保存 rejected，直到收到更高版本。
- 传输失败按 1、2、4、8、16、30 秒加抖动退避。认证失败、报告冲突、身份不符或版本倒退停止同步，保留数据面，在本机核查并重启恢复。
- 状态目录独占锁，state.json 持久化绑定、预留序号上界、已提交快照和拒绝记录。先预留 1024 个序号，重启跳过之前的预留区。临时文件同步后原子重命名并同步目录。目录同步失败时按新文件重建，持久化重新确认前不发成功报告。冷启动恢复可用监听并重试缺失项。损坏或身份错误停止启动，禁止手改版本号。

## 测量

GET /agent/v1/targets 返回 catalogRev 与 targets，使用 targetPort。POST /agent/v1/samples 使用 bindingId、catalogRev、minute、jobId、items。周期 jobId 为空字符串。每个样本包含 exitUid、endpointRev、measuredAt、status、delayUs。服务端拒绝错误版本、超窗、重复目标和错误状态，周期按分钟首次有效值保存。手动按任务与线路去重。目录变化取消待执行任务。暂停测量不影响实际转发。

# Agent 协议 v1

权威字段定义见 [wire.go](../internal/protocol/wire.go)。全部请求使用 HTTPS、Authorization Bearer；首次安装使用一次性票据，正常运行使用线路独立令牌，POST 为 JSON。后端根据令牌反推绑定。每次有效同步令 lastSeen 更新，15 秒未同步判离线。令牌撤销只禁止以后访问管理端。

## 首次安装

线路页面生成的一次性短票经标准输入传递。安装器只向原管理地址通过 HTTPS 发送短票，不放入 URL 或命令行参数，不跟随重定向。两个请求均为 POST，正文为 `{}`，使用 `Authorization: Bearer <短票>`。

1. `/agent/v1/enroll/plan` 返回 lineUid、host、ports、denyHosts、serverUrl、publicKey，不兑换绑定。安装端需先核对网卡和监听端口，解析管理机、线路和映射入口地址加入本机 denyIPs，并校验版本和下载内容。
2. `/agent/v1/enroll` 验证同一条线路、配置版本和安装计划，在单个事务中创建绑定并删除短票，返回原绑定格式 lineUid、bindingId、token、publicKey、serverUrl。正式令牌不出现在面板命令中。401 表示安装票已失效或使用过，409 表示配置或线路状态冲突。响应丢失时先核对面板绑定状态，不要重复签发。

管理机和入口机均应避免记录 Authorization 和请求/响应正文。复制的命令可能进入终端历史，在到期或兑换前请按敏感信息保管。

## TCP 目标签名

管理服务通过 systemd LoadCredential 读取原有 approval.key，启动时验证其与配置公钥一致。管理员保存 TCP 落地时，服务在同一事务内校验并签署数据库中的规范化端点，不提供独立签名接口。管理服务和已登录管理员现在都在目标授权的信任边界内。Agent 仍然固定部署时的 Ed25519 公钥，签名格式不变。签名消息由 ASCII 前缀、换行和如下顺序的 Go JSON 组成。

```text
astral-target-v1
{"exitUid":"u","exitId":"A","endpointRev":1,"host":"a.example","targetPort":443,"signature":""}
```

公钥和签名使用无填充标准 Base64。签名绑定资产 UID、ID、端点版本、规范化主机和端口，作用域为持同一公钥的所有入口。端点地址、端口或协议变化时增加版本；对新 TCP 端点重新签名后再发布快照。旧签名保持有效；旧库中未签名的落地首次被明确保存到启用的规则时补签，不在启动时批量签发。

使用域名意味着允许其以后解析到的合规地址。每次实际拨号重新验证全部解析结果，混入禁止地址则整组拒绝，只连接本次检查的数值 IP。本机策略还限制监听范围和 denyIPs。签名没有自动过期或独立撤销列表。若管理机被完全控制，旧签名仍可能被重放，紧急阻断需在本机防火墙隔离或轮换信任。日常移除先撤下规则并确认，再删资产。

## 入口本机服务

主控仅为与唯一所属线路 VPS 主机名或 IP 相同的落地签署 `localLineUid`，使用独立前缀 `astral-local-target-v1` 绑定线路、登记主机和服务端口。普通签名和远程目标防护不变。主控通过已认证同步上报中的版本号判断支持情况（v0.1.0-beta.10 起的本系列及 v0.1.0），不增加上报字段。旧 Agent 仍只会收到其支持的目标；其他线路不会收到同机目标或相应测速任务。

先升级主控和使用同机直连的 Agent。仅允许与本机 `listenIp` 一致、且确实存在于本地接口的公网地址；域名的全部解析结果须指向该地址。每次连接和测速都会重验目标、线路签名与控制机隔离，向已核验的数值公网 IP 发起连接，并固定同一源地址。不允许 `allowedPorts` 内的端口、22、8080 或控制机的非标准 HTTPS 端口。管理机与入口必须独立部署，DNS 模糊或网卡不匹配时拒绝，不回退到私网或回环。

新引入的直连端点在提交快照前逐一尝试 TCP 连接，同一端点去重，整次预检共用 3 秒预算。无法确认地址时上报 `LOCAL_ADDRESS_DENIED`，连接失败时上报 `LOCAL_SERVICE_UNREACHABLE`。整版失败前一版本继续生效，修复后在主控重试。已在用的同机端点和重启恢复的缓存快照不重复做连通性预检，真正拨号时仍需核验。仅此前 beta.9 已存在的 `localServices` 精确匹配项继续走 `127.0.0.1`，与公网路径互不回退，不自动增加配置。主控不会修改本地配置，也不会验证或转换应用层协议。


## 同步

POST /agent/v1/sync 的首次请求如下。seq 必须为正且高于此前接受的值。

```json
{"bindingId":"b","seq":1,"version":"1.0.0","runtime":"unknown","issues":[],"applied":null,"rejected":null,"applying":null}
```

响应包含 serverTime、bindingId、lineUid、desiredRev、catalogRev、measurementEnabled、refreshJobId、snapshot 和 sha256。无待领配置时 snapshot 为 null，sha256 为空字符串。快照 schema 为 1，内容包括 lineUid、revision、listeners。监听项包含 ruleId、port、epoch 和上述 Target 的全部字段。按原始快照字节验 SHA-256。rev 0 表示真实空快照。外部映射不进入快照，port 只表示本机监听端口。allowedPorts 沿用本机白名单；1–1023 仅允许逐个指定（如 [[443,443]]），不允许覆盖低端口的范围。低端口还需要系统许可，不能抢占已被其他服务占用的端口。

- Agent 启动立即同步，正常每轮完成后等待 5 秒加 0–199 毫秒随机偏移。首次确认监听正常、已应用版本与主控期望一致后，本次进程只记录一次 `initial sync ready`；这不代表落地可达。
- 每次同步携带当前实际运行状态 unknown、ready 或 degraded，issues 列出缺失端口。applied、applying、rejected 各自使用 revision 和 sha256，rejected 还携带 code。只有 ready 能推进确认。
- 接收后对非零版本发送 applying 进度，如已被更高版本替代则重新获取。整批应用完成后立即发送新 seq。HTTP 200 只表示报告已处理。拒绝后保存 rejected，直到收到更高版本。
- 传输失败按 1、2、4、8、16、30 秒加抖动退避。认证失败、报告冲突、身份不符或版本倒退停止同步，保留数据面，在本机核查并重启恢复。
- 状态目录独占锁，state.json 持久化绑定、预留序号上界、已提交快照和拒绝记录。先预留 1024 个序号，重启跳过之前的预留区。临时文件同步后原子重命名并同步目录。目录同步失败时按新文件重建，持久化重新确认前不发成功报告。冷启动恢复可用监听并重试缺失项。损坏或身份错误停止启动，禁止手改版本号。

## 测量

开启测量后，每个 Agent 按主控时间每分钟对目录中的 TCP 落地测量一轮，非仅当前转发目标。前 10 秒内首次符合条件的同步触发，整轮预算 50 秒，不补跑错过的分钟。手动刷新独立于周期历史；24 小时曲线按 15 分钟聚合，不是每 15 分钟测一次。

GET /agent/v1/targets 返回 catalogRev 与 targets，使用 targetPort。POST /agent/v1/samples 使用 bindingId、catalogRev、minute、jobId、items。周期 jobId 为空字符串。每个样本包含 exitUid、endpointRev、measuredAt、status、delayUs。服务端拒绝错误版本、超窗、重复目标和错误状态，周期按分钟首次有效值保存。手动按任务与线路去重。目录变化取消待执行任务。暂停测量不影响实际转发。

## 固定入口多端口（beta.11）

仅对支持该字段的面板绑定 Agent，主控确认快照属于该绑定、线路为固定模式且全部启用监听均有登记后，返回可选 fixedProof。它是对线路 UID、绑定 ID 和快照 SHA-256 的独立域 Ed25519 签名（见 protocol.FixedMessage）。旧版同步不带此字段。该签名不替代逐个落地的签名和既有本机地址、端口校验。

标准入口只接受签名快照中的实际高端口，不修改本机静态范围或操作系统权限。低端口仍需本地明确允许。使用动态端口的已应用快照连同证明持久化，离线恢复时重新校验。任一端口申请失败不提交新快照，保留此前成功的转发。

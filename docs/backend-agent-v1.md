> **历史设计稿，不能用作部署教程。** Astelo 已改用集中签名授权和新的安装路径。请使用 [VPS 部署指南](deployment.md) 和 [正式数据库迁移](../migrations/001_init.sql)。

# Astral Eclipse · 后端与入口 Agent 开发规格 v1

**状态**　待评审的实现契约，2026-12-13。仓库目前只有前端演示。文中 API、二进制、部署参数和 SLA 目标均待开发。配套 [SQLite 初始结构](backend-agent-v1.sql) 可在空库执行。示例中的域名、地址、标识和时间只用于测试，不代表真实服务器。

**交付目标**　管理员始终使用同一个入口地址。在网页把 `sh.example.com:10001` 的落地从香港切到东京后，新建 TCP 连接进入东京，已建立的连接继续走香港，另一端口不受影响。管理员能知道这次变更是否真正应用、失败后谁仍在转发，并能看见**从该入口到各候选落地服务端口**的连接耗时。

阅读顺序：[范围与决策](#scope) · [数据与约束](#data) · [一次切换](#switch) · [管理 API](#admin) · [Agent 协议](#wire) · [本地转发](#proxy) · [延迟分析](#latency) · [前端接入](#web) · [部署恢复](#deploy) · [验收与评分](#qa)。

<a id="scope"></a>
## 1. 范围与实现决策

### 1.1 谁做什么

```text
浏览器 ── 同源 HTTPS ── 管理后端 ── SQLite
                           ↑
             Agent 主动 HTTPS 同步、回执、上传样本
                           │
客户端 ── 固定入口 IP/域名:端口 ── 入口 VPS 上的 Agent ── 落地 VPS 已有的 TCP 服务
```

- 一条线路对应一台入口 VPS、一个 Agent。一个 Agent 持有多个监听端口。每条规则表示一个入口端口当前指向的一个落地。允许多条规则共用落地。不预生成线路与落地的所有转发组合。
- 落地只提供已存在的服务，不安装本项目 Agent。后端不承载用户 TCP 数据，入口不开放远程管理端口。管理面短暂中断，已运行的转发继续。
- 仅管理自己有权管理的 VPS 和明确批准的落地端点。客户端认证和加密由原有服务负责。转发层不解析用户协议、不注入 PROXY 头、不记录内容。落地看到的对端通常为入口服务器，部署前核对源地址白名单。
- v1 包含单管理员、线路/落地/规则、切换、审计、配置导出及空库导入、TCP 延迟分析。连接失败率不等于 IP 丢包率。没有 ICMP、机器探针、流量报表、通知、自动选路、多租户、远程命令执行及 Agent 自升级。
- UDP 只保留资产记录，不能参与 v1 转发及 TCP 测量。连接数、吞吐量暂不采集。界面显示未知或隐藏，严禁继续用演示值。

### 1.2 建议评审时先确认的默认值

| 选择 | v1 约定 | 原因与代价 |
|---|---|---|
| 实现 | Go 单模块，`cmd/server` 与 `cmd/agent` 两个 Linux 二进制，标准库 HTTP、net、database/sql，按需引入 SQLite 驱动和 x/crypto | 共享协议类型，前端仍用现有 Vite。提交 go.mod/go.sum，固定工具链和依赖版本 |
| 存储 | 单实例后端，SQLite 本地持久卷，WAL，单写队列或单写连接 | 以 4 入口 × 14 落地为基准，无 Redis、MQ、集群选主。扩容先测写入与历史查询 |
| 同步 | Agent 每 2 秒主动同步一次，变化时拉取整条线路快照，应用后立即回执 | 少量线路实现简单。在线正常网络下，点击至页面确认目标 p95 ≤ 4 秒，非硬实时 |
| 转发 | Agent 内置 TCP 监听与双向复制 | 原需求用 realm 举例。为明确控制单端口热切换和旧连接，首版选内置实现。暂不开发第二套引擎，不假设外部工具支持无损热载 |
| 离线修改 | 保存期望，显示等待，重连取最新版本 | 离线停用、删除也不会立刻关闭公网端口。界面必须明确提示 |
| 管理安全 | 同源 HTTPS、服务端会话；每条线路单独签发凭据 | 首次签发、换机、撤销走后端本机 CLI，避免增加独立运维菜单 |

建议目录按职责划分为 `internal/api`、`internal/store`、`internal/protocol`、`internal/agent`、`internal/forward`、`internal/latency`、`migrations`。两个程序共用快照结构和错误码，Agent 不依赖数据库。模块内先以普通函数和结构体实现。

### 1.3 实施顺序

| 阶段 | 可单独交付的结果 | 进入下一阶段前检查 |
|---|---|---|
| M1 | 空库迁移、管理员、配置校验、管理 API、操作/快照事务 | 用同一条请求重放，库内只有一次切换。无权限无法读配置 |
| M2 | Agent 同步、TCP 转发、启动恢复、回执 | 在隔离测试环境用两个本地回显服务，验证常连和新连接分流。通过 API 先跑通第 10 章的 T01–T10，M3 再从网页复测 |
| M3 | 替换前端本地读写，三个切换入口、失败展示、日志、导入导出 | 两个浏览器同时打开，切换、离线、重试都能看到同一结果 |
| M4 | 授权端点的定时与手动测量、历史聚合、三处延迟联动 | 固定样本算出第 7 章的数字。关闭测量后不影响转发 |
| M5 | 受限账户部署、备份恢复演练、升级、完整验收 | 提交测试证据、已知限制、回退步骤，按第 10 章评分 |

<a id="data"></a>
## 2. 先对齐现有前端与持久化

现状以 [network.ts](../src/lib/network.ts) 的 schema、`validate`、`commit` 和 [latency.ts](../src/lib/latency.ts) 为准。`astral-eclipse.network.v1` 是浏览器演示数据。生产首次启动返回空数组，严禁自动导入 demo 或任意浏览器缓存。

### 2.1 JSON 字段

| 对象 | 可写字段 | 只读字段与约束 |
|---|---|---|
| Line | `id,name,region,host,provider,type,expires,remark` | `agent` 由服务端计算。`host` 是客户使用的入口地址，不能拿到 VPS 上直接当监听网卡 |
| ExitNode | `id,name,region,host,port,protocol,provider,ipType,expires,remark` | `protocol` 仅 TCP 或 UDP，`port` 是落地的实际服务端口。改地址、端口或协议递增 `endpointRev` |
| ForwardRule | `id,lineId,exitId,port,enabled,remark` | `port` 是入口监听端口。`connections,speed` 读为 null，写入拒绝。`enabled` 为期望状态 |
| LineState | 无 | `lineId,desiredRev,appliedRev,runtime,sync,lastSeen,failedRev,errorCode,operationId,appliedListeners`，见第 3 章 |
| Audit | 无 | `id,time,actor,action,detail,requestId,operationId`。time 为 UTC Unix 毫秒，按自增 id 倒序 |

1. 新增时提供 id，沿用 LINE-01、EXIT-01、R1 或前端生成的 UUID。评审建议收紧为 `[A-Za-z0-9_-]{1,64}` 全串匹配，同类大小写不敏感唯一，显示保留原大小写。更新路径 id 与对象 id 一致且不可改。引用入库前解析为原始 id。旧备份存在不兼容 id 时逐项报告，不静默改名。
2. name 必填 1–100 个 Unicode 字符。region 严格取「中国大陆、中国香港、中国台湾、日本、新加坡、韩国、美国、英国、德国、澳大利亚、加拿大、法国、荷兰」。provider/type/ipType 最长 100，remark 最长 500。非必填文本缺省空串，expires 为空串或真实日历日期 YYYY-MM-DD，仅提示，不自动停用。文本去首尾空白，禁止控制字符。密码和凭据不做 trim。
3. host 必填，最多 253 字节。接受规范 IPv4、无方括号且无 zone 的 IPv6、ASCII 域名。域名每段 1–63 字节，仅字母数字和内部连字符。拒绝 URL、通配符、路径、端口、纯数字伪 IPv4。域名小写，IP 解析后统一表示并还原映射 IPv4。显示拼接才用 `[IPv6]:port`。端口为 JSON 整数 1–65535，拒绝布尔值、字符串和小数。实际允许监听范围还要经过 Agent 本机策略。
4. 新建规则必须选已存在的线路和 TCP 落地，enabled 必填布尔。停用规则仍占端口。数据库同时约束 `(lineId,port)`、`(规范化 line.host,port)`，满足 [ForwardsPage](../src/pages/ForwardsPage.tsx) 与 network.validate 的两层检查。不同入口可使用相同端口。域名别名指向同一物理机器由部署方确认，不能仅靠字符串推断。
5. 任何规则引用的线路或落地都不可删除，包括停用规则。变更被引用落地为 UDP 拒绝。跨线路迁移须先停用并确认旧线路已撤下监听，再改 lineId，最后启用。拒绝一步移动运行中规则。端口变更在同一线路内可一次提交。
6. 已发出撤下操作但尚未确认时，阻止释放旧绑定、删除旧资源或复用其监听端口给另一规则。检查最新已确认快照和自它以来**所有可能已被领取**的快照，含确认丢失的版本。保守实现取 `rev >= appliedRev` 至 desiredRev 的并集，未确认从 0 起，未绑定且无待确认退役记录的线路可直接编辑。旧快照里的同一规则允许更新目标、纠错和回退。拒绝冲突时返回相关 lineId/port/rev。确认撤下只证明停止接收新连接，销毁旧 VPS 前仍要等业务常连排空。

### 2.2 数据库落地细节

- [backend-agent-v1.sql](backend-agent-v1.sql) 是第一版迁移基线。每条 SQLite 连接打开 foreign_keys 和 busy_timeout，数据库存本地磁盘，写事务 `BEGIN IMMEDIATE`。参数绑定，不拼接用户输入。SQL 负责唯一、外键和基础检查，应用层仍需校验 JSON 类型、语义与授权。启动核对 user_version，迁移失败停止启动。参考 [SQLite 外键说明](https://www.sqlite.org/foreignkeys.html)。
- `config_meta.revision` 是全局业务配置修订号，初值 0。管理员一次有效业务变更只递增一次。心跳、回执、样本、登录、签发凭据不推进它。`catalog_rev` 在 TCP 候选集合或端点内容变化时每事务加一。每条线路另有从 0 起的 `desired_rev`。不要混用这三个计数。
- 创建线路即写空监听的 v0 快照。v0 不对应分发任务，未发布过业务版本时 operationId=null，首次空监听失败以 degraded 报告并本地重试。lines.uid、exits.uid、binding_id、operation id 由服务端随机生成，删除后重建同名资源发新 uid。rules.line_host 取自服务端线路，随 host 级联更新。业务 id 不能用作 Agent 身份凭据。
- 快照只含本线路所有启用规则，按 port 升序，数组为空写 `[]`。对比忽略 revision 的快照内容，实际变化才发新版。编辑名称、备注、入口展示地址、停用规则的目标只更新配置。编辑共享落地地址/端口时对所有启用引用线路分别发版，每条线路至多一次。删掉最后一个监听必须发布空数组。
- 每次配置提交在同一事务内写业务数据、修订号、快照、操作/分发记录、审计、幂等结果。网络调用和等待 Agent 在事务之外。数据库忙超时返回可重试错误。读取 network 时在同一读事务内构造一致视图。样本批量短事务写入，禁止占锁做 DNS 或 TCP 连接。

<a id="switch"></a>
## 3. 以一次真实切换为主线

### 3.1 端到端样例

初始配置修订号 42，LINE-01 已确认第 7 版，R1 指向 EXIT-01。管理员想切到 EXIT-05。下例用测试 id 缩写。请求头中的会话、CSRF 和幂等键见第 4 章。

```http
POST /api/v1/rules/R1/switch HTTP/1.1
Content-Type: application/json
If-Match: "42"
Idempotency-Key: 1db4ca9c-7a57-431f-84e8-c261b90ff719
X-CSRF-Token: <session-csrf>
Cookie: __Host-astral=<opaque-session>

{"exitId":"EXIT-05"}
```

服务端先从数据库取 R1，**只改 exitId**，保持 lineId、port、enabled、remark。提交后返回 HTTP 202，浏览器显示「正在切换 · 香港 01 → 东京 01」。

```json
{
  "revision": 43,
  "operationId": "op_43",
  "state": "pending",
  "deliveries": [
    {"lineId":"LINE-01","revision":8,"state":"pending","errorCode":null}
  ]
}
```

Agent 下次同步领取 v8，原端口继续监听，更新新连接使用的目标。确认后 `GET /api/v1/operations/op_43` 返回以下内容。

```json
{
  "revision":43,
  "operationId":"op_43",
  "state":"applied",
  "deliveries":[{"lineId":"LINE-01","revision":8,"state":"applied","errorCode":null}]
}
```

前端再读 network。当 R1 仍指向 EXIT-05、运行快照也一致、该线路在线且 ready，才提示「已切换至东京 01」。这里证明 Agent 已采用目标，不保证代理账号、TLS 或落地业务健康。切换前已建立的连接按第 6 章保留。

### 3.2 事务与重试伪代码

```text
authenticate, authorize, check CSRF, validate JSON shape and size
BEGIN IMMEDIATE
  lookup (adminId, Idempotency-Key) first
  if unexpired:
      same request hash -> return stored HTTP status and body
      different hash -> 409 IDEMPOTENCY_CONFLICT
  compare If-Match with current config revision, mismatch -> 412
  load current rows, validate references, reserved ports, protocol and transition
  derive affected lines from both old and new references
  write mutation; if unchanged store 200 unchanged with no operation and commit
  bump global revision once; bump catalog if necessary
  insert operation
  for each affected line:
      construct complete desired listeners
      skip if content equal (except explicit retry)
      increment desired_rev, persist immutable snapshot
      mark previous pending delivery for this line superseded
      insert new pending delivery
  append audit, store response including operationId and status for 24 hours
COMMIT
respond 202 when any delivery exists, otherwise 200 saved
```

- 请求指纹为大写方法、规范路径、If-Match 原值、原始 body 的长度分隔串取 SHA-256。一次用户意图生成一个 UUID，网络重试复用完全相同的字节与头。校验失败回滚，不能留下部分对象。幂等返回的是首次响应，最新进度查操作接口。幂等窗口过后先重读，不能盲重放。
- 两个页面同时基于 42 写入，只有第一个能成功。另一个收到 `412 REVISION_CONFLICT` 后更新视图并让用户重新选择。前端须保存**打开编辑器时**的版本，禁止轮询后用新版本覆盖旧表单的校验条件。
- 变化仅涉及元数据或停用规则时返回 `state=saved`，deliveries 为空，提示「配置已保存」。同一目标重复请求返回 `state=unchanged,operationId=null,deliveries=[]` 和当前 revision，不发新版本；若在等待，仍显示原进度。
- 失败不回写旧业务配置。用户可以修复原因后重试整条线路，或者选择原落地发出更高版本。两者都要重新校验。永不把 desiredRev 往回改。共享落地涉及多台机器只保证各台独立应用，界面逐条展示具体结果。

### 3.3 状态与展示

| 名称 | 取值及判断 |
|---|---|
| agent | 无绑定或尚无首次同步为「未安装」，最近一次有效同步距今 ≤ 15 秒为「在线」，其余为「离线」。服务端时间判定 |
| runtime | unknown 未知，ready 已按所报版本运行，degraded 监听异常或本地状态不确定。离线时保留最后报告并注记时间 |
| sync | 当前版明确拒绝为 failed；否则 appliedRev 与 desiredRev 相同且 ready 为 applied；其余为 pending。离线与同步分开，离线不能标「运行中」 |
| delivery | pending → applied、failed 或 superseded。明确拒绝为 failed，终态不可改。新版本替代未确认版本时标 superseded，表示不再等待，并不证明它从未短暂生效 |
| operation | 无分发为 saved。存在 pending 为 pending。全为同一终态取该终态。其余完成组合为 partial。失败或部分成功需展示每条线路和错误码 |
| appliedListeners | 最近确认的快照 listeners。未确认过为 null，确认空配置为 []。不要用当前 exits 表反查覆盖当时 host/targetPort |

删除或停用后若旧快照仍有监听，拓扑或行内提示保留「上次确认仍在转发」及旧端点，操作记录可继续查询。Agent 重启报告 degraded 时，旧确认仅作历史，不作为实时保证。断网 10 秒只改变等待文案，不能推断失败。明确拒绝后必须使用新版本重试；短暂传输故障直接重试同一版本。

<a id="admin"></a>
## 4. 管理 API

### 4.1 通用约定与身份

管理接口前缀 `/api/v1`，仅同源 HTTPS。请求与响应为 UTF-8 JSON，成功直接返回表中对象，无外层 data。时间均为 UTC Unix 毫秒，日期字段除外。列表无数据用 []。拒绝未知字段、重复 JSON 键、尾随第二个 JSON 值。普通管理请求 ≤ 64 KiB，批量与恢复 ≤ 5 MiB。错误不返回堆栈、凭据或数据库原文。

- 本机 `server admin init --email ...` 交互读取密码，禁止默认密码和密码命令行参数。单管理员，重复 init 拒绝。重置密码用独立命令并注销全部会话。密码用独立随机盐和 Argon2id，建议初值 64 MiB、3 次、并行度 1，按部署容量限制并发。见 [OWASP 密码存储](https://cheatsheetseries.owasp.org/cheatsheets/Password_Storage_Cheat_Sheet.html)。
- 登录只接受正确 Origin 和 application/json。账号/IP 双维度限制失败频率，默认 5 次/分钟，统一错误提示。会话用安全随机 32 字节，库内只存其 SHA-256，登录换新，绝对有效期 12 小时。Cookie 为 `__Host-astral`，Secure、HttpOnly、SameSite=Strict、Path=/，不带 Domain。禁止在 localStorage 存凭据。
- 除登录外，管理写请求验证会话、Origin 与 `X-CSRF-Token`，令牌与会话绑定，注销立即失效。禁用跨域读写，不信任外部伪造的转发头。返回敏感数据设 Cache-Control: no-store。参考 [OWASP 会话管理](https://cheatsheetseries.owasp.org/cheatsheets/Session_Management_Cheat_Sheet.html) 和 [CSRF 防护](https://cheatsheetseries.owasp.org/cheatsheets/Cross-Site_Request_Forgery_Prevention_Cheat_Sheet.html)。
- 所有配置写接口（下表标 W）需要 `If-Match: "当前配置版本"` 和 `Idempotency-Key`。从 network.revision 取值，状态轮询不改变这项写前提。登录、注销、恢复预检、测量刷新不属于配置写。Agent 接口不接受管理 Cookie。

### 4.2 路由清单

| 方法与路径 | 输入 | 结果 |
|---|---|---|
| POST /auth/login | `{email,password}` | 200 `{email,csrfToken,expiresAt}` 并设 Cookie |
| GET /auth/me | 无 | 同上，未登录 401 |
| POST /auth/logout | 空对象 | 204 无正文，清 Cookie |
| GET /network | 无 | 200 一致视图，字段见下。v1 前端沿用本地过滤和分组 |
| POST /lines、/exits、/rules（W） | 第 2 章对应可写对象 | 第 3 章写结果。新增规则 id 由前端生成 |
| PUT /lines/{id}、/exits/{id}、/rules/{id}（W） | 完整可写对象，含相同 id | 第 3 章写结果。修改启用状态也可走下方专用接口 |
| DELETE /lines/{id}、/exits/{id}、/rules/{id}（W） | 普通删除无正文；线路可传退役确认，见 [API](api.md) | 第 3 章写结果。仍在线或尚有引用返回 409；原机已停止或销毁时可在面板一次确认删除 |
| POST /rules/{id}/switch（W） | `{exitId}` | 只改目标，禁止传其他字段 |
| POST /rules/{id}/enabled（W） | `{enabled}` | true 启用、false 停用，不接受 toggle |
| POST /lines/{id}/retry（W） | `{failedRev}` | 仅当前版本 failed 时重新生成同内容的更高版本。其他情况 409 |
| POST /exits/import（W） | `{items:[ExitNode,...]}` | 1–500 条，全有或全无。允许缺 id，由后端生成 UUID，额外返回按原顺序排列的 ids |
| GET /operations/{id} | 无 | 第 3 章当前操作详情 |
| GET /logs | `beforeId?,limit?,action?,q?` | `{items,nextBeforeId}`，id 严格小于游标，默认及上限 200，末页游标 null |
| GET /backup | 无 | 下载 `{schemaVersion:1,lines,exits,rules}`，仅可写字段，应用大小与恢复上限一致 |
| POST /restore/validate | 备份本体 | 200 `{revision,counts:{lines,exits,rules},warnings:[]}` 或逐项错误，不产生写入 |
| POST /restore（W） | 同一份备份本体 | 仅空配置且无绑定时允许。重新全量校验，一次提交，按线路发布快照 |
| GET /latency/matrix、GET /latency/history、POST /latency/refresh、GET /latency/refresh/{id} | 见第 7 章 | 只操作已登记落地，不能通过参数指定任意网络地址 |

以下是单线路、两个候选落地切换中时的完整 network 示例。`lineStates` 以数组返回，按 lineId 关联。查询时同时给出最新分发操作 id，刷新页面后可继续跟踪。

```json
{
  "revision":43,
  "lines":[{"id":"LINE-01","name":"华东骨干主线","region":"中国大陆","host":"sh.example.com","provider":"上海联通","type":"IEPL","expires":"","remark":"","agent":"在线"}],
  "exits":[
    {"id":"EXIT-01","name":"香港 01","region":"中国香港","host":"hk01.example.com","port":443,"protocol":"TCP","provider":"HKT","ipType":"家宽","expires":"","remark":"","endpointRev":1},
    {"id":"EXIT-05","name":"东京 01","region":"日本","host":"tyo01.example.com","port":443,"protocol":"TCP","provider":"IIJ","ipType":"原生 IP","expires":"","remark":"","endpointRev":1}
  ],
  "rules":[{"id":"R1","lineId":"LINE-01","exitId":"EXIT-05","port":10001,"enabled":true,"remark":"","connections":null,"speed":null}],
  "lineStates":[{
    "lineId":"LINE-01","desiredRev":8,"appliedRev":7,"sync":"pending","runtime":"ready",
    "lastSeen":1797084000000,"failedRev":null,"errorCode":null,"operationId":"op_43",
    "appliedListeners":[{"ruleId":"R1","port":10001,"exitId":"EXIT-01","host":"hk01.example.com","targetPort":443}]
  }]
}
```

### 4.3 错误、备份与操作记录

```json
{"code":"LISTENER_CONFLICT","message":"监听地址已被占用","requestId":"req_23","fields":[{"path":"port","reason":"sh.example.com:10001 已被 R1 使用"}]}
```

| HTTP | 稳定 code | UI 动作 |
|---|---|---|
| 400 / 413 / 415 | INVALID_JSON / BODY_TOO_LARGE / CONTENT_TYPE | 修正输入，批量标示 `items[2].port`，界面提示第 3 条 |
| 401 / 403 | UNAUTHENTICATED / FORBIDDEN、CSRF_INVALID | 重新登录或阻止，清私有缓存 |
| 404 | NOT_FOUND | 刷新资源，保留未提交表单 |
| 409 | DUPLICATE_ID、LISTENER_CONFLICT、IN_USE、DRAIN_REQUIRED、IDEMPOTENCY_CONFLICT、RESTORE_NOT_EMPTY、INVALID_TRANSITION | 展示冲突资源和原因 |
| 412 / 428 | REVISION_CONFLICT / PRECONDITION_REQUIRED | 附 currentRevision，重新读取并确认 |
| 422 | VALIDATION_FAILED、UNSUPPORTED_PROTOCOL、INVALID_REFERENCE | 对应字段提示，禁止部分提交 |
| 429 / 503 / 500 | RATE_LIMITED / STORE_BUSY / INTERNAL | 429/503 给 Retry-After。未知结果重试同一幂等键，不提示已成功 |

- 支持 [SettingsPage](../src/pages/SettingsPage.tsx) 旧 `{lines,exits,rules,logs}` 文件。只在旧格式迁移入口剥离 agent、connections、speed、logs，列入 warnings。禁止恢复会话、Agent 凭据、运行状态、伪造审计和延迟。旧 UDP 引用、非法 id、大小写冲突等列全错误，不擅自丢弃规则。生产去掉「重置演示」，非空库整库恢复按第 9 章离线操作。导出预估超过 5 MiB 时明确报告并走数据库备份，不能生成无法导回的文件。
- 审计记录新增、编辑、删除、导入、启停、切换、重试、回执终态、签发/撤销、登录和恢复。例「R1 · 华东骨干主线 :10001 · 香港 01 → 东京 01 · 等待确认」「LINE-01 v8 已应用」。保存当时名称与业务 id；审计日志不随业务对象删除。审计与对应事务同提交，同一 ACK 不重复写日志。禁止记录密码、Cookie、Authorization、完整请求体与转发内容。

<a id="wire"></a>
## 5. Agent 身份与同步协议

### 5.1 绑定和凭据

1. 先建线路。在后端主机执行计划提供的 `server agent issue --line LINE-01`，只允许本机授权系统用户运行。事务内生成 bindingId 与 32 随机字节的 base64url 凭据，agents 表仅保存凭据 SHA-256 和绑定信息。一次性输出到受保护文件或交互终端，重复 issue 拒绝。通过已有安全管理通道交给该入口。
2. Agent 配置固定 serverUrl、lineUid、bindingId 和 tokenFile，使用系统可信 CA 或显式私有 CA，验证主机名，禁止忽略证书或跟随到其他源的重定向。接口前缀 `/agent/v1`，请求头 `Authorization: Bearer <token>`。认证后由数据库反推线路，body 中任何身份只做一致性校验。Agent 不可访问管理接口、别的线路、管理员数据或执行任意命令。
3. 每个绑定只允许运行一个进程。状态目录独占锁，禁止把目录克隆到另一主机。换机、密钥泄露、更换绑定按第 9 章处理。凭据泄露或 Agent 本机被控制时，服务端无法仅凭 ACK 证明机器真实在转发。
4. v1 采用短轮询。同步请求总超时 5 秒，正常每 2 秒一次，加少量随机偏移。应用完成、新错误、恢复后立即再同步。单一串行循环，不并发 apply。传输失败指数退避 1、2、4、8、16、30 秒并加随机抖动，成功复位。401/403 停止获取新配置并记录凭据异常，不重复刷请求。已运行转发按第 9 章的断联约定处理。

### 5.2 POST /agent/v1/sync

每次上报当前**实际运行**情况，同时请求最新快照。请求 ≤ 16 KiB，服务端响应只发该线路的快照，快照上限 1 MiB、每线路最多 256 条规则，超出在管理写入时拒绝。包含快照时响应为 JSON，原始快照作为独立的 `snapshot` 子对象原样嵌入，校验方式见下。

```json
{
  "bindingId":"bind_01","seq":101,"version":"1.0.0",
  "runtime":"ready",
  "applied":{"revision":7,"sha256":"51e77851199f001fc0e34a53d95d7df306250d98407ba65f8a6e626a63f61ac2"},
  "rejected":null
}
```

```json
{
  "serverTime":1797084000000,"lineUid":"lu_01","bindingId":"bind_01",
  "desiredRev":8,"catalogRev":3,"refreshJobId":null,
  "sha256":"9312d85fee10e0e4f11148c947c674bc3b8a00a867d5ac796518d9cdf4689977",
  "snapshot":{"schema":1,"lineUid":"lu_01","revision":8,"listeners":[{"ruleId":"R1","port":10001,"exitId":"EXIT-05","host":"tyo01.example.com","targetPort":443}]}
}
```

成功应用后立刻用下个 seq 发送以下请求。响应同上，已同步时 `snapshot=null,sha256=null`，响应保留 desiredRev 及测量提示。同步成功 HTTP 200 只代表后端已收到本次报告。

```json
{
  "bindingId":"bind_01","seq":102,"version":"1.0.0","runtime":"ready",
  "applied":{"revision":8,"sha256":"9312d85fee10e0e4f11148c947c674bc3b8a00a867d5ac796518d9cdf4689977"},
  "rejected":null
}
```

若应用前本机策略拒绝东京目标，旧版继续正常运行，改发下例。此例与上面的成功报告是互斥场景。被拒绝的版本不能重复自动应用。

```json
{
  "bindingId":"bind_01","seq":102,"version":"1.0.0","runtime":"ready",
  "applied":{"revision":7,"sha256":"51e77851199f001fc0e34a53d95d7df306250d98407ba65f8a6e626a63f61ac2"},
  "rejected":{"revision":8,"sha256":"9312d85fee10e0e4f11148c947c674bc3b8a00a867d5ac796518d9cdf4689977","code":"TARGET_DENIED"}
}
```

**快照字节测试向量**　分别对以下两行各取 SHA-256，小写 hex，去掉行尾换行。结果分别等于示例 v7、v8 的 sha256。服务端存一份紧凑 JSON 原始字节，不在响应阶段重新编码字段。Agent 先用 json.RawMessage 取子对象字节验摘要，再严格解码。摘要用于版本一致性，身份认证依赖 HTTPS 与凭据。

```jsonl
{"schema":1,"lineUid":"lu_01","revision":7,"listeners":[{"ruleId":"R1","port":10001,"exitId":"EXIT-01","host":"hk01.example.com","targetPort":443}]}
{"schema":1,"lineUid":"lu_01","revision":8,"listeners":[{"ruleId":"R1","port":10001,"exitId":"EXIT-05","host":"tyo01.example.com","targetPort":443}]}
```

### 5.3 必须实现的校验顺序

1. 首次启动没有已运行配置时 `applied=null,runtime=unknown,rejected=null`，不能用版本 0 代替未知。0 是一个真实空快照，照常应用并回报。Agent 不能因硬盘上有文件就上报 ready。
2. seq 为每个 binding 单调递增正整数。Agent 持久化预留一段序号，例如先把上界 1024 写盘再使用 1–1024，重启跳过未用段。每次网络尝试用新 seq，报告内容可重复。后端同事务校验绑定和 `seq > last_seq`，否则 `409 STALE_REPORT`，不能更新心跳或覆盖新状态。状态目录丢失按换绑处理。
3. 对照该 lineUid 存档的 revision 与 sha256。未知版本、错误摘要、超前版本、applied 低于上次确认、已拒绝版本冒充成功返回 `409 REPORT_MISMATCH`，停止自动推进并核对存档。首次之外本机丢状态可报 unknown/null，后台保留最后确认值，实际状态标未知并重发当前期望。更新 last_seen 用服务端接收时间。
4. ready 且合法 applied 时更新最近确认。报告比 desiredRev 小但比上次确认新，允许记录为中间运行状态，不能完成更新版本或反转 superseded。仅同线路同版本 pending → applied 才写成功审计。已确认版本重复上报只更新运行状态。degraded 不能确认新版本。
5. rejected 需确为本线路发过的更高版本，且与 applied 互斥。只对当前期望版本的 pending 记 failed 和错误码。更旧拒绝不污染当前状态。Agent 把明确拒绝记录持久化，重连仍报告，直到收到更高版本。服务端不重发已失败的当前版本。提交新快照时清空当前 failedRev/errorCode，历史保留。
6. 只有 Agent 本次未 ready 或所报版本与当前期望不一致，且当前版本未明确拒绝，才带 snapshot。校验 schema、lineUid、bindingId、desiredRev、字节摘要、规则 id 与端口唯一性，拒绝旧版和同版不同内容。相同版本且健康直接重复确认，禁止重开监听。若同版本本地监听异常，可恢复缺失监听后重新报告 ready。
7. 传输损坏、身份不符、协议未知时保持旧版，不发送假成功或把校验失败当作业务失败。对身份/协议问题停止重试并提示本地诊断，临时网络问题退避重试。若服务端返回低于本机持久化最高版本的期望，进入 `REVISION_REGRESSION`，按恢复流程处理。
8. 执行时收到后续切换不需要排队重放每个中间版本。已经在途的旧版可能短暂生效，下次同步直接取最新完整配置。禁止以「最后一个到达的响应」覆盖更高版本。
9. 不把测量上传当成心跳。控制面响应丢失时只重传本机真实状态；仅收到 HTTP 200 不能作为本地提交依据。

<a id="proxy"></a>
## 6. Agent 本地转发实现

### 6.1 两类地址和策略

- `line.host` 仅用于页面展示、地址唯一性和客户端连接。监听 IP 取 Agent 本机配置的**一个明确网卡地址**，监听端口来自规则。默认只绑定回环用于开发。生产显式配置网卡、允许监听的端口区间、入口防火墙及授权来源，默认拒绝范围外端口和管理端口。不要自动修改系统防火墙。
- 本机维护独立于后端的**批准目标清单**，按精确 host + targetPort 授权，必要时再限制预期 IP/CIDR。后端新增资产并不自动扩大 Agent 权限。实际接入新落地前按第 9 章更新相关入口清单，可从资产清单批量审核生成。未批准的测量返回 blocked，转发应用返回 TARGET_DENIED。不得接收 URL、脚本、任意路径或命令。
- 每次实际拨号前解析 A/AAAA，规范化所有结果。禁止回环、链路本地、私网、组播、未指定地址、云元数据、本机、控制面及其他已知入口监听回路；混合合法和禁用结果整体拒绝。验证后只拨这次批准的数值地址，不能再次按域名拨号。DNS 更新仍受同样约束。测试使用注入的受控拨号器/隔离测试网络，不提供生产绕过开关。详见 [OWASP SSRF 防护](https://cheatsheetseries.owasp.org/cheatsheets/Server_Side_Request_Forgery_Prevention_Cheat_Sheet.html)。
- 应用前验证策略与格式，**不以远端业务可达作为提交条件**。DNS 暂时失败、服务拒绝连接时，只影响实际拨号及测量。禁止自动指向另一个落地。监听是否成功、落地是否可达、旧连接是否结束是三个独立事实。

### 6.2 同一线路完整替换

一条线路只有一个配置写协程。维护 `port → listener` 表和一张只读 `port → {ruleId,exitId,host,targetPort}` 路由表。已接受连接保存目标副本。使用短锁或原子指针在一个提交点替换整张路由表，锁内禁止网络 I/O。

| 差异 | 应用动作 | 对存量连接的影响 |
|---|---|---|
| 同一 ruleId 和端口，仅目标变化 | 复用原监听，替换路由 | 已取得旧路由的连接继续使用旧目标，不重拨 |
| 新增、启用 | 先准备新监听，提交前不转发 | 无影响 |
| 停用、删除 | 提交时移除路由，停止接受新连接，关闭该规则已登记的双端连接和在途拨号 | 明确断开，界面操作前提示。其他规则不受影响 |
| 同规则改入口端口 | 先验证新端口可监听，再撤旧 | 原端口按停用处理；新端口失败则保留原状 |
| 配置内容一致、仅版本变化 | 更新版本和持久化记录 | 不重启、不重复监听 |

**崩溃一致性**　文件系统和 socket 无法一起做数据库事务。使用「已提交快照 + 临时文件 + 启动重放」明确边界。

1. 校验整个快照和本机策略，计算 diff。先为全部新增端口建立 listener，暂不启动转发，也不使用多进程端口复用绕过占用。任一失败，关闭所有暂存 listener，保留所有旧路由。返回 `PORT_IN_USE / LISTEN_DENIED / TARGET_DENIED / INVALID_SNAPSHOT`。
2. 把绑定、revision、sha256、原始快照写到同目录临时文件，权限 0600，fsync 文件，原子重命名替换 committed 文件，fsync 父目录。重命名前失败清理暂存资源，报告 `STATE_WRITE_FAILED`。重命名后状态不确定时进入 degraded，按已提交文件恢复，不能声称整批已回滚。
3. 在提交锁内交换路由表、登记新 listener 代次、使旧代次失效并标记待关闭的连接。解锁后启动新增 accept 循环、关闭废弃 listener 和应断开的会话。旧 accept 返回时检查代次，避免同端口重用后串线。完成本地自检才回报 ready。提交后出现异常先重建已提交版本，不能向后端发送矛盾的 NACK。
4. 进程启动校验绑定、文件摘要及当前策略。已提交文件有效则整批重建监听后再报 ready。若启动时某端口被占用，清理新建监听，报告 degraded，按退避重新尝试或获取更高版本。不把启动失败伪装成上次已经成功版本的首次拒绝。损坏文件隔离并要求在线重新核对，禁止自动信任更低版本。
5. 断电点测试至少覆盖准备中、rename 后未交换、交换后 ACK 发送前、ACK 返回丢失。重启后只见完整旧版或完整新版。进程重启会中断存量连接，无损保证只覆盖**进程持续运行时的同端口切换**。

### 6.3 单连接生命周期

```text
Accept → 核对 listener 代次并在同一把短锁下读路由、登记会话与 cancel
       → 复制目标后释放锁 → 按策略解析并限时拨号
       → 同时向两个方向复制字节
       → 单侧 EOF 对另一端 CloseWrite，允许反向响应完成
       → 双侧结束、超时、强制停用或异常时关闭连接并注销会话
```

- 切换分界点为读取路由副本的时刻。旧连接已拿到旧目标，即使尚在拨号，也不能改到新目标。停用与登记共享锁，检查取消信号，避免拨号返回后复活。不要在入口做 HTTP 解析或重写字节。半关闭行为参见 [Go TCPConn.CloseWrite](https://pkg.go.dev/net#TCPConn.CloseWrite)。
- 默认拨号总预算 5 秒含 DNS，整机并发会话 4096、每监听 1024，超额关闭新连接且限频记录。双向均无活动 30 分钟才超时，单向持续传输不应误杀。处理慢读写与背压，不能按流量无限增大内存。上述容量按机器与文件描述符预算可调整。
- 停止进程先停止接收，最多给已有会话 30 秒排空，再取消残余会话并退出。资源关闭可重复调用。局部 accept 循环意外退出应标 degraded，并尝试修复，避免网页一直显示正常。

<a id="latency"></a>
## 7. TCP 延迟与连接失败率

### 7.1 数据从哪里来

测量由入口 Agent 发起，目标为批准清单中的已登记 TCP 落地服务端口，包括尚未启用转发的候选落地。不能从浏览器、后端或公网第三方代测。只做 TCP 建连后立即关闭，不发送应用数据。结果仅说明该入口到该服务端口的 TCP 表现。服务若不允许空连接，部署时从批准清单中排除。

1. Agent 开始时及 sync.catalogRev 变化时调用 `GET /agent/v1/targets`。响应为 `{catalogRev,targets:[{exitUid,exitId,endpointRev,host,port}]}`，仅返回 TCP，空集用 []。用绑定确认来源。只收到目录变化不能触发监听重启。控制面失联超过 15 秒暂停新测量，已运行的转发保留。
2. 每个 UTC 分钟一次，每个目标每轮最多一次，不自动补测失败。在每分钟前 5 秒内按线路分散启动，默认并发 4，单项总超时 3 秒，整轮 50 秒，前一轮未结束不叠加。用单调时钟计从向选定数值 IP 发起 TCP connect 到连接建立的时间，排除 DNS、TLS、业务握手，整数微秒上报。多地址按固定地址族优先级和数值排序取首个合规地址。DNS 与连接共用总超时预算，DNS 阶段超时记 dns_error。
3. 周期批次用服务端 sync.serverTime 校准 UTC 分钟，记录实际测量时间。误差超过 30 秒暂停并报时钟错误。测量与转发分别限并发，转发优先。整轮预算耗尽时未测目标留空，记录覆盖率；不伪造超时。按 4×14 估算每天 80,640 条、7 天 564,480 条。上线前按实际数量验证能否在预算内完成，超预算降低频率需重新确认统计口径。
4. 手动刷新由网页发任务，Agent 从 sync.refreshJobId 领取。对该线路的当前目录做一轮，任务 60 秒有效。手动样本只更新 latest，不能改变历史权重。每条线路只保留一个活跃任务，冲突或 30 秒内重复发起返回 429 并给 Retry-After。未绑定或离线线路标 skipped。到期未完成标 expired。目录变更取消旧目录任务，刷新界面可重新执行。

### 7.2 上传及幂等

`POST /agent/v1/samples`，与 sync 使用同一凭据。每次上传该线路一轮结果，最大 1 MiB。`minute` 为 UTC 分钟序号 floor(unixMs/60000)。周期 jobId 为 null，手动使用真实 jobId。以下示例对应同一时间段的两个目标。

```json
{
  "bindingId":"bind_01","catalogRev":3,"minute":29951400,"jobId":null,
  "items":[
    {"exitUid":"eu_01","endpointRev":1,"measuredAt":1797084000123,"status":"ok","delayUs":34500},
    {"exitUid":"eu_05","endpointRev":1,"measuredAt":1797084000432,"status":"refused","delayUs":null}
  ]
}
```

- 验证绑定、目录版本、目标归属及 endpointRev、批内唯一、时间范围和状态。禁止提交 lineId 代替认证。周期上报需在该分钟起点后 120 秒内，measuredAt 属于该轮且不得超过服务端当前时间 5 秒，手动在任务窗口内。目录过时返回 `409 CATALOG_STALE`，丢弃旧批次重取目录，禁止把旧 host 的历史挂到新 host 上。
- `ok` 仅接受 0–3,000,000 微秒整数，其他状态必须传 null。`timeout/refused/unreachable` 为 TCP 连接尝试失败。`dns_error/blocked/local_error` 表示未得到有效 TCP 尝试，单独标示，不进入 TCP 失败率。离线与缺测不生成样本。
- 周期按 `lineUid,exitUid,endpointRev,minute` 唯一，重复批次首次有效值为准，不能覆盖已落库的该分钟值。只对新样本更新 latest，且按 measuredAt 严格递增。手动按 jobId + lineUid 首次完成有效，状态更新与 latest 同事务。重复上传同一有效批次返回 200 `{accepted:0,duplicates:N}`，成功初次返回 `{accepted:N,duplicates:0}`。无效批次整体拒绝。
- 过期清理每小时小批执行，保留最近 7 天另加当前分钟，查询限制窗口。修改落地端点立即从矩阵清除旧值，历史按当前 endpointRev 隔离。换机时清除该线路旧测量，避免把另一台机器的样本拼到一起。

### 7.3 管理端读取

| 接口 | 输入、输出 |
|---|---|
| GET /latency/matrix | 可选 `lineId`。返回 `{serverTime,revision,items:[{lineId,exitId,endpointRev,status,delayMs,measuredAt,stale}]}`。不返回 UDP 读数，页面依据配置标「UDP · —」。未测 status=unknown，delayMs、measuredAt 为 null |
| GET /latency/history | 必传 `lineId,exitId,range`，range 为 `1h/24h/7d`。返回下方结构。无效 range 返回 422，UDP 返回 UNSUPPORTED_PROTOCOL |
| POST /latency/refresh | body 为 `{}` 请求全部线路或 `{"lineId":"LINE-01"}` 请求一条线路。返回 202 `{jobId,expiresAt}`，只创建任务，无直接拨号 |
| GET /latency/refresh/{id} | 返回 `{jobId,finished,lines:[{lineId,state}]}`，全部不再 pending 时 finished=true。任务完成后重读矩阵，跳过与过期逐项提示 |

矩阵以 lineId + exitId 关联。超过 120 秒的读数标 stale，展示上次时间，不作为当前延迟排序。成功新鲜值从小到大，同值按 id，过期/失败/未知置后。展示保留 1 位小数，正常 0 必须显示 0.0 ms。点击失败单元格也能查历史。

**历史返回片段**（下例只列最后两个桶，实际必须补齐整个窗口）：

```json
{
  "lineId":"LINE-01","exitId":"EXIT-05","range":"1h","stepMinutes":1,
  "from":1797080460000,"to":1797084060000,
  "summary":{"minMs":10,"avgMs":14,"maxMs":20,"jitterMs":5,"failurePct":25,
             "successes":3,"failures":1,"excluded":1,"missing":55},
  "points":[
    {"time":1797083940000,"delay":12,"failure":0,"status":"ok"},
    {"time":1797084000000,"delay":20,"failure":0,"status":"ok"}
  ]
}
```

- 以 UTC 当前分钟结束时刻为 to（不含），from=to−窗口。1h 返回 60 个 1 分钟桶，24h 返回 96 个 15 分钟桶，7d 返回 84 个 120 分钟桶。按 from 对齐，time 是桶起点毫秒，升序。前端按本地时间显示，跨日显示日期。当前桶可能未完整。
- summary 用原始样本计算。min/avg/max 仅计成功。抖动按时间排序，取相邻成功样本延迟差的绝对值均值，沿用前端忽略中间失败的口径。失败率 = 100 × TCP 失败次数 / (成功次数 + TCP 失败次数)。无有效尝试时为 null；全部 TCP 失败时为 100%，延迟仍为 null。成功不足两次时 jitterMs 为 null。先算后舍入，ms 保留 1 位，百分数保留 2 位。
- 每桶 delay 取成功均值，failure 按相同分母计算。状态按无样本 missing、仅排除项 excluded、仅有效失败 failed、有效成功与失败混合 mixed、其余 ok。缺测补 null，图表断线。最新值从矩阵取，不能使用最后一个聚合桶代替。
- 手算验收用例：最后五分钟依次为 10 ms、timeout、dns_error、12 ms、20 ms，之前 55 分钟无记录。平均 14 ms，抖动 (2+8)/2 = 5 ms，失败率 1/4 = 25%，排除 1，缺测 55。若追加手动 8 ms，矩阵更新为 8 ms，历史统计保持不变。

<a id="web"></a>
## 8. 前端接入清单

| 现有文件 | 要修改的行为 |
|---|---|
| [App.tsx](../src/App.tsx)、[login-form.tsx](../src/components/login-form.tsx)、[nav-user.tsx](../src/components/nav-user.tsx)、[app-sidebar.tsx](../src/components/app-sidebar.tsx) | 当前表单直接跳转。启动先查 me，未认证不加载业务数据。只在登录成功后跳转。注销调用服务端并清理缓存。移除演示身份和未实现的第三方登录、注册、忘记密码入口 |
| [network.ts](../src/lib/network.ts) | 保留 useNetwork 订阅接口，将 actions 全部改为异步。拆开写 DTO 和带 nullable 运行字段的读 DTO。生产不读写演示 localStorage，不回退 demo。空、加载中、请求失败、已有旧缓存分别渲染。请求失败时显示上次成功时间 |
| [NetworkManager.tsx](../src/pages/NetworkManager.tsx) | 移除 Agent 状态下拉，改为只读。保留批量导入、地区筛选。编辑共享落地的地址前展示受影响线路/规则数，确认后按各线路回执显示。UDP 展示「仅登记」 |
| [ForwardsPage.tsx](../src/pages/ForwardsPage.tsx) | 保留 line/exit/new 参数。启停发显式布尔。编辑跨线路先提示停用。已停用规则切换仅保存。停用、删除、改端口前说明中断连接。禁止从表单选择 UDP |
| [DashboardPage.tsx](../src/pages/DashboardPage.tsx)、[exit-picker.tsx](../src/components/exit-picker.tsx) | 拓扑点选、首页列表、转发管理共用一次 switch 调用。发送期间防双击。移除本地直接 toast 成功。连线以 appliedListeners 为依据，期望差异轻量标记。切换中保留旧线，失败展示原因和重试。未知/离线不亮绿色在线点。连接数、吞吐量无源时隐藏或显示 — |
| [latency.ts](../src/lib/latency.ts)、[LatencyPage.tsx](../src/pages/LatencyPage.tsx) | 替换伪随机 latency、historyFor、refreshSamples。拓扑、选择面板、矩阵共享最新值；仅展开趋势时拉详情。刷新走 job，区分失败、超时、未知和过期。调整图表处理 null，删除「模拟」文案 |
| [LogsPage.tsx](../src/pages/LogsPage.tsx)、[SettingsPage.tsx](../src/pages/SettingsPage.tsx) | 读取服务端日志。备份先预检并确认，生产移除演示重置。保留亮色、暗色、跟随系统的本机偏好 |

**请求节奏**　进入页面立即取 network；可见页面每 10 秒更新，窗口恢复焦点立即刷新。操作 pending 时每 1 秒查操作，10 秒后减为每 5 秒，终态或页面卸载时停止并刷新 network。离线操作可关闭面板，重新进入仍可看到状态。矩阵可见时每分钟读取一次，手动 job 每 2 秒查至结束。隐藏页停止普通轮询。使用 AbortController 或递增请求序号，慢响应不能覆盖新请求。切换面板按当前 lineId 取数据，不能拿其他入口的延迟排序。

**提示语验收**　已保存但 Agent 离线显示「已保存，入口离线，恢复后应用」。端口冲突显示「监听端口被占用，原转发保持不变」仅限明确热更新前失败。失联或结果不明显示「暂未收到入口确认」。部分成功显示「2 条已应用，1 条失败」并列出失败线路。用户主动切换时，延迟异常只提示风险，不根据测量结果擅自切换。

<a id="deploy"></a>
## 9. 部署与恢复手册

以下命令名和文件是实现目标，目前不能直接在仓库运行。示例域名及地址用于说明配置结构。真实部署只允许使用受管资产。

### 9.1 建议配置

```json
{
  "listen":"127.0.0.1:8080",
  "publicOrigin":"https://panel.example.com",
  "database":"/var/lib/astral/server.db",
  "staticDir":"/opt/astral/dist",
  "sessionHours":12,
  "offlineSeconds":15,
  "measurementEnabled":true
}
```

```json
{
  "serverUrl":"https://panel.example.com",
  "lineUid":"lu_01",
  "bindingId":"bind_01",
  "tokenFile":"/etc/astral/agent.token",
  "stateDir":"/var/lib/astral-agent",
  "listenIp":"192.0.2.10",
  "allowedPorts":[[10000,10999]],
  "approvedTargetsFile":"/etc/astral/targets.json",
  "syncSeconds":2,
  "dialTimeoutMs":5000,
  "measureConcurrency":4
}
```

```json
[{"host":"hk01.example.com","port":443},{"host":"tyo01.example.com","port":443}]
```

- 服务端与 Agent 各提供 `--config`、`--version`、`check-config`。启动前检查必填项、文件权限、范围合法性和重复项。Agent 支持 SIGHUP 只重新读取批准清单，先校验再替换，错误保留旧清单。清单收紧立即拒绝新的未授权拨号，标明受影响监听 degraded；紧急阻断既有连接应先停用规则或在本机切断。
- 后端只监听本机，由同源反向代理完成 TLS。`/api/v1/*`、`/agent/v1/*` 不能走 SPA 回退，未知 API 返回 JSON 404。静态页面深链回退 index.html。`GET /healthz` 返回存活，`GET /readyz` 检查迁移版本和数据库可用性，失败 HTTP 503，不泄露配置。关闭代理对 API 的缓存，禁止记录敏感请求头和正文。
- 两个程序各用非 root 专用账户，systemd 设置 Restart=on-failure、NoNewPrivileges、受限可写目录。凭据 0600，状态目录 0700，批准清单由管理员维护，Agent 只读。设置足够文件描述符预算，依据连接上限检查。日志只含时间、级别、组件、requestId、operationId、lineId、revision、结果码和耗时等必要字段。
- 测量总开关关闭时 sync 返回 `measurementEnabled=false`，不再领取目录/测量，刷新接口返回 `409 MEASUREMENT_DISABLED`，后台和前端仍可读取旧历史。开启时该字段为 true，旧示例省略此字段时默认为 true。

### 9.2 首次部署与常用操作

1. 构建前端 `pnpm install --frozen-lockfile`、`pnpm lint`、`pnpm build`。构建后端 `go test ./...`、`go build -o bin/server ./cmd/server` 和 `go build -o bin/agent ./cmd/agent`。在目标 Linux 架构验证驱动及运行依赖。发布附版本号、平台与 SHA-256 清单。
2. 初始化空目录、TLS、反向代理和服务。执行 `server migrate`、`server admin init`，检查 readyz，登录后应看到空配置。新建线路与落地或使用预检通过的旧备份导入。严禁自动载入演示域名。
3. 签发各线路凭据，安装对应 Agent。先配置本机入口允许地址/端口及落地清单，启动后确认线路在线。全新线路先确认 v0 空快照，已有配置则直接确认最新快照。先用一个受控端口完成验证，再增加规则。
4. 新增落地时只需在相关入口批准一次该端点，支持统一分发一份经审核的清单，不需要逐个配置转发组合。先批准新目标，刷新测量，再从页面切换。变更落地域名或端口同理，旧地址等全部线路确认且旧会话排空后再撤下。
5. 定期清理过期会话和幂等记录、超过一天的刷新任务及过期采样。v1 保留操作、审计和配置快照，监控磁盘占用，禁止随意裁掉 Agent 可能仍在上报的版本。维护任务分批执行，不阻塞同步。

### 9.3 故障处置与回退

| 场景 | 处理顺序 | 恢复判据 |
|---|---|---|
| 入口离线 | 查看 lastSeen、TLS、凭据、进程。保留最后提交配置。若必须立即止流，使用该 VPS 的管理通道停服务或收紧访问规则 | 重连后仅取最新快照，核对实际新建连接 |
| 新端口被占 | 记录 PORT_IN_USE，不杀其他进程。核对本地监听，更改规则或修复冲突后重试 | 更高版本成功，旧端口按预期释放 |
| 错误落地 | 选择原落地并重新提交；共享落地地址变更需先恢复原 host/port | 所有相关线路分别确认，实际连接通过 |
| 凭据泄露 | `server agent revoke --line ...` 立即使旧 token 失效并写审计。另行隔离原机器 | 旧凭据被拒绝，旧主机无法再对外服务，再签发新绑定 |
| 计划换机/删除 | 停用并等待空快照确认，停止旧服务并禁用自启，撤销凭据，执行下方 confirm-retired。换机需清理本地旧状态、清除该线路旧测量，重新签发，再恢复规则。删除还须解除所有规则引用 | 旧机器不监听，只有一台机器拥有有效授权 |
| 整库灾难恢复 | 先停写并隔离 Agent，保留故障库副本，恢复一致备份，检查完整性和外键，失效全部会话及旧绑定，逐台核对实际配置与备份差异 | 不允许旧库自动下推低版本。确认原机已停，建立全新绑定及状态目录，再按核准配置发布并实测 |

**撤销不会远程关掉失联机器。** revoke 删除 agents 中有效凭据与绑定，同事务写入 retired_bindings，审计保留绑定标识及最后确认版本。未确认下线的机器须在管理端保持可追踪。network.lineStates 中该线路额外返回 retirementPending=true，界面优先显示「待确认下线」。用 retired_bindings 中未确认的记录阻止误删、重发凭据或复用旧端口，直至有权限的操作者验证原机器已隔离并通过本机 `server agent confirm-retired --line ...` 记录确认。删除线路时也可在面板原有的删除对话框直接确认原机已停用或销毁，服务端只撤销当时看到的离线绑定；真实引用或在线 Agent 仍不可删。不要仅凭后台显示未安装判定物理机器安全。确认退役时将该绑定尚未确认的 pending 标为 superseded，保留历史证据。重新签发时若最新版本已有终态且含启用规则，则在签发事务中额外发布同内容的更高版本和新操作，不能让旧绑定的成功或失败充当新机器的结果。

**备份**　用户 JSON 只承载业务配置。数据库备份使用 SQLite 一致备份机制，或停服完成检查点并确认数据库关闭后复制，不能在活跃写入时只复制主库。加密保存，限制恢复权限。升级前备份并在独立目录试恢复。服务端先兼容旧版 schema 再升级 Agent。回退二进制前确认数据库与配置兼容；迁移不兼容时走整库恢复，不能直接降版本。

<a id="qa"></a>
## 10. 验收、交接与审阅

### 10.1 必跑的端到端实验

在 CI 的隔离网络内启动两个仅用于测试的 TCP 服务 A、B。收到一行字节后分别返回 `A|原文`、`B|原文`，支持一条连接反复交互。用测试专用拨号器将示例授权目标映射给它们。合并前还需在自有预发布环境用真实 TCP 链路复测。不要让测试依赖公网第三方服务。

1. 固定 LINE-01，R1 的 10001 → A，R2 的 10002 → A。确认网络视图里两条监听均已应用。建立 C1 → 10001、C2 → 10002，发 `before`，均收到 `A|before`。
2. 网页切 R1 → B。提交后暂停 Agent 应用，断言 HTTP 202、旧线仍可见、页面没有成功提示。释放暂停，等待一致回执，记录点击、落库、收到快照、切表、确认和页面完成的时间点。
3. 不重连 C1 和 C2，分别发 `after`，仍收到 `A|after`。新建 C3 → 10001 收到 `B|after`，新建 C4 → 10002 仍为 A。核对入口 host、port、R2 与备注没被修改。成功标准以真实返回字节和控制面状态共同判断。
4. 停用 R1 并确认，C1、C3 关闭，新连接无法进入 10001，C2、C4 正常。重新启用应指向 B。释放所有套接字，检查会话表、文件描述符与 goroutine 回到稳定水平。

### 10.2 测试矩阵

| 编号 | 注入条件 | 必须观察到 |
|---|---|---|
| T01 | 上述两端口、两目标实验 | 旧连接保留，新连接切换，其他端口无扰动 |
| T02 | 同键重放、同键改 body、两个标签页同时写 | 首次响应复用、409、仅一条提交另一条 412，无重复版本或审计 |
| T03 | Agent 断网，连续切 A→B→C | 明示等待，旧操作 superseded，重连最终只使用最新 C |
| T04 | v8 应用后丢 ACK，再次同步；随后到达过期报告 | 最终一致，无重复监听、倒退、重复成功日志 |
| T05 | 批次新增两个端口，第二个已占用 | 第一新端口释放，整个旧版继续，failed 带错误码，修复后新版本成功 |
| T06 | 模拟写盘失败、rename 后崩溃、ACK 前重启 | 按第 6 章恢复完整版本，未实际重建不可报 ready |
| T07 | 两条线路共用落地，改目标地址，其中一条策略拒绝 | 每条独立发版，操作 partial，保留失败机器原地址与纠错入口 |
| T08 | 停用规则换目标、仅改备注、删除最后一条启用规则 | 前两项不动监听，最后一项发送 []，未确认前不能释放旧资源 |
| T09 | 停用仍占端口、大小写相同 host、规范化 IPv6、无效端口/日期、跨线路移动 | 接口和数据库约束有效，前端字段定位正确 |
| T10 | 双向大流量、半关闭、服务端迟回、单向长传、取消中拨号 | 字节一致，EOF 后仍可收响应，不泄漏连接，不复活已停用规则 |
| T11 | 未登录读写、跨站写、注销后重放、其他线路 token、已撤销 token | 401/403，无数据越权或配置变化，日志无秘密 |
| T12 | 目标未批准、混合 DNS 结果、域名解析变化、错误摘要或错误 lineUid | 拒绝非授权拨号，保留健康旧版，明确诊断 |
| T13 | 旧备份导入、重复 id、UDP 引用、非法第 3 行、超限文件、非空库恢复 | 合法数据一次提交，异常零写入，运行字段和旧日志不被信任 |
| T14 | 第 7 章固定样本、全失败、零延迟、无样本、跨日 | 统计与桶数精确，0 与 null 可区分，不显示假丢包 |
| T15 | 重复样本、旧手动任务、修改地址后晚到的旧结果 | 不覆盖新数据，不串历史，手动刷新不改变定时统计 |
| T16 | 三处切换、深浅色、手机、刷新页面、慢响应乱序 | 一致展示状态和延迟，旧响应不覆盖，新页面可找回 pending |
| T17 | 管理端停服、旧库恢复、撤销后换机 | 运行期数据面保持，恢复不倒灌旧配置，原绑定拒绝 |
| T18 | 4×14 规模，注入七天历史，连续 100 次交替切换并并行读历史 | 提交 p50/p95、失败数、资源峰值和环境明细，正常网络目标 p95 ≤ 4 秒。失败不得从统计报告消失 |

### 10.3 交付给实现者的完成标准

- 每阶段交付代码、迁移、测试、运行说明及已知缺口。先完成单线路闭环再做测量。禁止通过删除现有业务入口、生成随机指标、把 pending 直接改成成功来通过验收。
- 单元测试覆盖状态转移、参数校验、聚合算法。集成测试用真实临时 SQLite 文件和回环套接字。至少执行 `go test ./...`、`go test -race ./...`、`go vet ./...`、`pnpm lint`、`pnpm build`。并发测试在支持 race 的环境跑。浏览器实际验证切换、等待、失败、恢复，不用编译通过代替。
- 交付协议样例测试、管理 API 的 OpenAPI 文件、Agent 配置样例、systemd 单元、备份恢复记录、逐项 T01–T18 结果。测试结论区分自动化、预发布实测、未验证项。审阅者应能定位到测试文件、运行命令及脱敏证据。

### 10.4 Astra 评审表（100 分）

| 维度 | 分值 | 核心证据 |
|---|---:|---|
| 真正可用的转发切换 | 25 | T01、T05、T08、T10 的 TCP 字节和连接生命周期 |
| 一致性和故障恢复 | 25 | T02–T07、T17 的版本、事务、重启、换机证据 |
| 访问控制与数据边界 | 15 | T11、T12 的拒绝测试和脱敏日志 |
| 接口、数据及前端兼容 | 15 | T09、T13、T16 的导入、校验、页面录屏或自动化结果 |
| 延迟分析准确性 | 10 | T14、T15 的输入原始样本与手算对照 |
| 交付和可维护性 | 10 | T18、迁移、安装、恢复演练、可复跑测试和已知限制 |

**建议通过条件**　总分至少 90，且以下阻断项全部消除：无法实证新连接到达目标、未确认就报成功、错误切换导致无关端口中断、旧版本覆盖新版、越权读写或任意目标拨号、凭据出现在日志/导出中、失败后仍在用演示值。未跑实测的项目标为未验证，不用文字承诺替代证据。

**审阅时优先问的四个问题**

1. 入口在线但无法应用时，用户能否在一个页面同时看清期望目标、最后确认目标和原因？
2. 从提交到回执的任意一步断开网络、重启或者重复发送，是否会误报成功或撤销已经生效的新版本？
3. 停用与切换对既有连接的处理是否真的不同？有没有测试证明其他监听完全不受影响？
4. 测量是否来自正确入口、正确目标端口？缺测、DNS 故障、连接失败和成功 0 ms 有没有被混在一起？

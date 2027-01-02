# 管理 API

路由前缀 /api/v1。参阅 [OpenAPI](openapi.yaml) 和 [处理程序](../internal/server/http.go)。同源 HTTPS，UTF-8 JSON，时间为 UTC Unix 毫秒，日期为 YYYY-MM-DD。登录是唯一免会话管理接口。浏览器携带 Secure、HttpOnly、SameSite=Strict 的 __Host-astral Cookie，会话 12 小时。非 GET 验证 Origin，除登录外还需 X-CSRF-Token。普通请求 64 KiB，批量、恢复和备份 5 MiB。

|接口|用途|
|---|---|
|POST /auth/login，GET /auth/me，POST /auth/logout|登录返回 email、csrfToken、expiresAt，注销返回 204|
|GET /network|revision、lines、exits、rules、lineStates 的一致视图|
|POST /lines、/exits、/rules|新增完整对象；`POST /lines` 可省略 `id` 自动生成 UUID v4，`/exits` 和 `/rules` 的 `id` 由调用者生成|
|PUT 或 DELETE /lines/{id}、/exits/{id}、/rules/{id}|全量替换可写字段或删除，普通删除无正文。仅删除已停止或销毁的线路 Agent 时可传 `{"retireBinding":"<当前 lineStates.retirementBindingId>"}`；在线、真实引用或绑定已变化仍拒绝|
|POST /exits/import|items 数组 1–500 条，同一事务，允许省略 id，返回 ids|
|POST /rules/{id}/switch|exitId、profileId 必填。已启用规则更换目标主机或端口后断开旧会话|
|POST /rules/{id}/enabled|enabled 必填布尔|
|POST /lines/{id}/enrollment|未绑定时生成一次性安装命令；已绑定时生成原机重装或卸载命令|
|POST /lines/{id}/retry|failedRev 必须是当前失败版本，生成新版本|
|GET /operations/{id}|查询操作及每条线路的分发结果|
|GET /logs|可选 beforeId、limit、action、q，按 ID 倒序，每次最多 200 条|
|GET /backup|schemaVersion 2、lines、exits、rules，仅业务字段|
|POST /restore/validate、POST /restore|仅空配置允许，预检回滚，正式恢复重做校验|
|GET /latency/matrix|可选 lineId，返回 items、serverTime、revision；实际协议端口的样本有独立 profileId|
|GET /latency/history|lineId、exitId、range 必填，范围 1h、24h、7d；指定 profileId 可查协议端点|
|POST /latency/refresh，GET /latency/refresh/{id}|空对象刷新全部，也可指定 lineId，任务有效期 60 秒|
|GET /clash，PUT /clash|查询或保存订阅管理配置（JSON，最大 1 MiB）|
|GET、PUT /clash/domain|读取或保存加速订阅域名，传入 {"domain":"aa.com"}，空字符串清除|
|GET、POST、DELETE /clash/links/{id}|读取、生成/重置或停用订阅链接|
|POST /profiles/{id}/export|按需导出单个落地协议的直连分享链接|
|GET、POST /proxy-nodes|查看或新增独立节点，不含明文密码或 UUID|
|PUT、DELETE /proxy-nodes/{id}|按节点版本修改、删除，不影响入口转发|

## Clash / Mihomo 与 v2rayN 订阅

- 管理员在「配置模板」填写 YAML 开头，再组合启用的转发、策略组和规则。支持 Shadowsocks 与 Vless REALITY Vision。策略组与规则保留配置顺序，最后自动加入 MATCH。保存后可直接复制订阅 URL，不显示文件正文。
- `GET /api/v1/clash` 返回 revision、library、nodes 和 links。PUT 同接口提交 revision 与完整 library；版本冲突返回 409，重新读取后编辑。提交 origin 和 CSRF 与其他管理写入一致。
- `node:<id>` 可用于策略成员、规则目标和订阅兜底目标，ID 取自 `GET /clash` 中的 `nodes`，其中独立节点带 `standalone: true`。直接选中的规则节点不需要先建策略组。「全部可用转发」只包含转发，不会自动纳入独立节点。旧订阅若仍锁定原节点范围，需先在编辑订阅中切换为自动关联，才可引用范围外的新节点。
- `GET /api/v1/clash/links/{id}` 返回相对路径 `path`（原 Clash URL）和 `v2raynPath`，以及 `accelerationDomain`（未设置时为空字符串）。仅复制加速链接时使用该域名和 HTTPS。首次创建订阅自动创建链接。两种格式共用同一个令牌；POST 传空对象会生成新 URL 并让两种旧 URL 立即失效；DELETE 同时停用，返回 204。
- 客户端直接 GET `/clash/{token}.yaml`，无需管理员登录。请求会使用已保存的模板原文、当前启用的转发和正在选择的落地协议生成 YAML。转发节点使用对外入口地址和端口，禁用的转发不输出；被订阅引用的独立节点使用其配置的服务地址和端口。规则集由客户端按配置更新，主控不请求其 URL。
- v2rayN 直接 GET `/clash/{token}.txt`，按 Clash 相同的范围、顺序、名称和地址端口输出节点，不含模板、规则和策略组。每行一条 `ss://` 或 `vless://`，用换行符分隔后整体做标准 Base64 编码（不是加密），无节点时正文为空。
- URL 本身就是读取权限，只分享给订阅使用者；失效链接返回 404。主控不记录 URL 或订阅正文。若反向代理开启访问日志，请不要记录 `/clash/` 下的请求路径或应答体。使用现有 HTTPS 域名，不需要从公网开放 Go 服务的端口。
- 有订阅配置时请保留数据库和原签名密钥备份（不含在 JSON 业务备份里）。升级只涉及主控，Agent 和现有转发规则不变。

## 独立节点

`GET /api/v1/proxy-nodes` 返回 `{nodes: [...]}`。POST、PUT 提交完整节点记录：`name`、`host`、`port`、`protocol` 必填，不传 `exitId`。Shadowsocks 需要 `method`、`password`；Vless 固定 TCP REALITY Vision，需要 `uuid`、`publicKey`、`sni`，可传 `shortId`、`fingerprint`、`spiderX`。面板导入单节点链接后仍按这些字段保存。管理员接口不返回密码或 UUID；同协议编辑留空沿用，节点只进入明确选用的订阅，不进入线路、落地拓扑或 Agent。

POST、PUT、DELETE 使用既有同源会话和 CSRF 校验。PUT 与 DELETE 必须传 `If-Match: "<revision>"`（本节点的 revision，不是全局配置版本），否则返回 428；版本不符返回 412。DELETE 无正文；被策略、规则或订阅兜底引用时返回 409。写入成功均返回更新后的 `{nodes: [...]}`。有独立节点时，请备份 SQLite 数据库及原签名密钥，不能使用业务 JSON 导出。

## 写入约定

新增、修改、删除、切换、启停、重试、导入和正式恢复使用下列请求头。If-Match 为打开编辑器时的全局配置版本，同一操作的网络重试复用键、路径和原始正文，24 小时内返回首次结果。412 后重新读取并核对，不能静默覆盖。

```http
POST /api/v1/rules/R1/switch HTTP/1.1
Origin: https://panel.example.com
Content-Type: application/json
Cookie: __Host-astral=<session>
X-CSRF-Token: <session-token>
If-Match: "42"
Idempotency-Key: 1db4ca9c-7a57-431f-84e8-c261b90ff719

{"exitId":"EXIT-02","profileId":"PROFILE-02"}
```

仅支持强制切换，旧客户端可继续传 `mode: "force"`；显式传 `smooth` 将返回 422，防止旧客户端误断连接。编辑转发规则或修改共享落地主机、端口也会断开受影响规则的现有连接。仅更名或切换到相同主机和端口不触发断开。相同目标通常不产生新版本，旧库首次补签除外。停用规则只保存。202 表示等待执行，必须检查 operationId、对应线路最新版本、runtime、在线状态和 appliedListeners。200 saved 或 unchanged 表示配置保存或无变化。部分成功时检查 deliveries 中每个 errorCode。Agent 确认只能证明本地采用了路由，目标可达性和客户端认证另行验证。

资产共有 id、name、region、host、provider、expires、remark。线路可选固定入口映射。落地另有 port、protocol。规则写入 id、name、lineId、port、exitId、enabled、remark、profileId、profileIds。不传 name 兼容旧调用，保留原名或使用「转发 监听端口」。ID 和组标识使用 1–64 位英文字母、数字、下划线或连字符。组转为小写。agent、endpointRev、运行状态与流量均不可写。未采集的连接数和速率由页面显示横线。旧备份仅在迁移入口忽略运行字段和日志，需要先给所有 TCP 落地和规则补上正确的 compatGroup。

## 复制 Agent 命令

对已绑定的线路，同一路径、会话与请求头，传 `{"action":"redeploy"}` 或 `{"action":"uninstall"}`，不传监听端口。仅返回 `{"command":"…"}`，含发行版本、脚本摘要和绑定指纹，不含凭据，复制不修改绑定或执行操作。仅原机可用。

### 首次安装

管理端 POST /lines/{id}/enrollment 需要同源、管理会话、X-CSRF-Token 和 If-Match。请求体为 `{}`；仅在直连线路没有转发时传 `{"listenPort":18986}` 来指定需要允许的单个监听端口。固定映射使用所有组的 listenPort；有规则的直连线路授权已有规则逐个登记的端口，不扩大为连续范围。命令只用于首次安装，不会覆盖在线、离线或已签发尚未连接的绑定，也不会绕过待退役检查。

成功返回 command、expiresAt（Unix 毫秒）、ports。响应不进入幂等缓存，不能自动重试；重新生成会废弃本线路的上一条命令。命令包含 10 分钟有效的单次票据，请勿截图、分享或写入日志。安装计划或配置版本变化后请重新复制。GET /network 的 lineStates[].agentBound 表示是否已有绑定，不能只根据是否有心跳判断。

## 直连与固定映射

线路的 host 始终是 Agent 所在 VPS 地址。直连时不填映射字段，每条规则的 port 独立设置。若服务商已把一个外部入口转到 VPS 的固定端口，在同一条线路上填写这三个字段：

```json
{"id":"L","name":"专线","type":"VLESS","region":"日本","host":"vps.example","entryHost":"iepl.example","entryPort":35896,"listenPort":18986}
```

客户端连接 iepl.example:35896；服务商负责转到 vps.example:18986。POST /rules 仍需传 port=18986，切换落地同时提交 exitId 和 profileId，不能把外部端口当作监听端口。未新建启用规则时，仅录入线路不启动监听。每组监听端口允许一条规则，停用也保留端口。可追加 `"additionalMappings":[{"entryHost":"iepl.example","entryPort":8443,"listenPort":8443,"type":"Shadowsocks"}]`，每条线路最多 256 组（含首组）。PUT 是完整替换，有追加映射时必须带上数组；传 [] 清空追加项，再去掉首组三个字段可改直连。不可移除仍被规则引用的映射。业务备份 v2 保留追加项，没有新字段的旧备份仍可恢复。

- 422 LISTEN_PORT_MISMATCH：规则与固定监听端口不一致。
- 409 LISTENER_CONFLICT：入口或监听位置重复；需要切换时应操作已有规则。
- 409 LISTENER_IN_USE：现有转发的端口与新映射不符，先处理原转发。
- 409 ENTRY_CONFLICT：已有落地与外部入口端点完全相同。
- Agent 独立检查本地端口授权和占用。管理端保存成功不表示外部映射生效。

## 落地与转发

线路 type、节点 ipType 和 compatGroup 仅为旧数据兼容。落地 protocol 仍表示 TCP 或 UDP，只有 TCP 类型资产可录入协议。转发规则另用可选布尔字段 `udp` 指定是否同端口同时监听 TCP 和 UDP（新规则省略为 false；编辑省略保留旧值）。尚未升级的已上线 Agent 不可启用 UDP，返回 AGENT_UPGRADE_REQUIRED。管理端仅向同步请求含 `Astelo-Capabilities: udp-forward-v1` 的 Agent 发送含 UDP 的快照，旧 Agent 继续使用最后确认配置。

- POST /profiles：请求体含 exitId、protocol、host、port 和可选 name。Shadowsocks 需 method、password；Vless 固定为 TCP REALITY Vision，需 uuid、sni、publicKey，可传 shortId、fingerprint、spiderX。返回 ids[0]。PUT /profiles/{id} 同结构，原协议不变时密码或 UUID 留空沿用。DELETE 不带正文；引用中的配置禁止删除或原地更换关键参数。
- GET /network 的 exits[].profiles 提供 id、公开参数以及只读 matchKey，永不返回 password 或 uuid。不要将凭据放入名称、URL 或日志。含协议时 GET /backup 返回 409 DATABASE_BACKUP_REQUIRED，请备份数据库与签名密钥。
- `POST /profiles/{id}/export` 传 `{}`，沿用登录会话、同源和 CSRF 校验，不改变配置。仅返回指定协议的 `link`（含凭据），使用该协议真实服务地址与端口，不经过转发入口；复制后为独立静态链接，不受订阅停用或重置影响。
- POST /rules 或 PUT /rules/{id} 必须指定 1–256 个不重复的 profileIds，当前 profileId 必须在其中，且归属 exitId。Shadowsocks 的加密方式、密码或 Vless 的 SNI、UUID、Short ID 不一致时返回 422 PROFILE_MISMATCH。服务地址与端口不参与匹配。Vless 公钥不同客户端可能连不上。
- POST /rules/{id}/switch 只能选已绑定候选；旧规则先编辑录入固定候选。入站和下发仅做 TCP 转发，快照中 exitUid 为当前协议 ID（旧规则为落地 UID），不携带密码和 UUID。

普通 TCP 落地及协议无需 Agent 在线。新增、导入、恢复或变更端点时，在同一事务内校验并签名。请使用公网 IP 或完整域名；不允许用内网、回环、管理地址或外部映射入口端点作为普通目标。被策略拒绝时返回 422 TARGET_DENIED，整次写入回滚。Agent 仍须在每次连接时检查解析结果。

旧库里未签名的 TCP 落地须确保所有启用关联的线路类型匹配，首次提交引用该落地的启用规则时补签；升级、浏览和保存停用规则均不会批量激活。该落地若已被其他启用规则引用，签名同样适用于这些规则。旧版单项确认接口及相关状态字段已移除。

### 本机服务

在「新增落地」填写与线路 **VPS 地址** 完全相同的公网 IP 或域名、目标 TCP 服务端口。不要填外部映射地址、监听端口或回环地址。多个入口共用同一地址时不能推断归属。正常升级主控和所属 Agent 后即可选择保存的落地，不用逐目标执行命令。每个候选均须通过同机服务范围校验。

`GET /network` 的 `localLineId` 标明唯一所属线路；`localReady` 只表示最近上报的版本支持同机直连或保留了旧版精确配置，不代表在线或可达。普通落地省略这两个只读字段。不支持时可先保存落地，但不可选用（409 `LOCAL_SERVICE_PENDING`）；其他入口不可用（422 `LOCAL_LINE_MISMATCH`）。已经被转发引用的落地需要改成本机端点或更换本机端口时，另建落地再切换。业务备份恢复时本机规则默认停用。

- 新路径要求该地址实际配置在 Agent 网卡上且等于 `listenIp`。域名的所有解析结果都须指向该地址。多地址、纯 NAT、管理机同机、监听范围内端口、22、8080、管理机非标准 HTTPS 端口不支持。地址或端口校验失败返回 `LOCAL_ADDRESS_DENIED`。
- 服务应监听该公网地址或通配地址。仅监听 127.0.0.1 的服务不会被自动公开。新增同机直连应用前会尝试连接指定 TCP 端口，失败时返回 `LOCAL_SERVICE_UNREACHABLE`，不替换整条线路原先的生效配置。请核对服务后重试。既有 beta.9 的精确本机配置仍按旧方式使用回环。
- 请仅选择愿意经该入口对客户开放的服务。软件不会修改主机防火墙或转换应用协议。服务可达不代表客户端的应用层认证已通过。

## 状态和测量

lineStates 的 appliedListeners 为 null 表示尚未确认，空数组表示确认无监听。每条监听自身包含确认时的 host 和 targetPort。runtime 为 unknown、degraded 或 ready。离线时 lastSeen 和历史快照仍可显示。retirementPending 表示需要确认旧机隔离。

入口 Agent 继续使用原有采样格式。管理端为启用规则补充实际活跃的落地协议端点，只有同地址同端口的节点历史可复用。未启用的候选不会因被选为备选而新增探测。历史返回 summary 和 points。1h 为 60 个分钟桶，24h 为 96 个 15 分钟桶，7d 为 84 个 120 分钟桶。抖动为相邻成功值绝对差的平均。失败率分子为 timeout、refused、unreachable，分母加上 ok。dns_error、blocked、local_error 排除，缺测不补值。0 是真实结果。手动刷新只更新最新值，管理端不拨号。

错误体含 code、message、requestId。典型状态包括 400 格式错误、401 未登录、403 来源或 CSRF 错误、409 冲突或尚未撤下、412 版本变化、422 分组或业务校验失败、428 缺少写入前提、429 限频、503 数据库忙。

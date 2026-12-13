import { useState, type FormEvent } from "react"
import { PencilIcon, PlusIcon, SearchIcon, Trash2Icon, UploadIcon } from "lucide-react"
import { toast } from "sonner"
import { LineRules } from "@/components/line-rules"
import { AgentMenu } from "@/components/install-agent"
import { NodeFlag } from "@/components/node-flag"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import {
  Drawer,
  DrawerContent,
  DrawerDescription,
  DrawerFooter,
  DrawerHeader,
  DrawerTitle,
} from "@/components/ui/drawer"
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table"
import { useIsMobile } from "@/hooks/use-mobile"
import {
  useNetwork,
  localAddressHint,
  localAgentHint,
  proxyProtocol,
  proxyProtocolLabel,
  proxyProtocols,
  regions,
  newId,
  validateHost,
  endpoint,
  ingress,
  mappings,
  type EntryMapping,
  type Line,
  type ExitNode,
} from "@/lib/network"
type Node = Line | ExitNode
const selectClass =
  "h-9 min-w-0 rounded-lg border border-input bg-background px-2.5 text-sm outline-none focus-visible:ring-2 focus-visible:ring-ring/50"
// 旧分类只用于展示，不因修改其他字段而重写。
function protocolLabel(value: string) {
  return proxyProtocolLabel(value) || (value ? "旧分类：" + value : "未设置")
}

function LineTypeField({ value, editing, onChange, id = "field-type" }: {
  id?: string
  value: string
  editing: boolean
  onChange: (value: string) => void
}) {
  const label = protocolLabel(value)
  const protocol = proxyProtocol(value)
  const required = !editing || !!protocol
  return (
    <div className="grid min-w-0 gap-2">
      <Label htmlFor={id}>线路类型{required && " *"}</Label>
      <select
        id={id}
        className={selectClass}
        aria-describedby={id + "-hint"}
        required={required}
        value={protocol}
        onChange={(event) => onChange(event.target.value)}
      >
        <option value="" disabled>{required ? "请选择代理协议" : label}</option>
        {proxyProtocols.map((p) => <option key={p} value={p}>{protocolLabel(p)}</option>)}
      </select>
      <p id={id + "-hint"} className="text-xs text-muted-foreground">仅可转发到同协议的 TCP 落地。</p>
    </div>
  )
}

function MappingsEditor({ line, editing, onChange }: {
  line: Line
  editing: boolean
  onChange: (value: Line) => void
}) {
  const { rules, lineStates } = useNetwork()
  const state = lineStates.find((s) => s.lineId === line.id)
  const first = { entryHost: line.entryHost ?? "", entryPort: line.entryPort ?? 0, listenPort: line.listenPort ?? 0, type: line.type }
  const rows = [first, ...(line.additionalMappings ?? [])]
  function replace(next: EntryMapping[]) {
    const [primary, ...additionalMappings] = next
    onChange({ ...line, ...primary, entryPort: primary.entryPort || undefined, listenPort: primary.listenPort || undefined, additionalMappings })
  }
  return (
    <fieldset className="grid min-w-0 gap-3 rounded-lg border p-3">
      <legend className="px-1 text-sm font-medium">入口映射</legend>
      <p className="text-xs leading-5 text-muted-foreground">
        直连只选线路类型。固定入口可添加多组映射，共用一个 Agent，在「规则」中分别选择落地。
      </p>
      {rows.map((m, i) => {
        const field = (name: string) => i ? name + "-" + (i + 1) : name
        const update = (patch: Partial<EntryMapping>) => replace(rows.map((row, n) => n === i ? { ...row, ...patch } : row))
        const used = rules.some((r) => r.lineId === line.id && r.port === m.listenPort)
        return (
          <div key={i} className="grid min-w-0 gap-2 not-first:border-t not-first:pt-2">
            {rows.length > 1 && (
              <div className="flex items-center justify-between">
                <span className="font-medium">映射 {i + 1}</span>
                {used ? <span className="text-xs text-muted-foreground">已有转发</span> :
                  <Button type="button" variant="ghost" size="xs" aria-label={"移除映射 " + (i + 1)}
                    onClick={() => replace(rows.filter((_, n) => i !== n))}><Trash2Icon />移除</Button>}
              </div>
            )}
            <Label htmlFor={field("entry-host")}>入口地址</Label>
            <Input id={field("entry-host")} value={m.entryHost} required={rows.length > 1}
              placeholder="客户端连接的域名或 IP" spellCheck={false} onChange={(e) => update({entryHost:e.target.value})} />
            <div className="grid grid-cols-2 gap-3">
              <div className="grid min-w-0 gap-2">
                <Label htmlFor={field("entry-port")}>入口端口</Label>
                <Input id={field("entry-port")} type="number" min={1} max={65535} required={rows.length > 1}
                  placeholder="对外端口" value={m.entryPort || ""} onChange={(e) => update({entryPort:Number(e.target.value)})} />
              </div>
              <div className="grid min-w-0 gap-2">
                <Label htmlFor={field("listen-port")}>监听端口</Label>
                <Input id={field("listen-port")} type="number" min={1} max={65535} required={rows.length > 1}
                  placeholder="VPS 本地端口" value={m.listenPort || ""} onChange={(e) => update({listenPort:Number(e.target.value)})} />
              </div>
            </div>
            <LineTypeField id={field("field-type")} value={m.type} editing={editing && i===0} onChange={(type) => update({type})} />
            {m.entryHost && !!m.entryPort && line.host && !!m.listenPort && (
              <p className="break-all rounded-md bg-muted p-2 font-mono text-xs leading-5">
                {endpoint(m.entryHost, m.entryPort)} → {endpoint(line.host, m.listenPort)}
              </p>
            )}
          </div>
        )
      })}
      <Button type="button" variant="outline" size="sm" disabled={rows.length >= 256}
        onClick={() => replace([...rows, {entryHost: rows.at(-1)?.entryHost || line.host, entryPort: 0, listenPort: 0, type: rows.at(-1)?.type ?? ""}])}>
        <PlusIcon />添加端口映射
      </Button>
      {state?.agentBound && rows.some((row) => row.listenPort > 0 && row.listenPort < 1024 && !rules.some((r) => r.lineId === line.id && r.port === row.listenPort)) && (
        <p className="text-xs leading-5 text-muted-foreground">低于 1024 的监听端口须已在原机配置中允许，普通升级不会增加低端口权限。</p>
      )}
      {rows.length > 1 && state?.agentBound && !state.fixedSync && (
        <p className="text-xs leading-5 text-muted-foreground">
          {state.panelEnrolled ? "请先将原机 Agent 升级至 beta.11 并等待上线，再启用新增端口。" : "手动部署的 Agent 沿用本机端口范围。"}
        </p>
      )}
      <p className="text-xs leading-5 text-muted-foreground">保存映射不会启动监听，配置并启用转发后才会生效。</p>
    </fieldset>
  )
}

const blankLine = (): Line => ({
  id: "",
  name: "",
  region: regions[0],
  provider: "",
  host: "",
  type: "",
  agent: "未安装",
  expires: "",
  remark: "",
})
const blankExit = (): ExitNode => ({
  id: "",
  name: "",
  region: regions[0],
  provider: "",
  host: "",
  port: 443,
  protocol: "TCP",
  ipType: "",
  compatGroup: "",
  expires: "",
  remark: "",
})
export function NetworkManager({ kind }: { kind: "line" | "exit" }) {
  const {
    lines,
    lineStates,
    exits,
    rules,
    saveLine,
    saveExit,
    deleteLine,
    deleteExit,
    importExits,
    revision,
    busy,
  } = useNetwork()
  const [rev, setRev] = useState(revision)
  const mobile = useIsMobile()
  const isLine = kind === "line"
  const title = isLine ? "线路" : "落地"
  const items: Node[] = isLine ? lines : exits
  const [query, setQuery] = useState("")
  const [status, setStatus] = useState("")
  const [region, setRegion] = useState("")
  const [draft, setDraft] = useState<Node | null>(null)
  const [editing, setEditing] = useState(false)
  const [error, setError] = useState("")
  const [importing, setImporting] = useState(false)
  const [json, setJson] = useState("")
  const filtered = items.filter(
    (item) =>
      (!region || item.region === region) &&
      (!status || ("agent" in item ? item.agent : item.protocol) === status) &&
      [
        item.id,
        item.name,
        item.region,
        item.provider,
        item.host,
        "port" in item ? endpoint(item.host, item.port) : item.type,
        "agent" in item ? ingress(item) : "",
        ...("agent" in item ? mappings(item).flatMap((m) => [endpoint(m.entryHost,m.entryPort), endpoint(item.host,m.listenPort),protocolLabel(m.type)]) : []),
        "port" in item ? item.compatGroup : "",
        "port" in item ? item.ipType : "",
        protocolLabel("agent" in item ? item.type : item.ipType),
        item.remark,
      ].some((value) => value.toLowerCase().includes(query.trim().toLowerCase())),
  )
  const [rulesId, setRulesId] = useState("")
  const rulesLine = isLine && lines.find((line) => line.id === rulesId)
  function edit(item?: Node) {
    toast.dismiss()
    setError("")
    setRev(revision)
    setEditing(!!item)
    const prefix = isLine ? "LINE" : "EXIT"
    const max = items.reduce((value, node) => {
      const match = new RegExp(`^${prefix}-(\\d+)$`, "i").exec(node.id)
      return match ? Math.max(value, Number(match[1])) : value
    }, 0)
    setDraft(
      item
        ? { ...item }
        : {
            ...(isLine ? blankLine() : blankExit()),
            id: `${prefix}-${String(max + 1).padStart(2, "0")}`,
          },
    )
  }
  function setField(key: string, value: string | number | undefined) {
    setDraft((current) => (current ? { ...current, [key]: value } : current))
  }
  async function submit(event: FormEvent) {
    event.preventDefault()
    if (!draft) return
    try {
      if (!draft.id.trim() || !draft.name.trim() || !draft.region || !draft.host.trim())
        throw new Error("请填写编号、名称、地区和地址")
      if (!validateHost(draft.host.trim())) throw new Error("请输入有效的地址")
      if (!editing && items.some((item) => item.id.toLowerCase() === draft.id.trim().toLowerCase()))
        throw new Error("编号已存在")
      if ("port" in draft && (!Number.isInteger(draft.port) || draft.port < 1 || draft.port > 65535))
        throw new Error("端口须为 1 到 65535 的整数")
      const cleaned = {
        ...draft,
        id: draft.id.trim(),
        name: draft.name.trim(),
        host: draft.host.trim(),
      }
      if ("agent" in cleaned) {
        cleaned.entryHost = cleaned.entryHost?.trim()
        if (cleaned.entryHost || cleaned.entryPort || cleaned.listenPort) {
          if (
            !cleaned.entryHost ||
            !validateHost(cleaned.entryHost) ||
            !cleaned.entryPort ||
            !cleaned.listenPort
          )
            throw new Error("请完整填写入口地址、入口端口和监听端口，直连线路可全部留空")
          const rows = mappings(cleaned)
          const ports = new Set<number>()
          const addresses = new Set<string>()
          for (const m of rows) {
            const address = endpoint(m.entryHost.trim().toLowerCase(), m.entryPort)
            if (!validateHost(m.entryHost.trim()) || !m.entryPort || !m.listenPort)
              throw new Error("请完整填写每组映射的入口地址、入口端口和监听端口")
            if (ports.has(m.listenPort) || addresses.has(address)) throw new Error("入口地址和端口组合、监听端口都不能重复")
            ports.add(m.listenPort)
            addresses.add(address)
          }
          if (rules.some((r) => r.lineId === cleaned.id && !ports.has(r.port)))
            throw new Error("请保留已有转发对应的监听端口，或先移除对应转发")
        }
        await saveLine(cleaned, rev, editing)
      } else {
        const old = exits.find((x) => x.id === cleaned.id)
        const affected = rules.filter((r) => r.exitId === cleaned.id)
        if (
          old &&
          affected.length &&
          (old.port !== cleaned.port || old.host !== cleaned.host) &&
          !confirm(
            "影响 " +
              new Set(affected.map((r) => r.lineId)).size +
              " 条线路、" +
              affected.length +
              " 条规则。已启用规则的现有连接会断开，重连后使用新地址。确认修改？",
          )
        )
          return
        await saveExit(cleaned, rev, editing)
      }
      setDraft(null)
    } catch (err) {
      setError(err instanceof Error ? err.message : "保存失败")
    }
  }
  async function remove(item: Node) {
    if (!window.confirm(`确定删除「${item.name}」吗？`)) return
    try {
      if (isLine) await deleteLine(item.id)
      else await deleteExit(item.id)
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "删除失败")
    }
  }
  async function doImport() {
    try {
      const data: unknown = JSON.parse(json)
      if (!Array.isArray(data) || !data.length) throw new Error("请输入非空 JSON 数组")
      const nodes: ExitNode[] = data.map((item: Partial<ExitNode>, index: number) => {
        if (
          !item ||
          typeof item !== "object" ||
          !item.name ||
          !item.region ||
          !regions.includes(item.region) ||
          !item.host ||
          !validateHost(item.host) ||
          !Number.isInteger(item.port) ||
          item.port! < 1 ||
          item.port! > 65535 ||
          !["TCP", "UDP"].includes(item.protocol || "")
        )
          throw new Error(`第 ${index + 1} 条数据无效，请检查名称、地区、地址、端口及协议`)
        const ipType = typeof item.ipType === "string" && proxyProtocol(item.ipType)
        if (!ipType)
          throw new Error(`第 ${index + 1} 条数据请在 ipType 填写线路类型：${proxyProtocols.map(proxyProtocolLabel).join("、")}`)
        return {
          id: item.id || newId(),
          name: item.name,
          region: item.region,
          host: item.host,
          port: item.port!,
          protocol: item.protocol!,
          compatGroup: item.compatGroup ?? "",
          provider: item.provider || "",
          ipType,
          expires: item.expires || "",
          remark: item.remark || "",
        }
      })
      await importExits(nodes, rev)
      setImporting(false)
      setJson("")
      setError("")
    } catch (err) {
      setError(
        err instanceof SyntaxError
          ? "JSON 格式不正确，请检查括号、引号和逗号"
          : err instanceof Error
            ? err.message
            : "导入失败",
      )
    }
  }
  return (
    <div className="flex min-w-0 flex-col p-3 @xl/main:p-4">
      <div className="overflow-hidden rounded-xl border bg-card">
        <div className="flex flex-wrap items-center justify-between gap-3 p-4">
          <div className="flex items-baseline gap-2">
            <h2 className="text-base font-semibold">{isLine ? "入口线路" : "落地节点"}</h2>
            <span className="text-sm text-muted-foreground">{items.length}</span>
          </div>
          <div className="flex gap-2">
            {!isLine && (
              <Button
                variant="outline"
                onClick={() => {
                  setError("")
                  toast.dismiss()
                  setRev(revision)
                  setImporting(true)
                }}
              >
                <UploadIcon />
                批量导入
              </Button>
            )}
            <Button onClick={() => edit()}>
              <PlusIcon />
              新增{title}
            </Button>
          </div>
        </div>
        <div className="flex flex-wrap gap-2 px-4 pb-4">
          <div className="relative w-full @xl/main:min-w-40 @xl/main:flex-1">
            <SearchIcon className="pointer-events-none absolute top-2.5 left-3 size-4 text-muted-foreground" />
            <Input
              className="h-9 pl-9 text-sm"
              aria-label={`搜索${title}`}
              type="search"
              placeholder="名称、编号、地址或线路类型"
              value={query}
              onChange={(e) => setQuery(e.target.value)}
            />
          </div>
          <select
            aria-label="筛选地区"
            className={`${selectClass} flex-auto @xl/main:w-32 @xl/main:flex-none`}
            value={region}
            onChange={(e) => setRegion(e.target.value)}
          >
            <option value="">全部地区</option>
            {regions.map((r) => (
              <option key={r}>{r}</option>
            ))}
          </select>
          <select
            aria-label={isLine ? "筛选 Agent 状态" : "筛选协议"}
            className={`${selectClass} flex-auto @xl/main:flex-none`}
            value={status}
            onChange={(event) => setStatus(event.target.value)}
          >
            <option value="">{isLine ? "全部 Agent 状态" : "全部协议"}</option>
            {(isLine ? ["在线", "离线", "未安装"] : ["TCP", "UDP"]).map((value) => (
              <option key={value}>{value}</option>
            ))}
          </select>
        </div>
        <Table className="text-[13px] tabular-nums [&_td]:py-1.5">
          <TableHeader className="border-t bg-muted/40 [&_th]:h-9 [&_th]:text-xs [&_th]:text-muted-foreground">
            <TableRow>
              {isLine && <TableHead className="pl-4">状态</TableHead>}
              <TableHead className={isLine ? "" : "pl-4"}>名称</TableHead>
              {isLine && <TableHead>规则</TableHead>}
              <TableHead>地区</TableHead>
              {isLine ? (
                <>
                  <TableHead>入口地址</TableHead>
                  <TableHead>入口端口</TableHead>
                  <TableHead>监听端口</TableHead>
                  <TableHead>线路类型</TableHead>
                </>
              ) : (
                <>
                  <TableHead>落地地址</TableHead>
                  <TableHead>端口</TableHead>
                  <TableHead>协议</TableHead>
                  <TableHead>兼容分组</TableHead>
                  <TableHead>线路类型</TableHead>
                </>
              )}
              <TableHead>服务商</TableHead>
              <TableHead>到期时间</TableHead>
              <TableHead>备注</TableHead>
              <TableHead className="sticky right-0 z-10 bg-card pr-4 text-right shadow-[-1px_0_var(--border)]">操作</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {filtered.map((item) => {
              const line = "agent" in item ? item : undefined
              const owner = "port" in item && item.localLineId && item.protocol === "TCP"
                ? lines.find((l) => l.id === item.localLineId) : undefined
              const refs = line ? rules.filter((rule) => rule.lineId === line.id) : []
              const state = line && lineStates.find((s) => s.lineId === item.id)
              const statusLabel = state?.retirementPending ? "待下线"
                : state?.agentBound && line?.agent === "未安装" ? "待连接" : line?.agent
              const typeLabel = protocolLabel("agent" in item ? item.type : item.ipType)
              const entries = mappings(line)
              const directPorts = refs.map((r) => r.port).sort((a,b) => a-b).join(", ")
              return (
                <TableRow key={item.id}>
                  {line && (
                    <TableCell className="pl-4">
                      <span className="inline-flex items-center gap-1.5 text-xs" title={state?.retirementPending ? "待确认原入口下线" : statusLabel}>
                        <span className={`size-1.5 rounded-full ${statusLabel === "在线" ? "bg-emerald-500" : statusLabel === "离线" ? "bg-amber-500" : "bg-muted-foreground/60"}`} />
                        {statusLabel}
                      </span>
                    </TableCell>
                  )}
                  <TableCell className={`max-w-48 truncate font-medium ${line ? "" : "pl-4"}`} title={item.name}>
                    {item.name}
                    {"port" in item && owner && (
                      <span className="block truncate text-xs text-muted-foreground"
                        title={item.localReady ? localAddressHint : localAgentHint}>
                        {item.localReady ? "本机" : lineStates.some((s) => s.lineId === owner.id && s.agentBound)
                          ? "需升级 Agent 并上线" : "请先安装 Agent"} · {owner.name}
                      </span>
                    )}
                  </TableCell>
                  {line && (
                    <TableCell>
                      <Button variant="outline" size="xs" aria-label={line.name + "线路规则"}
                        onClick={() => setRulesId(line.id)}>{refs.length ? refs.length + " 条" : "配置"}</Button>
                    </TableCell>
                  )}
                  <TableCell><span className="flex items-center gap-1.5"><NodeFlag region={item.region} className="size-4 shrink-0" />{item.region}</span></TableCell>
                  {"agent" in item ? (
                    <>
                      <TableCell className="max-w-52">{entries.length ? entries.map((m) => <div key={m.listenPort} className="truncate leading-5" title={m.entryHost}>{m.entryHost}</div>) : <div className="truncate" title={item.host}>{item.host}</div>}</TableCell>
                      <TableCell className="max-w-32 truncate" title={entries.length ? undefined : directPorts}>{entries.length ? entries.map((m) => <div className="leading-5" key={m.listenPort}>{m.entryPort}</div>) : directPorts || "—"}</TableCell>
                      <TableCell className="max-w-32 truncate" title={entries.length ? undefined : directPorts}>{entries.length ? entries.map((m) => <div className="leading-5" key={m.listenPort}>{m.listenPort}</div>) : directPorts || "—"}</TableCell>
                    </>
                  ) : (
                    <>
                      <TableCell className="max-w-52 truncate" title={item.host}>{item.host}</TableCell>
                      <TableCell>{item.port}</TableCell>
                      <TableCell>{item.protocol}</TableCell>
                      <TableCell className="max-w-36 truncate" title={item.compatGroup}>{item.protocol === "TCP" ? item.compatGroup : "仅登记"}</TableCell>
                    </>
                  )}
                  <TableCell className="max-w-36 truncate" >{entries.length ? entries.map((m) => <div key={m.listenPort} className="truncate leading-5" title={protocolLabel(m.type)}>{protocolLabel(m.type)}</div>) : typeLabel}</TableCell>
                  <TableCell className="max-w-36 truncate" title={item.provider}>{item.provider || "—"}</TableCell>
                  <TableCell>{item.expires || "—"}</TableCell>
                  <TableCell className="max-w-40 truncate text-muted-foreground" title={item.remark}>{item.remark || "—"}</TableCell>
                  <TableCell className="sticky right-0 bg-card pr-2 shadow-[-1px_0_var(--border)]">
                    <div className="flex items-center justify-end gap-0.5">
                      <Button size="icon-sm" variant="ghost" title="编辑" aria-label={`编辑${item.name}`} onClick={() => edit(item)}><PencilIcon /></Button>
                      {line ? (
                        <AgentMenu key={line.id + ":" + state?.agentBound}
                          line={line}
                          needsPort={!line.listenPort && !refs.length}
                          revision={revision}
                          bound={!!state?.agentBound}
                          disabled={busy || !state || state.retirementPending}
                          remove={() => remove(item)}
                        />
                      ) : (
                        <Button size="icon-sm" variant="ghost" title="删除" aria-label={`删除${item.name}`} onClick={() => remove(item)}><Trash2Icon /></Button>
                      )}
                    </div>
                  </TableCell>
                </TableRow>
              )
            })}
          </TableBody>
        </Table>
        {rulesLine && <LineRules key={rulesLine.id} line={rulesLine} onClose={() => setRulesId("")} />}
        {!filtered.length && (
          <div className="p-10 text-center text-sm text-muted-foreground">
            {items.length ? (
              <>
                暂无匹配数据{" "}
                <Button
                  variant="link"
                  onClick={() => {
                    setRegion("")
                    setQuery("")
                    setStatus("")
                  }}
                >
                  清除筛选
                </Button>
              </>
            ) : (
              "暂无数据"
            )}
          </div>
        )}
      </div>
      <Drawer
        open={!!draft}
        onOpenChange={(open) => {
          if (!open) setDraft(null)
        }}
        swipeDirection={mobile ? "down" : "right"}
      >
        <DrawerContent>
          <DrawerHeader>
            <DrawerTitle>
              {editing ? "编辑" : "新增"}
              {title}
            </DrawerTitle>
            <DrawerDescription>填写{title}配置，带 * 为必填项。</DrawerDescription>
          </DrawerHeader>
          {draft && (
            <form
              id="network-form"
              onSubmit={submit}
              className="flex min-h-0 flex-1 flex-col gap-4 overflow-y-auto p-4 text-sm"
            >
              <div className="grid grid-cols-2 gap-3">
                <div className="grid min-w-0 gap-2">
                  <Label htmlFor="field-id">编号 *</Label>
                  <Input
                    id="field-id"
                    required
                    value={draft.id}
                    disabled={editing}
                    onChange={(event) => setField("id", event.target.value)}
                  />
                </div>
                <div className="grid min-w-0 gap-2">
                  <Label htmlFor="field-name">名称 *</Label>
                  <Input
                    id="field-name"
                    required
                    value={draft.name}
                    onChange={(event) => setField("name", event.target.value)}
                  />
                </div>
              </div>
              <div className="grid min-w-0 gap-2">
                <Label htmlFor="field-host">{isLine ? "Agent 所在 VPS 地址" : "落地地址"} *</Label>
                <Input
                  id="field-host"
                  required
                  value={draft.host}
                  placeholder="域名、IPv4 或 IPv6 地址"
                  spellCheck={false}
                  onChange={(event) => setField("host", event.target.value)}
                />
                {"port" in draft && draft.protocol === "TCP" &&
                  lines.some((line) => line.host.toLowerCase() === draft.host.trim().toLowerCase()) && (
                    <p className="text-xs leading-5 text-muted-foreground">{localAddressHint}</p>
                  )}
              </div>
              {"agent" in draft && <MappingsEditor line={draft} editing={editing} onChange={(next) => { setError(""); setDraft(next) }} />}
              {"port" in draft && (
                <div className="grid grid-cols-2 gap-3">
                  <div className="grid min-w-0 gap-2">
                    <Label htmlFor="field-port">端口 *</Label>
                    <Input
                      id="field-port"
                      type="number"
                      required
                      min={1}
                      max={65535}
                      value={draft.port || ""}
                      onChange={(event) => setField("port", Number(event.target.value))}
                    />
                  </div>
                  <div className="grid min-w-0 gap-2">
                    <Label htmlFor="node-status">协议</Label>
                    <select
                      id="node-status"
                      className={selectClass}
                      value={draft.protocol}
                      onChange={(event) => setField("protocol", event.target.value)}
                    >
                      <option>TCP</option>
                      <option>UDP</option>
                    </select>
                  </div>
                </div>
              )}
              <div className="grid grid-cols-2 gap-3">
                <div className="grid min-w-0 gap-2">
                  <Label htmlFor="node-region">地区 *</Label>
                  <select
                    id="node-region"
                    className={selectClass}
                    value={draft.region}
                    onChange={(event) => setField("region", event.target.value)}
                  >
                    {regions.map((region) => (
                      <option key={region}>{region}</option>
                    ))}
                  </select>
                </div>
                <div className="grid min-w-0 gap-2">
                  <Label htmlFor="field-provider">服务商</Label>
                  <Input
                    id="field-provider"
                    value={draft.provider}
                    onChange={(event) => setField("provider", event.target.value)}
                  />
                </div>
              </div>
              <div className="grid grid-cols-2 gap-3">
                {"port" in draft && <LineTypeField editing={editing} value={draft.ipType} onChange={(value) => setField("ipType", value)} />}
                {"agent" in draft && (
                  <div className="grid min-w-0 content-start gap-2">
                    <Label htmlFor="node-status">Agent 状态</Label>
                    <span id="node-status" className="flex h-9 items-center">{draft.agent}</span>
                  </div>
                )}
                <div className={isLine ? "col-span-2 grid gap-2" : "grid gap-2"}>
                  <Label htmlFor="field-expires">到期时间</Label>
                  <Input
                    id="field-expires"
                    type="date"
                    value={draft.expires}
                    onChange={(event) => setField("expires", event.target.value)}
                  />
                </div>
              </div>
              {"port" in draft && draft.protocol === "TCP" && (
                <div className="grid gap-2">
                  <Label htmlFor="compat">兼容分组 *</Label>
                  <Input
                    id="compat"
                    required
                    list="groups"
                    pattern="[a-zA-Z0-9_\-]{1,64}"
                    placeholder="group-a"
                    value={draft.compatGroup}
                    onChange={(e) => setField("compatGroup", e.target.value)}
                  />
                  <datalist id="groups">
                    {Array.from(new Set(exits.map((x) => x.compatGroup))).map((g) => (
                      <option key={g} value={g} />
                    ))}
                  </datalist>
                  <p className="text-xs text-muted-foreground">
                    仅填写标识，不要填写密钥。线路类型与分组均相同才可切换。
                  </p>
                </div>
              )}
              <div className="grid min-w-0 gap-2">
                <Label htmlFor="field-remark">备注</Label>
                <Input
                  id="field-remark"
                  value={draft.remark}
                  onChange={(event) => setField("remark", event.target.value)}
                />
              </div>
            </form>
          )}
          <DrawerFooter>
            {error && (
              <p role="alert" className="text-sm text-destructive">
                {error}
              </p>
            )}
            <Button type="submit" form="network-form" disabled={busy}>
              保存
            </Button>
            <Button variant="outline" onClick={() => setDraft(null)}>
              取消
            </Button>
          </DrawerFooter>
        </DrawerContent>
      </Drawer>
      <Drawer open={importing} onOpenChange={setImporting} swipeDirection={mobile ? "down" : "right"}>
        <DrawerContent>
          <DrawerHeader>
            <DrawerTitle>批量导入落地</DrawerTitle>
            <DrawerDescription>粘贴 JSON 数组，编号可省略。地区须为列表中的名称。ipType 填写线路类型，protocol 填写 TCP 或 UDP。</DrawerDescription>
          </DrawerHeader>
          <div className="flex min-h-0 flex-1 flex-col gap-3 overflow-y-auto p-4">
            <p className="text-xs text-muted-foreground">示例</p>
            <pre className="overflow-x-auto rounded-md bg-muted p-3 text-xs">
              {
                '[{"name":"香港节点","region":"中国香港","host":"hk.example.com","port":443,"protocol":"TCP","ipType":"Vless","compatGroup":"group-a"}]'
              }
            </pre>
            <textarea
              aria-label="导入数据"
              className="min-h-48 w-full rounded-md border border-input bg-background p-3 font-mono text-sm"
              value={json}
              onChange={(e) => setJson(e.target.value)}
              placeholder="粘贴 JSON 数组"
            />
            {error && (
              <p role="alert" className="text-sm text-destructive">
                {error}
              </p>
            )}
          </div>
          <DrawerFooter>
            <Button onClick={doImport}>导入</Button>
            <Button variant="outline" onClick={() => setImporting(false)}>
              取消
            </Button>
          </DrawerFooter>
        </DrawerContent>
      </Drawer>
    </div>
  )
}

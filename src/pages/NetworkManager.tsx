import { Fragment, useState, type FormEvent } from "react"
import { Link } from "react-router-dom"
import { PencilIcon, PlusIcon, SearchIcon, Trash2Icon, UploadIcon } from "lucide-react"
import { toast } from "sonner"
import { InstallAgent } from "@/components/install-agent"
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
  regions,
  newId,
  validateHost,
  endpoint,
  ingress,
  type Line,
  type ExitNode,
} from "@/lib/network"
type Node = Line | ExitNode
const selectClass =
  "h-9 min-w-0 rounded-lg border border-input bg-background px-2.5 text-sm outline-none focus-visible:ring-2 focus-visible:ring-ring/50"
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
        "agent" in item && item.listenPort ? endpoint(item.host, item.listenPort) : "",
        item.remark,
      ].some((value) => value.toLowerCase().includes(query.trim().toLowerCase())),
  )
  const groups = isLine
    ? [["", filtered] as const]
    : Array.from(new Set(filtered.map((item) => item.region))).map(
        (r) => [r, filtered.filter((item) => item.region === r)] as const,
      )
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
          if (rules.some((r) => r.lineId === cleaned.id && r.port !== cleaned.listenPort))
            throw new Error("现有转发使用了其他监听端口，请先处理原转发")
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
              " 条规则。新连接将使用修改后的地址，确认修改？",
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
        return {
          id: item.id || newId(),
          name: item.name,
          region: item.region,
          host: item.host,
          port: item.port!,
          protocol: item.protocol!,
          compatGroup: item.compatGroup ?? "",
          provider: item.provider || "",
          ipType: item.ipType || "",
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
    <div className="flex min-w-0 flex-col gap-5 p-3 @xl/main:p-5 @4xl/main:p-6">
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
              placeholder="名称、编号或地址"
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
        <Table className="table-fixed">
          <TableHeader className="border-t bg-muted/40 [&_th]:text-xs [&_th]:text-muted-foreground">
            <TableRow>
              <TableHead className="pl-4 @xl/main:w-[37%] @4xl/main:w-[30%]">名称 / 地址</TableHead>
              <TableHead className="hidden @xl/main:table-cell">
                {isLine ? "地区 / Agent" : "协议 / IP 类型"}
              </TableHead>
              {isLine && <TableHead className="hidden w-24 @4xl/main:table-cell">线路类型</TableHead>}
              <TableHead className="hidden @4xl/main:table-cell">服务商 / 到期时间</TableHead>
              <TableHead className="w-14 @xl/main:w-20">规则</TableHead>
              <TableHead className="w-24 pr-4 text-right">操作</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {groups.map(([group, rows]) => (
              <Fragment key={group}>
                {group && (
                  <TableRow className="bg-muted/25 hover:bg-muted/25">
                    <TableCell className="px-4 py-2">
                      <span className="flex items-center gap-2 text-xs text-muted-foreground">
                        <NodeFlag region={group} className="size-5" />
                        {group} · {rows.length} 个
                      </span>
                    </TableCell>
                    <TableCell className="hidden @xl/main:table-cell" />
                    <TableCell className="hidden @4xl/main:table-cell" />
                    <TableCell colSpan={2} />
                  </TableRow>
                )}
                {rows.map((item) => {
                  const count = rules.filter((rule) =>
                    isLine ? rule.lineId === item.id : rule.exitId === item.id,
                  ).length
                  const state = isLine ? lineStates.find((s) => s.lineId === item.id) : undefined
                  const agentLabel = "agent" in item && state?.agentBound && item.agent === "未安装"
                    ? "已绑定，待连接" : "agent" in item ? item.agent : ""
                  return (
                    <TableRow key={item.id}>
                      <TableCell className="overflow-hidden py-3 pl-4">
                        <div className="truncate font-medium" title={item.name}>
                          {item.name}
                        </div>
                        <div
                          className="truncate text-xs text-muted-foreground"
                          title={"port" in item ? endpoint(item.host, item.port) : ingress(item)}
                        >
                          {item.id} · {"port" in item ? endpoint(item.host, item.port) : ingress(item)}
                        </div>
                        {"agent" in item && item.listenPort && (
                          <div className="truncate text-xs text-muted-foreground" title={endpoint(item.host, item.listenPort)}>
                            监听 {endpoint(item.host, item.listenPort)}
                          </div>
                        )}
                        {"port" in item && (
                          <div className="text-xs text-muted-foreground">
                            {item.protocol === "UDP"
                              ? "UDP · 仅登记"
                              : item.compatGroup + " · TCP"}
                          </div>
                        )}
                        {"agent" in item && (
                          <div className="mt-1 flex items-center gap-1.5 text-xs text-muted-foreground @xl/main:hidden">
                            <span
                              className={`size-1.5 rounded-full ${
                                item.agent === "在线" ? "bg-emerald-500" : "bg-muted-foreground"
                              }`}
                            />
                            {agentLabel}
                          </div>
                        )}
                        {"agent" in item && state && !state.agentBound && !state.retirementPending && (
                          <InstallAgent
                            line={item}
                            needsPort={!item.listenPort && !count}
                            revision={revision}
                            disabled={busy}
                          />
                        )}
                        {state?.retirementPending && (
                          <span className="block text-xs text-muted-foreground">待确认原入口下线</span>
                        )}
                      </TableCell>
                      <TableCell className="hidden truncate @xl/main:table-cell">
                        {"agent" in item ? (
                          <div className="flex items-center gap-2">
                            <NodeFlag region={item.region} className="size-5" />
                            <span>{item.region}</span>
                            <span
                              className={`size-1.5 rounded-full ${
                                item.agent === "在线" ? "bg-emerald-500" : "bg-muted-foreground"
                              }`}
                            />
                            <span>{agentLabel}</span>
                          </div>
                        ) : (
                          `${item.protocol} / ${item.ipType || "—"}`
                        )}
                      </TableCell>
                      {"type" in item && (
                        <TableCell className="hidden truncate @4xl/main:table-cell" title={item.type}>
                          {item.type || "—"}
                        </TableCell>
                      )}
                      <TableCell className="hidden @4xl/main:table-cell">
                        <div className="truncate" title={item.provider}>
                          {item.provider || "—"}
                        </div>
                        <div className="text-xs text-muted-foreground">
                          {item.expires || "无到期时间"}
                        </div>
                      </TableCell>
                      <TableCell>
                        <Link
                          className="text-primary underline decoration-muted-foreground/40 underline-offset-4 hover:decoration-current"
                          to={`/forwards?${kind}=${encodeURIComponent(item.id)}${count ? "" : "&new=1"}`}
                          title={count ? "查看转发规则" : "新增转发规则"}
                        >
                          {count ? `${count} 条` : "配置"}
                        </Link>
                      </TableCell>
                      <TableCell className="pr-4">
                        <div className="flex justify-end gap-1">
                          <Button
                            size="icon"
                            variant="ghost"
                            aria-label={`编辑${item.name}`}
                            onClick={() => edit(item)}
                          >
                            <PencilIcon />
                          </Button>
                          <Button
                            size="icon"
                            variant="ghost"
                            aria-label={`删除${item.name}`}
                            onClick={() => remove(item)}
                          >
                            <Trash2Icon />
                          </Button>
                        </div>
                      </TableCell>
                    </TableRow>
                  )
                })}
              </Fragment>
            ))}
          </TableBody>
        </Table>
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
              </div>
              {"agent" in draft && (
                <fieldset className="grid min-w-0 gap-3 rounded-lg border p-3">
                  <legend className="px-1 text-sm font-medium">固定入口映射（可选）</legend>
                  <p className="text-xs leading-5 text-muted-foreground">
                    直连线路留空，端口在转发中设置。已有 IEPL 等固定映射时，填写服务商给你的入口和 VPS 实际接收的端口。
                  </p>
                  <div className="grid min-w-0 gap-2">
                    <Label htmlFor="entry-host">入口地址</Label>
                    <Input
                      id="entry-host"
                      value={draft.entryHost ?? ""}
                      spellCheck={false}
                      placeholder="客户端连接的域名或 IP"
                      onChange={(e) => setField("entryHost", e.target.value)}
                    />
                  </div>
                  <div className="grid grid-cols-2 gap-3">
                    <div className="grid min-w-0 gap-2">
                      <Label htmlFor="entry-port">入口端口</Label>
                      <Input
                        id="entry-port"
                        type="number"
                        min={1}
                        max={65535}
                        placeholder="对外端口"
                        value={draft.entryPort ?? ""}
                        onChange={(e) =>
                          setField("entryPort", e.target.value ? Number(e.target.value) : undefined)
                        }
                      />
                    </div>
                    <div className="grid min-w-0 gap-2">
                      <Label htmlFor="listen-port">监听端口</Label>
                      <Input
                        id="listen-port"
                        type="number"
                        min={1}
                        max={65535}
                        placeholder="VPS 本地端口"
                        value={draft.listenPort ?? ""}
                        onChange={(e) =>
                          setField("listenPort", e.target.value ? Number(e.target.value) : undefined)
                        }
                      />
                    </div>
                  </div>
                  {draft.entryHost && !!draft.entryPort && draft.host && !!draft.listenPort && (
                    <p className="break-all rounded-md bg-muted p-2 font-mono text-xs leading-5">
                      {ingress(draft)} → {endpoint(draft.host, draft.listenPort)}
                    </p>
                  )}
                  <p className="text-xs leading-5 text-muted-foreground">
                    保存线路不会启动监听。请确保端口空闲且在 Agent 允许范围内。
                  </p>
                </fieldset>
              )}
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
                {"agent" in draft ? (
                  <>
                    <div className="grid min-w-0 gap-2">
                      <Label htmlFor="field-type">线路类型</Label>
                      <Input
                        id="field-type"
                        list="line-types"
                        placeholder="选择或输入"
                        value={draft.type}
                        onChange={(event) => setField("type", event.target.value)}
                      />
                    </div>
                    <div className="grid min-w-0 gap-2">
                      <Label htmlFor="node-status">Agent 状态</Label>
                      <span>{draft.agent}</span>
                    </div>
                  </>
                ) : (
                  <div className="grid min-w-0 gap-2">
                    <Label htmlFor="field-ipType">IP 类型</Label>
                    <Input
                      id="field-ipType"
                      list="ip-types"
                      placeholder="选择或输入"
                      value={draft.ipType}
                      onChange={(event) => setField("ipType", event.target.value)}
                    />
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
                    仅填写标识，不要填写密钥。保存后即可在同组转发中选择。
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
              <datalist id="line-types">
                <option value="IEPL" />
                <option value="IPLC" />
                <option value="CN2" />
                <option value="普通公网" />
              </datalist>
              <datalist id="ip-types">
                <option value="家宽" />
                <option value="机房" />
                <option value="原生 IP" />
              </datalist>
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
            <DrawerDescription>粘贴 JSON 数组，编号可省略。地区须为列表中的名称。</DrawerDescription>
          </DrawerHeader>
          <div className="flex min-h-0 flex-1 flex-col gap-3 overflow-y-auto p-4">
            <p className="text-xs text-muted-foreground">示例</p>
            <pre className="overflow-x-auto rounded-md bg-muted p-3 text-xs">
              {
                '[{"name":"香港节点","region":"中国香港","host":"hk.example.com","port":443,"protocol":"TCP","compatGroup":"group-a"}]'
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

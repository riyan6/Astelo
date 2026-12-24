import { ExitPicker } from "@/components/exit-picker"
import * as React from "react"
import { Link, useSearchParams } from "react-router-dom"
import { PencilIcon, PlusIcon, PowerIcon, SearchIcon, Trash2Icon } from "lucide-react"
import { toast } from "sonner"

import { NodeFlag } from "@/components/node-flag"
import { SortScope, SortableGridRow } from "@/components/subscription-sort"
import { moveGridRows, orderGrid } from "@/lib/grid-order"
import { reorderGrid } from "@/lib/network"
import { Button } from "@/components/ui/button"
import {
  Drawer,
  DrawerClose,
  DrawerContent,
  DrawerDescription,
  DrawerFooter,
  DrawerHeader,
  DrawerTitle,
} from "@/components/ui/drawer"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table"
import { useIsMobile } from "@/hooks/use-mobile"
import { ProfileChoices } from "@/components/profile-choices"
import { activeTarget, ruleError, selectionError, targets } from "@/lib/profile-targets"
import { endpoint, ingress, mappings, localPortConflict, newId, useNetwork, type ForwardRule } from "@/lib/network"

const selectClass =
  "h-9 rounded-lg border border-input bg-background px-3 text-sm text-foreground outline-none focus-visible:ring-2 focus-visible:ring-ring/50 disabled:opacity-50"

export function ForwardsPage() {
  const { lines, lineStates, exits, rules, saveRule, deleteRule, enable, revision, busy, gridOrder } = useNetwork()
  const [params, setParams] = useSearchParams()
  const isMobile = useIsMobile()
  const lineFilter = params.get("line") ?? ""
  const exitFilter = params.get("exit") ?? ""
  const [status, setStatus] = React.useState("")
  const [search, setSearch] = React.useState("")
  const [editing, setEditing] = React.useState<ForwardRule | null>(null)
  const [open, setOpen] = React.useState(() => params.get("new") === "1")
  const [lineId, setLineId] = React.useState(() => params.get("line") ?? "")
  const [ids, setIds] = React.useState<string[]>([])
  const [rev, setRev] = React.useState(revision)
  const [udp, setUdp] = React.useState(false)
  const [port, setPort] = React.useState("")
  const selectedLine = lines.find((line) => line.id === lineId)
  const entries = mappings(selectedLine)
  const occupied = (p: number) => rules.some((r) => r.lineId === lineId && r.id !== editing?.id && r.port === p)
  const fixedPort = entries.find((m) => m.listenPort === Number(port))?.listenPort ??
    entries.find((m) => !occupied(m.listenPort))?.listenPort ?? entries[0]?.listenPort
  const conflict = !!fixedPort && occupied(fixedPort)
  const portTaken = localPortConflict(exits, lineId, fixedPort ?? Number(port))
  const [name, setName] = React.useState("")
  const [remark, setRemark] = React.useState("")
  const [error, setError] = React.useState("")

  const options = targets(exits)
  const selected = options.find(x => x.profileId === ids[0])
  const issue = selectionError(selectedLine, ids, options)

  function updateParam(key: string, value: string) {
    const next = new URLSearchParams(params)
    if (value) next.set(key, value)
    else next.delete(key)
    setParams(next, { replace: true })
  }

  function closeDrawer(nextOpen: boolean) {
    setOpen(nextOpen)
    if (!nextOpen && params.has("new")) updateParam("new", "")
  }

  function openForm(rule?: ForwardRule) {
    toast.dismiss()
    setRev(revision)
    const active = rule?.profileId
    setIds(active ? [active, ...(rule?.profileIds ?? []).filter(id => id !== active)] : [])
    setEditing(rule ?? null)
    setLineId(rule?.lineId ?? lineFilter)
    setPort(rule ? String(rule.port) : "")
    setUdp(rule?.udp ?? false)
    setName(rule?.name ?? "")
    setRemark(rule?.remark ?? "")
    setError("")
    setOpen(true)
  }

  async function save(event: React.FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (!name.trim()) return setError("请输入转发名称")
    const numericPort = fixedPort ?? Number(port)
    if (portTaken) return setError("监听端口与本机落地冲突")
    if (!selectedLine || !selected || issue) {
      setError(issue || "请选择落地协议")
      return
    }
    if (!Number.isInteger(numericPort) || numericPort < 1 || numericPort > 65535) {
      setError("请输入 1 到 65535 之间的端口")
      return
    }
    if (
      rules.some(
        (item) => item.id !== editing?.id && item.lineId === lineId && item.port === numericPort,
      )
    ) {
      setError("该入口线路的端口已被使用")
      return
    }
    try {
      if (
        editing?.enabled &&
        (editing.port !== numericPort || editing.profileId !== selected.profileId) &&
        !confirm("修改监听端口或切换到不同地址或端口会断开此规则已有连接，继续吗？")
      )
        return
      await saveRule(
        {
          id: editing?.id ?? newId(),
          name: name.trim(),
          lineId,
          exitId: selected.id,
          profileId: selected.profileId,
          profileIds: ids,
          port: numericPort,
          udp,
          enabled: editing?.enabled ?? true,
          remark: remark.trim(),
        },
        rev,
        !!editing,
      )
      closeDrawer(false)
    } catch (err) {
      setError(err instanceof Error ? err.message : "保存失败，请重试")
    }
  }

  async function changeRule(rule: ForwardRule) {
    const invalid = rule.profileId && ruleError(rule, lines.find(l => l.id === rule.lineId), options)
    if (!rule.enabled && invalid) {
      toast.error(invalid)
      return
    }
    if (rule.enabled && !confirm("停用将断开该规则所有连接，离线时将在恢复同步后执行。继续吗？")) return
    try {
      await enable(rule)
    } catch (e) {
      toast.error(String(e))
    }
  }

  async function remove(rule: ForwardRule) {
    if (!window.confirm("删除将断开此规则已有连接，离线时需等待恢复同步。继续吗？")) return
    try {
      await deleteRule(rule.id)
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "删除失败，请重试")
    }
  }

  const sortedRules = orderGrid(rules,gridOrder?.rules)
  const visible = sortedRules.filter((rule) => {
    const line = lines.find((item) => item.id === rule.lineId)
    const exit = activeTarget(rule, exits) ?? exits.find((item) => item.id === rule.exitId)
    const term = search.trim().toLowerCase()
    return (
      (!lineFilter || rule.lineId === lineFilter) &&
      (!exitFilter || rule.exitId === exitFilter) &&
      (!status || (status === "enabled") === rule.enabled) &&
      (!term ||
        [
          rule.name,
          line?.name,
          line && endpoint(line.host, rule.port),
          line && ingress(line, rule.port),
          exit?.name,
          exit && endpoint(exit.host, exit.port),
          exit?.region,
          exit?.provider,
          rule.remark,
        ].some((v) =>
          String(v ?? "")
            .toLowerCase()
            .includes(term),
        ))
    )
  })

  function clearFilters() {
    setSearch("")
    setStatus("")
    const next = new URLSearchParams(params)
    next.delete("line")
    next.delete("exit")
    setParams(next, { replace: true })
  }

  function ruleActions(rule: ForwardRule) {
    return (
      <div className="flex items-center justify-end gap-0.5">
        <ExitPicker rule={rule} />
        <Button
          variant="ghost"
          size="icon-sm"
          title={rule.enabled ? "停用" : "启用"}
          aria-label={rule.enabled ? "停用" : "启用"}
          onClick={() => changeRule(rule)}
        >
          <PowerIcon />
        </Button>
        <Button
          variant="ghost"
          size="icon-sm"
          title="编辑"
          aria-label="编辑"
          onClick={() => openForm(rule)}
        >
          <PencilIcon />
        </Button>
        <Button
          variant="ghost"
          size="icon-sm"
          title="删除"
          aria-label="删除"
          className="text-destructive"
          onClick={() => remove(rule)}
        >
          <Trash2Icon />
        </Button>
      </div>
    )
  }

  return (
    <div className="flex min-w-0 flex-col p-3 @xl/main:p-4">
      <section className="min-w-0 rounded-xl border bg-card">
        <div className="flex flex-wrap items-center justify-between gap-3 p-4">
          <h2 className="text-base font-semibold">
            转发规则{" "}
            <span className="ml-1 text-sm font-normal text-muted-foreground">{rules.length}</span>
          </h2>
          <Button onClick={() => openForm()} disabled={!lines.length || !exits.length}>
            <PlusIcon />
            新增转发
          </Button>
        </div>
        <div className="flex flex-wrap gap-2 px-4 pb-4">
          <div className="relative w-full @xl/main:min-w-40 @xl/main:flex-1">
            <SearchIcon className="absolute top-2.5 left-3 size-4 text-muted-foreground" />
            <Input
              className="h-9 pl-9"
              placeholder="搜索转发名称、线路、节点、地址或端口"
              value={search}
              onChange={(e) => setSearch(e.target.value)}
              aria-label="搜索转发规则"
            />
          </div>
          <select
            className={selectClass + " min-w-0 max-w-48 flex-auto @xl/main:flex-none"}
            aria-label="筛选入口线路"
            value={lineFilter}
            onChange={(e) => updateParam("line", e.target.value)}
          >
            <option value="">全部入口线路</option>
            {lineFilter && !lines.some((line) => line.id === lineFilter) && (
              <option value={lineFilter}>线路已不存在</option>
            )}
            {lines.map((line) => (
              <option key={line.id} value={line.id}>
                {line.name}
              </option>
            ))}
          </select>
          <select
            className={selectClass + " min-w-0 max-w-48 flex-auto @xl/main:flex-none"}
            aria-label="筛选落地节点"
            value={exitFilter}
            onChange={(e) => updateParam("exit", e.target.value)}
          >
            <option value="">全部落地节点</option>
            {exitFilter && !exits.some((exit) => exit.id === exitFilter) && (
              <option value={exitFilter}>节点已不存在</option>
            )}
            {exits.map((exit) => (
              <option key={exit.id} value={exit.id}>
                {exit.name}
              </option>
            ))}
          </select>
          <select
            className={selectClass + " min-w-0 max-w-48 flex-auto @xl/main:flex-none"}
            aria-label="筛选状态"
            value={status}
            onChange={(e) => setStatus(e.target.value)}
          >
            <option value="">全部状态</option>
            <option value="enabled">已启用</option>
            <option value="disabled">已停用</option>
          </select>
        </div>
        {!lines.length || !exits.length ? (
          <div className="flex min-h-52 flex-col items-center justify-center gap-3 border-t text-sm text-muted-foreground">
            {!lines.length ? "请先添加入口线路" : "请先添加落地节点"}
            <Button
              nativeButton={false}
              variant="outline"
              render={<Link to={!lines.length ? "/lines" : "/exits"} />}
            >
              {!lines.length ? "线路管理" : "落地管理"}
            </Button>
          </div>
        ) : visible.length === 0 ? (
          <div className="flex min-h-56 flex-col items-center justify-center gap-3 border-t px-4 text-center">
            <p className="text-sm font-medium">
              {rules.length || lineFilter || exitFilter || search || status
                ? "没有符合条件的转发规则"
                : "还没有转发规则"}
            </p>
            <p className="text-sm text-muted-foreground">
              {rules.length || lineFilter || exitFilter || search || status
                ? "调整搜索或筛选条件后重试"
                : "创建转发规则，将入口线路连接到落地节点"}
            </p>
            {lineFilter || exitFilter || search || status ? (
              <Button variant="outline" onClick={clearFilters}>
                清除筛选
              </Button>
            ) : (
              <Button variant="outline" onClick={() => openForm()}>
                <PlusIcon />
                新增转发
              </Button>
            )}
          </div>
        ) : (
          <div className="overflow-hidden rounded-b-xl border-t">
            <SortScope ids={visible.map(rule=>rule.id)}
              onMove={(from,to)=>void reorderGrid("rules",moveGridRows(sortedRules,visible,from,to))}>
            <Table className="text-[13px] tabular-nums [&_td]:py-1.5">
              <TableHeader className="bg-muted/40 [&_th]:h-9 [&_th]:text-xs [&_th]:text-muted-foreground">
                <TableRow>
                  <TableHead className="w-10 px-1" aria-label="排序" />
                  <TableHead className="pl-4">转发名称</TableHead>
                  <TableHead>入口线路</TableHead>
                  <TableHead>入口地址</TableHead>
                  <TableHead>落地节点</TableHead>
                  <TableHead>地区</TableHead>
                  <TableHead>落地地址</TableHead>
                  <TableHead>落地协议</TableHead>
                  <TableHead>转发传输</TableHead>
                  <TableHead>备注</TableHead>
                  <TableHead className="sticky right-0 bg-card pr-4 text-right shadow-[-1px_0_var(--border)]">操作</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {visible.map((rule) => {
                  const line = lines.find((item) => item.id === rule.lineId)
                  const exit = activeTarget(rule, exits) ?? exits.find((item) => item.id === rule.exitId)
                  const state = lineStates.find(s => s.lineId === rule.lineId)
                  const awaitingUpgrade = rule.enabled && rule.udp && state?.lastSeen != null && state.udpCapable === false
                  const entryAddress = line ? ingress(line, rule.port) : ""
                  const exitAddress = exit ? endpoint(exit.host, exit.port) : ""
                  return (
                    <SortableGridRow key={rule.id} id={rule.id} label={rule.name} disabled={busy || visible.length<2}>
                      <TableCell className="max-w-48 truncate pl-4 font-medium" title={rule.name}>{rule.name}</TableCell>
                      <TableCell className="max-w-40 truncate" title={line?.name}>{line?.name ?? "线路已不存在"}</TableCell>
                      <TableCell className="max-w-56 truncate" title={entryAddress || undefined}>{entryAddress || "—"}</TableCell>
                      <TableCell className="max-w-40 truncate font-medium" title={exit?.name}>{exit?.name ?? "节点已不存在"}</TableCell>
                      <TableCell>{exit ? <span className="flex items-center gap-1.5"><NodeFlag region={exit.region} className="size-4" />{exit.region}</span> : "—"}</TableCell>
                      <TableCell className="max-w-56 truncate" title={exitAddress || undefined}>{exitAddress || "—"}</TableCell>
                      <TableCell>{options.find(x => x.profileId === rule.profileId)?.profileType || "—"}</TableCell>
                      <TableCell>{rule.udp ? "TCP + UDP" : "TCP"}{awaitingUpgrade && <span className="ml-1 text-xs text-muted-foreground">（待升级 Agent）</span>}</TableCell>
                      <TableCell className="max-w-40 truncate text-muted-foreground" title={rule.remark}>{rule.remark || "—"}</TableCell>
                      <TableCell className="sticky right-0 bg-card pr-2 shadow-[-1px_0_var(--border)]">{ruleActions(rule)}</TableCell>
                    </SortableGridRow>
                  )
                })}
              </TableBody>
            </Table>
            </SortScope>
          </div>
        )}
      </section>
      <Drawer open={open} onOpenChange={closeDrawer} swipeDirection={isMobile ? "down" : "right"}>
        <DrawerContent>
          <DrawerHeader>
            <DrawerTitle>{editing ? "编辑转发" : "新增转发"}</DrawerTitle>
            <DrawerDescription>选择入口和固定可切换的落地协议。固定映射沿用线路监听端口。</DrawerDescription>
          </DrawerHeader>
          <form
            id="forward-form"
            onSubmit={save}
            className="flex flex-1 flex-col gap-5 overflow-y-auto p-4"
          >
            <div className="flex flex-col gap-2">
              <Label htmlFor="forward-name">转发名称</Label>
              <Input id="forward-name" required maxLength={100} value={name} placeholder="例如 香港日常"
                onChange={(e) => { setName(e.target.value); setError("") }} />
            </div>
            <div className="flex flex-col gap-2">
              <Label htmlFor="forward-line">入口线路</Label>
              <select
                id="forward-line"
                className={selectClass}
                disabled={editing?.enabled}
                value={lineId}
                onChange={(e) => {
                  setIds([])
                  setLineId(e.target.value)
                  setPort("")
                  setError("")
                }}
                required
              >
                <option value="">请选择入口线路</option>
                {lines.map((line) => (
                  <option key={line.id} value={line.id}>
                    {line.name} · {line.additionalMappings?.length ? mappings(line).length + " 组入口映射" : ingress(line)}
                  </option>
                ))}
              </select>
            </div>
            <div className="flex flex-col gap-2">
              <Label htmlFor="forward-port">监听端口</Label>
              {entries.length > 1 ? (
                <select id="forward-port" className={selectClass + " w-full min-w-0"} value={fixedPort}
                  onChange={(e) => { setPort(e.target.value); setError("") }}>
                  {entries.map((m) => (
                    <option key={m.listenPort} value={m.listenPort} disabled={occupied(m.listenPort)}>
                      {m.listenPort} · {endpoint(m.entryHost, m.entryPort)}{occupied(m.listenPort) ? "（已配置）" : ""}
                    </option>
                  ))}
                </select>
              ) : <Input
                id="forward-port"
                type="number"
                min="1"
                max="65535"
                required
                readOnly={!!fixedPort}
                value={fixedPort ?? port}
                onChange={(e) => setPort(e.target.value)}
                placeholder="例如 10001"
              />}
              {selectedLine && fixedPort && (
                <p className="break-all text-xs leading-5 text-muted-foreground">
                  入口 {ingress(selectedLine, fixedPort)} → 监听 {endpoint(selectedLine.host, fixedPort)}
                </p>
              )}
              {portTaken && <p role="alert" className="text-destructive">监听端口已被本机落地占用，请更换端口。</p>}
              {conflict && (
                <p className="text-sm text-destructive">
                  此入口已有转发，请在原规则上切换落地。
                </p>
              )}
            </div>
            <div className="flex flex-col gap-2">
              <Label htmlFor="forward-transport">转发传输</Label>
              <select id="forward-transport" value={udp ? "dual" : "tcp"} className={selectClass} onChange={e => { setUdp(e.target.value === "dual"); setError("") }}>
                <option value="tcp">仅 TCP</option>
                <option value="dual">TCP + UDP（同端口）</option>
              </select>
              {udp && <p className="text-xs text-muted-foreground">UDP 使用相同的监听端口和落地端口；入口映射、防火墙和落地服务也需要支持 UDP。</p>}
            </div>
            <ProfileChoices line={selectedLine} options={options} ids={ids} onChange={next => {setIds(next);setError("")}} />
            <div className="flex flex-col gap-2">
              <Label htmlFor="forward-remark">备注</Label>
              <Input
                id="forward-remark"
                value={remark}
                onChange={(e) => setRemark(e.target.value)}
                placeholder="可选"
              />
            </div>
            {error && (
              <p role="alert" className="text-sm text-destructive">
                {error}
              </p>
            )}
          </form>
          <DrawerFooter>
            <Button type="submit" disabled={busy || !!issue || !!conflict || portTaken} form="forward-form">
              保存
            </Button>
            <DrawerClose render={<Button type="button" variant="outline" />}>取消</DrawerClose>
          </DrawerFooter>
        </DrawerContent>
      </Drawer>
    </div>
  )
}

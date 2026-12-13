import { LineStatus } from "@/components/line-status"
import { ExitPicker } from "@/components/exit-picker"
import * as React from "react"
import { Link, useSearchParams } from "react-router-dom"
import { PencilIcon, PlusIcon, PowerIcon, SearchIcon, Trash2Icon } from "lucide-react"
import { toast } from "sonner"

import { NodeFlag } from "@/components/node-flag"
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
import { endpoint, ingress, newId, useNetwork, type ForwardRule } from "@/lib/network"

const selectClass =
  "h-9 rounded-lg border border-input bg-background px-3 text-sm text-foreground outline-none focus-visible:ring-2 focus-visible:ring-ring/50 disabled:opacity-50"

export function ForwardsPage() {
  const { lines, exits, rules, saveRule, deleteRule, enable, revision, busy } = useNetwork()
  const [params, setParams] = useSearchParams()
  const isMobile = useIsMobile()
  const lineFilter = params.get("line") ?? ""
  const exitFilter = params.get("exit") ?? ""
  const tcpExits = exits.filter((x) => x.protocol === "TCP")
  const groups = Array.from(new Set(tcpExits.map((x) => x.compatGroup)))
  const defaultGroup =
    tcpExits.find((x) => x.id === exitFilter)?.compatGroup ?? (groups.length === 1 ? groups[0] : "")
  const [status, setStatus] = React.useState("")
  const [search, setSearch] = React.useState("")
  const [editing, setEditing] = React.useState<ForwardRule | null>(null)
  const [open, setOpen] = React.useState(() => params.get("new") === "1")
  const [lineId, setLineId] = React.useState(() => params.get("line") ?? "")
  const [exitId, setExitId] = React.useState(() => params.get("exit") ?? "")
  const [rev, setRev] = React.useState(revision)
  const [group, setGroup] = React.useState(defaultGroup)
  const groupExits = tcpExits.filter((x) => x.compatGroup === group)
  const selected = groupExits.find((x) => x.id === exitId)
  const [port, setPort] = React.useState("")
  const selectedLine = lines.find((line) => line.id === lineId)
  const fixedPort = selectedLine?.listenPort
  const conflict = fixedPort && rules.find((r) => r.lineId === lineId && r.id !== editing?.id)
  const [remark, setRemark] = React.useState("")
  const [error, setError] = React.useState("")

  let placeholder = "请选择落地节点"
  let hint = "同组的 TCP 落地可用于多条转发。"
  if (!groups.length) {
    placeholder = "暂无 TCP 落地"
    hint = "转发仅支持 TCP，请先添加 TCP 落地。"
  } else if (!group) {
    placeholder = "请先选择兼容分组"
    hint = "选择分组后，将显示同组的 TCP 落地。"
  } else if (!groupExits.length) {
    placeholder = "本组暂无 TCP 落地"
    hint = "分组已变更，请重新打开表单。"
  }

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
    setGroup(rule?.compatGroup ?? defaultGroup)
    setEditing(rule ?? null)
    setLineId(rule?.lineId ?? lineFilter)
    setExitId(rule?.exitId ?? exitFilter)
    setPort(rule ? String(rule.port) : "")
    setRemark(rule?.remark ?? "")
    setError("")
    setOpen(true)
  }

  async function save(event: React.FormEvent<HTMLFormElement>) {
    event.preventDefault()
    const numericPort = fixedPort ?? Number(port)
    if (!lines.some((item) => item.id === lineId) || !selected) {
      setError("请选择有效的入口线路和同组的 TCP 落地")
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
        editing.port !== numericPort &&
        !confirm("修改端口将断开此规则的全部连接，继续吗？")
      )
        return
      await saveRule(
        {
          id: editing?.id ?? newId(),
          lineId,
          exitId,
          port: numericPort,
          enabled: editing?.enabled ?? true,
          remark: remark.trim(),
          compatGroup: group,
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

  const visible = rules.filter((rule) => {
    const line = lines.find((item) => item.id === rule.lineId)
    const exit = exits.find((item) => item.id === rule.exitId)
    const term = search.trim().toLowerCase()
    return (
      (!lineFilter || rule.lineId === lineFilter) &&
      (!exitFilter || rule.exitId === exitFilter) &&
      (!status || (status === "enabled") === rule.enabled) &&
      (!term ||
        [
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
      <div className="flex flex-wrap items-center gap-1 @4xl/main:justify-end">
        <ExitPicker rule={rule} />
        <Button
          variant="ghost"
          size="icon"
          title={rule.enabled ? "停用" : "启用"}
          aria-label={rule.enabled ? "停用" : "启用"}
          onClick={() => changeRule(rule)}
        >
          <PowerIcon />
        </Button>
        <Button
          variant="ghost"
          size="icon"
          title="编辑"
          aria-label="编辑"
          onClick={() => openForm(rule)}
        >
          <PencilIcon />
        </Button>
        <Button
          variant="ghost"
          size="icon"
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

  function ruleStatus(rule: ForwardRule) {
    return <LineStatus rule={rule} />
  }

  return (
    <div className="flex min-w-0 flex-col gap-5 p-3 @xl/main:p-5 @4xl/main:p-6">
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
              placeholder="搜索线路、节点、地址或端口"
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
          <>
            <div className="hidden border-t @4xl/main:block">
              <Table>
                <TableHeader className="[&_th]:text-xs [&_th]:text-muted-foreground">
                  <TableRow className="bg-muted/40">
                    <TableHead className="pl-4">入口线路 / 监听</TableHead>
                    <TableHead>落地节点 / 目标地址</TableHead>
                    <TableHead>协议</TableHead>
                    <TableHead>状态</TableHead>
                    <TableHead>备注</TableHead>
                    <TableHead className="pr-4 text-right">操作</TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {visible.map((rule) => {
                    const line = lines.find((item) => item.id === rule.lineId)
                    const exit = exits.find((item) => item.id === rule.exitId)
                    return (
                      <TableRow key={rule.id}>
                        <TableCell className="py-4 pl-4">
                          <div className="font-medium">{line?.name ?? "线路已不存在"}</div>
                          <div className="mt-1 font-mono text-xs text-muted-foreground">
                            {line ? ingress(line, rule.port) : "—"}
                            {line?.listenPort && <div>监听 {endpoint(line.host, rule.port)}</div>}
                          </div>
                        </TableCell>
                        <TableCell>
                          <div className="flex items-center gap-2">
                            {exit && <NodeFlag region={exit.region} className="size-5" />}
                            <span className="font-medium">{exit?.name ?? "节点已不存在"}</span>
                          </div>
                          <div className="mt-1 font-mono text-xs text-muted-foreground">
                            {exit ? endpoint(exit.host, exit.port) : "—"}
                          </div>
                        </TableCell>
                        <TableCell>{exit?.protocol ?? "—"}</TableCell>
                        <TableCell>{ruleStatus(rule)}</TableCell>
                        <TableCell
                          className="max-w-28 truncate text-muted-foreground"
                          title={rule.remark}
                        >
                          {rule.remark || "—"}
                        </TableCell>
                        <TableCell className="pr-4">{ruleActions(rule)}</TableCell>
                      </TableRow>
                    )
                  })}
                </TableBody>
              </Table>
            </div>
            <div className="border-t @4xl/main:hidden">
              {visible.map((rule) => {
                const line = lines.find((item) => item.id === rule.lineId)
                const exit = exits.find((item) => item.id === rule.exitId)
                return (
                  <div key={rule.id} className="space-y-3 border-b p-4 last:border-0">
                    <div className="flex items-start justify-between gap-3">
                      <div className="min-w-0">
                        <div className="truncate text-sm font-medium">
                          {line?.name ?? "线路已不存在"}
                        </div>
                        <div className="mt-1 break-all font-mono text-xs text-muted-foreground">
                          {line ? ingress(line, rule.port) : "—"}
                          {line?.listenPort && <div>监听 {endpoint(line.host, rule.port)}</div>}
                        </div>
                      </div>
                      {ruleStatus(rule)}
                    </div>
                    <div className="flex items-center gap-2 text-sm">
                      {exit && <NodeFlag region={exit.region} className="size-5 shrink-0" />}
                      <span className="font-medium">{exit?.name ?? "节点已不存在"}</span>
                      <span className="text-xs text-muted-foreground">{exit?.protocol}</span>
                    </div>
                    <div className="break-all font-mono text-xs text-muted-foreground">
                      {exit ? endpoint(exit.host, exit.port) : "—"}
                    </div>
                    {rule.remark && (
                      <div className="break-words text-xs text-muted-foreground">{rule.remark}</div>
                    )}
                    {ruleActions(rule)}
                  </div>
                )
              })}
            </div>
          </>
        )}
      </section>
      <Drawer open={open} onOpenChange={closeDrawer} swipeDirection={isMobile ? "down" : "right"}>
        <DrawerContent>
          <DrawerHeader>
            <DrawerTitle>{editing ? "编辑转发" : "新增转发"}</DrawerTitle>
            <DrawerDescription>选择入口线路和落地，固定映射将沿用线路的监听端口。</DrawerDescription>
          </DrawerHeader>
          <form
            id="forward-form"
            onSubmit={save}
            className="flex flex-1 flex-col gap-5 overflow-y-auto p-4"
          >
            <div className="flex flex-col gap-2">
              <Label htmlFor="forward-line">入口线路</Label>
              <select
                id="forward-line"
                className={selectClass}
                disabled={editing?.enabled}
                value={lineId}
                onChange={(e) => {
                  setLineId(e.target.value)
                  setError("")
                }}
                required
              >
                <option value="">请选择入口线路</option>
                {lines.map((line) => (
                  <option key={line.id} value={line.id}>
                    {line.name} · {ingress(line)}
                  </option>
                ))}
              </select>
            </div>
            <div className="flex flex-col gap-2">
              <Label htmlFor="forward-port">监听端口</Label>
              <Input
                id="forward-port"
                type="number"
                min="1"
                max="65535"
                required
                readOnly={!!fixedPort}
                value={fixedPort ?? port}
                onChange={(e) => setPort(e.target.value)}
                placeholder="例如 10001"
              />
              {selectedLine && fixedPort && (
                <p className="break-all text-xs leading-5 text-muted-foreground">
                  入口 {ingress(selectedLine)} → 监听 {endpoint(selectedLine.host, fixedPort)}
                </p>
              )}
              {conflict && (
                <p className="text-sm text-destructive">
                  此入口已有转发，请在原规则上切换落地。
                </p>
              )}
            </div>
            <div className="flex flex-col gap-2">
              <Label htmlFor="forward-group">兼容分组</Label>
              <select
                id="forward-group"
                className={selectClass}
                required
                value={group}
                disabled={editing?.enabled}
                onChange={(e) => {
                  setGroup(e.target.value)
                  setExitId("")
                }}
              >
                <option value="">{groups.length ? "请选择分组" : "暂无 TCP 分组"}</option>
                {groups.map((g) => (
                  <option key={g}>{g}</option>
                ))}
              </select>
              <Label htmlFor="forward-exit">落地节点</Label>
              <select
                id="forward-exit"
                className={selectClass}
                value={selected?.id ?? ""}
                disabled={!group}
                aria-describedby="forward-exit-hint"
                onChange={(e) => setExitId(e.target.value)}
                required
              >
                <option value="">{placeholder}</option>
                {groupExits.map((exit) => (
                  <option key={exit.id} value={exit.id}>
                    {exit.name} · {endpoint(exit.host, exit.port)} · TCP
                  </option>
                ))}
              </select>
              <p
                id="forward-exit-hint"
                role="status"
                className="break-words text-xs leading-5 text-muted-foreground"
              >
                {hint}
                {!groups.length && (
                  <Link to="/exits" className="ml-1 underline underline-offset-2">
                    查看落地管理
                  </Link>
                )}
              </p>
            </div>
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
            <Button type="submit" disabled={busy || !selected || !!conflict} form="forward-form">
              保存
            </Button>
            <DrawerClose render={<Button type="button" variant="outline" />}>取消</DrawerClose>
          </DrawerFooter>
        </DrawerContent>
      </Drawer>
    </div>
  )
}

import { useState, type FormEvent } from "react"
import { CheckIcon, SearchIcon } from "lucide-react"
import { toast } from "sonner"
import { latency, latencyText, useSampleTime } from "@/lib/latency"
import { eligible, endpoint, ingress, lineAt, mappings, localPortConflict, newId, localAgentHint, pendingLocal, proxyProtocolLabel, selectable, useNetwork, type ForwardRule, type Line } from "@/lib/network"
import { LineStatus } from "./line-status"
import { NodeFlag } from "./node-flag"
import { Button } from "./ui/button"
import { Input } from "./ui/input"
import { Label } from "./ui/label"
import { Sheet, SheetContent, SheetDescription, SheetHeader, SheetTitle } from "./ui/sheet"

export function LineRules({ line, onClose }: { line: Line; onClose: () => void }) {
  const { rules, exits, busy } = useNetwork()
  const [selected, setSelected] = useState("")
  const choices = rules.filter((r) => r.lineId === line.id).sort((a, b) => a.port - b.port)
  const entries = mappings(line)
  const idle = entries.filter((m) => !choices.some((r) => r.port === m.listenPort))
  const selectedPort = selected.startsWith("new:") ? Number(selected.slice(4)) : 0
  const adding = idle.find((m) => m.listenPort === selectedPort) ?? (!choices.length ? idle[0] : undefined)
  const rule = selectedPort ? choices.find((r) => r.port === selectedPort) :
    selected ? choices.find((r) => r.id === selected) : choices[0]

  return (
    <Sheet open onOpenChange={(open) => { if (!open) onClose() }}>
      <SheetContent className="gap-0 data-[side=right]:w-full data-[side=right]:sm:max-w-md">
        <SheetHeader className="shrink-0 border-b pr-11">
          <SheetTitle className="break-all">{line.name} · 线路规则</SheetTitle>
          <SheetDescription className="break-all">{line.id} · {entries.length > 1 ? entries.length + " 组映射 · 共用 1 个 Agent" : ingress(line)}</SheetDescription>
        </SheetHeader>
        <div className="min-h-0 flex-1 overflow-y-auto">
          {choices.length > 0 || entries.length > 0 ? (
            <>
              <div className="grid gap-1 p-3">
                {choices.map((r) => {
                  const exit = exits.find((x) => x.id === r.exitId)
                  return (
                    <button
                      key={r.id}
                      type="button"
                      aria-pressed={r.id === rule?.id}
                      className="flex cursor-pointer items-center justify-between gap-2 rounded-lg border border-transparent px-3 py-2 text-left hover:bg-muted aria-pressed:border-border aria-pressed:bg-muted/60"
                      disabled={busy}
                      onClick={() => setSelected(r.id)}
                    >
                      <span className="min-w-0">
                        <span className="block truncate font-medium">{ingress(line, r.port)} → {exit?.name ?? r.exitId}</span>
                        <span className="block truncate text-xs text-muted-foreground">
                          监听 :{r.port} · {proxyProtocolLabel(lineAt(line, r.port).type)} · {exit && endpoint(exit.host, exit.port)}{r.remark && " · " + r.remark}
                        </span>
                      </span>
                      <span className="max-w-[40%] break-all text-right"><LineStatus rule={r} /></span>
                    </button>
                  )
                })}
                {idle.map((m) => (
                  <button key={m.listenPort} type="button" disabled={busy}
                    aria-pressed={adding?.listenPort === m.listenPort}
                    className="flex cursor-pointer items-center justify-between gap-2 rounded-lg border border-dashed px-3 py-2 text-left hover:bg-muted aria-pressed:bg-muted/60"
                    onClick={() => setSelected("new:" + m.listenPort)}>
                    <span className="min-w-0">
                      <span className="block truncate font-medium">{ingress(line, m.listenPort)}</span>
                      <span className="text-xs text-muted-foreground">监听 :{m.listenPort} · {proxyProtocolLabel(m.type)}</span>
                    </span>
                    <span className="shrink-0 text-xs">配置转发</span>
                  </button>
                ))}
              </div>
              {adding ? <FirstRule key={adding.listenPort} line={{ ...line, ...adding }}
                onCreated={() => setSelected("new:" + adding.listenPort)} /> : rule ? (
                <LineDestinations line={line} rule={rule} key={rule.id} />
              ) : (
                <p role="status" className="p-4 text-muted-foreground">原规则已移除，请重新选择。</p>
              )}
            </>
          ) : (
            <FirstRule line={line} />
          )}
        </div>
      </SheetContent>
    </Sheet>
  )
}

function LineDestinations({ line, rule }: { line: Line; rule: ForwardRule }) {
  const { exits, switchExit, revision, busy, lineStates, storageError } = useNetwork()
  const [query, setQuery] = useState("")
  const matrix = useSampleTime()
  const applied = lineStates.find((s) => s.lineId === line.id)?.appliedListeners?.find((r) => r.ruleId === rule.id)
  const protocol = proxyProtocolLabel(lineAt(line,rule.port).type)
  const matches = exits.filter((x) => eligible(rule, x, line))
  const pending = exits.some((x) => pendingLocal(lineAt(line, rule.port), x, rule.compatGroup))
  const currentAllowed = matches.some((x) => x.id === rule.exitId)
  const term = query.trim().toLowerCase()
  const shown = matches.filter((x) =>
    [x.name, x.id, x.region, x.provider, endpoint(x.host, x.port)].some((s) => s.toLowerCase().includes(term)),
  )
  return (
    <section className="border-t p-4">
      <div className="mb-1 flex items-center justify-between gap-2">
        <h3 className="font-medium">切换落地</h3>
        <span className="truncate text-xs text-muted-foreground">{protocol || "类型待补录"} · TCP · {rule.compatGroup} · {matches.length} 个</span>
      </div>
      <p className="text-xs leading-5 text-muted-foreground">
        {rule.enabled ? "切到不同地址或端口时，本规则已有连接会断开。" : "该规则已停用，切换不会启用监听。"}
      </p>
      {applied && (applied.exitId !== rule.exitId || applied.endpointRev !== exits.find((x) => x.id === rule.exitId)?.endpointRev) && (
        <p className="mt-1 break-all text-xs text-muted-foreground">
          上次确认：{endpoint(applied.host, applied.targetPort)}
        </p>
      )}
      <div className="relative my-3">
        <SearchIcon className="pointer-events-none absolute top-2 left-2.5 size-4 text-muted-foreground" />
        <Input type="search" className="pl-8" aria-label="筛选同组落地" placeholder="搜索同组落地、地区或地址" value={query} onChange={(e) => setQuery(e.target.value)} />
      </div>
      <div className="divide-y">
        {shown.map((exit) => {
          const current = rule.exitId === exit.id
          const delay = latencyText(latency(line, exit, matrix))
          return (
            <div className="flex items-center gap-2 py-2.5" key={exit.id}>
              <NodeFlag className="size-5 shrink-0" region={exit.region} />
              <div className="min-w-0 flex-1">
                <div className="truncate font-medium" title={exit.name}>{exit.name}</div>
                <div className="truncate text-xs text-muted-foreground" title={endpoint(exit.host, exit.port)}>{endpoint(exit.host, exit.port)}</div>
              </div>
              <span className="max-w-24 truncate text-xs tabular-nums text-muted-foreground" title={delay}>{delay}</span>
              {current ? (
                <span className="flex min-w-14 items-center justify-center gap-1 text-xs font-medium"><CheckIcon className="size-3.5" />已选</span>
              ) : (
                <Button variant="outline" size="sm" aria-label={"切换到" + exit.name} disabled={busy || !!storageError}
                  onClick={async () => {
                    try {
                      await switchExit(rule, exit, revision)
                      setQuery("")
                    } catch (err) {
                      toast.error(err instanceof Error ? err.message : "切换失败")
                    }
                  }}
                >切换</Button>
              )}
            </div>
          )
        })}
      </div>
      {pending && <p className="pt-3 text-xs text-muted-foreground">{localAgentHint}</p>}
      {!shown.length && (!pending || term) && (
        <p className="py-3 text-center text-xs text-muted-foreground">
          {!protocol ? "请先编辑本线路，补录线路类型。" : term ? "没有匹配的落地" : "本组暂无同协议 TCP 落地，请核对落地的线路类型。"}
        </p>
      )}
      {currentAllowed && matches.length === 1 && <p className="pt-3 text-xs text-muted-foreground">本组暂无其他同协议 TCP 落地。</p>}
    </section>
  )
}

// 尚无规则时也留在本线路。首条规则的分组来自所选 TCP 落地，而非随意填写。
function FirstRule({ line, onCreated }: { line: Line; onCreated?: () => void }) {
  const { exits, busy, revision, saveRule, storageError } = useNetwork()
  const [rev] = useState(revision)
  const [port, setPort] = useState("")
  const [exitId, setExitId] = useState("")
  const [error, setError] = useState("")
  const protocol = proxyProtocolLabel(line.type)
  const nodes = exits.filter((x) => selectable(line, x))
  const pending = exits.some((x) => pendingLocal(line, x))
  const exit = nodes.find((x) => x.id === exitId)
  const portTaken = localPortConflict(exits, line.id, line.listenPort || Number(port))
  async function create(event: FormEvent) {
    event.preventDefault()
    if (!exit || busy || portTaken) return
    try {
      await saveRule({
        id: newId(), lineId: line.id, port: line.listenPort || Number(port), exitId: exit.id,
        enabled: true, compatGroup: exit.compatGroup, remark: "",
      }, rev, false)
      onCreated?.()
    } catch (e) {
      setError(e instanceof Error ? e.message : "创建失败")
    }
  }
  return (
    <form className="grid gap-3 p-4" onSubmit={create}>
      <h3 className="font-medium">{line.listenPort ? "配置转发 · " + protocol : "新增首条转发"}</h3>
      <Label htmlFor="first-listener">监听端口</Label>
      <Input id="first-listener" required type="number" min={1} max={65535} readOnly={!!line.listenPort}
        value={line.listenPort || port} onChange={(e) => setPort(e.target.value)} />
      {portTaken && <p role="alert" className="text-destructive">监听端口已被本机落地占用，请更换端口。</p>}
      <Label htmlFor="first-target">落地节点</Label>
      <select id="first-target" required value={exit?.id ?? ""} onChange={(e) => setExitId(e.target.value)}
        className="h-9 min-w-0 max-w-full rounded-lg border border-input bg-background px-2">
        <option value="">{nodes.length ? "请选择 " + protocol + " 落地" : protocol ? "暂无同协议 TCP 落地" : "请先编辑线路，补录线路类型"}</option>
        {nodes.map((x) => <option key={x.id} value={x.id}>{x.name} · {endpoint(x.host, x.port)} · {x.compatGroup}</option>)}
      </select>
      {pending && <p className="text-xs text-muted-foreground">{localAgentHint}</p>}
      {error && <p role="alert" className="text-destructive">{error}</p>}
      <Button type="submit" disabled={busy || !exit || portTaken || !!storageError}>保存并启用</Button>
    </form>
  )
}

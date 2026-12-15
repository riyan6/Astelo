import { useState, type FormEvent } from "react"
import { CheckIcon, SearchIcon } from "lucide-react"
import { toast } from "sonner"
import { latency, latencyText, useSampleTime } from "@/lib/latency"
import { ProfileChoices } from "./profile-choices"
import { activeTarget, targets, ruleTargets, selectionError, differentKeys } from "@/lib/profile-targets"
import { endpoint, ingress, mappings, localPortConflict, newId, proxyProtocolLabel, useNetwork, type ForwardRule, type Line } from "@/lib/network"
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
                  const exit = activeTarget(r, exits) ?? exits.find((x) => x.id === r.exitId)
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
                        <span className="block truncate font-medium">{r.name} → {exit?.name ?? r.exitId}</span>
                        <span className="block truncate text-xs text-muted-foreground">
                          {ingress(line, r.port)} · 监听 :{r.port} · {exit && endpoint(exit.host, exit.port)}{r.remark && " · " + r.remark}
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
                      <span className="text-xs text-muted-foreground">监听 :{m.listenPort}</span>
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
  const matches = ruleTargets(rule, line, targets(exits))
  const protocol = proxyProtocolLabel(matches[0]?.profileType)
  const currentAllowed = matches.some((x) => x.profileId === rule.profileId)
  const term = query.trim().toLowerCase()
  const shown = matches.filter((x) =>
    [x.name, x.profileName, x.id, x.region, x.provider, endpoint(x.host, x.port)].some((s) => s.toLowerCase().includes(term)),
  )
  return (
    <section className="border-t p-4">
      <div className="mb-1 flex items-center justify-between gap-2">
        <h3 className="font-medium">切换落地</h3>
        <span className="truncate text-xs text-muted-foreground">{protocol || "未选择协议"} · TCP · {matches.length} 个</span>
      </div>
      <p className="text-xs leading-5 text-muted-foreground">
        {rule.enabled ? "切到不同地址或端口时，本规则已有连接会断开。" : "该规则已停用，切换不会启用监听。"}
      </p>
      {applied && (applied.exitId !== rule.exitId || (rule.profileId && applied.exitUid !== rule.profileId)) && (
        <p className="mt-1 break-all text-xs text-muted-foreground">
          上次确认：{endpoint(applied.host, applied.targetPort)}
        </p>
      )}
      {differentKeys(matches) && <p className="text-xs text-amber-600">公钥不同，原客户端配置可能连不上</p>}
      <div className="relative my-3">
        <SearchIcon className="pointer-events-none absolute top-2 left-2.5 size-4 text-muted-foreground" />
        <Input type="search" className="pl-8" aria-label="筛选候选落地" placeholder="搜索候选落地、地区或地址" value={query} onChange={(e) => setQuery(e.target.value)} />
      </div>
      <div className="divide-y">
        {shown.map((exit) => {
          const current = rule.profileId === exit.profileId
          const delay = latencyText(latency(line, exit, matrix))
          return (
            <div className="flex items-center gap-2 py-2.5" key={exit.profileId}>
              <NodeFlag className="size-5 shrink-0" region={exit.region} />
              <div className="min-w-0 flex-1">
                <div className="truncate font-medium" title={exit.name}>{exit.name} · {exit.profileName}</div>
                <div className="truncate text-xs text-muted-foreground" title={endpoint(exit.host, exit.port)}>{endpoint(exit.host, exit.port)}</div>
              </div>
              <span className="max-w-24 truncate text-xs tabular-nums text-muted-foreground" title={delay}>{delay}</span>
              {current ? (
                <span className="flex min-w-14 items-center justify-center gap-1 text-xs font-medium"><CheckIcon className="size-3.5" />已选</span>
              ) : (
                <Button variant="outline" size="sm" aria-label={"切换到" + exit.name + " " + exit.profileName} disabled={busy || !!storageError}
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
      {!shown.length && (
        <p className="py-3 text-center text-xs text-muted-foreground">
          {term ? "没有匹配的落地" : "请先在转发管理中选择落地协议。"}
        </p>
      )}
      {currentAllowed && matches.length === 1 && <p className="pt-3 text-xs text-muted-foreground">本规则仅选择了一条落地协议。</p>}
    </section>
  )
}

// 在本线路新增首条规则时，也使用相同的候选校验。
function FirstRule({ line, onCreated }: { line: Line; onCreated?: () => void }) {
  const { exits, busy, revision, saveRule, storageError } = useNetwork()
  const [rev] = useState(revision)
  const [port, setPort] = useState("")
  const [name, setName] = useState("")
  const [ids, setIds] = useState<string[]>([])
  const [error, setError] = useState("")
  const options = targets(exits)
  const portTaken = localPortConflict(exits, line.id, line.listenPort || Number(port))
  const issue = selectionError(line, ids, options) || portTaken
  const exit = options.find(x => x.profileId === ids[0])
  async function create(event: FormEvent) {
    event.preventDefault()
    if (!exit || busy || issue) return
    if (!name.trim()) return setError("请输入转发名称")
    try {
      await saveRule({
        id: newId(), name: name.trim(), lineId: line.id, port: line.listenPort || Number(port), exitId: exit.id,
        enabled: true, profileId: exit.profileId, profileIds: ids, remark: "",
      }, rev, false)
      onCreated?.()
    } catch (e) {
      setError(e instanceof Error ? e.message : "创建失败")
    }
  }
  return (
    <form className="grid gap-3 p-4" onSubmit={create}>
      <h3 className="font-medium">新增首条转发</h3>
      <Label htmlFor="first-rule-name">转发名称</Label>
      <Input id="first-rule-name" required maxLength={100} value={name} placeholder="例如 香港日常"
        onChange={(e) => { setName(e.target.value); setError("") }} />
      <Label htmlFor="first-listener">监听端口</Label>
      <Input id="first-listener" required type="number" min={1} max={65535} readOnly={!!line.listenPort}
        value={line.listenPort || port} onChange={(e) => setPort(e.target.value)} />
      {portTaken && <p role="alert" className="text-destructive">监听端口与本机落地冲突</p>}
      <ProfileChoices line={line} options={options} ids={ids} onChange={next => {setIds(next);setError("")}} />
      {error && <p role="alert" className="text-destructive">{error}</p>}
      <Button type="submit" disabled={busy || !exit || !!storageError || !!issue}>保存并启用</Button>
    </form>
  )
}

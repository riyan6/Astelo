import { useState } from "react"
import { ArrowLeftRightIcon, RefreshCwIcon, ArrowDownNarrowWideIcon } from "lucide-react"
import { toast } from "sonner"
import {
  eligible,
  endpoint,
  ingress,
  lineAt,
  localAgentHint,
  pendingLocal,
  proxyProtocolLabel,
  useNetwork,
  type ForwardRule,
} from "@/lib/network"
import { latency, latencyText, refreshSamples, useSampleTime } from "@/lib/latency"
import { NodeFlag } from "./node-flag"
import { Button } from "./ui/button"
import { Input } from "./ui/input"
import {
  Sheet,
  SheetContent,
  SheetDescription,
  SheetHeader,
  SheetTitle,
  SheetTrigger,
} from "./ui/sheet"

export function ExitPicker({ rule, onSwitched }: { rule: ForwardRule; onSwitched?: () => void }) {
  const { lines, exits, switchExit, revision, busy, lineStates } = useNetwork()
  const line = lineAt(lines.find((item) => item.id === rule.lineId)!, rule.port)
  const protocol = proxyProtocolLabel(line.type)
  const [rev, setRev] = useState(revision)
  const applied = lineStates
    .find((s) => s.lineId === rule.lineId)
    ?.appliedListeners?.find((r) => r.ruleId === rule.id)
  const [open, setOpen] = useState(false)
  const [search, setSearch] = useState("")
  const [sorted, setSorted] = useState(false)
  const time = useSampleTime()
  const pending = open && exits.some((x) => pendingLocal(line, x, rule.compatGroup))
  const matches = open
    ? exits
        .filter((x) => eligible(rule, x, line))
        .filter((exit) =>
          [exit.region, exit.name, exit.provider, endpoint(exit.host, exit.port)].some((v) =>
            v.toLowerCase().includes(search.trim().toLowerCase()),
          ),
        )
        .map((exit) => ({ exit, value: latency(line, exit, time) }))
    : []
  if (sorted)
    matches.sort(
      (a, b) =>
        (a.value?.stale ? Infinity : (a.value?.delayMs ?? Infinity)) -
          (b.value?.stale ? Infinity : (b.value?.delayMs ?? Infinity)) ||
        a.exit.id.localeCompare(b.exit.id),
    )
  const groups = sorted ? [""] : Array.from(new Set(matches.map(({ exit }) => exit.region)))
  return (
    <Sheet
      open={open}
      onOpenChange={(next) => {
        setOpen(next)
        if (next) {
          setSearch("")
          setRev(revision)
        }
      }}
    >
      <SheetTrigger
        aria-label={line.name + "端口" + rule.port + "切换落地"}
        render={<Button size="sm" variant="outline" />}
      >
        <ArrowLeftRightIcon />
        <span className="hidden @xs/main:inline">
          切换<span className="hidden @xl/main:inline">落地</span>
        </span>
      </SheetTrigger>
      <SheetContent className="data-[side=right]:w-full data-[side=right]:sm:max-w-md gap-0">
        <SheetHeader className="pr-10">
          <SheetTitle>切换落地</SheetTitle>
          <SheetDescription className="break-all">
            {line.name} · {ingress(line, rule.port)}
            {line.listenPort && (
              <span className="block">监听 {endpoint(line.host, rule.port)}</span>
            )}
          </SheetDescription>
        </SheetHeader>
        <div className="px-4 pb-3 border-b">
          {rule.enabled && (
            <p className="mb-3 text-xs text-muted-foreground">
              切到不同地址或端口时，本规则的现有连接会断开。
            </p>
          )}
          <Input
            type="search"
            placeholder="搜索地区、节点、服务商或地址"
            aria-label="搜索落地"
            value={search}
            onChange={(e) => setSearch(e.target.value)}
          />
          <div className="flex items-center mt-3 gap-1">
            <span className="text-xs text-muted-foreground mr-auto">
              {protocol || "类型待补齐"} · {rule.compatGroup}
            </span>
            <Button
              size="sm"
              variant={sorted ? "secondary" : "ghost"}
              aria-pressed={sorted}
              onClick={() => setSorted(!sorted)}
            >
              <ArrowDownNarrowWideIcon />
              按延迟
            </Button>
            <Button size="sm" variant="ghost" onClick={refreshSamples}>
              <RefreshCwIcon />
              刷新
            </Button>
          </div>
        </div>
        <div className="min-h-0 overflow-y-auto p-2">
          {pending && <p className="p-2 text-xs text-muted-foreground">{localAgentHint}</p>}
          {!matches.length && (!pending || search.trim()) && (
            <p className="text-center p-6 text-muted-foreground">
              {!protocol
                ? "请在线路管理中补齐此入口的线路类型"
                : search.trim()
                  ? "没有匹配的节点"
                  : "没有同类型、同兼容组的 TCP 落地"}
            </p>
          )}
          {groups.map((region) => (
            <section key={region}>
              {region && (
                <h3 className="flex gap-2 items-center text-xs text-muted-foreground px-2 py-2">
                  <NodeFlag className="size-4" region={region} />
                  {region}
                </h3>
              )}
              {matches
                .filter(({ exit }) => !region || exit.region === region)
                .map(({ exit, value }) => {
                  const current = rule.exitId === exit.id
                  return (
                    <button
                      key={exit.id}
                      disabled={current || busy}
                      className="flex w-full items-center gap-2 text-left p-2 rounded-lg hover:bg-muted disabled:bg-muted enabled:cursor-pointer"
                      onClick={async () => {
                        try {
                          await switchExit(rule, exit, rev)
                          setOpen(false)
                          onSwitched?.()
                        } catch (err) {
                          toast.error(err instanceof Error ? err.message : "切换失败")
                        }
                      }}
                    >
                      {sorted && <NodeFlag region={exit.region} className="size-4 shrink-0" />}
                      <span className="min-w-0 mr-auto">
                        <span className="block truncate font-medium">{exit.name}</span>
                        <span className="block truncate text-xs text-muted-foreground">
                          {exit.provider} · {endpoint(exit.host, exit.port)}
                        </span>
                      </span>
                      {applied?.exitId === exit.id && <span className="text-xs">上次确认</span>}
                      {current && (
                        <span className="text-xs text-muted-foreground shrink-0">期望</span>
                      )}
                      <span className="text-xs tabular-nums shrink-0">
                        {exit.protocol === "TCP" ? latencyText(value) : "UDP · —"}
                      </span>
                    </button>
                  )
                })}
            </section>
          ))}
        </div>
      </SheetContent>
    </Sheet>
  )
}

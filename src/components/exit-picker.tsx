import { useState } from "react"
import { ArrowLeftRightIcon, RefreshCwIcon, ArrowDownNarrowWideIcon } from "lucide-react"
import { toast } from "sonner"
import {
  endpoint,
  ingress,
  proxyProtocolLabel,
  useNetwork,
  type ForwardRule,
} from "@/lib/network"
import { ruleTargets, targets, differentKeys } from "@/lib/profile-targets"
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
  const line = lines.find((item) => item.id === rule.lineId)!
  const [rev, setRev] = useState(revision)
  const applied = lineStates
    .find((s) => s.lineId === rule.lineId)
    ?.appliedListeners?.find((r) => r.ruleId === rule.id)
  const [open, setOpen] = useState(false)
  const [search, setSearch] = useState("")
  const [sorted, setSorted] = useState(false)
  const time = useSampleTime()
  const candidates = ruleTargets(rule, line, targets(exits))
  const protocol = proxyProtocolLabel(candidates[0]?.profileType)
  const matches = open
    ? candidates
        .filter((exit) =>
          [exit.region, exit.name, exit.profileName, exit.provider, endpoint(exit.host, exit.port)].some((v) =>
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
          {differentKeys(candidates) && <p className="mb-2 text-xs text-amber-600">公钥不同，原客户端配置可能连不上</p>}
          <Input
            type="search"
            placeholder="搜索地区、节点、服务商或地址"
            aria-label="搜索落地"
            value={search}
            onChange={(e) => setSearch(e.target.value)}
          />
          <div className="flex items-center mt-3 gap-1">
            <span className="text-xs text-muted-foreground mr-auto">
              {protocol || "未选择协议"} · {candidates.length} 个候选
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
          {!matches.length && (
            <p className="text-center p-6 text-muted-foreground">
              {search.trim()
                  ? "没有匹配的节点"
                  : "请先编辑转发并选择落地协议"}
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
                  const current = rule.profileId === exit.profileId
                  return (
                    <button
                      key={exit.profileId}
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
                        <span className="block truncate font-medium">{exit.name} · {exit.profileName}</span>
                        <span className="block truncate text-xs text-muted-foreground">
                          {exit.provider} · {endpoint(exit.host, exit.port)}
                        </span>
                      </span>
                      {applied?.exitUid === exit.profileId && <span className="text-xs">上次确认</span>}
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

import { useState } from "react"
import { RefreshCwIcon } from "lucide-react"
import {
  Bar,
  CartesianGrid,
  ComposedChart,
  Line,
  ResponsiveContainer,
  Tooltip,
  XAxis,
  YAxis,
} from "recharts"
import { Button } from "@/components/ui/button"
import { LoadingScreen } from "@/components/loading-screen"
import { NodeFlag } from "@/components/node-flag"
import { Sheet, SheetContent, SheetHeader, SheetTitle, SheetDescription } from "@/components/ui/sheet"
import { endpoint, useNetwork, type ExitNode, type Line as Entry } from "@/lib/network"
import { useTrend, latency, latencyText, refreshSamples, useSampleTime } from "@/lib/latency"

function clock(t: number) {
  return new Date(t).toTimeString().slice(0, 5)
}
function date(t: number) {
  const d = new Date(t)
  return d.getMonth() + 1 + "/" + d.getDate()
}
function Trend({
  line,
  exit,
  time,
}: {
  line: Entry
  exit: ExitNode
  time: ReturnType<typeof useSampleTime>
}) {
  const [hours, setHours] = useState(24)
  const result = useTrend(line, exit, hours, time)
  const stats = result?.data
  if (!stats)
    return (
      <>
        <SheetHeader className="pr-10">
          <SheetTitle className="break-all">
            {line.name} → {exit.name}
          </SheetTitle>
          <SheetDescription className="break-all">
            入口 Agent → 落地 · TCP · {endpoint(exit.host, exit.port)}
          </SheetDescription>
        </SheetHeader>
        {result?.error ? (
          <p role="alert" className="px-4 text-sm text-destructive">
            {result.error}
          </p>
        ) : (
          <LoadingScreen label="正在读取历史趋势" className="bg-transparent" />
        )}
      </>
    )
  return (
    <>
      <SheetHeader className="pr-10">
        <SheetTitle className="break-all">
          {line.name} → {exit.name}
        </SheetTitle>
        <SheetDescription className="break-all">
          入口 Agent → 落地 · TCP · {endpoint(exit.host, exit.port)}
        </SheetDescription>
      </SheetHeader>
      <div className="px-4 space-y-6">
        <div className="flex gap-1">
          {[1, 24, 168].map((h) => (
            <Button
              key={h}
              variant={hours === h ? "secondary" : "ghost"}
              aria-pressed={hours === h}
              size="sm"
              onClick={() => setHours(h)}
            >
              {h === 168 ? "7 天" : h + " 小时"}
            </Button>
          ))}
        </div>
        <dl className="grid grid-cols-3 gap-y-5 tabular-nums">
          {Object.entries({
            最新: latencyText(latency(line, exit, time)),
            平均: stats.summary.avgMs,
            抖动: stats.summary.jitterMs,
            最低: stats.summary.minMs,
            最高: stats.summary.maxMs,
            连接失败率:
              stats.summary.failurePct === null ? "—" : stats.summary.failurePct.toFixed(2) + "%",
          }).map(([label, v]) => (
            <div key={label}>
              <dt className="text-xs text-muted-foreground mb-1">{label}</dt>
              <dd className="font-medium">{typeof v === "number" ? latencyText(v) : (v ?? "—")}</dd>
            </div>
          ))}
        </dl>
        <div className="flex gap-4 text-xs">
          <span className="text-teal-700 dark:text-teal-400">● 平均延迟 (ms)</span>
          <span className="text-orange-700 dark:text-orange-400">● 连接失败率 (%)</span>
        </div>
        <div className="h-64 text-xs">
          {!stats.points.some((point) => point.delay !== null || point.failure !== null) ? (
            <p className="grid h-full place-items-center text-muted-foreground">该时段暂无测量数据</p>
          ) : (
            <ResponsiveContainer width="100%" height="100%">
              <ComposedChart data={stats.points} margin={{ top: 8, right: 4, bottom: 0, left: 0 }}>
                <CartesianGrid vertical={false} stroke="var(--border)" />
                <XAxis
                  dataKey="time"
                  minTickGap={25}
                  tickFormatter={hours === 168 ? date : clock}
                  tickLine={false}
                  axisLine={false}
                />
                <YAxis width={36} tickLine={false} axisLine={false} domain={["auto", "auto"]} />
                <YAxis
                  yAxisId="failure"
                  orientation="right"
                  width={32}
                  axisLine={false}
                  tickLine={false}
                  domain={[0, "auto"]}
                  allowDecimals={false}
                />
                <Tooltip
                  labelFormatter={(t) => date(+t) + " " + clock(+t)}
                  contentStyle={{
                    background: "var(--popover)",
                    border: "1px solid var(--border)",
                    borderRadius: 8,
                  }}
                  cursor={{ fill: "var(--muted)" }}
                />
                <Bar
                  dataKey="failure"
                  name="连接失败率"
                  unit="%"
                  yAxisId="failure"
                  fill="#d98b46"
                  fillOpacity={0.65}
                  isAnimationActive={false}
                />
                <Line
                  type="linear"
                  name="平均延迟"
                  unit=" ms"
                  dataKey="delay"
                  dot={false}
                  stroke="#209e90"
                  strokeWidth={2}
                  isAnimationActive={false}
                />
              </ComposedChart>
            </ResponsiveContainer>
          )}
        </div>
        <p className="text-xs text-muted-foreground leading-6">
          每分钟测量一次 TCP 连接，每 {stats.stepMinutes}{" "}
          分钟汇总一次。抖动取相邻成功样本的延迟差绝对值的平均值。连接失败率不代表网络丢包率。
        </p>
      </div>
    </>
  )
}

export default function LatencyPage() {
  const { lines, exits, lineStates } = useNetwork()
  const time = useSampleTime()
  const [lineFilter, setLineFilter] = useState("")
  const [refreshing, setRefreshing] = useState(false)
  const [selected, setSelected] = useState<{ lineId: string; exitId: string } | null>(null)
  const currentLine = lines.find((l) => l.id === selected?.lineId)
  const currentExit = exits.find((x) => x.id === selected?.exitId && x.protocol === "TCP" &&
    (!x.localLineId || (x.localLineId === currentLine?.id && x.localReady)))
  const source = lines.find((l) => l.id === lineFilter)
  const visibleLines = source ? [source] : lines
  // 转置矩阵时保留相同地区的落地相邻，查询仍按入口、落地、端点版本匹配。
  const regions = Array.from(new Set(exits.map((e) => e.region)))
  const targets = regions.flatMap((region) => exits.filter((x) => x.region === region))
  return (
    <div className="min-w-0 p-3 @xl/main:p-4">
      <section className="overflow-hidden rounded-xl border bg-card">
        <div className="flex flex-wrap items-center gap-3 p-4">
          <div className="mr-auto">
            <h2 className="text-base font-semibold">入口 Agent → 落地</h2>
            <p className="mt-1 text-xs text-muted-foreground">TCP 连接延迟 · 点击数值查看历史趋势</p>
          </div>
          <div className="flex w-full min-w-0 items-center gap-2 @2xl/main:w-auto">
            <select
              aria-label="筛选入口 Agent"
              className="h-8 min-w-0 flex-1 rounded-lg border border-input bg-background px-2 text-sm @2xl/main:w-48"
              value={source?.id ?? ""}
              onChange={(e) => setLineFilter(e.target.value)}
            >
              <option value="">全部入口</option>
              {lines.map((line) => (
                <option key={line.id} value={line.id}>{line.name} · {line.agent}</option>
              ))}
            </select>
            <Button
              size="sm"
              variant="outline"
              disabled={refreshing || !lines.length || !exits.some((x) => x.protocol === "TCP" && (!x.localLineId || x.localReady))}
              onClick={async () => {
                setRefreshing(true)
                try {
                  await refreshSamples()
                } finally {
                  setRefreshing(false)
                }
              }}
            >
              <RefreshCwIcon className={refreshing ? "animate-spin" : ""} />
              {refreshing ? "测量中" : "刷新全部"}
            </Button>
          </div>
        </div>
        {!lines.length || !exits.length ? (
          <p className="border-y p-10 text-center text-muted-foreground">请先添加入口线路和落地节点</p>
        ) : (
          <div className="max-h-[72dvh] overflow-auto border-y">
            <table aria-label="入口 Agent 到落地的 TCP 延迟" className="w-full border-separate border-spacing-0 text-left text-sm">
              <thead className="sticky top-0 z-10 text-xs text-muted-foreground">
                <tr>
                  <th scope="col" className="sticky left-0 z-10 border-r border-b bg-card px-3 py-3 font-medium whitespace-nowrap">
                    入口 Agent → 落地
                  </th>
                  {targets.map((exit) => (
                    <th
                      key={exit.id}
                      scope="col"
                      className="min-w-28 border-b bg-card px-2 py-3 text-center font-medium"
                      title={exit.name + " · " + endpoint(exit.host, exit.port)}
                    >
                      <div className="flex items-center justify-center gap-1.5 text-foreground">
                        <NodeFlag className="size-4 shrink-0" region={exit.region} />
                        <span className="max-w-32 truncate">{exit.name}</span>
                      </div>
                    </th>
                  ))}
                </tr>
              </thead>
              <tbody>
                {visibleLines.map((line) => {
                  const state = lineStates.find((s) => s.lineId === line.id)
                  return (
                    <tr key={line.id} className="not-last:[&>*]:border-b">
                      <th
                        scope="row"
                        className="sticky left-0 border-r bg-card px-3 py-2 font-medium"
                        title={line.name + " · " + line.host}
                      >
                        <div className="flex items-center gap-1.5">
                          <NodeFlag className="size-4 shrink-0" region={line.region} />
                          <span className="max-w-24 truncate @xl/main:max-w-44">{line.name}</span>
                        </div>
                      </th>
                      {targets.map((exit) => {
                        const value = latency(line, exit, time)
                        const active =
                          line.agent === "在线" && state?.runtime === "ready" &&
                          state.appliedListeners?.some(
                            (r) => r.exitId === exit.id && r.host === exit.host && r.targetPort === exit.port,
                          )
                        const label = latencyText(value)
                        return (
                          <td key={exit.id} className="p-1 text-center text-xs tabular-nums">
                            {exit.protocol === "UDP" ? (
                              <span className="text-muted-foreground" title="不测量 UDP 端口">UDP · —</span>
                            ) : exit.localLineId && exit.localLineId !== line.id ? (
                              <span className="text-muted-foreground" title="仅所属入口测量本机落地">—</span>
                            ) : exit.localLineId && !exit.localReady ? (
                              <span className="text-muted-foreground">等待 Agent</span>
                            ) : (
                              <button
                                aria-label={line.name + " 到 " + exit.name + " " + label}
                                title={line.name + " → " + exit.name + " · " + label}
                                onClick={() => setSelected({ lineId: line.id, exitId: exit.id })}
                                className={
                                  "min-h-9 w-full cursor-pointer rounded-md px-1 py-1 hover:ring-1 hover:ring-ring " +
                                  (!value || value.stale || value.status === "unknown"
                                    ? "bg-muted text-muted-foreground"
                                    : value.delayMs === null
                                      ? "bg-red-500/10 text-red-600 dark:text-red-400"
                                      : value.delayMs < 45
                                        ? "bg-teal-500/10 text-teal-800 dark:text-teal-300"
                                        : value.delayMs < 100
                                          ? "bg-muted text-foreground"
                                          : "bg-amber-500/10 text-amber-800 dark:text-amber-300")
                                }
                              >
                                {active && (
                                  <span className="mr-1.5 inline-block size-1.5 rounded-full bg-current align-middle" title="转发中" />
                                )}
                                {label}
                              </button>
                            )}
                          </td>
                        )
                      })}
                    </tr>
                  )
                })}
              </tbody>
            </table>
          </div>
        )}
        <div className="flex flex-wrap items-center gap-4 p-4 text-xs text-muted-foreground">
          <span>● 转发中</span>
          <span className="text-teal-700 dark:text-teal-300">低于 45 ms</span>
          <span>45–99.9 ms</span>
          <span className="text-amber-700 dark:text-amber-300">100 ms 及以上</span>
          <span role="status" className="break-all @xl/main:ml-auto">
            {time.error || (time.serverTime ? "更新于 " + new Date(time.serverTime).toLocaleString() : "暂无数据")}
          </span>
        </div>
      </section>
      <Sheet
        open={!!currentLine && !!currentExit}
        onOpenChange={(open) => {
          if (!open) setSelected(null)
        }}
      >
        <SheetContent className="overflow-y-auto data-[side=right]:w-full data-[side=right]:sm:max-w-xl">
          {currentLine && currentExit && (
            <Trend
              key={currentLine.id + ":" + currentExit.id + ":" + currentExit.endpointRev}
              line={currentLine}
              exit={currentExit}
              time={time}
            />
          )}
        </SheetContent>
      </Sheet>
    </div>
  )
}

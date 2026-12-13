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
      <SheetHeader>
        <SheetTitle>TCP 延迟</SheetTitle>
        <SheetDescription>{result?.error ?? "读取中…"}</SheetDescription>
      </SheetHeader>
    )
  return (
    <>
      <SheetHeader className="pr-10">
        <SheetTitle className="break-all">
          {line.name} → {exit.name}
        </SheetTitle>
        <SheetDescription className="break-all">TCP · {endpoint(exit.host, exit.port)}</SheetDescription>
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
  const [selected, setSelected] = useState<{ line: Entry; exit: ExitNode } | null>(null)
  const currentLine = lines.find((l) => l.id === selected?.line.id)
  const currentExit = exits.find((x) => x.id === selected?.exit.id && x.protocol === "TCP")
  const regions = Array.from(new Set(exits.map((e) => e.region)))
  return (
    <div className="min-w-0 p-3 @xl/main:p-5 @4xl/main:p-6">
      <section className="rounded-xl border bg-card overflow-hidden">
        <div className="p-4 @xl/main:p-5 flex flex-wrap gap-3 items-center">
          <div className="mr-auto">
            <h2 className="font-semibold text-base">TCP 延迟矩阵</h2>
            <p className="text-xs text-muted-foreground mt-1">
              入口线路 → 落地端口 · 点击延迟查看历史趋势
            </p>
          </div>
          <span className="text-xs text-muted-foreground">
            {time.error || (time.serverTime ? new Date(time.serverTime).toLocaleString() : "暂无数据")}
          </span>
          <Button size="sm" variant="outline" onClick={refreshSamples}>
            <RefreshCwIcon />
            刷新
          </Button>
        </div>
        {!lines.length || !exits.length ? (
          <p className="text-center p-10 text-muted-foreground">请先添加入口线路和落地节点</p>
        ) : (
          <div className="overflow-auto max-h-[72dvh] border-y">
            <table className="w-full text-sm text-left border-separate border-spacing-0">
              <thead className="sticky top-0 z-10 text-xs text-muted-foreground">
                <tr>
                  <th className="sticky left-0 bg-card px-4 h-10 border-b font-medium">落地节点</th>
                  {lines.map((line) => (
                    <th key={line.id} className="bg-card border-b text-center min-w-28 font-medium">
                      <span className="block max-w-44 mx-auto truncate" title={line.host}>
                        {line.name}
                      </span>
                    </th>
                  ))}
                </tr>
              </thead>
              {regions.map((region) => (
                <tbody key={region}>
                  {exits
                    .filter((e) => e.region === region)
                    .map((exit, i) => (
                      <tr key={exit.id} className={i === 0 ? "[&>td]:border-t [&>th]:border-t" : ""}>
                        <th
                          className="sticky left-0 bg-card px-4 font-medium"
                          title={endpoint(exit.host, exit.port)}
                        >
                          <div className="flex gap-2 items-center whitespace-nowrap">
                            <NodeFlag className="size-4" region={region} />
                            <span className="truncate max-w-28">{exit.name}</span>
                            <span className="text-xs text-muted-foreground hidden @xl/main:inline">
                              :{exit.port}
                            </span>
                          </div>
                        </th>
                        {lines.map((line) => {
                          const value = latency(line, exit, time)
                          const active =
                            line.agent === "在线" &&
                            lineStates.some(
                              (s) =>
                                s.lineId === line.id &&
                                s.runtime === "ready" &&
                                s.appliedListeners?.some(
                                  (r) =>
                                    r.exitId === exit.id &&
                                    r.host === exit.host &&
                                    r.targetPort === exit.port,
                                ),
                            )
                          return (
                            <td key={line.id} className="p-1 text-center tabular-nums text-xs">
                              {exit.protocol === "UDP" ? (
                                "UDP · —"
                              ) : (
                                <button
                                  aria-label={line.name + " 到 " + exit.name + " " + latencyText(value)}
                                  onClick={() => setSelected({ line, exit })}
                                  className={
                                    "w-full rounded-md h-8 cursor-pointer hover:ring-1 hover:ring-ring " +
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
                                    <span
                                      className="inline-block size-1.5 mr-1.5 rounded-full bg-current align-middle"
                                      title="转发中"
                                    />
                                  )}
                                  {latencyText(value)}
                                </button>
                              )}
                            </td>
                          )
                        })}
                      </tr>
                    ))}
                </tbody>
              ))}
            </table>
          </div>
        )}
        <div className="flex flex-wrap items-center gap-4 p-4 text-xs text-muted-foreground">
          <span>● 转发中</span>
          <span className="text-teal-700 dark:text-teal-300">低于 45 ms</span>
          <span>45–99.9 ms</span>
          <span className="text-amber-700 dark:text-amber-300">100 ms 及以上</span>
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

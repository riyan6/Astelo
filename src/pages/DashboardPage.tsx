import { Fragment, useEffect, useRef, useState } from "react"
import {
  PlusIcon,
  MinusIcon,
  ScanIcon,
  ChevronDownIcon,
  ActivityIcon,
  MaximizeIcon,
  MonitorIcon,
  MinimizeIcon,
  PauseIcon,
  PlayIcon,
  SearchIcon,
  ServerIcon,
  ArrowUpRightIcon,
} from "lucide-react"
import { Link } from "react-router-dom"
import { LineStatus } from "@/components/line-status"
import { eligible, endpoint, ingress, useNetwork } from "@/lib/network"
import { toast } from "sonner"

import { NodeFlag } from "@/components/node-flag"
import { Button } from "@/components/ui/button"
import { ExitPicker } from "@/components/exit-picker"
import { latency, latencyText, useSampleTime, useTrend } from "@/lib/latency"
import { Input } from "@/components/ui/input"
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table"
import "./dashboard.css"

function TopologyPaths({
  targets,
  lineY,
  exitY,
  source,
  destination,
  fromClient = false,
}: {
  lineY: number[]
  exitY: number[]
  targets: number[]
  source: number | null
  destination: number | null
  fromClient?: boolean
}) {
  const svg = useRef<SVGSVGElement>(null)
  const [size, setSize] = useState({ width: 0, height: 0 })
  useEffect(() => {
    const observer = new ResizeObserver(([entry]) => {
      const { width, height } = entry.contentRect
      setSize({ width, height })
    })
    observer.observe(svg.current!)
    return () => observer.disconnect()
  }, [])

  const { width, height } = size
  // 上行线按入口从上往下转弯，下行线反过来，汇入同一节点时不会互相穿越。
  const lanes = targets
    .map((target, id) => ({
      id,
      order: exitY[target] < lineY[id] ? id : targets.length * 2 - id,
    }))
    .sort((a, b) => a.order - b.order)
  return (
    <svg
      ref={svg}
      className={fromClient ? "topology-paths client-paths" : "topology-paths"}
      aria-hidden="true"
    >
      {width > 0 &&
        targets.map((target, id) => {
          if (target < 0) return null
          const line = (height * lineY[id]) / 100
          // 同一落地的接点按入口顺序排开。
          const peers = targets.flatMap((value, i) => (exitY[value] === exitY[target] ? [i] : []))
          const offset = (peers.indexOf(id) - (peers.length - 1) / 2) * Math.min(7, 28 / peers.length)
          const start = fromClient
            ? height / 2 + (id - (targets.length - 1) / 2) * Math.min(10, 42 / targets.length)
            : line
          const end = fromClient ? line : (height * exitY[target]) / 100 + offset
          const direction = Math.sign(end - start)
          const radius = Math.min(13, width / 8, Math.abs(end - start) / 2)
          const turn = fromClient
            ? width * (0.75 - Math.abs(lineY[id] - 50) / 95)
            : width *
              (0.16 + (0.68 * (lanes.findIndex((lane) => lane.id === id) + 0.5)) / targets.length)
          const path =
            `M0 ${start} H${turn - radius} ` +
            `Q${turn} ${start} ${turn} ${start + radius * direction} ` +
            `V${end - radius * direction} ` +
            `Q${turn} ${end} ${turn + radius} ${end} H${width}`
          const dim =
            (source !== null && source !== id) || (destination !== null && destination !== target)
          return (
            <g
              key={id}
              data-dim={dim}
              className={id < targets.length / 2 ? "route-teal" : "route-violet"}
            >
              <path d={path} className="route-gap" />
              <path d={path} />
              <circle cy={start} r="3" />
              <circle cx={width} cy={end} r="3" />
              <circle
                className="route-flow"
                r="2.5"
                style={{
                  offsetPath: `path("${path}")`,
                  animationDelay: `-${id * 1.3 + (fromClient ? 0 : 2)}s`,
                }}
              />
            </g>
          )
        })}
    </svg>
  )
}

export function DashboardPage() {
  const {
    lines,
    exits: nodes,
    rules,
    switchExit: submitSwitch,
    revision,
    lineStates,
    busy,
  } = useNetwork()
  const [selectedRev, setSelectedRev] = useState(0)
  const [force, setForce] = useState(false)
  const groups = Array.from(new Set(nodes.map((node) => node.region)))
  const exits = groups.flatMap((region, group) => {
    const members = nodes.filter((node) => node.region === region)
    return members.map((node, index) => ({ ...node, group, first: index === 0, count: members.length }))
  })
  const routes = rules.map((rule) => {
    const line = lines.find((line) => line.id === rule.lineId)!
    const exit = nodes.find((node) => node.id === rule.exitId)!
    return {
      ...rule,
      rule,
      name: line.name,
      address: ingress(line, rule.port),
      listener: line.listenPort ? endpoint(line.host, rule.port) : "",
      exit,
    }
  })
  // 一条入口可以监听多个端口，按规则独立切换。停用的规则仅在下方列表展示。
  const active = routes.flatMap((rule) => {
    const applied = lineStates
      .find((s) => s.lineId === rule.lineId)
      ?.appliedListeners?.find((r) => r.ruleId === rule.id)
    if (!applied) return []
    const exit = nodes.find((n) => n.id === applied.exitId)
    return exit
      ? [
          {
            ...rule,
            exitId: applied.exitId,
            port: applied.port,
            address: ingress(lines.find((l) => l.id === rule.lineId)!, applied.port),
            exit: {
              ...exit,
              host: applied.host,
              port: applied.targetPort,
              endpointRev: applied.endpointRev,
            },
          },
        ]
      : []
  })
  const sources = lines.flatMap((line) => {
    const ports = active.filter((rule) => rule.lineId === line.id)
    return (ports.length ? ports : [null]).map((rule) => ({ line, rule }))
  })
  const targets = sources.map(({ rule }) => exits.findIndex((exit) => exit.id === rule?.exitId))
  const [collapsed, setCollapsed] = useState<string[]>([])
  const [showLatency, setShowLatency] = useState(false)
  const time = useSampleTime()
  let rows = 0
  const rowNumbers = exits.map(({ region, first }) => {
    if (first) rows++
    if (!collapsed.includes(region)) rows++
    return rows - 0.5
  })
  const graphHeight = Math.max(rows * 36, sources.length * 80, 400)
  const viewport = useRef<HTMLDivElement>(null)
  const [height, setHeight] = useState(0)
  const [zoom, setZoom] = useState(1)
  const [pan, setPan] = useState({ x: 0, y: 0 })
  const drag = useRef<{ x: number; y: number; id: number } | null>(null)
  const hasGraph = !!lines.length && !!exits.length
  useEffect(() => {
    if (!viewport.current) return
    const observer = new ResizeObserver(([entry]) => setHeight(entry.contentRect.height))
    observer.observe(viewport.current)
    return () => observer.disconnect()
  }, [hasGraph])
  function fit() {
    setZoom(1)
    setPan({ x: 0, y: 0 })
  }
  const scale = zoom * Math.min(1, (height || graphHeight) / graphHeight)

  const lineY = sources.map(
    (_, i) => 50 + (i - (sources.length - 1) / 2) * Math.min(18, 100 / sources.length),
  )
  const exitY = rowNumbers.map((row) => (row * 100) / rows)
  const [sourceId, setSource] = useState<string | null>(null)
  const [destinationId, setDestination] = useState<string | null>(null)
  const sourceIndex = sources.findIndex(({ rule }) => rule?.id === sourceId)
  const exitIndex = exits.findIndex((exit) => exit.id === destinationId)
  const source = sourceIndex < 0 ? null : sourceIndex
  const destination = exitIndex < 0 ? null : exitIndex
  const [hovered, setHovered] = useState<{ source: number | null; destination: number | null } | null>(
    null,
  )
  const hoveredSource = showLatency && hovered?.source != null ? sources[hovered.source] : undefined
  const trendData = useTrend(hoveredSource?.line, hoveredSource?.rule?.exit, 1, time)?.data
  const highlight =
    source === null && destination === null && hovered ? hovered : { source, destination }
  const [paused, setPaused] = useState(
    () => window.matchMedia("(prefers-reduced-motion: reduce)").matches,
  )
  const [fullscreen, setFullscreen] = useState(false)
  const topology = useRef<HTMLElement>(null)
  const [search, setSearch] = useState("")
  useEffect(() => {
    const syncFullscreen = () => {
      fit()
      setFullscreen(document.fullscreenElement === topology.current)
    }
    document.addEventListener("fullscreenchange", syncFullscreen)
    return () => document.removeEventListener("fullscreenchange", syncFullscreen)
  }, [])

  const filtered = routes.filter(({ name, address, listener, exit }) =>
    [name, address, listener, exit.name, exit.host, exit.region, exit.provider].some((text) =>
      text.toLowerCase().includes(search.trim().toLowerCase()),
    ),
  )
  const metrics = [
    { label: "入口线路", value: lines.length },
    { label: "落地节点", value: exits.length },
    { label: "当前连接", value: "—" },
    { label: "总吞吐量", value: "—" },
  ]

  function clearSelection() {
    setForce(false)
    setSource(null)
    setDestination(null)
    setHovered(null)
  }

  async function switchExit(ruleId: string, exitId: string) {
    const rule = rules.find((item) => item.id === ruleId)
    const exit = exits.find((item) => item.id === exitId)
    clearSelection()
    if (!rule || !exit || rule.exitId === exitId) return
    try {
      if (force && !confirm("确认断开此规则全部已有连接？")) return
      await submitSwitch(rule, exit, force, selectedRev)
    } catch (error) {
      toast.error(error instanceof Error ? error.message : "切换失败")
    }
  }

  return (
    <div className="flex min-w-0 flex-col gap-5 p-3 @xl/main:p-5 @4xl/main:p-6">
      <section
        ref={topology}
        className="topology"
        aria-label="线路拓扑"
        data-paused={
          paused ||
          lines.some((l) => l.agent !== "在线") ||
          lineStates.some((s) => s.runtime !== "ready")
        }
        onKeyDown={(event) => {
          if (event.key === "Escape") clearSelection()
        }}
      >
        <div className="topology-toolbar">
          <h2 className="text-base font-semibold">线路拓扑</h2>
          <label className="flex items-center gap-1 text-xs">
            <input type="checkbox" checked={force} onChange={(e) => setForce(e.target.checked)} />
            强制切换
          </label>
          <div className="ml-auto flex gap-1">
            {hasGraph && (
              <>
                <button
                  className="topology-control delay-toggle"
                  aria-label="显示延迟"
                  title="显示延迟"
                  aria-pressed={showLatency}
                  onClick={() => setShowLatency(!showLatency)}
                >
                  <ActivityIcon />
                  <span>延迟</span>
                </button>
                <button
                  className="topology-control"
                  aria-label="缩小"
                  title="缩小"
                  disabled={zoom <= 0.5}
                  onClick={() => setZoom(Math.max(0.5, zoom - 0.25))}
                >
                  <MinusIcon />
                </button>
                <button
                  className="topology-control"
                  aria-label="放大"
                  title="放大"
                  disabled={scale >= 3}
                  onClick={() => setZoom(zoom * 1.25)}
                >
                  <PlusIcon />
                </button>
                <button
                  className="topology-control"
                  aria-label="适应画布"
                  title="适应画布"
                  onClick={fit}
                >
                  <ScanIcon />
                </button>
              </>
            )}
            <button
              className="topology-control"
              aria-label={paused ? "播放流量动画" : "暂停流量动画"}
              title={paused ? "播放流量动画" : "暂停流量动画"}
              onClick={() => setPaused(!paused)}
            >
              {paused ? <PlayIcon /> : <PauseIcon />}
            </button>
            {document.fullscreenEnabled && (
              <button
                className="topology-control"
                aria-label={fullscreen ? "退出全屏" : "全屏查看"}
                title={fullscreen ? "退出全屏" : "全屏查看"}
                onClick={async () => {
                  try {
                    if (fullscreen) await document.exitFullscreen()
                    else await topology.current?.requestFullscreen()
                  } catch {
                    toast.error("当前浏览器无法切换全屏")
                  }
                }}
              >
                {fullscreen ? <MinimizeIcon /> : <MaximizeIcon />}
              </button>
            )}
          </div>
        </div>

        <div className="topology-space">
          {!lines.length || !exits.length ? (
            <div className="flex h-64 flex-col items-center justify-center gap-3 text-sm text-muted-foreground">
              {!lines.length ? "请先添加入口线路" : "请先添加落地节点"}
              <Button
                variant="outline"
                nativeButton={false}
                render={<Link to={!lines.length ? "/lines" : "/exits"} />}
              >
                {!lines.length ? "线路管理" : "落地管理"}
              </Button>
            </div>
          ) : (
            <div
              className="topology-viewport"
              ref={viewport}
              style={{
                height: "min(" + graphHeight + "px, 74dvh)",
                touchAction: zoom > 1 ? "none" : "pan-y",
              }}
              onPointerDown={(e) => {
                if (e.button !== 0 || (e.target as Element).closest("button,a")) return
                e.currentTarget.setPointerCapture(e.pointerId)
                drag.current = { x: e.clientX - pan.x, y: e.clientY - pan.y, id: e.pointerId }
              }}
              onPointerMove={(e) => {
                const start = drag.current
                if (start?.id === e.pointerId) setPan({ x: e.clientX - start.x, y: e.clientY - start.y })
              }}
              onLostPointerCapture={() => {
                drag.current = null
              }}
            >
              <div
                className="topology-graph"
                style={{
                  height: Math.max(graphHeight, height),
                  transform: "translate(" + pan.x + "px," + pan.y + "px) scale(" + scale + ")",
                }}
              >
                <div className="topology-client topology-node">
                  <MonitorIcon />
                  客户端
                </div>
                <TopologyPaths lineY={lineY} exitY={exitY} targets={targets} {...highlight} fromClient />
                <div className="topology-column">
                  {sources.map(({ line, rule }, id) => {
                    const style = { top: `${lineY[id]}%` }
                    if (!rule) {
                      const configured = rules.some((item) => item.lineId === line.id)
                      return (
                        <Link
                          key={`line-${line.id}`}
                          style={style}
                          className="topology-node topology-source unassigned"
                          to={`/forwards?line=${encodeURIComponent(line.id)}${configured ? "" : "&new=1"}`}
                        >
                          <ServerIcon />
                          <span>
                            {line.name}
                            <small>{configured ? "暂无确认监听" : "配置转发"}</small>
                          </span>
                          <ArrowUpRightIcon />
                        </Link>
                      )
                    }
                    const trend =
                      showLatency && hovered?.source === id && rule.exit.protocol === "TCP"
                        ? trendData
                        : null
                    return (
                      <button
                        key={rule.id}
                        className="topology-node topology-source disabled:opacity-40"
                        title={`${line.name} · ${rule.address} · 监听 ${endpoint(line.host, rule.port)}`}
                        style={style}
                        aria-pressed={source === id}
                        disabled={
                          busy ||
                          !rule.enabled ||
                          (destination !== null && !eligible(rule, exits[destination]))
                        }
                        data-linked={highlight.destination === targets[id]}
                        onPointerEnter={(event) => {
                          if (event.pointerType === "mouse")
                            setHovered({ source: id, destination: null })
                        }}
                        onPointerLeave={() => setHovered(null)}
                        onClick={() =>
                          destination !== null
                            ? switchExit(rule.id, exits[destination].id)
                            : (setSelectedRev(revision), setSource(source === id ? null : rule.id))
                        }
                      >
                        <ServerIcon />
                        <span>
                          {line.name}
                          <small>{rule.address}</small>
                          <small className="compact-port">
                            :{line.listenPort === rule.port ? line.entryPort : rule.port}
                          </small>
                          {showLatency && (
                            <small className="route-latency">
                              {rule.exit.protocol === "TCP"
                                ? latencyText(latency(line, rule.exit, time))
                                : "UDP · —"}
                              {trend && (
                                <svg viewBox="0 0 60 14" aria-label="近一小时延迟趋势">
                                  <path
                                    stroke="currentColor"
                                    fill="none"
                                    d={trend.points
                                      .map(({ delay }, i) => {
                                        if (delay === null) return ""
                                        const y =
                                          12 -
                                          (10 * (delay - trend.summary.minMs!)) /
                                            Math.max(1, trend.summary.maxMs! - trend.summary.minMs!)
                                        return (
                                          (i === 0 || trend.points[i - 1].delay === null ? "M" : "L") +
                                          i +
                                          " " +
                                          y
                                        )
                                      })
                                      .join(" ")}
                                  />
                                </svg>
                              )}
                            </small>
                          )}
                        </span>
                      </button>
                    )
                  })}
                </div>
                <TopologyPaths lineY={lineY} exitY={exitY} targets={targets} {...highlight} />
                <div className="topology-exits">
                  {exits.map(({ id: nodeId, name, region, provider, first, count, host, port }, id) => (
                    <Fragment key={nodeId}>
                      {first && (
                        <button
                          className="topology-region"
                          aria-expanded={!collapsed.includes(region)}
                          onClick={() => {
                            setCollapsed(
                              collapsed.includes(region)
                                ? collapsed.filter((r) => r !== region)
                                : [...collapsed, region],
                            )
                            if (destination !== null && exits[destination].region === region)
                              setDestination(null)
                            fit()
                          }}
                        >
                          <NodeFlag region={region} className="size-4" />
                          {region}
                          <span>{count}</span>
                          <ChevronDownIcon className="size-3" />
                        </button>
                      )}
                      {!collapsed.includes(region) && (
                        <button
                          className="topology-node topology-exit disabled:opacity-40"
                          title={`${name} · ${endpoint(host, port)}`}
                          aria-pressed={destination === id}
                          disabled={
                            busy ||
                            exits[id].protocol !== "TCP" ||
                            (source !== null && !eligible(sources[source].rule!, exits[id]))
                          }
                          data-active={targets.includes(id)}
                          data-linked={highlight.source !== null && targets[highlight.source] === id}
                          onPointerEnter={(event) => {
                            if (event.pointerType === "mouse" && targets.includes(id))
                              setHovered({ source: null, destination: id })
                          }}
                          onPointerLeave={() => setHovered(null)}
                          onClick={() =>
                            source !== null
                              ? switchExit(sources[source].rule!.id, nodeId)
                              : (setSelectedRev(revision),
                                setDestination(destination === id ? null : nodeId))
                          }
                        >
                          <span className="truncate">{name}</span>
                          <small className="truncate">{provider}</small>
                        </button>
                      )}
                    </Fragment>
                  ))}
                </div>
              </div>
            </div>
          )}
          {lines.length > 0 && exits.length > 0 && (
            <div className="topology-hint" aria-live="polite">
              {source !== null
                ? `${sources[source].line.name} ${sources[source].rule?.address} · 选择新的落地节点`
                : destination !== null
                  ? `${exits[destination].name} · 选择要接入的线路`
                  : active.length
                    ? "点击入口线路，再选择落地节点"
                    : "点击入口线路配置转发规则"}
              {(source !== null || destination !== null) && (
                <button className="text-foreground hover:underline" onClick={clearSelection}>
                  取消
                </button>
              )}
            </div>
          )}
        </div>
        <dl className="topology-metrics">
          {metrics.map(({ label, value }) => (
            <div key={label}>
              <dt>{label}</dt>
              <dd>{value}</dd>
            </div>
          ))}
        </dl>
      </section>

      <section className="rounded-xl border bg-card text-card-foreground">
        <div className="flex flex-wrap items-center gap-2 p-4 @xl/main:px-5">
          <h2 className="mr-auto text-base font-semibold">转发列表</h2>
          <Button size="sm" variant="ghost" nativeButton={false} render={<Link to="/forwards" />}>
            管理转发
            <ArrowUpRightIcon />
          </Button>
          <div className="relative w-full @md/main:w-48 @xl/main:w-56">
            <SearchIcon className="absolute top-2 left-2.5 size-4 text-muted-foreground" />
            <Input
              type="search"
              className="pl-8 text-sm"
              placeholder="搜索线路或节点"
              aria-label="搜索线路或节点"
              value={search}
              onChange={(event) => setSearch(event.target.value)}
            />
          </div>
        </div>
        <Table>
          <TableHeader className="border-t bg-muted/50 [&_th]:text-xs [&_th]:text-muted-foreground">
            <TableRow>
              <TableHead className="pl-4 @xl/main:pl-5">入口线路</TableHead>
              <TableHead className="hidden @4xl/main:table-cell">入口地址 / 监听</TableHead>
              <TableHead>落地节点</TableHead>
              <TableHead className="hidden @2xl/main:table-cell">连接数</TableHead>
              <TableHead className="hidden @3xl/main:table-cell">状态</TableHead>
              <TableHead className="pr-4 text-right @xl/main:pr-5">操作</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {filtered.map((route) => {
              const { id, name, address, exit, enabled, port } = route
              return (
                <TableRow key={id} className="text-xs @xl/main:text-sm">
                  <TableCell className="py-3 pl-4 font-medium @xl/main:pl-5">
                    <span className="block max-w-24 truncate @sm/main:max-w-44" title={name}>
                      {name}
                    </span>
                    <span className="block text-xs text-muted-foreground @sm/main:hidden">
                      {route.listener ? address : `:${port}`}
                    </span>
                    {route.listener && (
                      <span className="block text-xs text-muted-foreground @4xl/main:hidden">监听 :{port}</span>
                    )}
                    {!enabled && (
                      <span className="block text-xs text-muted-foreground @3xl/main:hidden">
                        已停用
                      </span>
                    )}
                    <div className="hidden max-w-44 truncate text-xs text-muted-foreground @sm/main:block @4xl/main:hidden">
                      {address}
                    </div>
                  </TableCell>
                  <TableCell className="hidden font-mono text-xs text-muted-foreground @4xl/main:table-cell">
                    {address}
                    {route.listener && <div>监听 {route.listener}</div>}
                  </TableCell>
                  <TableCell className="px-1 @sm/main:px-2">
                    <div className="flex items-center gap-1.5">
                      <NodeFlag region={exit.region} className="size-4 shrink-0 @xl/main:size-5" />
                      <span className="max-w-16 truncate @sm/main:max-w-40" title={exit.name}>
                        {exit.name}
                      </span>
                    </div>
                  </TableCell>
                  <TableCell className="hidden tabular-nums @2xl/main:table-cell">—</TableCell>
                  <TableCell className="hidden @3xl/main:table-cell">
                    <LineStatus rule={route.rule} />
                  </TableCell>
                  <TableCell className="pr-4 text-right @xl/main:pr-5">
                    <ExitPicker rule={route.rule} onSwitched={clearSelection} />
                  </TableCell>
                </TableRow>
              )
            })}
            {!filtered.length && (
              <TableRow>
                <TableCell colSpan={6} className="h-24 text-center text-muted-foreground">
                  {routes.length ? "未找到匹配的转发规则" : "暂无转发规则"}
                </TableCell>
              </TableRow>
            )}
          </TableBody>
        </Table>
      </section>
    </div>
  )
}

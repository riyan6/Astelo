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
  ArrowUpRightIcon,
} from "lucide-react"
import { Link } from "react-router-dom"
import { ruleTargets, targets as profileTargets, differentKeys, type Target } from "@/lib/profile-targets"
import { agentError, endpoint, ingress, ingressParts, proxyProtocolLabel, useNetwork } from "@/lib/network"
import { toast } from "sonner"

import { NodeFlag } from "@/components/node-flag"
import { orderGrid } from "@/lib/grid-order"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { latency, latencyText, useSampleTime, useTrend } from "@/lib/latency"
import "./dashboard.css"

function NodeBadges({ port, protocol, note, lineName }: {
  port?: number
  protocol?: string
  note?: string
  lineName?: string
}) {
  return (
    <span className="topology-badges">
      <Badge variant="outline" className="topology-port">
        {port ? `:${port}` : "未配置"}
      </Badge>
      {lineName && (
        <Badge variant="secondary" className="min-w-0 shrink font-normal text-muted-foreground" title={lineName}>
          <span className="truncate">{lineName}</span>
        </Badge>
      )}
      {protocol && <Badge variant="secondary" data-protocol={protocol}>{protocol}</Badge>}
      {note && <small className="truncate" title={note}>{note}</small>}
    </span>
  )
}

function TopologyPaths({
  targets,
  lineY,
  exitY,
  source,
  destination,
  fromClient = false,
  labels,
  pending,
  dormant,
}: {
  lineY: number[]
  exitY: number[]
  targets: number[]
  source: number | null
  destination: number | null
  fromClient?: boolean
  labels?: { text: string; description: string; muted: boolean; trend?: string }[]
  pending: boolean[]
  dormant: boolean[]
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
  // 每条线按自己的入口和实际落地取中点。多线交叉时给标签错开放置，曲线随锚点走。
  const edges = targets.flatMap((target, id) => {
    if (target < 0) return []
    const line = (height * lineY[id]) / 100
    const peers = targets.flatMap((value, i) => (exitY[value] === exitY[target] ? [i] : []))
    const offset = (peers.indexOf(id) - (peers.length - 1) / 2) * Math.min(7, 28 / peers.length)
    const start = fromClient
      ? height / 2 + (id - (targets.length - 1) / 2) * Math.min(10, 42 / targets.length)
      : line
    const end = fromClient ? line : (height * exitY[target]) / 100 + offset
    return [{ id, target, start, end, mid: (start + end) / 2 }]
  })
  if (!fromClient) {
    const sorted = [...edges].sort((a, b) => a.mid - b.mid || a.id - b.id)
    let low = 14
    for (const edge of sorted) {
      edge.mid = Math.max(edge.mid, low)
      low = edge.mid + 28
    }
    let high = height - 14
    for (const edge of sorted.reverse()) {
      edge.mid = Math.min(edge.mid, high)
      high = edge.mid - 28
    }
  }
  return (
    <svg
      ref={svg}
      className={fromClient ? "topology-paths client-paths" : "topology-paths"}
      aria-hidden="true"
    >
      {width > 0 &&
        edges.map(({ id, target, start, end, mid }) => {
          const path = `M0 ${start} C${width * 0.24} ${start},${width * 0.26} ${mid},${width * 0.5} ${mid} S${width * 0.76} ${end},${width} ${end}`
          const dim =
            (source !== null && source !== id) || (destination !== null && destination !== target)
          return (
            <g
              key={id}
              data-dim={dim}
              data-pending={pending[id]}
              data-dormant={dormant[id]}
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
      {labels &&
        width > 0 &&
        edges.map(({ id, target, mid }) => {
          const { text, description, muted, trend } = labels[id]
          const dim =
            (source !== null && source !== id) || (destination !== null && destination !== target)
          const w = Math.min(width - 4, Math.max(50, text.length * 6.6 + 18))
          return (
            <g
              key={"badge-" + id}
              className="route-latency"
              transform={`translate(${width / 2} ${mid})`}
              data-muted={muted}
              data-dim={dim}
            >
              <title>{description}</title>
              <rect x={-w / 2} y={-10} width={w} height={20} rx={10} />
              <text y={4} textAnchor="middle">
                {text}
              </text>
              {trend && (
                <g transform="translate(-33 13)">
                  <rect width={66} height={20} rx={5} />
                  <path transform="translate(3 3)" d={trend} />
                </g>
              )}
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
    storageError,
    gridOrder,
  } = useNetwork()
  const [selectedRev, setSelectedRev] = useState(0)
  const options = profileTargets(nodes)
  const allowed = new Map(rules.map(r => [r.id, ruleTargets(r, lines.find(l => l.id === r.lineId), options)]))
  function eligible(rule: {id: string}, target: Target) {
    return allowed.get(rule.id)?.some(t => t.profileId === target.profileId)
  }
  const referenced = new Set(rules.flatMap(r => r.profileIds ?? []))
  const receipts = lineStates.flatMap(s => s.appliedListeners ?? [])
  for (const r of receipts) referenced.add(r.exitUid)
  const cards = nodes.map(node => {
    const used = options.filter(x => x.id === node.id && referenced.has(x.profileId))
    // 旧规则只画现有连线；不默认给它绑定同类型配置。
    if (!used.length || rules.some(r => !r.profileId && r.exitId === node.id)) {
      used.push({ ...node, profileId: "legacy:" + node.id, profileName: "" })
    }
    // 候选刚被改掉时，保留 Agent 最后确认的端点，不把旧连线画到新落地。
    for (const receipt of receipts.filter(r => r.exitId === node.id)) {
      if (used.some(x => x.profileId === receipt.exitUid)) continue
      if (receipt.host === node.host && receipt.targetPort === node.port &&
          used.some(x => x.profileId === "legacy:" + node.id)) continue
      used.push({ ...node, profileId: receipt.exitUid, profileName: "上次确认",
        host: receipt.host, port: receipt.targetPort, endpointRev: undefined })
    }
    return { ...node, profiles: used }
  })
  const groups = Array.from(new Set(cards.map(node => node.region)), region => ({
    region,
    members: cards.filter(node => node.region === region),
  }))
  const exits = groups.flatMap(group => group.members.flatMap(node => node.profiles))
  // 先用 Agent 最后确认的监听；只有从未确认过的规则才画虚线，不把期望误当作生效。
  const sources = lines.flatMap((line) => {
    const state = lineStates.find((s) => s.lineId === line.id)
    const routes = rules
      .filter((r) => r.lineId === line.id)
      .flatMap((rule) => {
        const applied = state?.appliedListeners?.find((r) => r.ruleId === rule.id)
        if (!applied && !rule.enabled) return []
        const node = applied
          ? exits.find(n => n.profileId === applied.exitUid) ?? exits.find(n => n.profileId === "legacy:" + applied.exitId)
          : exits.find(n => n.profileId === (rule.profileId ?? "legacy:" + rule.exitId))
        if (!node) return []
        const port = applied?.port ?? rule.port
        const isProfile = !node.profileId.startsWith("legacy:")
        const sameEndpoint = applied && applied.host === node.host && applied.targetPort === node.port
        const sameProfile = sameEndpoint && isProfile && applied.endpointRev === node.profileEndpointRev
        const sameLegacy = sameEndpoint && !isProfile && applied.endpointRev === node.endpointRev
        const exit = applied
          ? {
              ...node,
              host: applied.host,
              port: applied.targetPort,
              endpointRev: sameProfile || sameLegacy ? node.endpointRev : undefined,
              profileEndpointRev: sameProfile ? node.profileEndpointRev : undefined,
            }
          : node
        const dormant =
          !!storageError || line.agent !== "在线" || state?.runtime !== "ready" || !applied
        const failure = state?.sync === "failed" ? agentError(state.errorCode) : ""
        const status = failure && applied ? "失败 · 上次确认" : !applied
          ? state?.sync === "failed"
            ? "应用失败"
            : "待确认"
          : dormant || state?.sync !== "applied"
            ? "上次确认"
            : ""
        return [
          {
            ...rule,
            port,
            address: ingress(line, port),
            exitId: node.id,
            exit,
            failure,
            pending: !applied,
            dormant,
            status,
          },
        ]
      })
    return (routes.length ? routes : [null]).map((rule) => ({ line, rule }))
  })
  // 自定义转发顺序同步拓扑源卡，空入口置后；未设置时保留原来的分组顺序。
  if (gridOrder?.rules?.length) {
    const rank = new Map(orderGrid(rules,gridOrder.rules).map((rule,i)=>[rule.id,i]))
    sources.sort((a,b)=>(rank.get(a.rule?.id ?? "") ?? rules.length)-(rank.get(b.rule?.id ?? "") ?? rules.length))
  }
  const pending = sources.map(({ rule }) => !!rule?.pending)
  const dormant = sources.map(({ rule }) => !!rule?.dormant)
  const targets = sources.map(({ rule }) => exits.findIndex((exit) => exit.profileId === rule?.exit.profileId))
  const [collapsed, setCollapsed] = useState<string[]>([])
  const [showLatency, setShowLatency] = useState(true)

  const time = useSampleTime()
  // 地区、落地标题和每个协议各占一行。折叠时所有端点收拢到地区标题。
  const rowHeight = 30
  let rows = 0
  const rowNumbers = groups.flatMap(({ region, members }) => {
    const header = rows++ + 0.5
    const hidden = collapsed.includes(region)
    return members.flatMap(({ profiles }) => {
      if (!hidden) rows++
      return profiles.map(() => hidden ? header : rows++ + 0.5)
    })
  })
  const exitHeight = rows * rowHeight
  const graphHeight = Math.max(exitHeight, sources.length * 84, 340)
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

  const canvasHeight = Math.max(graphHeight, height)
  const lineGap = Math.min(94, canvasHeight / sources.length)
  const lineY = sources.map(
    (_, i) => 50 + ((i - (sources.length - 1) / 2) * lineGap * 100) / canvasHeight,
  )
  const exitY = rowNumbers.map((row) => 50 + ((row / rows - 0.5) * exitHeight * 100) / canvasHeight)
  const [sourceId, setSource] = useState<string | null>(null)
  const [destinationId, setDestination] = useState<string | null>(null)
  const sourceIndex = sources.findIndex(({ rule }) => rule?.id === sourceId)
  const exitIndex = exits.findIndex((exit) => exit.profileId === destinationId)
  const source = sourceIndex < 0 ? null : sourceIndex
  const destination = exitIndex < 0 ? null : exitIndex
  const [hovered, setHovered] = useState<{
    source: number | null
    destination: number | null
  } | null>(null)
  const hoveredSource = showLatency && hovered?.source != null ? sources[hovered.source] : undefined
  const trendData = useTrend(hoveredSource?.line, hoveredSource?.rule?.exit, 1, time)?.data
  const highlight =
    source === null && destination === null && hovered ? hovered : { source, destination }
  const [paused, setPaused] = useState(
    () => window.matchMedia("(prefers-reduced-motion: reduce)").matches,
  )
  const [fullscreen, setFullscreen] = useState(false)
  const topology = useRef<HTMLElement>(null)
  useEffect(() => {
    const syncFullscreen = () => {
      fit()
      setFullscreen(document.fullscreenElement === topology.current)
    }
    document.addEventListener("fullscreenchange", syncFullscreen)
    return () => document.removeEventListener("fullscreenchange", syncFullscreen)
  }, [])

  const labels = sources.map(({ line, rule }, id) => {
    const value =
      rule && !rule.pending && time.revision === revision
        ? latency(line, rule.exit, time)
        : undefined
    const text = rule?.pending ? rule.status : !value?.measuredAt ? "未测量" : value.stale ? "已过期" : latencyText(value)
    const description = rule?.pending ? text :
      `入口到落地端口 ${rule?.exit.port} TCP 延迟：${value?.measuredAt ? latencyText(value) : "未测量"}`
    const trend =
      hovered?.source === id && !value?.stale && value && trendData
        ? trendData.points
            .map(({ delay }, i) => {
              if (delay === null) return ""
              const y =
                12 -
                (10 * (delay - trendData.summary.minMs!)) /
                  Math.max(1, trendData.summary.maxMs! - trendData.summary.minMs!)
              return (i === 0 || trendData.points[i - 1].delay === null ? "M" : "L") + i + " " + y
            })
            .join(" ")
        : undefined
    return {
      text,
      description,
      trend,
      muted: !value || value.stale || value.delayMs === null || !!rule?.dormant,
    }
  })

  function clearSelection() {
    setSource(null)
    setDestination(null)
    setHovered(null)
  }

  async function switchExit(ruleId: string, profileId: string) {
    const rule = rules.find((item) => item.id === ruleId)
    const exit = exits.find((item) => item.profileId === profileId)
    clearSelection()
    if (!rule || !exit || rule.profileId === profileId) return
    try {
      await submitSwitch(rule, exit, selectedRev)
    } catch (error) {
      toast.error(error instanceof Error ? error.message : "切换失败")
    }
  }

  return (
    <div className="flex min-w-0 flex-1 flex-col p-2 @xl/main:p-4">
      <section
        ref={topology}
        className="topology"
        aria-label="线路拓扑"
        data-paused={paused}
        onKeyDown={(event) => {
          if (event.key === "Escape") clearSelection()
        }}
      >
        <div className="topology-toolbar">
          <h2 className="text-base font-semibold">线路拓扑</h2>
          <span className="topology-counts">
            {sources.filter(s => s.rule).length} 转发 · {nodes.length} 落地
          </span>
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
                touchAction: zoom > 1 ? "none" : "pan-y",
              }}
              onPointerDown={(e) => {
                if (e.button !== 0 || (e.target as Element).closest("button,a")) return
                e.currentTarget.setPointerCapture(e.pointerId)
                drag.current = { x: e.clientX - pan.x, y: e.clientY - pan.y, id: e.pointerId }
              }}
              onPointerMove={(e) => {
                const start = drag.current
                if (start?.id === e.pointerId)
                  setPan({ x: e.clientX - start.x, y: e.clientY - start.y })
              }}
              onLostPointerCapture={() => {
                drag.current = null
              }}
            >
              <div
                className="topology-graph"
                style={{
                  height: canvasHeight,
                  transform: "translate(" + pan.x + "px," + pan.y + "px) scale(" + scale + ")",
                }}
              >
                <div className="topology-client topology-node">
                  <MonitorIcon />
                  客户端
                </div>
                <TopologyPaths
                  lineY={lineY}
                  exitY={exitY}
                  targets={targets}
                  {...highlight}
                  pending={pending}
                  dormant={dormant}
                  fromClient
                />
                <div className="topology-column">
                  {sources.map(({ line, rule }, id) => {
                    const style = { top: `${lineY[id]}%` }
                    const entry = ingressParts(line, rule?.port)
                    if (!rule) {
                      const configured = rules.some((item) => item.lineId === line.id)
                      return (
                        <Link
                          key={`line-${line.id}`}
                          style={style}
                          className="topology-node topology-source unassigned"
                          title={`${line.name} · ${line.region} · 未配置转发`}
                          to={`/forwards?line=${encodeURIComponent(line.id)}${configured ? "" : "&new=1"}`}
                        >
                          <span className="topology-heading">
                            <NodeFlag region={line.region} className="topology-flag" />
                            <span className="truncate">{line.region} · 未配置转发</span>
                            <ArrowUpRightIcon />
                          </span>
                          <NodeBadges port={entry.port} lineName={line.name} />
                          <small>{configured ? "暂无确认监听" : "配置转发"}</small>
                        </Link>
                      )
                    }
                    return (
                      <button
                        key={rule.id}
                        className="topology-node topology-source disabled:opacity-40"
                        title={rule.failure || `${line.name} · ${rule.name} · ${line.region} · ${rule.address} · 监听 ${endpoint(line.host, rule.port)} → ${rule.exit.name} · ${endpoint(rule.exit.host, rule.exit.port)}`}
                        aria-label={[
                          rule.name,
                          line.name,
                          line.region,
                          rule.address,
                          rule.status,
                          rule.failure,
                          rule.exit.name,
                          showLatency && labels[id].description,
                        ]
                          .filter(Boolean)
                          .join(" · ")}
                        style={style}
                        aria-pressed={source === id}
                        disabled={
                          busy ||
                          !rule.enabled ||
                          !allowed.get(rule.id)?.length ||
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
                            ? switchExit(rule.id, exits[destination].profileId)
                            : (setSelectedRev(revision), setSource(source === id ? null : rule.id))
                        }
                      >
                        <span className="topology-heading">
                          <NodeFlag region={line.region} className="topology-flag" />
                          <span className="truncate">{rule.name}</span>
                          {rule.status && <small className="topology-note">{rule.status}</small>}
                        </span>
                        <NodeBadges port={entry.port} lineName={line.name} />
                      </button>
                    )
                  })}
                </div>
                <TopologyPaths
                  lineY={lineY}
                  exitY={exitY}
                  targets={targets}
                  {...highlight}
                  pending={pending}
                  dormant={dormant}
                  labels={showLatency ? labels : undefined}
                />
                <div className="topology-exits" style={{ height: exitHeight, gridAutoRows: rowHeight }}>
                  {groups.map(({ region, members }) => (
                    <Fragment key={region}>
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
                        {collapsed.includes(region) && (
                          <NodeFlag region={region} className="size-4" />
                        )}
                        {region}
                        <span>{members.length}</span>
                        <ChevronDownIcon className="size-3" />
                      </button>
                      {!collapsed.includes(region) && members.map(({ id, name, provider, profiles }) => (
                        <div
                          key={id}
                          role="group"
                          aria-label={name}
                          className="topology-node topology-exit"
                          style={{ gridRow: `span ${profiles.length + 1}` }}
                          data-active={profiles.some(profile => targets.includes(exits.indexOf(profile)))}
                        >
                          <span className="topology-heading">
                            <NodeFlag region={region} className="topology-flag" />
                            <span className="truncate">{name}</span>
                          </span>
                          {profiles.map(profile => {
                            const index = exits.indexOf(profile)
                            const { profileId, profileName, profileType, host, port } = profile
                            const protocol = proxyProtocolLabel(profileType)
                            const active = targets.includes(index)
                            return (
                              <button
                                key={profileId}
                                className="topology-profile disabled:opacity-40"
                                title={`${name} · ${protocol || "未选择协议"} · ${endpoint(host, port)}`}
                                aria-pressed={destination === index}
                                disabled={busy || !sources.some(({ rule }, i) =>
                                  (source === null || i === source) && rule?.enabled && eligible(rule, profile)
                                )}
                                data-linked={highlight.source !== null && targets[highlight.source] === index}
                                onPointerEnter={event => {
                                  if (event.pointerType === "mouse" && active)
                                    setHovered({ source: null, destination: index })
                                }}
                                onPointerLeave={() => setHovered(null)}
                                onClick={() =>
                                  source !== null
                                    ? switchExit(sources[source].rule!.id, profileId)
                                    : (setSelectedRev(revision),
                                      setDestination(destination === index ? null : profileId))
                                }
                              >
                                <NodeBadges
                                  port={port}
                                  protocol={protocol}
                                  note={profile.localLineId && !profile.localReady ? "等待 Agent" : profileName || provider}
                                />
                              </button>
                            )
                          })}
                        </div>
                      ))}
                    </Fragment>
                  ))}
                </div>
              </div>
            </div>
          )}
          {lines.length > 0 && exits.length > 0 && (
            <div className="topology-hint" aria-live="polite">
              {source !== null
                ? `${sources[source].rule?.name} ${sources[source].rule?.address} · 仅可切换已选落地，换址将断开当前连接`
                : destination !== null
                  ? `${exits[destination].name} · 选择已绑定的转发，换址将断开当前连接`
                  : sources.some((s) => s.rule)
                    ? sources.some(({ rule }) => rule && !rule.profileId)
                      ? "未绑定协议的规则请先在转发管理中选择落地协议"
                      : "点击转发，再选择已绑定的落地协议"
                    : "点击入口线路配置转发规则"}
              {source !== null && differentKeys(allowed.get(sources[source].rule!.id) ?? []) && (
                <span className="text-amber-600">公钥不同，原客户端配置可能连不上</span>
              )}
              {(source !== null || destination !== null) && (
                <button className="text-foreground hover:underline" onClick={clearSelection}>
                  取消
                </button>
              )}
            </div>
          )}
        </div>
      </section>
    </div>
  )
}

import { useEffect, useState, useSyncExternalStore } from "react"
import { api, type Line, type ExitNode } from "./network"
import type { Target } from "./profile-targets"
import { toast } from "sonner"
type Reading = {
  lineId: string
  exitId: string
  profileId?: string
  endpointRev: number
  delayMs: number | null
  status: string
  measuredAt: number | null
  stale: boolean
}
type Matrix = { revision: number; serverTime: number; items: Reading[]; error?: string }
type Trend = {
  stepMinutes: number
  summary: {
    minMs: number | null
    avgMs: number | null
    maxMs: number | null
    jitterMs: number | null
    failurePct: number | null
  }
  points: { time: number; delay: number | null; failure: number | null }[]
}
const empty: Matrix = { revision: -1, serverTime: 0, items: [] }
let matrix = empty,
  seq = 0,
  updated = 0
const listeners = new Set<() => void>()
function subscribe(fn: () => void) {
  listeners.add(fn)
  return () => {
    listeners.delete(fn)
  }
}
function set(m: Matrix) {
  matrix = m
  listeners.forEach((fn) => fn())
}
export function clearLatency() {
  seq++
  updated = 0
  set(empty)
}
export function useSampleTime() {
  return useSyncExternalStore(subscribe, () => matrix)
}
export async function loadMatrix(rev: number, force = false) {
  if (!force && matrix.revision === rev && Date.now() - updated < 60000) return
  const id = ++seq
  try {
    const m = await api<Matrix>("latency/matrix")
    if (id === seq && m.revision === rev) {
      updated = Date.now()
      set(m)
    }
  } catch (e) {
    if (id === seq)
      set({ ...matrix, error: String(e), items: matrix.items.map((r) => ({ ...r, stale: true })) })
  }
}
export async function refreshSamples() {
  try {
    const { jobId } = await api<{ jobId: string }>("latency/refresh", "POST", {})
    toast.info("已请求入口测量")
    for (let i = 0; i < 32; i++) {
      await new Promise((r) => setTimeout(r, 2000))
      const job = await api<{ finished: boolean; lines: { lineId: string; state: string }[] }>(
        "latency/refresh/" + jobId,
      )
      if (job.finished) {
        await loadMatrix(matrix.revision, true)
        const skipped = job.lines.filter((l) => l.state !== "done")
        if (skipped.length) toast.warning(skipped.map((l) => l.lineId + " " + l.state).join(" · "))
        else toast.success("测量完成")
        return
      }
    }
    toast.warning("未收到测量结果")
  } catch (e) {
    toast.error(String(e))
  }
}
export function latency(line: Line, x: ExitNode | Target, m: Matrix) {
  let result: Reading | undefined
  for (const r of m.items) {
    if (r.lineId !== line.id || r.exitId !== x.id) continue
    const matches = r.profileId
      ? "profileId" in x && r.profileId === x.profileId && r.endpointRev === x.profileEndpointRev
      : r.endpointRev === x.endpointRev
    if (matches && (!result || (r.measuredAt ?? 0) > (result.measuredAt ?? 0))) result = r
  }
  return result
}
export function latencyText(v: Reading | number | null | undefined) {
  if (typeof v === "number") return v.toFixed(1) + " ms"
  if (!v) return "—"
  const labels: Record<string, string> = {
    timeout: "超时",
    blocked: "测量受限",
    refused: "拒绝连接",
    dns_error: "解析失败",
    unreachable: "不可达",
    local_error: "本机异常",
  }
  const label = v.delayMs === null ? (labels[v.status] ?? "—") : v.delayMs.toFixed(1) + " ms"
  return v.stale ? "过期 " + label + " " + new Date(v.measuredAt!).toLocaleString() : label
}
export function useTrend(line: Line | undefined, exit: ExitNode | Target | undefined, hours: number, m: Matrix) {
  const reading = line && exit ? latency(line, exit, m) : undefined
  const profileId = reading?.profileId
  const endpointRev = reading?.endpointRev
  const url = line && exit && (endpointRev || exit.endpointRev)
    ? "latency/history?" + new URLSearchParams({
        lineId: line.id, exitId: exit.id, range: hours === 168 ? "7d" : hours + "h",
        ...(profileId ? { profileId } : {}),
      })
    : ""
  const [result, setResult] = useState<{ url: string; data?: Trend; error?: string }>()
  useEffect(() => {
    let alive = true
    if (url)
      void api<Trend>(url)
        .then((data) => {
          if (alive) setResult({ url, data })
        })
        .catch((e) => {
          if (alive) setResult({ url, error: String(e) })
        })
    return () => {
      alive = false
    }
  }, [url, m.serverTime, endpointRev])
  return result?.url === url ? result : undefined
}

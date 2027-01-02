import { useSyncExternalStore } from "react"
import { z } from "zod"
import type { GridKind, GridOrders } from "./grid-order"
import { ruleTargets, targets, type SavedProfile, type Target } from "./profile-targets"
export { proxyProtocol, proxyProtocolLabel, proxyProtocols, sameProtocol } from "./proxy-protocol"

export const regions = [
  "中国大陆",
  "中国香港",
  "中国台湾",
  "日本",
  "新加坡",
  "韩国",
  "美国",
  "英国",
  "德国",
  "澳大利亚",
  "加拿大",
  "法国",
  "荷兰",
]

export function validateHost(host: string) {
  if (typeof host !== "string" || !host || host.length > 253) return false
  if (host.includes(":")) return z.ipv6().safeParse(host).success
  if (/^[\d.]+$/.test(host)) return z.ipv4().safeParse(host).success
  return host.split(".").every((label) => /^[a-z\d](?:[a-z\d-]{0,61}[a-z\d])?$/i.test(label))
}

export function endpoint(host: string, port: number) {
  return host.includes(":") ? `[${host}]:${port}` : `${host}:${port}`
}

export function newId() {
  return crypto.randomUUID?.() ?? crypto.getRandomValues(new Uint32Array(4)).join("-")
}

import { toast } from "sonner"
import { loadMatrix, clearLatency } from "./latency"

type Asset = {
  id: string
  name: string
  host: string
  region: string
  provider: string
  remark: string
  expires: string
}
export type EntryMapping = {
  entryHost: string
  entryPort: number
  listenPort: number
  type: string
}
export type Line = Asset & {
  additionalMappings?: EntryMapping[]
  type: string
  agent: string
  entryHost?: string
  entryPort?: number
  listenPort?: number
}

// 面板按列表展示；第一组沿用原字段，旧线路无需重新录入或换绑。
export function mappings(line?: Line): EntryMapping[] {
  if (!line?.listenPort || !line.entryHost || !line.entryPort) return []
  const { entryHost, entryPort, listenPort, type } = line
  return [{ entryHost, entryPort, listenPort, type }, ...(line.additionalMappings ?? [])]
}

export function mappingAt(line: Line | undefined, port: number) {
  return mappings(line).find((m) => m.listenPort === port)
}

export function lineAt(line: Line, port: number) {
  const mapping = mappingAt(line, port)
  return mapping ? { ...line, type: mapping.type } : line
}

// 只有对应的监听端口才显示映射，不能把旧的 Agent 回执误报成新入口。
export function ingressParts(line: Line, port?: number) {
  const m = mappingAt(line, port ?? line.listenPort ?? 0)
  return m ? { host: m.entryHost, port: m.entryPort } : { host: line.host, port }
}

export function ingress(line: Line, port?: number) {
  const mapping = mappingAt(line, port ?? line.listenPort ?? 0)
  if (mapping) return endpoint(mapping.entryHost, mapping.entryPort)
  return port ? endpoint(line.host, port) : line.host
}

export type ExitNode = Asset & {
  port: number
  protocol: "TCP" | "UDP"
  profiles?: SavedProfile[]
  ipType: string
  compatGroup: string
  endpointRev?: number
  readonly localLineId?: string
  readonly localReady?: boolean
}
export type ForwardRule = {
  id: string
  name: string
  lineId: string
  exitId: string
  port: number
  enabled: boolean
  udp?: boolean
  remark: string
  compatGroup?: string
  profileIds?: string[]
  profileId?: string
}
type Listener = {
  exitUid: string
  endpointRev: number
  ruleId: string
  port: number
  exitId: string
  host: string
  targetPort: number
}
export type LineState = {
  lineId: string
  runtime: string
  sync: string
  appliedListeners: Listener[] | null
  desiredRev: number
  appliedRev: number | null
  failedRev: number | null
  errorCode: string
  operationId: string | null
  issues: number[] | null
  retirementBindingId?: string
  retirementPending: boolean
  agentBound: boolean
  panelEnrolled?: boolean
  udpCapable?: boolean
  fixedSync?: boolean
  lastSeen: number | null
}
type Network = {
  revision: number
  lines: Line[]
  exits: ExitNode[]
  rules: ForwardRule[]
  lineStates: LineState[]
  gridOrder?: GridOrders
}
type View = Network & {
  email: string
  loaded: boolean
  storageError: string
  busy: boolean
  proxyNodeCount?: number
  subscriptionCount?: number
}
type Operation = {
  state: string
  operationId: string | null
  deliveries: { lineId: string; state: string; errorCode: string | null }[]
}
const empty: View = {
  revision: 0,
  lines: [],
  exits: [],
  rules: [],
  lineStates: [],
  gridOrder: {},
  email: "",
  loaded: false,
  storageError: "",
  busy: false,
  proxyNodeCount: undefined,
  subscriptionCount: undefined,
}
let view = empty,
  csrf = "",
  sequence = 0,
  session = 0,
  lastSuccess = ""
const listeners = new Set<() => void>()
function update(patch: Partial<View>) {
  view = { ...view, ...patch }
  listeners.forEach((fn) => fn())
}
function subscribe(fn: () => void) {
  listeners.add(fn)
  return () => {
    listeners.delete(fn)
  }
}
function clear() {
  session++
  sequence++
  csrf = ""
  lastSuccess = ""
  clearLatency()
  update(empty)
}
export async function api<T>(
  path: string,
  method = "GET",
  body?: unknown,
  headers: Record<string, string> = {},
): Promise<T> {
  const generation = session
  const response = await fetch("/api/v1/" + path, {
    method,
    cache: "no-store",
    signal: AbortSignal.timeout(15000),
    headers: { "Content-Type": "application/json", "X-CSRF-Token": csrf, ...headers },
    body: body === undefined ? undefined : JSON.stringify(body),
  })
  const data = response.status === 204 ? null : await response.json()
  if (generation !== session) throw Error("会话已更改")
  if (response.status === 401 && path !== "auth/login") {
    clear()
    window.location.replace("/login")
  }
  if (!response.ok) {
    if (response.status === 412) void reload()
    throw Object.assign(Error(data?.message || "请求失败 " + response.status), { status: response.status, code: data?.code })
  }
  return data as T
}

// 本地开发连接旧管理端时，按管理端和登录账号隔离测试域名。
export function devSubscriptionDomain(value?: string) {
  if (!import.meta.env.DEV || !import.meta.env.ASTELO_PUBLIC_LINK_ORIGIN || !view.email) return ""
  const key = `astelo:subscription-domain:${import.meta.env.ASTELO_PUBLIC_LINK_ORIGIN}:${view.email}`
  const domain = value ?? localStorage.getItem(key) ?? ""
  if (domain && (!validateHost(domain) || !/\.[a-z][a-z0-9-]*$/i.test(domain))) {
    if (value === undefined) return ""
    throw Error("请输入有效域名，例如 aa.com，无需协议、端口或路径")
  }
  if (value === "") localStorage.removeItem(key)
  else if (value !== undefined) localStorage.setItem(key, value)
  return domain
}

export async function login(email: string, password: string) {
  clear()
  const result = await api<{ csrfToken: string }>("auth/login", "POST", { email, password })
  csrf = result.csrfToken
}
export async function logout() {
  await api("auth/logout", "POST", {})
  clear()
}
export function setProxyNodeCount(count: number) {
  if (view.proxyNodeCount !== count) update({ proxyNodeCount: count })
}
export function setSubscriptionCount(count: number) {
  if (view.subscriptionCount !== count) update({ subscriptionCount: count })
}
export function startNetwork() {
  let alive = true,
    timer = 0
  const tick = async () => {
    window.clearTimeout(timer)
    if (!alive || document.hidden) return
    const generation = session
    if (!view.loaded && view.storageError) update({ storageError: "" })
    const results = await Promise.allSettled([
      !csrf || !view.email
        ? api<{ email: string; csrfToken: string }>("auth/me").then((user) => {
            if (!alive || generation !== session) return
            csrf = user.csrfToken
            update({ email: user.email })
          })
        : Promise.resolve(),
      reload(),
      view.proxyNodeCount === undefined
        ? api<{ nodes: unknown[] }>("proxy-nodes").then((res) => {
            if (alive && generation === session) setProxyNodeCount(res.nodes.length)
          })
        : Promise.resolve(),
      view.subscriptionCount === undefined
        ? api<{ library: { subscriptions: unknown[] } }>("clash").then((res) => {
            if (alive && generation === session) setSubscriptionCount(res.library.subscriptions.length)
          })
        : Promise.resolve(),
    ])
    if (results[0].status === "rejected" && alive && generation === session) {
      update({ storageError: String(results[0].reason) || "读取配置失败" })
    }
    if (alive && generation === session)
      timer = window.setTimeout(
        tick,
        view.lineStates.some(
          (s) =>
            s.operationId &&
            ["pending", "applying"].includes(s.sync) &&
            view.lines.some((l) => l.id === s.lineId && l.agent === "在线"),
        )
          ? 1500
          : 10000,
      )
  }
  void tick()
  document.addEventListener("visibilitychange", tick)
  return () => {
    alive = false
    clearTimeout(timer)
    document.removeEventListener("visibilitychange", tick)
  }
}
async function reload() {
  const seq = ++sequence
  const generation = session
  try {
    const n = await api<Network>("network")
    if (seq !== sequence || generation !== session || n.revision < view.revision) return
    lastSuccess = new Date().toLocaleString()
    update({ ...n, loaded: true, storageError: "" })
    void loadMatrix(n.revision)
  } catch (e) {
    if (seq === sequence && generation === session)
      update({ storageError: (String(e) || "读取配置失败") + (lastSuccess ? " · 上次更新 " + lastSuccess : "") })
  }
}
export const localAgentHint = "本机落地需要 beta.10 或更高版本的 Agent 上线。"
export const localAddressHint = "服务应监听入口网卡的公网地址或通配地址，不支持回环地址、内网地址或 NAT 映射。"

export function localPortConflict(exits: ExitNode[], lineId: string, port: number) {
  return !!lineId && exits.some((x) => (x.localLineId === lineId && x.port === port) ||
    x.profiles?.some(p => p.localLineId === lineId && p.port === port))
}

function exitPayload(x: ExitNode) {
  const { id, name, host, port, protocol, region, provider, remark, expires } = x
  return { id, name, host, port, protocol, region, provider, remark, expires }
}

export function agentError(code: string) {
  if (code === "LISTEN_DENIED") return "Agent 当前不支持此监听端口，请检查版本和本机端口配置。"
  if (code === "LOW_PORT_REQUIRED") return "新增低端口需要在原机更新服务权限。原有转发仍保留。"
  if (code === "PORT_IN_USE") return "监听端口已被占用或无法绑定，原有转发仍保留。"
  if (code === "LOCAL_ADDRESS_DENIED")
    return "本机落地校验失败，请检查网卡公网地址、域名解析、端口冲突及管理端隔离。"
  if (code === "LOCAL_SERVICE_UNREACHABLE")
    return "本机服务不可达，请检查端口，并确认 TCP 服务监听入口公网地址或通配地址。"
  return code
}

export function stateText(s?: LineState, line?: Line) {
  if (s?.retirementPending) return "待确认下线"
  if (line?.agent !== "在线") return "Agent " + (line?.agent ?? "未知")
  if (s?.runtime === "degraded") return "监听异常 " + (s.issues ?? []).join(", ")
  if (s?.sync === "failed") return "应用失败 " + agentError(s.errorCode)
  if (s?.sync === "applied") return "已应用"
  return s?.sync === "applying" ? "正在应用" : "等待下发"
}
async function follow(op: Operation, generation: number) {
  for (let i = 0; generation === session && i < 20; i++) {
    await new Promise((resolve) => setTimeout(resolve, i < 10 ? 1000 : 5000))
    if (generation !== session || document.hidden) return
    try {
      const result = await api<Operation>("operations/" + op.operationId)
      await reload()
      if (["pending", "applying"].includes(result.state)) continue
      if (result.state === "applied") {
        if (
          result.deliveries.every(
            (d) =>
              view.lineStates.some(
                (s) =>
                  s.lineId === d.lineId &&
                  s.operationId === op.operationId &&
                  s.sync === "applied" &&
                  s.runtime === "ready",
              ) && view.lines.some((l) => l.id === d.lineId && l.agent === "在线"),
          ) &&
          !view.storageError
        )
          toast.success("Agent 已确认应用")
      } else if (result.state === "superseded") toast.info("已由后续配置替代")
      else
        toast.error(result.deliveries.map((d) => d.lineId + " " + agentError(d.errorCode || d.state)).join(" · "))
      return
    } catch {
      toast.warning("暂未收到入口确认")
      return
    }
  }
}
export async function write(path: string, method: string, body: unknown, revision: number) {
  const generation = session
  if (view.busy) throw Error("正在提交，请稍候")
  update({ busy: true })
  const headers = { "If-Match": '"' + revision + '"', "Idempotency-Key": newId() }
  const send = () => api<Operation>(path, method, body, headers)
  try {
    const op = await send().catch((e) => {
      if (generation === session && (e instanceof TypeError || e?.name === "TimeoutError")) return send()
      throw e
    })
    await reload()
    if (op.state === "pending") {
      toast.info(
        op.deliveries.some((d) => view.lines.find((l) => l.id === d.lineId)?.agent !== "在线")
          ? "已保存，入口离线，恢复后应用"
          : "已保存，等待入口确认",
      )
      void follow(op, session)
    } else toast.success(op.state === "unchanged" ? "配置未变化" : "配置已保存")
  } finally {
    if (generation === session) update({ busy: false })
  }
}
export async function saveGridOrder(kind: GridKind, change: {previous:string[];ids:string[]}) {
  return api<{order:string[];revision:number}>("resource-order/"+kind,"PUT",change)
}

export async function reorderGrid(kind: Exclude<GridKind,"proxy-nodes">, change: {previous:string[];ids:string[]}) {
  if (view.busy) return
  const generation = session
  update({ busy:true })
  try {
    const result = await saveGridOrder(kind,change)
    if (generation===session) {
      update({gridOrder:{...view.gridOrder,[kind]:result.order}})
      await reload()
    }
  } catch (error) {
    if (generation===session) {
      toast.error(error instanceof Error ? error.message : "顺序保存失败")
      await reload()
    }
  } finally {
    if (generation===session) update({busy:false})
  }
}

export function useNetwork() {
  const n = useSyncExternalStore(subscribe, () => view)
  return {
    ...n,
    saveLine: (l: Line, rev: number, editing: boolean) => {
      const { id, name, host, type, region, provider, remark, expires, entryHost, entryPort, listenPort } = l
      return write(
        editing ? "lines/" + id : "lines",
        editing ? "PUT" : "POST",
        {
          ...(editing ? { id } : {}),
          name,
          host,
          type,
          region,
          provider,
          remark,
          expires,
          entryHost,
          entryPort,
          listenPort,
          additionalMappings: l.additionalMappings ?? [],
        },
        rev,
      )
    },
    saveExit: (x: ExitNode, rev: number, editing: boolean) =>
      write(
        editing ? "exits/" + x.id : "exits",
        editing ? "PUT" : "POST",
        exitPayload(x),
        rev,
      ),
    importExits: (items: ExitNode[], rev: number) => write("exits/import", "POST", { items: items.map(exitPayload) }, rev),
    deleteExit: (id: string) => write("exits/" + id, "DELETE", undefined, n.revision),
    deleteLine: (id: string, retireBinding?: string) =>
      write("lines/" + id, "DELETE", retireBinding ? { retireBinding } : undefined, n.revision),
    deleteRule: (id: string) => write("rules/" + id, "DELETE", undefined, n.revision),
    saveRule: (r: ForwardRule, rev: number, editing: boolean) =>
      write(editing ? "rules/" + r.id : "rules", editing ? "PUT" : "POST", r, rev),
    enable: (r: ForwardRule) =>
      write("rules/" + r.id + "/enabled", "POST", { enabled: !r.enabled }, n.revision),
    switchExit: (rule: ForwardRule, x: Target, rev: number) => {
      const line = n.lines.find((l) => l.id === rule.lineId)
      if (!ruleTargets(rule, line, targets(n.exits)).some(t => t.id === x.id && t.profileId === x.profileId))
        throw Error("请选择此入口已配置的候选协议")
      return write(
        "rules/" + rule.id + "/switch",
        "POST",
        { exitId: x.id, profileId: x.profileId, mode: "force" },
        rev,
      )
    },
  }
}

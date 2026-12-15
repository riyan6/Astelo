import type { ExitNode, Line, ForwardRule } from "./network"
import type { Protocol } from "./exit-profiles"

export type SavedProfile = {
  id: string; name: string; host: string; port: number; protocol: Protocol; matchKey: string; endpointRev: number
  method?: string; publicKey?: string; sni?: string; shortId?: string; fingerprint?: string; spiderX?: string
  localLineId?: string; localReady?: boolean
}

export type Target = ExitNode & { profileId: string; profileName: string; profileType?: Protocol; profileEndpointRev?: number; matchKey?: string; publicKey?: string }

export function targets(exits: ExitNode[]): Target[] {
  return exits.flatMap(x => (x.profiles ?? []).map((p, i) => ({
    ...x, profileId: p.id, profileName: p.name || "配置 " + (i + 1),
    host: p.host, port: p.port, profileType: p.protocol, profileEndpointRev: p.endpointRev, matchKey: p.matchKey, publicKey: p.publicKey,
    localLineId: p.localLineId, localReady: p.localReady,
    // 只有探测地址及端口完全一致时，才可复用节点默认端点的历史。
    endpointRev: x.host === p.host && x.port === p.port && x.localLineId === p.localLineId ? x.endpointRev : undefined,
  })))
}

export function differences(a: Target, b: Target) {
  if (a.profileType !== b.profileType) return ["协议类型"]
  if (!a.matchKey || a.matchKey !== b.matchKey)
    return a.profileType === "Vless" ? ["SNI、UUID 或 Short ID"] : ["加密方式或密码"]
  return []
}

export function differentKeys(selected: Target[]) {
  return new Set(selected.flatMap(x => x.publicKey ? [x.publicKey] : [])).size > 1
}

export function unavailable(line: Line | undefined, x: Target) {
  if (x.protocol !== "TCP") return "请选择 TCP 落地协议"
  if (x.localLineId && line?.id !== x.localLineId) return "本机协议仅可用于所属线路"
  if (x.localLineId && !x.localReady) return "请等待所属线路 Agent 上线并确认支持本机转发"
  return ""
}

export function selectionError(line: Line | undefined, ids: string[], options: Target[]) {
  if (!line) return "请选择入口线路"
  if (!ids.length) return "请至少选择一个落地协议"
  if (new Set(ids).size !== ids.length) return "请勿重复选择同一个落地协议"
  const first = options.find(x => x.profileId === ids[0])
  for (const id of ids) {
    const x = options.find(item => item.profileId === id)
    if (!x || !first) return "落地协议已失效，请重新选择"
    const reason = unavailable(line, x)
    if (reason) return reason
    const fields = differences(first, x)
    if (fields.length) return fields.join("、") + "不一致"
  }
  return ""
}

export function ruleError(r: ForwardRule, line: Line | undefined, options: Target[]) {
  const ids = r.profileIds ?? []
  if (!r.profileId || !ids.includes(r.profileId) ||
      !options.some(t => t.profileId === r.profileId && t.id === r.exitId))
    return "请在转发管理中重新选择落地协议"
  return selectionError(line, ids, options)
}

export function ruleTargets(r: ForwardRule, line: Line | undefined, options: Target[]) {
  if (line?.id !== r.lineId || ruleError(r, line, options)) return []
  return options.filter(x => r.profileIds?.includes(x.profileId))
}

export function activeTarget(r: ForwardRule, exits: ExitNode[]) {
  return targets(exits).find(x => x.profileId === r.profileId && x.id === r.exitId)
}

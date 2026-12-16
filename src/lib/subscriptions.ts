import { z } from "zod"
import { validateHost } from "./network"

export const matchTypes = ["DOMAIN-SUFFIX", "DOMAIN", "DOMAIN-KEYWORD", "IP-CIDR", "IP-CIDR6", "GEOIP", "GEOSITE", "RULE-SET"] as const
type Entity<K extends string> = { id:string; kind:K; name:string }
export type Library = {
  subscriptions: (Entity<"subscriptions"> & {template:string; nodes:string[]; policies:string[]; policyOrder?:string[]; rules:string[]; fallback:string})[]
  rules: {id:string; kind:"rules"; enabled:boolean; match:typeof matchTypes[number]; value:string; target:string}[]
  policies: (Entity<"policies"> & {type:"select"|"url-test"|"fallback"; all:boolean; members:string[]; url:string; interval:number})[]
  sets: (Entity<"sets"> & {source:"inline"|"http"; behavior:"domain"|"ipcidr"|"classical"; format:"yaml"|"text"|"mrs";
    url:string; interval:number; payload:string})[]
  templates: (Entity<"templates"> & {header:string})[]
}
export type Section = keyof Library
export type Row = Library[Section][number]
export type Subscription = Library["subscriptions"][number]
type SetRecord = Library["sets"][number]
export type Choice = { id: string; name: string; detail?: string }
export type Endpoint = Choice & { standalone?: boolean }
export type ClashView = { library: Library; revision: number; nodes: Endpoint[]; links: Record<string, boolean> }
export const builtins = [{id:"DIRECT",name:"DIRECT"},{id:"REJECT",name:"REJECT"}]
const reserved = new Set(["DIRECT","REJECT","REJECT-DROP","PASS","COMPATIBLE","GLOBAL","PROXY","MATCH"])
const idPattern = /[,\r\n]/
const validName = (name: string) => !!name.trim() && !idPattern.test(name) && name.length <= 100
const seconds = (n:number) => Number.isInteger(n) && n > 0 && n <= 31536000

const probe = "https://www.gstatic.com/generate_204"
const starterHeader = "mixed-port: 7890\nallow-lan: false\nmode: rule\nlog-level: info\nipv6: false\n"
export function freshItem(kind: Section, id: string, db: Library): Row {
  const base = {id, name:""}
  switch (kind) {
    case "subscriptions": return {...base, kind, template:db.templates[0]?.id ?? "",
      nodes:[], policies:[], rules:db.rules.map(r=>r.id), fallback:db.policies[0]?.id ?? "DIRECT"}
    case "rules": return {id, kind, match:"DOMAIN-SUFFIX", value:"", target:"DIRECT", enabled:true}
    case "sets": return {...base, kind, source:"inline", behavior:"domain", format:"yaml", payload:"", url:"", interval:86400}
    case "policies": return {...base, kind, type:"select", all:false, members:[], url:probe, interval:300}
    case "templates": return {...base, kind, header:starterHeader}
  }
}

export function named(list:Choice[], id:string) {
  return list.find(v=>v.id===id)?.name ?? "已失效"
}
export function targetName(db:Library, id:string, nodes:Endpoint[] = []) {
  if (id.startsWith("node:")) {
    const n=nodes.find(x=>x.id===id.slice(5))
    return n ? (n.standalone?"节点 · ":"转发 · ")+n.name : "已失效节点"
  }
  return named([...builtins, ...db.policies],id)
}
export function ruleTargetOptions(db:Library,nodes:Endpoint[]): Choice[] {
  return [...builtins,
    ...db.policies.map(g=>({id:g.id,name:"策略组 · "+g.name})),
    ...nodes.map(n=>({id:"node:"+n.id,name:targetName(db,"node:"+n.id,nodes)+(n.detail?" · "+n.detail:"")})),
  ]
}
export function ruleName(db:Library, r:Library["rules"][number]) {
  return r.match+","+(r.match==="RULE-SET" ? named(db.sets,r.value) : r.value)
}
export function includedRules(db:Library, s:Subscription) {
  return db.rules.filter(r=>s.rules.includes(r.id) && r.enabled)
}
export function includedPolicies(db:Library,s:Subscription) {
  const byId = new Map(db.policies.map(g=>[g.id,g]))
  const needed = new Set<string>()
  function include(id:string) {
    const group = byId.get(id)
    if (!group || needed.has(id)) return
    needed.add(id)
    for (const m of group.members) if (m.startsWith("group:")) include(m.slice(6))
  }
  include(s.fallback)
  for (const id of s.policies) include(id)
  for (const r of includedRules(db,s)) include(r.target)
  if (!s.policyOrder?.length) return db.policies.filter(g=>needed.has(g.id))
  // 只按已有覆盖值排前面；新引用到的组跟随管理页顺序。
  const ordered = s.policyOrder.flatMap(id=>needed.delete(id) ? [byId.get(id)!] : [])
  return [...ordered,...db.policies.filter(g=>needed.has(g.id))]
}

export function includedNodeCount(groups:Library["policies"],s:Subscription,nodes:Endpoint[],rules:Library["rules"]) {
  if (s.nodes.length) return nodes.filter(n=>s.nodes.includes(n.id)).length
  const allForwards=groups.some(g=>g.all)
  const selected = new Set([...groups.flatMap(g=>g.members),
    ...rules.filter(r=>r.enabled && s.rules.includes(r.id)).map(r=>r.target),s.fallback])
  return nodes.filter(n=>selected.has("node:"+n.id) || allForwards && !n.standalone).length
}

// 不能把自己或能间接回到自己的组列为候选。
export function policyChoices(db:Library,id:string,nodes:Endpoint[]):Choice[] {
  const parents = new Map<string,string[]>()
  for (const g of db.policies) {
    for (const m of g.members) if (m.startsWith("group:")) {
      const key=m.slice(6)
      const refs=parents.get(key)??[]
      refs.push(g.id)
      parents.set(key,refs)
    }
  }
  const blocked = new Set([id])
  for (const key of blocked) for (const parent of parents.get(key)??[]) blocked.add(parent)
  return [
    ...builtins.map(b=>({...b,detail:"内置"})),
    ...db.policies.filter(g=>!blocked.has(g.id)).map(g=>({id:"group:"+g.id,name:g.name,detail:"策略组"})),
    ...nodes.map(n=>({...n,id:"node:"+n.id,detail:(n.standalone?"独立节点":"转发")+(n.detail?" · "+n.detail:"")})),
  ]
}

export function entries(s:SetRecord) {
  return s.payload.split(/\r?\n/).map(l=>l.trim()).filter(Boolean)
}
function http(value:string) {
  try {
    const u = new URL(value)
    return ["https:","http:"].includes(u.protocol) && !u.username && !u.password && !/\s/.test(value)
  } catch { return false }
}
function matchError(type:string, value:string):string {
  if (!value || idPattern.test(value)) return "匹配值不能为空，也不能包含逗号或换行"
  if (type==="DOMAIN" || type==="DOMAIN-SUFFIX") {
    if (!validateHost(value) || value.includes(":")) return "请输入域名，例如 github.com"
  }
  if (type==="IP-CIDR" && !z.cidrv4().safeParse(value).success) return "请输入 IPv4 网段，例如 192.168.0.0/16"
  if (type==="IP-CIDR6" && !z.cidrv6().safeParse(value).success) return "请输入 IPv6 网段，例如 fd00::/8"
  return ""
}
export function validateRow(db:Library,row:Row,nodes:Endpoint[]): string {
  if (row.kind!=="rules") {
    if (!validName(row.name)) return "名称不能为空，不能有逗号或换行，最多 100 字"
    if (db[row.kind].some(x=>x.id!==row.id && x.name===row.name)) return "名称已存在"
  }
  switch (row.kind) {
    case "rules": {
      if (!ruleTargetOptions(db,nodes).some(x=>x.id===row.target)) return "请选择目标策略"
      if (row.match==="RULE-SET") return db.sets.some(x=>x.id===row.value) ? "" : "请先添加或选择规则集"
      return matchError(row.match,row.value)
    }
    case "templates":
      return "" // 由主控校验 YAML，保留用户的模板原文。
    case "policies":
      if (reserved.has(row.name.toUpperCase())) return "策略名与内置策略重名"
      if (!row.all) {
        if (!row.members.length || row.members.length>256) return "请选择 1–256 个成员"
        const allowed = new Set(policyChoices(db,row.id,nodes).map(x=>x.id))
        const previous = db.policies.find(g=>g.id===row.id)
        for (const m of row.members) {
          if (!allowed.has(m) && !(m.startsWith("node:") && previous?.members.includes(m))) return "成员已失效或会形成循环引用"
        }
      }
      if (row.type!=="select" && (!http(row.url) || !seconds(row.interval))) return "请输入有效的 HTTP(S) 测试地址和正整数检测周期"
      return ""
    case "sets": {
      if (row.source==="http") {
        if (!http(row.url) || !seconds(row.interval)) return "请输入有效的 HTTP(S) 规则集地址和正整数更新周期"
        return row.behavior==="classical" && row.format==="mrs" ? "MRS 仅支持 domain 和 ipcidr" : ""
      }
      const list = entries(row)
      if (!list.length) return "请至少输入一行规则"
      for (const [i,line] of list.entries()) {
        if (row.behavior==="domain" && (/[\s,/:]/.test(line) || !validateHost(line.replace(/^([*+])\./,"").replace(/^\./,""))))
          return "第 "+(i+1)+" 行请输入域名，例如 +.example.com"
        if (row.behavior==="ipcidr" && !z.cidrv4().safeParse(line).success && !z.cidrv6().safeParse(line).success)
          return "第 "+(i+1)+" 行请输入有效的 IP 网段"
        if (row.behavior==="classical") {
          const parts=line.split(",")
          if (parts.length!==2 || !matchTypes.some(t=>t===parts[0] && t!=="RULE-SET") || matchError(parts[0],parts[1]))
            return "第 "+(i+1)+" 行应为基础规则，不带策略，例如 DOMAIN-SUFFIX,example.com"
        }
      }
      return ""
    }
    case "subscriptions": {
      if (!db.templates.some(t=>t.id===row.template)) return "请选择配置模板"
      if (row.rules.some(id=>!db.rules.some(r=>r.id===id))) return "规则已删除，请重新选择"
      if (!ruleTargetOptions(db,nodes).some(x=>x.id===row.fallback)) return "请选择兜底策略"
      for (const r of includedRules(db,row)) {
        const issue=validateRow(db,r,nodes)
        if (issue) return issue
      }
      return ""
    }
  }
}
export function referencedBy(db:Library,row:Row) {
  switch (row.kind) {
    case "subscriptions":return ""
    case "templates":return db.subscriptions.find(s=>s.template===row.id)?.name ?? ""
    case "rules":return db.subscriptions.find(s=>s.rules.includes(row.id))?.name ?? ""
    case "policies":return db.subscriptions.find(s=>s.policies.includes(row.id)||s.fallback===row.id)?.name ||
      db.policies.find(p=>p.members.includes("group:"+row.id))?.name ||
      (db.rules.some(r=>r.target===row.id) ? "分流规则" : "")
    case "sets":return db.rules.some(r=>r.match==="RULE-SET"&&r.value===row.id) ? "分流规则" : ""
  }
}

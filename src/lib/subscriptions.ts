import { z } from "zod"
import { validateHost } from "./network"

export const matchTypes = ["DOMAIN-SUFFIX", "DOMAIN", "DOMAIN-KEYWORD", "IP-CIDR", "IP-CIDR6", "GEOIP", "GEOSITE", "RULE-SET"] as const
type Entity<K extends string> = { id:string; kind:K; name:string }
export type Library = {
  subscriptions: (Entity<"subscriptions"> & {template:string; nodes:string[]; policies:string[]; rules:string[]; fallback:string})[]
  rules: {id:string; kind:"rules"; enabled:boolean; match:typeof matchTypes[number]; value:string; target:string}[]
  policies: (Entity<"policies"> & {type:"select"|"url-test"|"fallback"; all:boolean; nodes:string[]; url:string; interval:number})[]
  sets: (Entity<"sets"> & {source:"inline"|"http"; behavior:"domain"|"ipcidr"|"classical"; format:"yaml"|"text"|"mrs";
    url:string; interval:number; payload:string})[]
  templates: (Entity<"templates"> & {header:string})[]
}
export type Section = keyof Library
export type Row = Library[Section][number]
export type Subscription = Library["subscriptions"][number]
type SetRecord = Library["sets"][number]
export type Choice = { id: string; name: string; detail?: string }
export type Endpoint = Choice
export type ClashView = { library: Library; revision: number; nodes: Endpoint[]; links: Record<string, boolean> }
export const builtins = [{id:"DIRECT",name:"DIRECT"},{id:"REJECT",name:"REJECT"}]
const reserved = new Set(["DIRECT","REJECT","REJECT-DROP","PASS","COMPATIBLE","GLOBAL","PROXY","MATCH"])
const idPattern = /[,\r\n]/
const validName = (name: string) => !!name.trim() && !idPattern.test(name) && name.length <= 100
const seconds = (n:number) => Number.isInteger(n) && n > 0 && n <= 31536000

const probe = "https://www.gstatic.com/generate_204"
const starterHeader = "mixed-port: 7890\nallow-lan: false\nmode: rule\nlog-level: info\nipv6: false\n"
export function freshItem(kind: Section, id: string, db: Library, nodes: Endpoint[]): Row {
  const base = {id, name:""}
  switch (kind) {
    case "subscriptions": return {...base, kind, template:db.templates[0]?.id ?? "",
      nodes:nodes.map(n=>n.id), policies:[], rules:db.rules.map(r=>r.id), fallback:db.policies[0]?.id ?? "DIRECT"}
    case "rules": return {id, kind, match:"DOMAIN-SUFFIX", value:"", target:"DIRECT", enabled:true}
    case "sets": return {...base, kind, source:"inline", behavior:"domain", format:"yaml", payload:"", url:"", interval:86400}
    case "policies": return {...base, kind, type:"select", all:true, nodes:[], url:probe, interval:300}
    case "templates": return {...base, kind, header:starterHeader}
  }
}

export function named(list:Choice[], id:string) {
  return list.find(v=>v.id===id)?.name ?? "已失效"
}
export function targetName(db:Library, id:string) {
  return named([...builtins, ...db.policies],id)
}
export function ruleName(db:Library, r:Library["rules"][number]) {
  return r.match+","+(r.match==="RULE-SET" ? named(db.sets,r.value) : r.value)
}
export function includedRules(db:Library, s:Subscription) {
  return db.rules.filter(r=>s.rules.includes(r.id) && r.enabled)
}
export function requiredPolicies(db:Library,s:Subscription) {
  return new Set([s.fallback,...includedRules(db,s).map(r=>r.target)].filter(id=>!builtins.some(b=>b.id===id)))
}
export function includedPolicies(db:Library,s:Subscription) {
  const needed = requiredPolicies(db,s)
  return db.policies.filter(g=>needed.has(g.id) || s.policies.includes(g.id))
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
      if (![...builtins,...db.policies].some(x=>x.id===row.target)) return "请选择目标策略"
      if (row.match==="RULE-SET") return db.sets.some(x=>x.id===row.value) ? "" : "请先添加或选择规则集"
      return matchError(row.match,row.value)
    }
    case "templates":
      return "" // 由主控校验 YAML，保留用户的模板原文。
    case "policies":
      if (reserved.has(row.name.toUpperCase())) return "策略名与内置策略重名"
      if (!row.all && !row.nodes.some(id=>nodes.some(n=>n.id===id))) return "请至少选择一个可用节点"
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
      if (!row.nodes.length) return "请至少选择一条转发"
      for (const id of row.nodes) {
        const n = nodes.find(x=>x.id===id)
        if (!n) return "有转发已停用或协议失效，请编辑订阅重新选择"
      }
      if (row.rules.some(id=>!db.rules.some(r=>r.id===id))) return "规则已删除，请重新选择"
      for (const id of [...requiredPolicies(db,row),...row.policies]) {
        const g = db.policies.find(p=>p.id===id)
        if (!g) return "策略不存在，请重新选择"
        if (!g.all && !g.nodes.some(node=>row.nodes.includes(node))) return "所选转发不包含「"+g.name+"」的节点"
      }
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
      (db.rules.some(r=>r.target===row.id) ? "分流规则" : "")
    case "sets":return db.rules.some(r=>r.match==="RULE-SET"&&r.value===row.id) ? "分流规则" : ""
  }
}

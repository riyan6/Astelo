import type { SavedProfile } from "./profile-targets"
export const methods = [
  "aes-256-gcm", "aes-128-gcm", "aes-192-gcm", "chacha20-ietf-poly1305",
  "xchacha20-ietf-poly1305", "2022-blake3-aes-128-gcm",
  "2022-blake3-aes-256-gcm", "2022-blake3-chacha20-poly1305",
]

import { validateHost, type ExitNode } from "./network"

export type Protocol = "Shadowsocks" | "Vless"
export type Profile = {
  name: string; host: string; port: string
} & (
  | { protocol: "Shadowsocks"; method: string; password: string }
  | { protocol: "Vless"; uuid: string; publicKey: string; sni: string; shortId: string; fingerprint: string; spiderX: string }
)


export function blankProfile(node: Pick<ExitNode, "host"|"port">, protocol: Protocol): Profile {
  const address = { name: "", host: node.host, port: String(node.port) }
  return protocol === "Shadowsocks"
    ? { ...address, protocol, method: methods[0], password: "" }
    : { ...address, protocol, uuid: "", publicKey: "", sni: "", shortId: "", fingerprint: "", spiderX: "" }
}

class ProfileError extends Error {}
function fail(message: string): never {
  throw new ProfileError(message)
}

export function validateProfile(p: Profile, editing = false) {
  if (!validateHost(p.host)) return "请填写有效的服务地址（域名、IPv4 或 IPv6）"
  if (!/^\d{1,5}$/.test(p.port) || +p.port < 1 || +p.port > 65535) return "服务端口应为 1 到 65535 的整数"
  if (p.name.length > 100 || /[\r\n]/.test(p.name)) return "名称限 100 个字符，不支持换行"
  if (p.protocol === "Shadowsocks") {
    if (!methods.includes(p.method)) return "不支持此加密方式，请查看手动录入中的可选项"
    if (editing && !p.password) return ""
    if (!p.password.trim() || /[\r\n]/.test(p.password)) return "请填写有效的密码"
    if (p.method.startsWith("2022-")) {
      const size = p.method.includes("aes-128") ? 16 : 32
      try { if (atob(p.password).length !== size) throw Error() }
      catch { return "当前加密方式需要 " + size + " 字节的 Base64 密钥" }
    }
  } else {
    if ((!editing || p.uuid) && !/^[a-f0-9]{8}-(?:[a-f0-9]{4}-){3}[a-f0-9]{12}$/i.test(p.uuid)) return "请填写完整的 UUID（8-4-4-4-12）"
    if (!/^[\w-]{43}=?$/.test(p.publicKey)) return "请填写 32 字节的 Base64URL 公钥"
    if (!validateHost(p.sni) || /^[\d.]+$/.test(p.sni) || p.sni.includes(":")) return "请填写有效的 SNI 域名"
    if (!/^(?:[a-f\d]{2}){0,8}$/i.test(p.shortId)) return "Short ID 最多 16 位十六进制字符，长度须为偶数"
  }
  return ""
}

function base64(value: string) {
  const binary = atob(value.replace(/-/g, "+").replace(/_/g, "/"))
  return new TextDecoder("utf-8", { fatal: true }).decode(Uint8Array.from(binary, c => c.charCodeAt(0)))
}

// 不把原始链接交给浏览器导航，也不将异常中的链接或密钥转给 UI。
function parse(raw: string): Profile {
  const match = /^(ss|vless):\/\/([^?#\s]+)(?:\?([^#\s]*))?(?:#(.*))?$/i.exec(raw.trim())
  if (!match || raw.length > 8192) fail("请粘贴一条 ss:// 或 vless:// 节点链接，不支持订阅网址或批量导入")
  const ss = match[1].toLowerCase() === "ss"
  const params = new URLSearchParams(match[3])
  const name = decodeURIComponent((match[4] || "").replace(/\+/g, " ")).trim()
  if (params.has("plugin")) fail("不支持带插件的节点链接")
  const legacy = ss && !match[2].includes("@")
  const authority = legacy ? base64(decodeURIComponent(match[2])) : match[2]
  const at = authority.lastIndexOf("@")
  if (at <= 0) fail("节点链接缺少认证信息或地址")
  const address = /^(?:\[([^\]]+)\]|([^:/@]+)):(\d+)\/?$/.exec(authority.slice(at + 1))
  if (!address) fail("请检查服务地址和端口，IPv6 地址须用方括号包裹")
  const common = { name, host: address[1] || address[2], port: address[3] }
  const user = legacy ? authority.slice(0, at) : decodeURIComponent(authority.slice(0, at))
  if (ss) {
    if (params.size) fail("不支持附带额外参数的 Shadowsocks 链接")
    const encoded = !user.includes(":")
    const auth = encoded ? base64(user) : user
    const split = auth.indexOf(":")
    if (split < 1) fail("缺少 Shadowsocks 加密方式或密码")
    const method = auth.slice(0, split)
    if ((legacy || encoded) && method.startsWith("2022-")) fail("Shadowsocks 2022 请使用百分号编码的明文格式")
    return { ...common, protocol: "Shadowsocks", method, password: auth.slice(split + 1) }
  }
  if (params.get("security") !== "reality") fail("只支持 security=reality 的 Vless 链接")
  if (params.get("flow") !== "xtls-rprx-vision") fail("只支持 flow=xtls-rprx-vision 的 Vless 链接")
  if (!["tcp", "raw"].includes(params.get("type") ?? "tcp") || (params.get("headerType") ?? "none") !== "none")
    fail("仅支持无额外封装的 TCP 传输")
  if ((params.get("encryption") ?? "none") !== "none") fail("仅支持 encryption=none")
  const keys = ["security", "flow", "type", "headerType", "encryption", "sni", "pbk", "sid", "fp", "spx"]
  params.forEach((_, k) => {
    if (!keys.includes(k) || params.getAll(k).length !== 1) fail("链接含不支持或重复的参数，请检查后重试")
  })
  return { ...common, protocol: "Vless", uuid: user, publicKey: params.get("pbk") || "",
    sni: params.get("sni") || "", shortId: params.get("sid") || "",
    fingerprint: params.get("fp") || "", spiderX: params.get("spx") || "" }
}

export function parseProfile(raw: string): Profile | string {
  try {
    const result = parse(raw)
    return validateProfile(result) || result
  } catch (error) {
    return error instanceof ProfileError ? error.message : "请检查链接中的 Base64 或百分号编码"
  }
}

export type ProfileMetadata = Omit<SavedProfile, "id"|"matchKey"|"endpointRev"|"localLineId"|"localReady">

export function editableProfile(p: ProfileMetadata): Profile {
  const common = { name: p.name, host: p.host, port: String(p.port) }
  return p.protocol === "Shadowsocks"
    ? { ...common, protocol: p.protocol, method: p.method ?? "", password: "" }
    : { ...common, protocol: p.protocol, uuid: "", publicKey: p.publicKey ?? "", sni: p.sni ?? "",
        shortId: p.shortId ?? "", fingerprint: p.fingerprint ?? "", spiderX: p.spiderX ?? "" }
}

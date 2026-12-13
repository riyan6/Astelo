import type { ExitNode, Line } from "./network"

export const proxyProtocols = ["Shadowsocks", "VLESS"]

// 旧分类、空值不会因字符串相同而匹配；SS 是 Shadowsocks 的历史简称。
export function proxyProtocol(value?: string): string {
  const key = value?.trim().toLowerCase()
  if (key === "ss") return "Shadowsocks"
  return proxyProtocols.find((p) => p.toLowerCase() === key) ?? ""
}

export function proxyProtocolLabel(value?: string): string {
  const protocol = proxyProtocol(value)
  return protocol === "VLESS" ? "Vless" : protocol
}

export function sameProtocol(line: Line | undefined, exit: ExitNode) {
  const protocol = proxyProtocol(line?.type)
  return !!protocol && protocol === proxyProtocol(exit.ipType)
}

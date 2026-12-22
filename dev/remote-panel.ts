import { request } from "node:https"
import type { OutgoingHttpHeaders } from "node:http"
import type { Plugin } from "vite"

export function panelOrigin(raw: string | undefined): string {
  const value = raw?.trim()
  if (!value) return ""
  try {
    const url = new URL(value)
    if (/^https:\/\/[^/\\?#]+\/?$/.test(value) && !url.username && !url.password) return url.origin
  } catch { /* fall through to the configuration hint */ }
  throw Error("管理端地址（.env.dev 的 BASE_URL）必须是 HTTPS 源站地址，不带账号、路径、查询或片段")
}

const subscription = /^\/clash\/[A-Za-z0-9_-]{43}\.(yaml|txt)$/
const session = "__Host-astral="

export function remotePanel(origin: string): Plugin {
  return {
    name: "astelo-local-panel",
    config: () => ({ server: { host: "localhost", cors: false } }),
    configResolved(config) {
      if (config.server.host !== "localhost" || config.server.cors !== false) {
        throw Error("远端管理模式仅允许 localhost；请移除 --host 和 --cors 参数")
      }
    },
    configureServer(server) {
      server.middlewares.use((req, res, next) => {
        const path = req.url ?? ""
        const admin = path.startsWith("/api/v1/")
        if (!admin && !subscription.test(path)) return next()
        const method = req.method ?? "GET"
        const read = method === "GET" || method === "HEAD"
        const scheme = server.config.server.https ? "https" : "http"
        const local = new URL(`${scheme}://localhost:${req.socket.localPort}`)
        const site = req.headers["sec-fetch-site"]
        const supplied = req.headers.origin
        const peer = req.socket.remoteAddress

        // 非只读请求必须来自正在浏览的这个本地端口，再转换为管理端原有的 Origin。
        if (!(peer === "127.0.0.1" || peer === "::1" || peer === "::ffff:127.0.0.1") ||
            req.headers.host !== local.host ||
            (site !== undefined && site !== "same-origin" && site !== "none") ||
            (supplied !== undefined && supplied !== local.origin) || (!read && supplied !== local.origin)) {
          res.writeHead(403).end()
          return
        }
        if (!admin && !read) { res.writeHead(405, { Allow: "GET, HEAD" }).end(); return }
        // 管理地址不能靠路径归一化跳到其他服务（例如 Agent 接口）。
        const pathname = path.split("?")[0]
        if (/[\\#]|%2[ef]|%5c/i.test(pathname) || pathname.split("/").some(s => s === "." || s === "..")) {
          res.writeHead(400).end()
          return
        }
        const headers: OutgoingHttpHeaders = {}
        for (const key of ["accept", "content-type", "content-length", "if-match", "idempotency-key", "x-csrf-token"]) {
          if (req.headers[key] !== undefined) headers[key] = req.headers[key]
        }
        if (supplied) headers.origin = origin
        if (admin) {
          // localhost 的 Cookie 不按端口隔离，只把 Astelo 自己的会话发给管理端。
          const cookie = req.headers.cookie?.split(";").map(c => c.trim()).find(c => c.startsWith(session))
          if (cookie) headers.cookie = cookie
        }
        const fail = () => {
          if (res.headersSent) res.destroy()
          else if (!res.destroyed) res.writeHead(502, { "Content-Type": "application/json" })
            .end(JSON.stringify({ message: "无法连接管理端，请检查公网地址、网络和 HTTPS 证书" }))
        }
        const upstream = request(origin, { method, path, headers, rejectUnauthorized: true }, reply => {
          const outgoing: OutgoingHttpHeaders = {}
          for (const key of ["content-type", "content-length", "content-encoding", "cache-control", "etag",
            "content-disposition", "referrer-policy", "x-content-type-options", "allow", "retry-after"]) {
            if (reply.headers[key] !== undefined) outgoing[key] = reply.headers[key]
          }
          const cookies = admin && reply.headers["set-cookie"]?.filter(c => c.startsWith(session))
          if (cookies && cookies.length) outgoing["set-cookie"] = cookies
          res.writeHead(reply.statusCode ?? 502, outgoing)
          reply.on("error", fail).pipe(res)
        })
        upstream.setTimeout(15_000, () => upstream.destroy(Error("timeout")))
        upstream.on("error", fail)
        res.on("close", () => upstream.destroy())
        req.pipe(upstream)
      })
    },
  }
}

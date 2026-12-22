import { useEffect, useMemo, useState } from "react"
import { PageLoadError } from "@/components/loading-screen"
import { Input } from "@/components/ui/input"
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table"
import { useGlobalLoading } from "@/lib/loading"
import { api } from "@/lib/network"

export function LogsPage() {
  type Item = { time: number; action: string; detail: string }
  const [logs, setLogs] = useState<Item[]>([])
  const [loaded, setLoaded] = useState(false)
  const [retry, setRetry] = useState(0)
  const [error, setError] = useState("")
  useEffect(() => {
    let active = true
    const load = () => {
      void api<{ items: Item[] }>("logs")
        .then((r) => {
          if (active) {
            setLogs(r.items)
            setError("")
            setLoaded(true)
          }
        })
        .catch((e) => {
          if (active) setError(e instanceof Error && e.message ? e.message : "读取操作日志失败")
        })
    }
    load()
    const timer = setInterval(() => {
      if (!document.hidden) load()
    }, 10000)
    return () => {
      active = false
      clearInterval(timer)
    }
  }, [retry])
  const [query, setQuery] = useState("")
  const [action, setAction] = useState("")
  const actions = useMemo(() => Array.from(new Set(logs.map((log) => log.action))), [logs])
  const filtered = logs
    .slice(0, 200)
    .filter(
      (log) =>
        (!action || log.action === action) &&
        `${log.action} ${log.detail}`.toLowerCase().includes(query.trim().toLowerCase()),
    )

  useGlobalLoading(!loaded && !error, "正在读取操作日志")

  if (!loaded) {
    if (error) {
      return (
        <PageLoadError
          message={error}
          onRetry={() => {
            setError("")
            setRetry((n) => n + 1)
          }}
        />
      )
    }
    return null
  }

  return (
    <div className="flex min-w-0 flex-col gap-5 p-3 @xl/main:p-5 @4xl/main:p-6">
      <section className="rounded-xl border bg-card">
        <div className="flex flex-wrap items-center gap-3 p-5">
          <div className="mr-auto">
            <h2 className="text-base font-semibold">操作记录</h2>
            <p className="mt-1 text-xs text-muted-foreground">
              {error || "服务端最近 200 条记录"} · 共 {logs.length} 条
            </p>
          </div>
          <Input
            type="search"
            aria-label="搜索操作记录"
            placeholder="搜索操作或内容"
            className="w-36 flex-auto @lg/main:max-w-56"
            value={query}
            onChange={(event) => setQuery(event.target.value)}
          />
          <select
            aria-label="筛选操作"
            value={action}
            onChange={(event) => setAction(event.target.value)}
            className="h-8 rounded-lg border border-input bg-background px-2 text-sm"
          >
            <option value="">全部操作</option>
            {actions.map((item) => (
              <option key={item} value={item}>
                {item}
              </option>
            ))}
          </select>
        </div>
        <Table>
          <TableHeader className="border-t bg-muted/50 [&_th]:text-xs [&_th]:text-muted-foreground">
            <TableRow>
              <TableHead className="hidden w-52 pl-5 @xl/main:table-cell">时间</TableHead>
              <TableHead className="w-28 pl-5 @xl/main:pl-2">操作</TableHead>
              <TableHead>内容</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {filtered.map((log, index) => (
              <TableRow key={`${log.time}-${index}`}>
                <TableCell className="hidden pl-5 text-muted-foreground @xl/main:table-cell">
                  {new Date(log.time).toLocaleString("zh-CN", { hour12: false })}
                </TableCell>
                <TableCell className="pl-5 @xl/main:pl-2">
                  {log.action}
                  <time className="mt-1 block w-20 text-xs whitespace-normal text-muted-foreground @xl/main:hidden">
                    {new Date(log.time).toLocaleString("zh-CN", { hour12: false })}
                  </time>
                </TableCell>
                <TableCell className="whitespace-normal break-all">{log.detail}</TableCell>
              </TableRow>
            ))}
            {!filtered.length && (
              <TableRow>
                <TableCell colSpan={3} className="h-24 text-center text-muted-foreground">
                  {logs.length ? "没有匹配的操作记录" : "暂无操作记录"}
                </TableCell>
              </TableRow>
            )}
          </TableBody>
        </Table>
      </section>
    </div>
  )
}

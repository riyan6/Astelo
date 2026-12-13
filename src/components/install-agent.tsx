import { useState } from "react"
import { CopyIcon, EllipsisIcon, Trash2Icon } from "lucide-react"
import { toast } from "sonner"
import { api, type Line } from "@/lib/network"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuSeparator, DropdownMenuTrigger } from "@/components/ui/dropdown-menu"
import { Drawer, DrawerContent, DrawerDescription, DrawerFooter, DrawerHeader, DrawerTitle } from "@/components/ui/drawer"

type Action = "install" | "redeploy" | "uninstall"
type Ticket = { command: string; expiresAt?: number }
type Props = {
  line: Line
  needsPort: boolean
  bound: boolean
  revision: number
  disabled: boolean
  remove: () => void
}

export function AgentMenu({ line, needsPort, bound, revision, disabled, remove }: Props) {
  const [busy, setBusy] = useState(false)
  const [dialog, setDialog] = useState<Action | null>(null)
  const [port, setPort] = useState("")
  const [fallback, setFallback] = useState<Ticket | null>(null)
  const labels = { install: "部署", redeploy: "部署", uninstall: "卸载" }
  const descriptions = {
    install: "10 分钟内有效，仅可绑定一次。重新生成会使旧命令失效，请勿分享。",
    redeploy: "仅在已绑定的原机重装或修复，不可迁移。执行可能中断当前连接。",
    uninstall: "仅在原机执行后停用并移除服务，保留配置、凭据和绑定。现有连接将断开。",
  }

  function close() {
    setDialog(null)
    setPort("")
    setFallback(null)
  }

  async function copy(action: Action) {
    if (busy || disabled) return
    setBusy(true)
    try {
      const ticket = fallback ?? await api<Ticket>(
        "lines/" + encodeURIComponent(line.id) + "/enrollment",
        "POST",
        action === "install" ? (needsPort ? { listenPort: Number(port) } : {}) : { action },
        { "If-Match": `"${revision}"` },
      )
      if (!ticket.command) throw Error("未获取到命令，请重试")
      if (ticket.expiresAt && ticket.expiresAt <= Date.now()) {
        close()
        throw Error("安装命令已过期，请重新复制")
      }
      try {
        await navigator.clipboard.writeText(ticket.command)
      } catch {
        setFallback(ticket)
        setDialog(action)
        return
      }
      close()
      toast.success("已复制 " + line.name + " 的 Agent " + labels[action] + "命令", {
        description: "未执行。" + descriptions[action],
        duration: 8000,
      })
    } catch (error) {
      toast.error(error instanceof Error ? error.message : "生成命令失败")
    } finally {
      setBusy(false)
    }
  }

  return (
    <>
      <DropdownMenu>
        <DropdownMenuTrigger aria-label={line.name + "更多操作"} render={<Button size="sm" variant="ghost" title="更多操作" />}>
          <EllipsisIcon /><span className="hidden @xl/main:inline">更多</span>
        </DropdownMenuTrigger>
        <DropdownMenuContent align="end" className="w-60">
          <DropdownMenuItem className="py-2" disabled={busy || disabled}
            onClick={() => bound ? void copy("redeploy") : needsPort ? setDialog("install") : void copy("install")}>
            <CopyIcon />
            <span>复制 Agent 部署命令<span className="block text-xs text-muted-foreground">
              {bound ? "原机重装或修复，不更换绑定" : "在入口 VPS 首次安装"}
            </span></span>
          </DropdownMenuItem>
          <DropdownMenuItem className="py-2" disabled={busy || disabled || !bound} onClick={() => void copy("uninstall")}>
            <CopyIcon />
            <span>复制 Agent 卸载命令<span className="block text-xs text-muted-foreground">
              {bound ? "执行后保留配置和绑定" : "仅限已绑定的线路"}
            </span></span>
          </DropdownMenuItem>
          <DropdownMenuSeparator />
          <DropdownMenuItem disabled={busy} variant="destructive" onClick={remove}><Trash2Icon />删除线路</DropdownMenuItem>
        </DropdownMenuContent>
      </DropdownMenu>
      <Drawer open={!!dialog} onOpenChange={(next) => { if (!next && !busy) close() }}>
        <DrawerContent>
          <DrawerHeader>
            <DrawerTitle>{dialog && labels[dialog]} Agent · {line.name}</DrawerTitle>
            <DrawerDescription className="break-all">
              {line.host} · 使用 root 执行。{dialog && descriptions[dialog]}
            </DrawerDescription>
          </DrawerHeader>
          <form
            className="grid gap-3 overflow-auto px-4 pb-4"
            onSubmit={(event) => { event.preventDefault(); if (dialog) void copy(dialog) }}
          >
            {fallback ? (
              <>
                <Label htmlFor={"cmd-" + line.id}>浏览器未允许自动复制，请手动复制或重试</Label>
                <textarea
                  id={"cmd-" + line.id}
                  className="min-h-32 w-full select-text rounded-md border p-2 font-mono text-xs"
                  value={fallback.command}
                  readOnly
                  spellCheck={false}
                  onFocus={(e) => e.target.select()}
                />
              </>
            ) : (
              <>
                <Label htmlFor={"port-" + line.id}>允许监听的端口</Label>
                <Input
                  id={"port-" + line.id}
                  type="number"
                  required
                  min={1}
                  max={65535}
                  value={port}
                  onChange={(e) => setPort(e.target.value)}
                />
                <p className="text-sm text-muted-foreground">
                  这条直连线路还没有转发。只允许所填端口，添加转发后才会监听。
                </p>
              </>
            )}
            <DrawerFooter className="px-0 pb-0">
              <Button type="submit" disabled={busy || disabled}>
                {fallback ? "重新复制" : "复制部署命令"}
              </Button>
              <Button type="button" variant="outline" onClick={close} disabled={busy}>关闭</Button>
            </DrawerFooter>
          </form>
        </DrawerContent>
      </Drawer>
    </>
  )
}

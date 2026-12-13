import { useState } from "react"
import { CopyIcon } from "lucide-react"
import { toast } from "sonner"
import { api, type Line } from "@/lib/network"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import {
  Drawer,
  DrawerContent,
  DrawerDescription,
  DrawerFooter,
  DrawerHeader,
  DrawerTitle,
} from "@/components/ui/drawer"

type Ticket = { command: string; expiresAt: number; ports: number[] }
type Props = { line: Line; needsPort: boolean; revision: number; disabled: boolean }

export function InstallAgent({ line, needsPort, revision, disabled }: Props) {
  const [busy, setBusy] = useState(false)
  const [open, setOpen] = useState(false)
  const [port, setPort] = useState("")
  const [fallback, setFallback] = useState<Ticket | null>(null)

  function close() {
    setOpen(false)
    setPort("")
    setFallback(null)
  }

  async function copy() {
    if (busy || disabled) return
    setBusy(true)
    try {
      const ticket = fallback ?? await api<Ticket>(
        "lines/" + line.id + "/enrollment",
        "POST",
        needsPort ? { listenPort: Number(port) } : {},
        { "If-Match": `"${revision}"` },
      )
      if (fallback && ticket.expiresAt <= Date.now()) {
        close()
        throw Error("安装命令已过期，请重新复制")
      }
      try {
        await navigator.clipboard.writeText(ticket.command)
      } catch {
        // 浏览器拒绝异步写入时，允许用户再次点击或手动全选同一条命令。
        setFallback(ticket)
        setOpen(true)
        return
      }
      close()
      toast.success("已复制 " + line.name + " 的安装命令", {
        description: "请在 " + line.host + " 上用 root 执行。10 分钟内有效，仅可绑定一次，请勿分享。",
        duration: 8000,
      })
    } catch (error) {
      toast.error(error instanceof Error ? error.message : "生成安装命令失败")
    } finally {
      setBusy(false)
    }
  }

  return (
    <>
      <Button
        className="mt-1"
        size="xs"
        variant="outline"
        disabled={busy || disabled}
        title={"在 " + line.host + " 上安装 Agent，重新复制会使旧命令失效"}
        onClick={() => needsPort ? setOpen(true) : void copy()}
      >
        <CopyIcon />
        {busy ? "正在生成…" : "复制安装命令"}
      </Button>
      <Drawer open={open} onOpenChange={(next) => { if (!next && !busy) close() }}>
        <DrawerContent>
          <DrawerHeader>
            <DrawerTitle>安装 Agent · {line.name}</DrawerTitle>
            <DrawerDescription className="break-all">
              {line.host} · 使用 root 执行。命令 10 分钟内有效，重新生成会使旧命令失效。
            </DrawerDescription>
          </DrawerHeader>
          <form
            className="grid gap-3 overflow-auto px-4 pb-4"
            onSubmit={(event) => { event.preventDefault(); void copy() }}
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
                {fallback ? "重新复制" : "复制安装命令"}
              </Button>
              <Button type="button" variant="outline" onClick={close} disabled={busy}>关闭</Button>
            </DrawerFooter>
          </form>
        </DrawerContent>
      </Drawer>
    </>
  )
}

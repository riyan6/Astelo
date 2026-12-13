import { useState } from "react"
import { CopyIcon } from "lucide-react"
import { toast } from "sonner"
import { api, endpoint, useNetwork, type ExitNode } from "@/lib/network"
import { Button } from "./ui/button"
import { Drawer, DrawerContent, DrawerDescription, DrawerHeader, DrawerTitle } from "./ui/drawer"

// 只有主控识别出的本机地址才会进入这里。前端不解析域名，也不能代替 Agent 确认端口。
export function LocalExit({ exit }: { exit: ExitNode }) {
  const { lines, lineStates, revision, busy, storageError } = useNetwork()
  const [pending, setPending] = useState(false)
  const [manual, setManual] = useState("")
  const owner = lines.find((l) => l.id === exit.localLineId)
  const state = lineStates.find((s) => s.lineId === owner?.id)
  if (!owner || exit.protocol !== "TCP") return null
  if (exit.localReady)
    return <span className="block truncate text-xs text-muted-foreground">本机 · {owner.name}</span>
  if (!state?.agentBound || state.retirementPending)
    return <span className="block truncate text-xs text-muted-foreground">请先在 {owner.name} 安装 Agent</span>

  const instructions = `在「${owner.name}」原机终端执行，核对后输入端口 ${exit.port}。可能重启 Agent。`
  async function copy() {
    if (!owner || busy || pending || storageError) return
    setPending(true)
    try {
      const result = await api<{ command: string }>(
        "lines/" + encodeURIComponent(owner.id) + "/enrollment",
        "POST",
        { action: "authorize-local", host: exit.host, port: exit.port },
        { "If-Match": `"${revision}"` },
      )
      if (Object.keys(result).length !== 1 || typeof result.command !== "string" || !result.command)
        throw Error("未取得本机授权命令，请检查管理端版本")
      try {
        await navigator.clipboard.writeText(result.command)
      } catch {
        setManual(result.command)
        return
      }
      toast.success("已复制本机授权命令，未执行", { description: instructions, duration: 9000 })
    } catch (e) {
      toast.error(e instanceof Error ? e.message : "获取授权命令失败")
    } finally {
      setPending(false)
    }
  }
  return (
    <>
      <Button
        size="xs"
        variant="outline"
        className="mt-1 flex"
        aria-label={exit.name + "复制本机授权命令"}
        title={instructions}
        disabled={busy || pending || !!storageError}
        onClick={copy}
      >
        <CopyIcon />{pending ? "获取中…" : "待本机授权 · 复制命令"}
      </Button>
      <Drawer open={!!manual} onOpenChange={(open) => { if (!open) setManual("") }}>
        <DrawerContent>
          <DrawerHeader>
            <DrawerTitle>手动复制本机授权命令</DrawerTitle>
            <DrawerDescription className="break-all">
              {endpoint(exit.host, exit.port)} · {instructions}
            </DrawerDescription>
          </DrawerHeader>
          <textarea
            aria-label="本机授权命令"
            spellCheck={false}
            className="mx-4 min-h-32 select-text rounded-md border p-2 font-mono text-xs"
            value={manual}
            readOnly
            onFocus={(e) => e.target.select()}
          />
          <Button variant="outline" className="m-4" onClick={() => setManual("")}>关闭</Button>
        </DrawerContent>
      </Drawer>
    </>
  )
}

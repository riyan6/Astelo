import { useState, type FormEvent } from "react"
import { CopyIcon, LinkIcon, PlusIcon, PencilIcon, Trash2Icon } from "lucide-react"
import { toast } from "sonner"
import type { SavedProfile } from "@/lib/profile-targets"
import { api, endpoint, write, useNetwork, type ExitNode } from "@/lib/network"
import { copyLink } from "@/lib/copy-link"
import { blankProfile, editableProfile, parseProfile, validateProfile } from "@/lib/exit-profiles"
import { ProfileFields, ProfileLinkField } from "./proxy-profile-fields"
import { Badge } from "./ui/badge"
import { Button } from "./ui/button"
import { Sheet, SheetContent, SheetHeader, SheetTitle } from "./ui/sheet"

export function ExitProfiles({ node, onClose }: { node: ExitNode; onClose: () => void }) {
  const { revision, busy } = useNetwork()
  const items = node.profiles ?? []
  const [screen, setScreen] = useState<"list" | "paste" | "manual" | "review" | "edit">("list")
  const [editId, setEditId] = useState("")
  const [rev, setRev] = useState(revision)
  const [deleting, setDeleting] = useState("")
  const [exporting, setExporting] = useState(false)
  const [raw, setRaw] = useState("")
  const [error, setError] = useState("")
  const initialType = items[0]?.protocol ?? "Shadowsocks"
  const [draft, setDraft] = useState(() => blankProfile(node, initialType))

  function reset(next: "list" | "paste" | "manual" = "list") {
    setError("")
    setRaw("")
    setEditId(""); setRev(revision)
    setDeleting("")
    setDraft(blankProfile(node, initialType))
    setScreen(next)
  }

  async function submit(e: FormEvent) {
    e.preventDefault()
    if (screen === "paste") {
      const parsed = parseProfile(raw)
      if (typeof parsed === "string") return setError(parsed)
      setDraft(parsed)
      setRaw("")
      setError("")
      setScreen("review")
      return
    }
    const cleaned = { ...draft, name: draft.name.trim(), host: draft.host.trim(), port: draft.port.trim() }
    const message = validateProfile(cleaned, !!editId)
    if (message) return setError(message)
    try {
      await write(editId ? "profiles/" + editId : "profiles", editId ? "PUT" : "POST",
        { ...cleaned, exitId: node.id, port: +cleaned.port }, rev)
      reset()
    } catch (err) {
      setError(err instanceof Error ? err.message : "保存失败")
    }
  }

  async function exportLink(p: SavedProfile) {
    setExporting(true)
    try {
      const pending = api<{ link: string }>("profiles/" + encodeURIComponent(p.id) + "/export", "POST", {})
      const manual = await copyLink(pending.then(result => result.link))
      if (manual) window.prompt("浏览器未允许自动复制，请手动复制该协议链接", manual)
      else toast.success(p.protocol + " 协议链接已复制")
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "导出失败")
    } finally {
      setExporting(false)
    }
  }

  function edit(p: SavedProfile) {
    setDraft(editableProfile(p))
    setEditId(p.id)
    setRev(revision)
    setScreen("edit")
    setDeleting("")
  }



  return (
    <Sheet open onOpenChange={open => { if (!open) onClose() }}>
      <SheetContent className="gap-0 data-[side=right]:w-full data-[side=right]:sm:max-w-md">
        <SheetHeader className="shrink-0 border-b pr-11">
          <SheetTitle className="break-all">{node.name} · 落地协议</SheetTitle>
        </SheetHeader>
        {screen === "list" ? (
          <section className="min-h-0 flex-1 overflow-y-auto p-4">
            <div className="mb-4 flex flex-wrap items-center gap-2">
              <h3 className="mr-auto text-sm font-medium">已添加 {items.length} 条</h3>
              <Button variant="outline" size="sm" onClick={() => reset("manual")}><PlusIcon/>手动录入</Button>
              <Button size="sm" onClick={() => reset("paste")}><LinkIcon/>粘贴链接</Button>
            </div>
            {!items.length && (
              <div className="rounded-xl border border-dashed px-3 py-8 text-center">
                <p className="text-sm font-medium">还没有协议</p>
                <p className="mt-1 text-xs text-muted-foreground">可添加多条 Shadowsocks 和 Vless（REALITY · Vision）</p>
              </div>
            )}
            {items.map((p, i) => (
              <div key={p.id} className="mb-2 flex items-center gap-1 rounded-xl border px-3 py-3 text-sm">
                <div className="min-w-0 flex-1">
                  <div className="flex items-center gap-2">
                    <Badge variant="secondary">{p.protocol}</Badge>
                    <span className="truncate font-medium">{p.name || "配置 " + (i + 1)}</span>
                  </div>
                  <p className="mt-1 break-all text-xs text-muted-foreground">
                    {endpoint(p.host, +p.port)} · {p.protocol === "Vless" ? "REALITY · Vision" : p.method}
                  </p>
                </div>
                {deleting === p.id ? <>
                  <Button size="xs" variant="ghost" onClick={() => setDeleting("")}>取消</Button>
                  <Button size="xs" variant="destructive" disabled={busy} onClick={async () => {
                    try { await write("profiles/" + p.id, "DELETE", undefined, rev); setDeleting("") }
                    catch (err) { toast.error(err instanceof Error ? err.message : "删除失败") }
                  }}>确定删除</Button>
                </> : <>
                  <Button size="icon-sm" variant="ghost" title="导出协议链接" aria-label={"导出协议链接 " + (i + 1)}
                    disabled={busy || exporting} onClick={() => void exportLink(p)}><CopyIcon/></Button>
                  <Button size="icon-sm" variant="ghost" aria-label={"编辑协议 " + (i + 1)} onClick={() => {
                    edit(p)
                  }}><PencilIcon/></Button>
                  <Button size="icon-sm" variant="ghost" aria-label={"删除协议 " + (i + 1)} onClick={() => {setRev(revision);setDeleting(p.id)}}><Trash2Icon/></Button>
                </>}
              </div>
            ))}
          </section>
        ) : (
          <form className="flex min-h-0 flex-1 flex-col text-sm" autoComplete="off" onSubmit={submit} onChange={() => setError("")}>
            <div key={screen} className="min-h-0 flex-1 space-y-4 overflow-y-auto p-4">
              <h3 className="font-semibold">{{ paste: "粘贴链接", manual: "手动录入", review: "核对导入信息", edit: "编辑协议" }[screen]}</h3>
              {screen === "paste" ? <ProfileLinkField raw={raw} setRaw={setRaw}/> :
                <ProfileFields draft={draft} setDraft={setDraft} allowProtocolChange={screen === "manual"} editing={!!editId}/>}
            </div>
            <div className="shrink-0 space-y-2 border-t p-4">
              {error && <p role="alert" className="text-sm text-destructive">{error}</p>}
              <div className="flex justify-end gap-2">
                <Button type="button" variant="outline" onClick={() => reset()}>取消</Button>
                <Button type="submit" disabled={busy}>{screen === "paste" ? "解析链接" : "保存协议"}</Button>
              </div>
            </div>
          </form>
        )}
      </SheetContent>
    </Sheet>
  )
}

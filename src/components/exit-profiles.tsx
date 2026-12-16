import { useState, type FormEvent } from "react"
import { CopyIcon, LinkIcon, PlusIcon, PencilIcon, Trash2Icon } from "lucide-react"
import { toast } from "sonner"
import type { SavedProfile } from "@/lib/profile-targets"
import { api, endpoint, write, useNetwork, type ExitNode } from "@/lib/network"
import { copyLink } from "@/lib/copy-link"
import { blankProfile, methods, parseProfile, validateProfile, type Protocol } from "@/lib/exit-profiles"
import { Badge } from "./ui/badge"
import { Button } from "./ui/button"
import { Input } from "./ui/input"
import { Sheet, SheetContent, SheetHeader, SheetTitle } from "./ui/sheet"

const selectClass = "h-8 w-full min-w-0 rounded-lg border border-input bg-background px-2 text-sm"
const protocols: Protocol[] = ["Shadowsocks", "Vless"]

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
    const common = { name: p.name, host: p.host, port: String(p.port) }
    setDraft(p.protocol === "Shadowsocks"
      ? { ...common, protocol: p.protocol, method: p.method ?? "", password: "" }
      : { ...common, protocol: p.protocol, uuid: "", publicKey: p.publicKey ?? "", sni: p.sni ?? "",
          shortId: p.shortId ?? "", fingerprint: p.fingerprint ?? "", spiderX: p.spiderX ?? "" })
    setEditId(p.id)
    setRev(revision)
    setScreen("edit")
    setDeleting("")
  }

  function field(label: string, value: string, change: (value: string) => void, placeholder = "", secret = false) {
    return (
      <label className="grid min-w-0 gap-1.5 font-medium">
        {label}
        <Input value={value} className="font-normal" placeholder={secret && editId ? "留空沿用原值" : placeholder} spellCheck={false}
          type={secret ? "password" : "text"} autoComplete={secret ? "new-password" : "off"}
          onChange={e => change(e.target.value)} />
      </label>
    )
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
              {screen === "paste" ? <>
                <label className="grid min-w-0 gap-2 font-medium">
                  单个节点链接
                  <Input type="password" autoComplete="new-password" value={raw} maxLength={8192} placeholder="ss:// 或 vless://" onChange={e => setRaw(e.target.value)} />
                </label>
                <p className="text-xs leading-5 text-muted-foreground">仅在本页解析，不访问订阅网址。Vless 仅支持 REALITY + Vision。</p>
              </> : <>
                <div className="grid grid-cols-2 gap-3">
                  <label className="grid min-w-0 gap-1.5 font-medium">协议类型
                    <select className={selectClass} value={draft.protocol} disabled={screen !== "manual"} onChange={e => {
                      const base = blankProfile(node, e.target.value as Protocol)
                      setDraft({ ...base, name: draft.name, host: draft.host, port: draft.port })
                    }}>
                      {protocols.map(p => <option key={p}>{p}</option>)}
                    </select>
                  </label>
                  {field("名称（可选）", draft.name, name => setDraft({ ...draft, name }), "区分不同配置")}
                </div>
                <div className="grid grid-cols-[minmax(0,1fr)_6rem] gap-3">
                  {field("服务地址", draft.host, host => setDraft({ ...draft, host }))}
                  {field("服务端口", draft.port, port => setDraft({ ...draft, port }))}
                </div>
                {draft.protocol === "Shadowsocks" ? <>
                  <label className="grid gap-1.5 font-medium">加密方式
                    <select className={selectClass} value={draft.method} onChange={e => setDraft({ ...draft, method: e.target.value })}>
                      {methods.map(m => <option key={m}>{m}</option>)}
                    </select>
                  </label>
                  {field("密码", draft.password, password => setDraft({ ...draft, password }),
                    draft.method.startsWith("2022-") ? "Base64 密钥" : "输入密码", true)}
                </> : <>
                  <div className="flex flex-wrap gap-2"><Badge variant="secondary">REALITY</Badge><Badge variant="outline">xtls-rprx-vision</Badge></div>
                  {field("UUID", draft.uuid, uuid => setDraft({ ...draft, uuid }), "输入 UUID", true)}
                  {field("REALITY 公钥", draft.publicKey, publicKey => setDraft({ ...draft, publicKey }), "Base64URL 公钥")}
                  {field("SNI", draft.sni, sni => setDraft({ ...draft, sni }), "edge.example")}
                  <div className="grid grid-cols-2 gap-3">
                    {field("Short ID（可选）", draft.shortId, shortId => setDraft({ ...draft, shortId }))}
                    {field("指纹（可选）", draft.fingerprint, fingerprint => setDraft({ ...draft, fingerprint }), "chrome")}
                  </div>
                  {field("SpiderX（可选）", draft.spiderX, spiderX => setDraft({ ...draft, spiderX }))}
                </>}
              </>}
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

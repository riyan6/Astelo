import { useEffect, useRef, useState } from "react"
import { useTheme } from "next-themes"
import { toast } from "sonner"
import { Input } from "@/components/ui/input"
import { Button } from "@/components/ui/button"
import { api, devSubscriptionDomain, write } from "@/lib/network"

export function SettingsPage() {
  const { theme, setTheme } = useTheme()
  const input = useRef<HTMLInputElement>(null)

  const [domain, setDomain] = useState("")
  const [savedDomain, setSavedDomain] = useState<string>()
  const [localOnly, setLocalOnly] = useState(false)
  const [saving, setSaving] = useState(false)

  useEffect(() => {
    let active = true
    api<{ domain: string }>("clash/domain").catch(error => {
      if (import.meta.env.DEV && import.meta.env.ASTELO_PUBLIC_LINK_ORIGIN &&
          error.status === 404 && error.code === "NOT_FOUND") {
        return { domain: devSubscriptionDomain(), local: true }
      }
      throw error
    }).then(result => {
      if (!active) return
      setLocalOnly("local" in result)
      setDomain(result.domain)
      setSavedDomain(result.domain)
    }).catch(error => {
      if (active) toast.error("读取加速订阅域名失败，" + error.message)
    })
    return () => { active = false }
  }, [])

  async function saveDomain() {
    setSaving(true)
    try {
      const value = domain.trim().toLowerCase()
      const result = localOnly
        ? { domain: devSubscriptionDomain(value) }
        : await api<{ domain: string }>("clash/domain", "PUT", { domain: value })
      setDomain(result.domain)
      setSavedDomain(result.domain)
      toast.success(result.domain ? "加速订阅域名已保存" : "加速订阅域名已清空")
    } catch (error) {
      toast.error(error instanceof Error ? error.message : "保存失败")
    } finally {
      setSaving(false)
    }
  }

  async function exportData() {
    try {
      const data = JSON.stringify(await api("backup"))
      const url = URL.createObjectURL(new Blob([data], { type: "application/json" }))
      const anchor = document.createElement("a")
      anchor.href = url
      anchor.download = "astelo-backup.json"
      anchor.click()
      URL.revokeObjectURL(url)
    } catch (e) {
      toast.error(String(e))
    }
  }

  async function importData(file: File) {
    try {
      if (file.size > 5 * 1024 * 1024) throw new Error("备份文件不能超过 5 MB")
      const data: unknown = JSON.parse(await file.text())
      const preview = await api<{
        revision: number
        warnings: string[]
        counts: Record<string, number>
      }>("restore/validate", "POST", data)
      if (
        !confirm(
          JSON.stringify(preview.counts) + "\n" + preview.warnings.join("\n") + "\n确认恢复至空配置？",
        )
      )
        return
      await write("restore", "POST", data, preview.revision)
    } catch (error) {
      toast.error(
        error instanceof SyntaxError
          ? "文件不是有效的 JSON"
          : error instanceof Error
            ? error.message
            : "恢复失败",
      )
    }
  }

  return (
    <div className="flex min-w-0 flex-col gap-5 p-3 @xl/main:p-5 @4xl/main:p-6">
      <p className="text-sm text-muted-foreground">主题保存在本机，业务配置由管理服务器保存。</p>
      <section className="rounded-xl border bg-card p-5">
        <h2 className="text-base font-semibold">外观</h2>
        <p className="mt-1 text-sm text-muted-foreground">选择界面的显示模式。</p>
        <div className="mt-4 flex flex-wrap gap-2" role="group" aria-label="主题模式">
          {[
            ["light", "浅色"],
            ["dark", "深色"],
            ["system", "自动"],
          ].map(([value, label]) => (
            <Button
              key={value}
              type="button"
              variant={theme === value ? "default" : "outline"}
              aria-pressed={theme === value}
              onClick={() => setTheme(value)}
            >
              {label}
            </Button>
          ))}
        </div>
      </section>
      <section className="rounded-xl border bg-card p-5">
        <h2 className="text-base font-semibold"><label htmlFor="acceleration-domain">加速订阅域名</label></h2>
        <p className="mt-1 text-sm text-muted-foreground">
          仅用于「订阅管理 → 更多」中的加速订阅链接。请使用你控制的域名，开启 HTTPS 并将 /clash/ 转发到管理端。
        </p>
        <form className="mt-4 flex max-w-md items-center gap-2" onSubmit={event => {
          event.preventDefault()
          void saveDomain()
        }}>
          <Input id="acceleration-domain" placeholder="aa.com" autoCapitalize="none" spellCheck={false}
            value={domain} disabled={saving || savedDomain === undefined}
            onChange={event => setDomain(event.target.value)} />
          <Button type="submit" disabled={saving || savedDomain === undefined || domain.trim() === savedDomain}>
            {saving ? "保存中…" : "保存"}
          </Button>
        </form>
        <p className="mt-2 text-xs text-muted-foreground">{localOnly
          ? "当前管理端尚未支持此设置，测试域名仅保存在本浏览器。升级管理端后请重新设置。"
          : "只填域名，清空后保存即可停用加速复制。"}</p>
      </section>
      <section className="rounded-xl border bg-card p-5">
        <h2 className="text-base font-semibold">数据备份</h2>
        <p className="mt-1 text-sm text-muted-foreground">
          未录入落地协议时可导出 JSON。含协议配置时，请备份 SQLite 数据库和原签名密钥。
        </p>
        <div className="mt-4 flex flex-wrap gap-2">
          <Button variant="outline" onClick={exportData}>
            导出 JSON
          </Button>
          <Button variant="outline" onClick={() => input.current?.click()}>
            恢复备份
          </Button>
          <input
            ref={input}
            type="file"
            accept=".json,application/json"
            className="sr-only"
            aria-label="选择备份文件"
            onChange={(event) => {
              const file = event.target.files?.[0]
              event.target.value = ""
              if (file) void importData(file)
            }}
          />
        </div>
      </section>
    </div>
  )
}

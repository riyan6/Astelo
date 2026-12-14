import { useRef } from "react"
import { useTheme } from "next-themes"
import { toast } from "sonner"
import { Button } from "@/components/ui/button"
import { api, write } from "@/lib/network"

export function SettingsPage() {
  const { theme, setTheme } = useTheme()
  const input = useRef<HTMLInputElement>(null)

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

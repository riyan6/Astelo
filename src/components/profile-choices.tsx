import { Link } from "react-router-dom"
import { toast } from "sonner"
import { endpoint, type Line } from "@/lib/network"
import { unavailable, differences, differentKeys, selectionError, type Target } from "@/lib/profile-targets"
import { Button } from "./ui/button"
import { NodeFlag } from "./node-flag"

export function ProfileChoices({ line, options, ids, onChange }: {
  line?: Line; options: Target[]; ids: string[]; onChange: (ids: string[]) => void
}) {
  const active = options.find(x => x.profileId === ids[0])
  const selected = options.filter(x => ids.includes(x.profileId))
  const eligible = (x: Target) => !unavailable(line, x)
  // 首选前展示完整清单，首选后只保留匹配项。旧选择即使失效也能取消。
  const choices = !active ? options : options.filter(x =>
    ids.includes(x.profileId) || (eligible(x) && !differences(active, x).length))
  const issue = ids.length ? selectionError(line, ids, options) : ""

  function toggle(x: Target) {
    if (ids.includes(x.profileId)) return onChange(ids.filter(id => id !== x.profileId))
    if (!line) return toast.error("请先选择入口线路")
    if (!eligible(x)) return toast.error(unavailable(line, x))
    onChange([...ids, x.profileId])
  }

  return (
    <fieldset aria-labelledby="profile-count" className="grid min-w-0 gap-2">
      <div className="flex items-center justify-between gap-2">
        <span className="text-sm font-medium" id="profile-count">落地协议 · 已选 {ids.length} 条</span>
        {ids.length > 0 && <Button type="button" size="xs" variant="ghost" onClick={() => onChange([])}>清空选择</Button>}
      </div>
      {issue && <p role="alert" className="text-xs text-destructive">{issue}</p>}
      {!line ? <p className="text-xs text-muted-foreground">请先选择入口线路，再勾选落地协议。</p>
        : !options.some(eligible) ? <p className="text-sm text-muted-foreground">暂无可选的落地协议，请在
          <Link to="/exits" className="underline">落地管理</Link>添加对应的 TCP 配置。</p>
        : <p className="text-xs leading-5 text-muted-foreground">
            {active ? "仅显示匹配的 " + active.profileType + " 配置，端口可不同。" : "首选决定本条转发的协议，之后只显示匹配项。"}
          </p>}
      {differentKeys(selected) && <p role="status" className="text-xs text-amber-600">公钥不同，原客户端配置可能连不上。</p>}
      {choices.length > 0 && (
        <div className="max-h-72 divide-y overflow-y-auto rounded-lg border">
          {choices.map(x => {
            const checked = ids.includes(x.profileId)
            const current = ids[0] === x.profileId
            return (
              <div key={x.profileId} className="flex items-center gap-1 px-2 hover:bg-muted/40">
                <label className="flex min-w-0 flex-1 cursor-pointer items-center gap-2 py-2">
                  <input type="checkbox" className="shrink-0 accent-primary" checked={checked} onChange={() => toggle(x)} />
                  <NodeFlag region={x.region} className="size-4 shrink-0" />
                  <span className="min-w-0">
                    <span className="block truncate text-sm">{x.name} · {x.profileName}</span>
                    <span className="block truncate text-xs text-muted-foreground">{x.profileType} · {endpoint(x.host, x.port)}{x.localLineId && (x.localReady ? " · 本机" : " · 等待 Agent")}</span>
                  </span>
                </label>
                {current ? <span className="text-xs font-medium text-emerald-600">当前落地</span>
                  : checked && <Button type="button" size="xs" variant="outline" onClick={() => onChange([x.profileId, ...ids.filter(id => id !== x.profileId)])}>设为当前</Button>}
              </div>
            )
          })}
        </div>
      )}
    </fieldset>
  )
}

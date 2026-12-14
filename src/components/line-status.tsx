import { stateText, useNetwork, write, type ForwardRule } from "@/lib/network"
import { toast } from "sonner"
export function LineStatus({ rule }: { rule: ForwardRule }) {
  const { lineStates, lines, exits, storageError } = useNetwork()
  const s = lineStates.find((x) => x.lineId === rule.lineId)
  const l = lines.find((x) => x.id === rule.lineId)
  const applied = s?.appliedListeners?.find((r) => r.ruleId === rule.id)
  if (storageError) return <span className="text-xs">上次确认 · 状态未知</span>
  const target = exits.find((x) => x.id === rule.exitId)
  if (
    rule.enabled &&
    applied?.port === rule.port &&
    applied.exitId === rule.exitId &&
    (rule.profileId ? applied.exitUid === rule.profileId : applied.endpointRev === target?.endpointRev) &&
    l?.agent === "在线" &&
    s?.runtime === "ready" &&
    s.sync !== "applied"
  )
    return <span className="text-xs">上次确认一致</span>
  return <span className="text-xs">{!rule.enabled && !applied ? "已停用" : stateText(s, l)}</span>
}
export function PendingLines() {
  const { lineStates, lines, revision } = useNetwork()
  return lineStates.map((s) => {
    const line = lines.find((l) => l.id === s.lineId)
    if (s.sync === "applied" && line?.agent === "在线" && !s.retirementPending) return null
    return (
      <div
        key={s.lineId}
        className="mx-4 mt-2 rounded-lg border bg-muted/40 px-3 py-2 text-xs break-all"
      >
        <strong>
          {line?.name} · {stateText(s, line)}
        </strong>{" "}
        · 期望 v{s.desiredRev} · 上次确认 {s.appliedRev === null ? "暂无" : "v" + s.appliedRev}
        {s.lastSeen && " · " + new Date(s.lastSeen).toLocaleString()}
        {s.appliedListeners?.map((r) => (
          <div key={r.ruleId}>
            :{r.port} → {r.exitId} · {r.host} :{r.targetPort}
          </div>
        ))}
        {s.failedRev !== null && (
          <button
            className="underline"
            onClick={() =>
              void write(
                "lines/" + s.lineId + "/retry",
                "POST",
                { failedRev: s.failedRev },
                revision,
              ).catch((e) => toast.error(String(e)))
            }
          >
            重试 {s.errorCode}
          </button>
        )}
      </div>
    )
  })
}

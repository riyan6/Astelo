import { toast } from "sonner"

import { Button } from "@/components/ui/button"
import { endpoint, useNetwork, write, type ExitNode } from "@/lib/network"

type Props = {
  exit: ExitNode
  revision: number
  onApproved?: (revision: number) => void
}

export function ApproveExit({ exit, revision, onApproved }: Props) {
  const { busy, panelApproval } = useNetwork()
  if (!panelApproval || exit.approved || exit.protocol !== "TCP" || !exit.approvalDigest) return null

  async function approve() {
    const { id, host, port, endpointRev, approvalDigest } = exit
    const address = endpoint(host, port)
    if (
      !window.confirm(
        `确认授权 TCP 落地？\n\n${address}\n编号：${id} · 分组：${exit.compatGroup}\n\n` +
          "使用同一公钥的所有入口均可使用此目标。请确认地址和端口无误。",
      )
    ) return
    try {
      const next = await write(
        "exits/" + id + "/approve",
        "POST",
        { host, port, endpointRev, digest: approvalDigest },
        revision,
      )
      onApproved?.(next)
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "审核失败，请重试")
    }
  }

  return (
    <Button
      type="button"
      variant={onApproved ? "outline" : "link"}
      size="xs"
      disabled={busy}
      aria-label={`审核落地 ${exit.name}`}
      onClick={approve}
    >
      审核落地
    </Button>
  )
}

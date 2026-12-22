import { useId } from "react"

import { Button } from "@/components/ui/button"
import { useGlobalLoading, useLoadingState } from "@/lib/loading"
import { cn } from "@/lib/utils"

export function GlobalLoadingOverlay() {
  const { active, visible, label, opaque } = useLoadingState()
  const labelId = useId()

  if (!visible) return null

  return (
    <div
      role="status"
      aria-live="polite"
      aria-busy={active}
      aria-hidden={!active || undefined}
      data-active={active ? "true" : "false"}
      data-opaque={opaque ? "true" : "false"}
      className={cn(
        "global-loading-overlay fixed inset-0 z-60 flex items-center justify-center",
        opaque ? "bg-background" : "bg-background/70 supports-backdrop-filter:backdrop-blur-sm",
        active ? "pointer-events-auto opacity-100" : "pointer-events-none opacity-0",
      )}
    >
      <div className="flex min-w-36 flex-col items-center gap-3 rounded-2xl border bg-card/95 px-7 py-5 shadow-lg">
        <progress aria-labelledby={labelId} className="loading-spinner" />
        <span id={labelId} className="text-xs font-medium tracking-wide text-muted-foreground">
          {label}
        </span>
      </div>
    </div>
  )
}

export function GlobalLoadingFallback({
  label = "正在加载页面",
  opaque = false,
}: {
  label?: string
  opaque?: boolean
}) {
  useGlobalLoading(true, label, { opaque })
  return opaque ? <div className="min-h-svh bg-background" /> : null
}

export function LoadingScreen({
  fullscreen = false,
  label = "正在加载",
  className,
}: {
  fullscreen?: boolean
  label?: string
  className?: string
}) {
  const labelId = useId()

  return (
    <div
      role="status"
      aria-live="polite"
      aria-busy="true"
      className={cn(
        "flex flex-col items-center justify-center gap-3 bg-background",
        fullscreen ? "min-h-svh w-full" : "min-h-64 flex-1",
        className,
      )}
    >
      <progress aria-labelledby={labelId} className="loading-spinner" />
      <span id={labelId} className="text-xs font-medium tracking-wide text-muted-foreground">
        {label}
      </span>
    </div>
  )
}

export function PageLoadError({
  message,
  onRetry,
  fullscreen = false,
}: {
  message: string
  onRetry: () => void
  fullscreen?: boolean
}) {
  return (
    <div
      className={cn(
        "flex items-center justify-center bg-background p-6",
        fullscreen ? "min-h-svh w-full" : "min-h-64 flex-1",
      )}
    >
      <div className="flex max-w-sm flex-col items-center gap-3 rounded-xl border bg-card p-6 text-center">
        <p role="alert" className="text-sm text-destructive">
          {message}
        </p>
        <Button variant="outline" size="sm" onClick={onRetry}>
          重试
        </Button>
      </div>
    </div>
  )
}

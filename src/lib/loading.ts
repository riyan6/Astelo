import { useLayoutEffect, useSyncExternalStore } from "react"

export type LoadingSnapshot = {
  active: boolean
  visible: boolean
  label: string
  opaque: boolean
}

type Entry = {
  id: symbol
  label: string
  opaque: boolean
}

const DEFAULT_LABEL = "正在加载"
const HIDE_DELAY_MS = 160

const entries: Entry[] = []
const listeners = new Set<() => void>()
let hideTimer: number | undefined
let snapshot: LoadingSnapshot = {
  active: false,
  visible: false,
  label: DEFAULT_LABEL,
  opaque: false,
}

function emit() {
  listeners.forEach((listener) => listener())
}

function subscribe(listener: () => void) {
  listeners.add(listener)
  return () => {
    listeners.delete(listener)
  }
}

function getSnapshot() {
  return snapshot
}

function prefersReducedMotion() {
  return typeof window !== "undefined" && window.matchMedia?.("(prefers-reduced-motion: reduce)").matches
}

export function beginLoading(label = DEFAULT_LABEL, options?: { opaque?: boolean }): () => void {
  if (hideTimer !== undefined) {
    window.clearTimeout(hideTimer)
    hideTimer = undefined
  }

  const entry: Entry = {
    id: Symbol(),
    label: label || DEFAULT_LABEL,
    opaque: Boolean(options?.opaque),
  }
  entries.push(entry)

  snapshot = {
    active: true,
    visible: true,
    label: entry.label,
    opaque: entries.some((item) => item.opaque),
  }
  emit()

  let closed = false
  return () => {
    if (closed) return
    closed = true

    const index = entries.findIndex((item) => item.id === entry.id)
    if (index === -1) return
    entries.splice(index, 1)

    if (entries.length > 0) {
      const latest = entries[entries.length - 1]
      snapshot = {
        active: true,
        visible: true,
        label: latest.label,
        opaque: entries.some((item) => item.opaque),
      }
      emit()
      return
    }

    if (prefersReducedMotion()) {
      snapshot = {
        active: false,
        visible: false,
        label: snapshot.label,
        opaque: false,
      }
      emit()
      return
    }

    snapshot = {
      active: false,
      visible: true,
      label: snapshot.label,
      opaque: snapshot.opaque,
    }
    emit()

    hideTimer = window.setTimeout(() => {
      hideTimer = undefined
      if (entries.length > 0) return
      snapshot = {
        active: false,
        visible: false,
        label: snapshot.label,
        opaque: false,
      }
      emit()
    }, HIDE_DELAY_MS)
  }
}

export function useLoadingState(): LoadingSnapshot {
  return useSyncExternalStore(subscribe, getSnapshot, getSnapshot)
}

export function useGlobalLoading(
  active: boolean,
  label = DEFAULT_LABEL,
  options?: { opaque?: boolean },
) {
  const opaque = Boolean(options?.opaque)
  useLayoutEffect(() => {
    if (!active) return
    return beginLoading(label, { opaque })
  }, [active, label, opaque])
}

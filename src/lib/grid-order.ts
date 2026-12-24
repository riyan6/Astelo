import { arrayMove } from "@dnd-kit/sortable"

export type GridKind = "lines" | "exits" | "rules" | "proxy-nodes"
export type GridOrders = Partial<Record<GridKind, string[]>>

// User-defined order is independent of insertion order; new records go last.
export function orderGrid<T extends { id: string }>(items: T[], order?: string[]): T[] {
  if (!order?.length) return items
  const rank = new Map(order.map((id, i) => [id, i]))
  return [...items].sort((a,b) => (rank.get(a.id) ?? order.length) - (rank.get(b.id) ?? order.length))
}

// A filtered view changes only slots belonging to visible rows.
export function moveGridRows<T extends { id: string }>(items: T[], visible: T[], from: number, to: number) {
  const previous = items.map(item=>item.id)
  const visibleIds = visible.map(item=>item.id)
  const moving = new Set(visibleIds)
  const reordered = arrayMove(visibleIds,from,to)
  let index=0
  return {previous, ids:previous.map(id=>moving.has(id)?reordered[index++]:id)}
}

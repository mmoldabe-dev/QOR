import { useSyncExternalStore } from 'react'

/**
 * Непрочитанные сообщения чата по фондам для бейджа на вкладке «Чат».
 * Сообщения в ленту уведомлений не попадают: их слишком много, лента остаётся про деньги.
 */
class ChatUnread {
  private counts = new Map<string, number>()
  private active: string | null = null
  private listeners = new Set<() => void>()
  private snapshot: ReadonlyMap<string, number> = new Map()

  /** Экран чата фонда открыт: его сообщения сразу прочитаны. */
  setActive(fundId: string | null): void {
    this.active = fundId
    if (fundId !== null) this.clear(fundId)
  }

  record(fundId: string): void {
    if (this.active === fundId) return
    this.counts.set(fundId, (this.counts.get(fundId) ?? 0) + 1)
    this.publish()
  }

  clear(fundId: string): void {
    if (!this.counts.delete(fundId)) return
    this.publish()
  }

  reset(): void {
    this.active = null
    this.counts.clear()
    this.publish()
  }

  subscribe = (listener: () => void): (() => void) => {
    this.listeners.add(listener)
    return () => this.listeners.delete(listener)
  }

  getSnapshot = (): ReadonlyMap<string, number> => this.snapshot

  private publish(): void {
    this.snapshot = new Map(this.counts)
    for (const listener of this.listeners) listener()
  }
}

export const chatUnread = new ChatUnread()

export function useChatUnread(fundId: string): number {
  return useSyncExternalStore(
    chatUnread.subscribe,
    () => chatUnread.getSnapshot().get(fundId) ?? 0,
    () => 0,
  )
}

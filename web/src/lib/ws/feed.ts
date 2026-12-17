import { useSyncExternalStore } from 'react'
import type { FundEvent } from '../ws/events'

/**
 * Лента последних событий фонда в памяти. Пополняется WebSocket-клиентом,
 * отображается на экране фонда. Это кэш UI, не источник правды.
 */
const MAX_EVENTS = 50

class EventFeed {
  private events: FundEvent[] = []
  private listeners = new Set<() => void>()

  push(event: FundEvent): void {
    this.events = [event, ...this.events].slice(0, MAX_EVENTS)
    for (const listener of this.listeners) listener()
  }

  clear(): void {
    this.events = []
    for (const listener of this.listeners) listener()
  }

  forFund(fundId: string): FundEvent[] {
    return this.events.filter((e) => e.fund_id === fundId)
  }

  subscribe = (listener: () => void): (() => void) => {
    this.listeners.add(listener)
    return () => this.listeners.delete(listener)
  }

  getSnapshot = (): FundEvent[] => this.events
}

export const eventFeed = new EventFeed()

/** Хук для чтения ленты фонда с обновлением по приходу событий. */
export function useFundFeed(fundId: string): FundEvent[] {
  return useSyncExternalStore(eventFeed.subscribe, eventFeed.getSnapshot, eventFeed.getSnapshot).filter(
    (e) => e.fund_id === fundId,
  )
}

/** Количество событий во всех фондах — для бейджа уведомлений. */
export function useFeedCount(): number {
  return useSyncExternalStore(
    eventFeed.subscribe,
    () => eventFeed.getSnapshot().length,
    () => 0,
  )
}

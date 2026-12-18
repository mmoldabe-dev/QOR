import { useSyncExternalStore } from 'react'
import { ReconnectingSocket, defaultWsUrl, type WsStatus } from '../lib/ws/client'
import { toFundEvent, queryKeysToInvalidate } from '../lib/ws/events'
import { eventFeed } from '../lib/ws/feed'
import { API_BASE } from '../api/client'
import { queryClient } from './query-client'
import { handleSocialEvent, resetSocialState } from './social-events'

/**
 * Единый WebSocket на всё приложение. Событие фонда:
 * 1) попадает в ленту (feed), 2) инвалидирует затронутые запросы TanStack Query.
 */
export const fundSocket = new ReconnectingSocket(() => defaultWsUrl(API_BASE))

fundSocket.onEvent((envelope) => {
  const event = toFundEvent(envelope)
  if (!event) return
  if (handleSocialEvent(event)) eventFeed.push(event)
  for (const key of queryKeysToInvalidate(event)) {
    void queryClient.invalidateQueries({ queryKey: [...key] })
  }
})

// События при обрыве теряются (api/events/README): после переподключения перечитываем всё
let hasBeenOpen = false
fundSocket.onStatus((status) => {
  if (status !== 'open') return
  if (hasBeenOpen) void queryClient.invalidateQueries()
  hasBeenOpen = true
})

let started = false

/** Подключить сокет один раз на живой сессии приложения. */
export function startFundSocket(): void {
  if (started) return
  started = true
  fundSocket.connect()
}

/** Закрыть сокет при выходе: следующий вход откроет его заново уже с новой сессией. */
export function stopFundSocket(): void {
  if (!started) return
  started = false
  hasBeenOpen = false
  fundSocket.disconnect()
  eventFeed.clear()
  resetSocialState()
}

const subscribeStatus = (onChange: () => void) => fundSocket.onStatus(() => onChange())
const statusSnapshot = () => fundSocket.status

/** Статус соединения для индикатора в шапке. */
export function useWsStatus(): WsStatus {
  return useSyncExternalStore(subscribeStatus, statusSnapshot, statusSnapshot)
}

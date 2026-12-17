/**
 * Переподключающийся WebSocket-клиент для ленты событий фонда.
 * Дедупликация по id, экспоненциальная пауза переподключения, аккуратные статусы для UI.
 */

export type WsStatus = 'idle' | 'connecting' | 'open' | 'reconnecting' | 'closed'

export interface WsEnvelope {
  id: string
  type: string
  fund_id: string
  occurred_at: string
  data: unknown
}

/** Миллисекунды до следующей попытки; на успехе счётчик сбрасывается. */
export const RECONNECT_BACKOFF_MS = [1_000, 2_000, 5_000, 10_000, 30_000] as const

const DEDUPE_WINDOW = 50

export function isWsEnvelope(value: unknown): value is WsEnvelope {
  if (typeof value !== 'object' || value === null) return false
  const v = value as Record<string, unknown>
  return (
    typeof v['id'] === 'string' &&
    typeof v['type'] === 'string' &&
    typeof v['fund_id'] === 'string' &&
    typeof v['occurred_at'] === 'string' &&
    'data' in v
  )
}

export interface ReconnectingSocketOptions {
  /** Подмена WebSocket в тестах. */
  WebSocket?: typeof WebSocket
  backoff?: readonly number[]
}

type Listener<T> = (value: T) => void

export class ReconnectingSocket {
  private readonly urlProvider: () => string
  private readonly wsOverride?: typeof WebSocket
  private readonly backoff: readonly number[]
  private ws: WebSocket | null = null
  private attempt = 0
  private reconnectTimer: ReturnType<typeof setTimeout> | null = null
  private manuallyClosed = false
  private recentIds: string[] = []
  private eventListeners = new Set<Listener<WsEnvelope>>()
  private statusListeners = new Set<Listener<WsStatus>>()
  private currentStatus: WsStatus = 'idle'

  constructor(urlProvider: () => string, options: ReconnectingSocketOptions = {}) {
    this.urlProvider = urlProvider
    this.wsOverride = options.WebSocket
    this.backoff = options.backoff ?? RECONNECT_BACKOFF_MS
  }

  get status(): WsStatus {
    return this.currentStatus
  }

  connect(): void {
    this.manuallyClosed = false
    this.open()
  }

  disconnect(): void {
    this.manuallyClosed = true
    if (this.reconnectTimer !== null) {
      clearTimeout(this.reconnectTimer)
      this.reconnectTimer = null
    }
    this.ws?.close()
    this.ws = null
    this.setStatus('closed')
  }

  onEvent(listener: Listener<WsEnvelope>): () => void {
    this.eventListeners.add(listener)
    return () => this.eventListeners.delete(listener)
  }

  onStatus(listener: Listener<WsStatus>): () => void {
    this.statusListeners.add(listener)
    return () => this.statusListeners.delete(listener)
  }

  private setStatus(status: WsStatus): void {
    this.currentStatus = status
    for (const listener of this.statusListeners) listener(status)
  }

  private open(): void {
    if (this.ws) return
    this.setStatus(this.attempt === 0 ? 'connecting' : 'reconnecting')
    // Конструктор берём в момент подключения: перехватчики (MSW) патчат
    // globalThis.WebSocket уже после загрузки модуля.
    const WSImpl = this.wsOverride ?? globalThis.WebSocket
    let socket: WebSocket
    try {
      socket = new WSImpl(this.urlProvider())
    } catch {
      this.scheduleReconnect()
      return
    }
    this.ws = socket
    socket.onopen = () => {
      this.attempt = 0
      this.setStatus('open')
    }
    socket.onmessage = (event: MessageEvent) => {
      const envelope = this.parseMessage(event.data)
      if (envelope === null || this.isDuplicate(envelope.id)) return
      this.remember(envelope.id)
      for (const listener of this.eventListeners) listener(envelope)
    }
    const handleClose = () => {
      socket.onopen = null
      socket.onmessage = null
      socket.onclose = null
      socket.onerror = null
      if (this.ws === socket) this.ws = null
      if (this.manuallyClosed) {
        this.setStatus('closed')
        return
      }
      this.scheduleReconnect()
    }
    socket.onclose = handleClose
    socket.onerror = handleClose
  }

  private scheduleReconnect(): void {
    if (this.manuallyClosed || this.reconnectTimer !== null) return
    const delay = this.backoff[Math.min(this.attempt, this.backoff.length - 1)] ?? 30_000
    this.attempt += 1
    this.setStatus('reconnecting')
    this.reconnectTimer = setTimeout(() => {
      this.reconnectTimer = null
      this.open()
    }, delay)
  }

  private parseMessage(raw: unknown): WsEnvelope | null {
    if (typeof raw !== 'string') return null
    try {
      const parsed: unknown = JSON.parse(raw)
      return isWsEnvelope(parsed) ? parsed : null
    } catch {
      return null
    }
  }

  private isDuplicate(id: string): boolean {
    return this.recentIds.includes(id)
  }

  private remember(id: string): void {
    this.recentIds.push(id)
    if (this.recentIds.length > DEDUPE_WINDOW) this.recentIds.shift()
  }
}

/** ws(s):// на том же origin, путь из контракта. */
export function defaultWsUrl(apiBaseUrl: string = '/api/v1'): string {
  const protocol = globalThis.location?.protocol === 'https:' ? 'wss:' : 'ws:'
  const host = globalThis.location?.host ?? 'localhost:5173'
  return `${protocol}//${host}${apiBaseUrl}/ws`
}

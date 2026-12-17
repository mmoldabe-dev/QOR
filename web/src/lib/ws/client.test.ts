import { describe, expect, it, vi, afterEach } from 'vitest'
import { ReconnectingSocket, defaultWsUrl, type WsEnvelope } from './client'

class FakeWebSocket {
  static instances: FakeWebSocket[] = []
  static lastInstance(): FakeWebSocket {
    const ws = FakeWebSocket.instances.at(-1)
    if (!ws) throw new Error('no websocket created')
    return ws
  }

  static STATUS = { CONNECTING: 0, OPEN: 1, CLOSING: 2, CLOSED: 3 }

  url: string
  onopen: (() => void) | null = null
  onmessage: ((event: { data: unknown }) => void) | null = null
  onclose: (() => void) | null = null
  onerror: (() => void) | null = null
  closed = false

  constructor(url: string) {
    this.url = url
    FakeWebSocket.instances.push(this)
  }

  close(): void {
    this.closed = true
    this.onclose?.()
  }

  serverSend(payload: unknown): void {
    this.onmessage?.({ data: typeof payload === 'string' ? payload : JSON.stringify(payload) })
  }
}

function envelope(id: string, type = 'vote.cast'): WsEnvelope {
  return { id, type, fund_id: 'fund-1', occurred_at: '2026-12-16T12:00:00Z', data: {} }
}

afterEach(() => {
  vi.useRealTimers()
})

describe('ReconnectingSocket', () => {
  it('устанавливает соединение и сообщает статус open', () => {
    FakeWebSocket.instances = []
    const statuses: string[] = []
    const socket = new ReconnectingSocket(() => 'ws://test/ws', { WebSocket: FakeWebSocket as unknown as typeof WebSocket })
    socket.onStatus((s) => statuses.push(s))
    socket.connect()
    expect(FakeWebSocket.lastInstance().url).toBe('ws://test/ws')
    FakeWebSocket.lastInstance().onopen?.()
    expect(statuses).toContain('open')
  })

  it('передаёт события подписчикам', () => {
    FakeWebSocket.instances = []
    const events: WsEnvelope[] = []
    const socket = new ReconnectingSocket(() => 'ws://test/ws', { WebSocket: FakeWebSocket as unknown as typeof WebSocket })
    socket.onEvent((e) => events.push(e))
    socket.connect()
    FakeWebSocket.lastInstance().serverSend(envelope('1'))
    FakeWebSocket.lastInstance().serverSend(JSON.stringify(envelope('2')))
    expect(events.map((e) => e.id)).toEqual(['1', '2'])
  })

  it('дедуплицирует по id и игнорит мусор', () => {
    FakeWebSocket.instances = []
    const events: WsEnvelope[] = []
    const socket = new ReconnectingSocket(() => 'ws://test/ws', { WebSocket: FakeWebSocket as unknown as typeof WebSocket })
    socket.onEvent((e) => events.push(e))
    socket.connect()
    const ws = FakeWebSocket.lastInstance()
    ws.serverSend(envelope('1'))
    ws.serverSend(envelope('1'))
    ws.serverSend('not json')
    ws.serverSend({ id: 'x' })
    ws.serverSend(42)
    expect(events).toHaveLength(1)
  })

  it('переподключается с backoff после закрытия сервером', () => {
    vi.useFakeTimers()
    FakeWebSocket.instances = []
    const socket = new ReconnectingSocket(() => 'ws://test/ws', { WebSocket: FakeWebSocket as unknown as typeof WebSocket })
    socket.connect()
    FakeWebSocket.lastInstance().onopen?.()
    FakeWebSocket.lastInstance().close()
    expect(socket.status).toBe('reconnecting')
    vi.advanceTimersByTime(999)
    expect(FakeWebSocket.instances).toHaveLength(1)
    vi.advanceTimersByTime(1)
    expect(FakeWebSocket.instances).toHaveLength(2)
    // после успеха счётчик сбрасывается, следующая пауза снова 1с
    FakeWebSocket.lastInstance().onopen?.()
    FakeWebSocket.lastInstance().close()
    vi.advanceTimersByTime(999)
    expect(FakeWebSocket.instances).toHaveLength(2)
    vi.advanceTimersByTime(1)
    expect(FakeWebSocket.instances).toHaveLength(3)
  })

  it('disconnect не переподключается', () => {
    vi.useFakeTimers()
    FakeWebSocket.instances = []
    const socket = new ReconnectingSocket(() => 'ws://test/ws', { WebSocket: FakeWebSocket as unknown as typeof WebSocket })
    socket.connect()
    socket.disconnect()
    expect(socket.status).toBe('closed')
    vi.advanceTimersByTime(60_000)
    expect(FakeWebSocket.instances).toHaveLength(1)
  })
})

describe('defaultWsUrl', () => {
  it('строит адрес по базовому пути', () => {
    Object.defineProperty(globalThis, 'location', { value: { protocol: 'https:', host: 'qor.example' }, configurable: true })
    expect(defaultWsUrl('/api/v1')).toBe('wss://qor.example/api/v1/ws')
    Object.defineProperty(globalThis, 'location', { value: { protocol: 'http:', host: 'localhost:5173' }, configurable: true })
    expect(defaultWsUrl('/api/v1')).toBe('ws://localhost:5173/api/v1/ws')
  })
})

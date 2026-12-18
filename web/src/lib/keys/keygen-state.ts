/**
 * Промежуточное состояние церемонии DKG между раундами. Секрет: хранится только в памяти
 * вкладки и никогда не пишется на диск и не уходит на сервер. После перезагрузки страницы
 * посреди церемонии раунд придётся начинать заново (церемонию перезапускает владелец).
 */
const states = new Map<string, Uint8Array>()

export function setKeygenState(sessionId: string, state: Uint8Array): void {
  states.get(sessionId)?.fill(0)
  states.set(sessionId, state)
}

export function getKeygenState(sessionId: string): Uint8Array | null {
  return states.get(sessionId) ?? null
}

export function clearKeygenState(sessionId: string): void {
  states.get(sessionId)?.fill(0)
  states.delete(sessionId)
}

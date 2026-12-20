/**
 * Промежуточное состояние церемонии DKG между раундами. Секрет: хранится только в памяти
 * вкладки и никогда не пишется на диск и не уходит на сервер. После перезагрузки страницы
 * посреди церемонии раунд придётся начинать заново (церемонию перезапускает владелец).
 */
import type { KeygenRound1Result, KeygenRound2Result } from '../signer/types'

type Pending<T> = { payload: Omit<T, 'state'>; requestId: string }

export type KeygenProgress = {
  state?: Uint8Array
  round1?: Pending<KeygenRound1Result>
  round2?: Pending<KeygenRound2Result>
  finalize?: { groupPublicPackage: string; requestId: string }
}

const ceremonies = new Map<string, KeygenProgress>()

export function getKeygenProgress(sessionId: string): KeygenProgress | undefined {
  return ceremonies.get(sessionId)
}

export function beginKeygenProgress(sessionId: string): KeygenProgress {
  const progress: KeygenProgress = {}
  ceremonies.set(sessionId, progress)
  return progress
}

export function replaceKeygenState(progress: KeygenProgress, state: Uint8Array): void {
  progress.state?.fill(0)
  progress.state = state
}

export function clearKeygenState(sessionId: string): void {
  ceremonies.get(sessionId)?.state?.fill(0)
  ceremonies.delete(sessionId)
}

export function clearKeygenProgress(): void {
  for (const sessionId of ceremonies.keys()) clearKeygenState(sessionId)
}

import { ApiError } from '../../api/errors'

/**
 * Готовая частичная подпись, которую ещё не приняли. Nonces уже израсходованы, подписывать
 * второй раз нельзя (раскроет долю), поэтому при сбое сети повторяем отправку той же подписи
 * с тем же ключом идемпотентности (signer.d.ts). В памяти вкладки, на диск не пишем.
 */
const pending = new Map<string, { signatureShare: string; idempotencyKey: string }>()

export function getPendingShare(sessionId: string): { signatureShare: string; idempotencyKey: string } | undefined {
  return pending.get(sessionId)
}

export function setPendingShare(sessionId: string, signatureShare: string, idempotencyKey: string): void {
  pending.set(sessionId, { signatureShare, idempotencyKey })
}

/** Сервер ответил (принял или отказал): повторять ту же подпись незачем. Сетевой сбой подпись сохраняет. */
export function settlePendingShare(sessionId: string, error?: unknown): void {
  if (error === undefined || error instanceof ApiError) pending.delete(sessionId)
}

export function clearPendingShares(): void {
  pending.clear()
}

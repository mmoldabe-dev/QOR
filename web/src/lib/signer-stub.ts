/**
 * Заглушка signer-wasm до этапа 2 (Азамат): отдаёт случайные opaque-байты.
 * Настоящая реализация генерирует одноразовые nonces и частичные подписи FROST.
 * Интерфейс сохраняем тот же, чтобы подмена не тронула экраны.
 */

export function randomOpaque(len = 48): string {
  const bytes = new Uint8Array(len)
  crypto.getRandomValues(bytes)
  let binary = ''
  for (const byte of bytes) binary += String.fromCharCode(byte)
  return btoa(binary)
}

export interface SignerApi {
  /** Commitment первого раунда подписи (голос «за»). */
  makeCommitment: () => string
  /** Частичная подпись из пакета второго раунда. */
  makeSignatureShare: (signingPackageBase64: string) => string
}

export const signerStub: SignerApi = {
  makeCommitment: () => randomOpaque(64),
  makeSignatureShare: (_signingPackageBase64: string) => randomOpaque(96),
}

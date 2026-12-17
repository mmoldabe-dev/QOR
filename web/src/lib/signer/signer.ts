import type { Signer } from './types'
import { createStubSigner } from './stub'

/**
 * Единственная точка подмены: когда Азамат опубликует npm-пакет @qor/signer-wasm,
 * достаточно добавить его в зависимости — loadSigner() начнёт возвращать wasm-реализацию.
 * До того возвращается демо-заглушка с тем же интерфейсом.
 */

const REAL_SIGNER_MODULE = '@qor/signer-wasm'

let cached: Promise<Signer> | null = null

export async function loadSigner(): Promise<Signer> {
  if (cached) return cached
  cached = (async () => {
    try {
      const specifier = REAL_SIGNER_MODULE
      const modUnknown: unknown = await import(/* @vite-ignore */ specifier)
      const mod = modUnknown as { loadSigner: () => Promise<Signer> }
      return await mod.loadSigner()
    } catch {
      // Пакета ещё нет — демо-реализация с тем же интерфейсом
      return createStubSigner()
    }
  })()
  return cached
}

export type { Signer, SignerError, SignerErrorCode } from './types'

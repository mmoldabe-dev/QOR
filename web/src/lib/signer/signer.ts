import type { Signer } from './types'

export const isDemoSigner = import.meta.env.DEV &&
  (import.meta.env.VITE_ENABLE_MSW === '1' || import.meta.env.VITE_SIGNER_MODE === 'stub')

let demo: Signer | undefined

export async function loadSigner(): Promise<Signer> {
  if (isDemoSigner) {
    const { createStubSigner } = await import('./stub')
    return demo ??= createStubSigner()
  }

  const { loadSigner: loadWasmSigner } = await import('@qor/signer-wasm')
  return loadWasmSigner()
}

export type { Signer, SignerError, SignerErrorCode } from './types'

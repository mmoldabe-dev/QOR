import type {
  ApprovedSpend,
  CommitmentResult,
  KeygenFinalizeInput,
  KeygenFinalizeResult,
  KeygenRound1Result,
  KeygenRound2Input,
  KeygenRound2Result,
  KeygenStartInput,
  SignInput,
  SignResult,
  Signer,
  SignerErrorCode,
} from './types'
import { randomOpaque } from './random'

/**
 * Демо-реализация Signer с интерфейсом signer.d.ts v0, пока wasm от Азамата
 * не опубликован. Генерирует случайные opaque-байты: формат проходит, криптографии нет.
 * Единственное место, которое заменит настоящий loadSigner().
 */

export function signerError(code: SignerErrorCode, message: string, memberId?: string): Error {
  const error = new Error(message) as Error & { name: string; code: SignerErrorCode; memberId?: string }
  error.name = 'SignerError'
  error.code = code
  error.memberId = memberId
  return error
}

function randomState(): Uint8Array {
  const bytes = new Uint8Array(64)
  crypto.getRandomValues(bytes)
  return bytes
}

function checkMembers(participants: { memberId: string }[], count: number, where: string): void {
  if (participants.length < count) {
    throw signerError('invalid_input', `${where}: участников меньше ${count}`)
  }
  const unique = new Set(participants.map((p) => p.memberId))
  if (unique.size !== participants.length) {
    throw signerError('invalid_input', `${where}: дубли участников`)
  }
}

export function createStubSigner(): Signer {
  return {
    keygenRound1(input: KeygenStartInput): Promise<KeygenRound1Result> {
      checkMembers(input.participants, 2, 'keygenRound1')
      return Promise.resolve({ state: randomState(), publicPackage: randomOpaque(96), transportPublicKey: randomOpaque(32) })
    },

    keygenRound2(input: KeygenRound2Input): Promise<KeygenRound2Result> {
      checkMembers(input.participants, 2, 'keygenRound2')
      const others = input.participants.slice(1)
      return Promise.resolve({
        state: randomState(),
        packages: others.map((p) => ({ recipientMemberId: p.memberId, encryptedPackage: randomOpaque(96) })),
        // Демо: код выглядит как настоящий, криптографии за ним нет
        safetyCode: randomOpaque(4).slice(0, 8),
      })
    },

    keygenFinalize(_input: KeygenFinalizeInput): Promise<KeygenFinalizeResult> {
      return Promise.resolve({ keyShare: randomState(), groupPublicPackage: randomOpaque(128) })
    },

    createCommitment(_keyShare: Uint8Array): Promise<CommitmentResult> {
      // В настоящей реализации: 16 пар nonces по числу возможных нот в трате
      return Promise.resolve({ nonces: randomState(), commitment: randomOpaque(64) })
    },

    sign(input: SignInput): Promise<SignResult> {
      const { approved } = input
      if (!input.keyShare.length || !input.nonces.length || !input.package || !input.verificationPayload) {
        return Promise.reject(signerError('invalid_input', 'sign: не хватает данных для подписи'))
      }
      if (approved.network !== 'testnet' || approved.outputs.length === 0) {
        return Promise.reject(signerError('invalid_input', 'sign: некорректный approved'))
      }
      for (const output of approved.outputs) {
        if (!output.address || !/^[1-9][0-9]{0,18}$/.test(output.amountZat)) {
          return Promise.reject(signerError('transaction_mismatch', `sign: некорректный выход ${output.address}`))
        }
      }
      // Заглушка не разбирает PCZT: настоящая реализация сверяет транзакцию с approved
      return Promise.resolve({ signatureShare: randomOpaque(96), feeZat: approved.maxFeeZat })
    },
  }
}

export type { ApprovedSpend, SignInput, SignResult, Signer }

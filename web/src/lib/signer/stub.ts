import { translate } from '../../i18n/translate'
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

const TAG_OFFSET = 32

/** Состояние церемонии помнит, чей это браузер и какая сессия: 32 случайных байта и метка. */
function stateFor(memberId: string, sessionId: string): Uint8Array {
  const tag = new TextEncoder().encode(`${memberId}|${sessionId}`)
  const bytes = new Uint8Array(TAG_OFFSET + tag.length)
  crypto.getRandomValues(bytes.subarray(0, TAG_OFFSET))
  bytes.set(tag, TAG_OFFSET)
  return bytes
}

function tagOf(state: Uint8Array): { memberId: string; sessionId: string } {
  const [memberId = '', sessionId = ''] = new TextDecoder().decode(state.subarray(TAG_OFFSET)).split('|')
  return { memberId, sessionId }
}

/** Публичный результат у всех участников обязан совпасть: выводим его из id сессии. */
async function demoGroupPackage(sessionId: string): Promise<string> {
  const parts: Uint8Array[] = []
  for (let i = 0; i < 4; i++) {
    const digest = await crypto.subtle.digest('SHA-256', new TextEncoder().encode(`qor-demo-group:${sessionId}:${i}`))
    parts.push(new Uint8Array(digest))
  }
  let binary = ''
  for (const part of parts) for (const byte of part) binary += String.fromCharCode(byte)
  return btoa(binary)
}

function checkMembers(participants: { memberId: string }[], count: number, where: string): void {
  if (participants.length < count) {
    throw signerError('invalid_input', translate("{0}: участников меньше {1}", where, count))
  }
  const unique = new Set(participants.map((p) => p.memberId))
  if (unique.size !== participants.length) {
    throw signerError('invalid_input', translate("{0}: дубли участников", where))
  }
}

export function createStubSigner(): Signer {
  return {
    keygenRound1(input: KeygenStartInput): Promise<KeygenRound1Result> {
      checkMembers(input.participants, 2, 'keygenRound1')
      return Promise.resolve({ state: stateFor(input.myMemberId, input.keygenSessionId), publicPackage: randomOpaque(96), transportPublicKey: randomOpaque(32) })
    },

    keygenRound2(input: KeygenRound2Input): Promise<KeygenRound2Result> {
      checkMembers(input.participants, 2, 'keygenRound2')
      const me = tagOf(input.state).memberId
      const others = input.participants.filter((p) => p.memberId !== me)
      return Promise.resolve({
        state: input.state,
        packages: others.map((p) => ({ recipientMemberId: p.memberId, encryptedPackage: randomOpaque(96) })),
        // Демо: код выглядит как настоящий, криптографии за ним нет
        safetyCode: randomOpaque(4).slice(0, 8),
      })
    },

    async keygenFinalize(input: KeygenFinalizeInput): Promise<KeygenFinalizeResult> {
      return { keyShare: randomState(), groupPublicPackage: await demoGroupPackage(tagOf(input.state).sessionId) }
    },

    createCommitment(_keyShare: Uint8Array): Promise<CommitmentResult> {
      // В настоящей реализации: 16 пар nonces по числу возможных нот в трате
      return Promise.resolve({ nonces: randomState(), commitment: randomOpaque(64) })
    },

    sign(input: SignInput): Promise<SignResult> {
      const { approved } = input
      if (!input.keyShare.length || !input.nonces.length || !input.package || !input.verificationPayload) {
        return Promise.reject(signerError('invalid_input', translate("sign: не хватает данных для подписи")))
      }
      if (approved.network !== 'testnet' || approved.outputs.length === 0) {
        return Promise.reject(signerError('invalid_input', translate("sign: некорректный approved")))
      }
      for (const output of approved.outputs) {
        if (!output.address || !/^[1-9][0-9]{0,18}$/.test(output.amountZat)) {
          return Promise.reject(signerError('transaction_mismatch', translate("sign: некорректный выход {0}", output.address)))
        }
      }
      // Заглушка не разбирает PCZT: настоящая реализация сверяет транзакцию с approved
      return Promise.resolve({ signatureShare: randomOpaque(96), feeZat: approved.maxFeeZat })
    },
  }
}

export type { ApprovedSpend, SignInput, SignResult, Signer }

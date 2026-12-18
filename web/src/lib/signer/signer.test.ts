import { describe, expect, it } from 'vitest'
import type { SignInput, SignResult, Signer } from './types'
import { createStubSigner, signerError } from './stub'

describe('stub signer (интерфейс signer.d.ts v0)', () => {
  const signer: Signer = createStubSigner()

  it('keygenRound1 возвращает пакеты и состояние', async () => {
    const result = await signer.keygenRound1({
      keygenSessionId: 's1',
      fundId: 'f1',
      threshold: 2,
      myMemberId: 'm1',
      participants: [
        { memberId: 'm1', identifier: 'aQ==' },
        { memberId: 'm2', identifier: 'aQ==' },
      ],
    })
    expect(result.publicPackage).toBeTruthy()
    expect(result.transportPublicKey).toBeTruthy()
    expect(result.state).toBeInstanceOf(Uint8Array)
    expect(result.state.length).toBeGreaterThan(0)
  })

  it('keygenRound2 создаёт пакет каждому другому участнику и safetyCode', async () => {
    const round1 = await signer.keygenRound1({
      keygenSessionId: 's1',
      fundId: 'f1',
      threshold: 2,
      myMemberId: 'm1',
      participants: [
        { memberId: 'm1', identifier: 'aQ==' },
        { memberId: 'm2', identifier: 'aQ==' },
        { memberId: 'm3', identifier: 'aQ==' },
      ],
    })
    const result = await signer.keygenRound2({
      state: round1.state,
      participants: [
        { memberId: 'm1', identifier: 'aQ==', round1Package: 'x', transportPublicKey: 'y' },
        { memberId: 'm2', identifier: 'aQ==', round1Package: 'x', transportPublicKey: 'y' },
        { memberId: 'm3', identifier: 'aQ==', round1Package: 'x', transportPublicKey: 'y' },
      ],
    })
    expect(result.packages.map((p) => p.recipientMemberId).sort()).toEqual(['m2', 'm3'])
    expect(result.safetyCode).toHaveLength(8)
  })

  it('keygenRound2 не шлёт пакет самому себе, даже если участник не первый', async () => {
    const participants = ['m1', 'm2', 'm3'].map((memberId) => ({ memberId, identifier: 'aQ==' }))
    const round1 = await signer.keygenRound1({ keygenSessionId: 's1', fundId: 'f1', threshold: 2, myMemberId: 'm2', participants })
    const result = await signer.keygenRound2({
      state: round1.state,
      participants: participants.map((p) => ({ ...p, round1Package: 'x', transportPublicKey: 'y' })),
    })
    expect(result.packages.map((p) => p.recipientMemberId).sort()).toEqual(['m1', 'm3'])
  })

  it('keygenFinalize даёт всем участникам сессии одинаковый публичный результат', async () => {
    const participants = ['m1', 'm2'].map((memberId) => ({ memberId, identifier: 'aQ==' }))
    const finalize = async (myMemberId: string, keygenSessionId: string) => {
      const round1 = await signer.keygenRound1({ keygenSessionId, fundId: 'f1', threshold: 2, myMemberId, participants })
      return signer.keygenFinalize({ state: round1.state, received: [] })
    }
    const first = await finalize('m1', 's1')
    const second = await finalize('m2', 's1')
    const other = await finalize('m1', 's2')
    expect(first.groupPublicPackage).toBe(second.groupPublicPackage)
    expect(first.groupPublicPackage).not.toBe(other.groupPublicPackage)
    expect(first.keyShare).not.toEqual(second.keyShare)
  })

  it('createCommitment возвращает commitment и nonces', async () => {
    const { commitment, nonces } = await signer.createCommitment(new Uint8Array(32))
    expect(commitment).toBeTruthy()
    expect(nonces.length).toBeGreaterThan(0)
  })

  it('sign возвращает signatureShare и комиссию из approved', async () => {
    const input: SignInput = {
      keyShare: new Uint8Array(32),
      nonces: new Uint8Array(32),
      package: 'cGFja2FnZQ==',
      verificationPayload: 'cGN6dA==',
      approved: {
        network: 'testnet',
        outputs: [{ address: 'utest1abc', amountZat: '150000000' }],
        maxFeeZat: '15000',
      },
    }
    const result: SignResult = await signer.sign(input)
    expect(result.signatureShare).toBeTruthy()
    expect(result.feeZat).toBe('15000')
  })

  it('sign отклоняет некорректные данные кодом invalid_input', async () => {
    await expect(
      signer.sign({
        keyShare: new Uint8Array(0),
        nonces: new Uint8Array(32),
        package: 'cGFja2FnZQ==',
        verificationPayload: 'cGN6dA==',
        approved: { network: 'testnet', outputs: [{ address: 'utest1abc', amountZat: '150000000' }], maxFeeZat: '15000' },
      }),
    ).rejects.toMatchObject({ name: 'SignerError', code: 'invalid_input' })
  })

  it('sign отклоняет некорректную сумму как transaction_mismatch', async () => {
    await expect(
      signer.sign({
        keyShare: new Uint8Array(32),
        nonces: new Uint8Array(32),
        package: 'cGFja2FnZQ==',
        verificationPayload: 'cGN6dA==',
        approved: { network: 'testnet', outputs: [{ address: 'utest1abc', amountZat: '-5' }], maxFeeZat: '15000' },
      }),
    ).rejects.toMatchObject({ name: 'SignerError', code: 'transaction_mismatch' })
  })

  it('signerError собирает ошибку с кодом и участником', () => {
    const error = signerError('package_mismatch', 'пакет для другого фонда', 'm2')
    expect(error.name).toBe('SignerError')
    expect((error as unknown as { code: string }).code).toBe('package_mismatch')
    expect((error as unknown as { memberId?: string }).memberId).toBe('m2')
  })
})

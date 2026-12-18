import { describe, expect, it } from 'vitest'
import type { components } from '../api/types.gen'
import { attributableDeposits, buildRepaymentBody, guaranteeRoom, isOverdue, repaymentFormSchema } from './loans'

type Tx = components['schemas']['ChainTransaction']
type Repayment = components['schemas']['LoanRepayment']

const tx = (over: Partial<Tx>): Tx =>
  ({ txid: 'a', direction: 'incoming', status: 'confirmed', amount_zat: '100', confirmations: 3, detected_at: '2026-12-01T00:00:00Z', my_deposit_zat: '100', ...over })

describe('attributableDeposits', () => {
  it('оставляет только подтверждённые входящие с суммой на адрес участника', () => {
    const list = [
      tx({ txid: 'ok' }),
      tx({ txid: 'pending', status: 'pending' }),
      tx({ txid: 'out', direction: 'outgoing' }),
      tx({ txid: 'other', my_deposit_zat: undefined }),
    ]
    expect(attributableDeposits(list, []).map((d) => d.txid)).toEqual(['ok'])
  })
  it('вычитает уже засчитанные возвраты этого займа', () => {
    const repayments = [{ txid: 'a', amount_zat: '30' }, { txid: 'a', amount_zat: '20' }] as Repayment[]
    const [deposit] = attributableDeposits([tx({})], repayments)
    expect(deposit?.usedZat).toBe(50n)
    expect(deposit?.remainingZat).toBe(50n)
  })
  it('остаток не уходит в минус', () => {
    const [deposit] = attributableDeposits([tx({})], [{ txid: 'a', amount_zat: '500' } as Repayment])
    expect(deposit?.remainingZat).toBe(0n)
  })
})

describe('isOverdue', () => {
  const now = Date.parse('2026-12-10T00:00:00Z')
  it('активный заём с прошедшим сроком просрочен', () => {
    expect(isOverdue({ status: 'active', due_at: '2026-12-01T00:00:00Z' }, now)).toBe(true)
  })
  it('возвращённый или без срока нет', () => {
    expect(isOverdue({ status: 'repaid', due_at: '2026-12-01T00:00:00Z' }, now)).toBe(false)
    expect(isOverdue({ status: 'active' }, now)).toBe(false)
  })
})

describe('repaymentFormSchema и buildRepaymentBody', () => {
  const txid = 'a'.repeat(64)
  it('собирает тело с zatoshi из ZEC', () => {
    const v = repaymentFormSchema.parse({ txid: txid.toUpperCase(), outputIndex: '1', amount: '0,2' })
    expect(buildRepaymentBody(v)).toEqual({ txid, output_index: 1, amount_zat: '20000000' })
  })
  it('короткий txid и отрицательный индекс отклоняются', () => {
    expect(repaymentFormSchema.safeParse({ txid: 'abc', outputIndex: '0', amount: '1' }).success).toBe(false)
    expect(repaymentFormSchema.safeParse({ txid, outputIndex: '-1', amount: '1' }).success).toBe(false)
  })
})

describe('guaranteeRoom', () => {
  it('вычитает только действующие гарантии и не уходит в минус', () => {
    const list = [{ amount_zat: '30', status: 'active' }, { amount_zat: '50', status: 'released' }] as const
    expect(guaranteeRoom('100', list)).toBe(70n)
    expect(guaranteeRoom('10', list)).toBe(0n)
  })
})

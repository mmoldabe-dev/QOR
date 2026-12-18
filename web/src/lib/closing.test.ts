import { describe, expect, it } from 'vitest'
import { BLOCKER_META, buildClosingPayoutBody, closingStage, payoutTotals } from './closing'

describe('payoutTotals', () => {
  it('считает только положительные выплаты', () => {
    const payouts = [
      { member_id: 'a', net_zat: '3', payout_zat: '599986667' },
      { member_id: 'b', net_zat: '1', payout_zat: '299993333' },
      { member_id: 'c', net_zat: '0', payout_zat: '0' },
    ]
    expect(payoutTotals(payouts)).toEqual({ recipients: 2, total: 899980000n })
  })
})

describe('BLOCKER_META', () => {
  it('покрывает все коды контракта', () => {
    expect(Object.keys(BLOCKER_META).sort()).toEqual(
      ['guarantees_active', 'loans_outstanding', 'payout_address_missing', 'payout_in_progress', 'payout_recipients_missing', 'pots_not_empty', 'proposals_in_flight'],
    )
  })
})

describe('buildClosingPayoutBody', () => {
  it('комиссия в zatoshi и срок голосования', () => {
    expect(buildClosingPayoutBody({ maxFee: '0,0002', hours: '72' }, Date.UTC(2026, 11, 1))).toEqual({ max_fee_zat: '20000', expires_at: '2026-12-04T00:00:00.000Z' })
  })
})

describe('closingStage', () => {
  it('active, closing, closed идут по порядку', () => {
    expect([closingStage('active'), closingStage('closing'), closingStage('closed'), closingStage('keygen')]).toEqual([0, 1, 2, -1])
  })
})

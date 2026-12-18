import { describe, expect, it } from 'vitest'
import {
  buildLoanInput,
  buildPotTransferInput,
  buildSpendInput,
  buildWriteoffInput,
  dueDateToIso,
  loanFormSchema,
  potTransferFormSchema,
  spendFormSchema,
} from './proposal-forms'

const NOW = Date.UTC(2026, 11, 1)

describe('buildSpendInput', () => {
  const base = { recipient: ' utest1abcdefgh ', amount: '1,5', maxFee: '0.0001', sourcePotId: '', purpose: ' Гостевой дом ', hours: '24' }
  it('переводит ZEC в zatoshi через bigint и чистит поля', () => {
    expect(buildSpendInput(base, NOW)).toEqual({
      amount_zat: '150000000',
      max_fee_zat: '10000',
      recipient: 'utest1abcdefgh',
      purpose: 'Гостевой дом',
      expires_at: '2026-12-02T00:00:00.000Z',
    })
  })
  it('добавляет source_pot_id только когда копилка выбрана', () => {
    expect(buildSpendInput({ ...base, sourcePotId: 'pot-1' }, NOW).source_pot_id).toBe('pot-1')
    expect('source_pot_id' in buildSpendInput(base, NOW)).toBe(false)
  })
})

describe('buildPotTransferInput', () => {
  it('без recipient и комиссии', () => {
    const body = buildPotTransferInput({ potId: 'p', direction: 'from_pot', amount: '0.00000001', purpose: 'вернуть', hours: '72' }, NOW)
    expect(body).toEqual({ amount_zat: '1', pot_id: 'p', direction: 'from_pot', purpose: 'вернуть', expires_at: '2026-12-04T00:00:00.000Z' })
  })
})

describe('buildLoanInput и срок', () => {
  it('срок возврата необязателен', () => {
    const body = buildLoanInput(
      { borrowerMemberId: 'm', recipient: 'utest1abcdefgh', amount: '2', maxFee: '0', dueDate: '', purpose: 'до зарплаты', hours: '24' },
      NOW,
    )
    expect(body.borrower_member_id).toBe('m')
    expect('due_at' in body).toBe(false)
  })
  it('прошедшая дата не принимается', () => {
    expect(dueDateToIso('2020-01-01', NOW)).toBeUndefined()
    expect(dueDateToIso('2027-01-01', NOW)).toBeDefined()
    expect(dueDateToIso('мусор', NOW)).toBeUndefined()
  })
})

describe('buildWriteoffInput', () => {
  it('сумма равна остатку долга', () => {
    expect(buildWriteoffInput({ loanId: 'l', purpose: 'не вернёт', hours: '24' }, '70000000', NOW).amount_zat).toBe('70000000')
  })
})

describe('схемы', () => {
  it('сумма с девятью знаками отклоняется', () => {
    const r = spendFormSchema.safeParse({ recipient: 'utest1abcdefgh', amount: '0.123456789', maxFee: '0', sourcePotId: '', purpose: 'x', hours: '24' })
    expect(r.success).toBe(false)
  })
  it('нулевой перенос отклоняется', () => {
    expect(potTransferFormSchema.safeParse({ potId: 'p', direction: 'to_pot', amount: '0', purpose: 'x', hours: '24' }).success).toBe(false)
  })
  it('короткий адрес и пустой заёмщик отклоняются', () => {
    const r = loanFormSchema.safeParse({ borrowerMemberId: '', recipient: 'u', amount: '1', maxFee: '0', dueDate: '', purpose: 'x', hours: '24' })
    expect(r.success).toBe(false)
  })
})

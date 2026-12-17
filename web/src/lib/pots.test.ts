import { describe, expect, it } from 'vitest'
import type { components } from '../api/types.gen'
import { buildPotBody, potCloseBlocker, proposalsTouchingPot } from './pots'

type Proposal = components['schemas']['Proposal']
const proposal = (over: Partial<Proposal>): Proposal => ({ id: 'p', status: 'voting', ...over }) as Proposal

describe('proposalsTouchingPot', () => {
  it('берёт переносы и расходы из копилки, чужие нет', () => {
    const list = [proposal({ id: 'a', pot_id: 'x' }), proposal({ id: 'b', source_pot_id: 'x' }), proposal({ id: 'c', pot_id: 'y' })]
    expect(proposalsTouchingPot(list, 'x').map((p) => p.id)).toEqual(['a', 'b'])
  })
})

describe('potCloseBlocker', () => {
  const empty = { status: 'active', balance_zat: '0' } as const
  it('пустую копилку без заявок закрыть можно', () => {
    expect(potCloseBlocker(empty, [proposal({ status: 'confirmed' })])).toBeNull()
  })
  it('остаток мешает', () => {
    expect(potCloseBlocker({ ...empty, balance_zat: '1' }, [])).toMatch(/остались деньги/)
  })
  it('открытая заявка мешает, завершённая нет', () => {
    expect(potCloseBlocker(empty, [proposal({ status: 'voting' })])).toMatch(/открытые заявки/)
    expect(potCloseBlocker(empty, [proposal({ status: 'rejected' })])).toBeNull()
  })
  it('закрытая уже закрыта', () => {
    expect(potCloseBlocker({ status: 'closed', balance_zat: '0' }, [])).toMatch(/уже закрыта/)
  })
})

describe('buildPotBody', () => {
  it('пустая цель не уходит в запрос', () => {
    expect(buildPotBody({ name: ' Отпуск ', goal: '' })).toEqual({ name: 'Отпуск' })
  })
  it('цель переводится в zatoshi', () => {
    expect(buildPotBody({ name: 'Отпуск', goal: '5' })).toEqual({ name: 'Отпуск', target_zat: '500000000' })
  })
})

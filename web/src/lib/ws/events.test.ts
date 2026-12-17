import { describe, expect, it } from 'vitest'
import { describeEvent, queryKeysToInvalidate, toFundEvent } from './events'

function event(type: string, data: Record<string, unknown>, fundId = 'fund-1') {
  return toFundEvent({ id: '1', type, fund_id: fundId, occurred_at: '2026-12-16T12:00:00Z', data })
}

describe('toFundEvent', () => {
  it('принимает известные типы', () => {
    expect(event('vote.cast', {})).not.toBeNull()
    expect(event('tx.confirmed', {})).not.toBeNull()
  })
  it('отбрасывает неизвестные и мусор', () => {
    expect(event('future.event', {})).toBeNull()
    expect(toFundEvent('string')).toBeNull()
    expect(toFundEvent(null)).toBeNull()
  })
})

describe('describeEvent', () => {
  it('описывает деньги и участников', () => {
    expect(describeEvent(event('deposit.confirmed', { amount_zat: '150000000' })!)).toBe('Пополнение 1.5 ZEC зачислено')
    expect(describeEvent(event('member.joined', { name: 'Азамат' })!)).toBe('Азамат присоединился к фонду')
    expect(describeEvent(event('vote.cast', { decision: 'reject' })!)).toBe('Голос «против» отдан')
    expect(describeEvent(event('keygen.round_ready', { round: 2 })!)).toBe('Раунд 2 создания ключа готов')
  })
})

describe('queryKeysToInvalidate', () => {
  it('vote.cast инвалидирует конкретную заявку', () => {
    const keys = queryKeysToInvalidate(event('vote.cast', { proposal_id: 'p-1' })!)
    expect(keys).toContainEqual(['proposal', 'p-1'])
    expect(keys).toContainEqual(['proposals'])
  })

  it('signing.package_ready инвалидирует сессию подписи', () => {
    const keys = queryKeysToInvalidate(
      event('signing.package_ready', { signing_session_id: 's-1', proposal_id: 'p-1', deadline: '2026-12-16T13:00:00Z' })!,
    )
    expect(keys).toContainEqual(['signing', 's-1'])
    expect(keys).toContainEqual(['proposal', 'p-1'])
  })

  it('deposit.confirmed инвалидирует баланс и транзакции', () => {
    const keys = queryKeysToInvalidate(event('deposit.confirmed', { txid: 'a'.repeat(64), amount_zat: '1' })!)
    expect(keys).toContainEqual(['balance'])
    expect(keys).toContainEqual(['transactions'])
  })

  it('member.joined инвалидирует состав и карточку фонда', () => {
    const keys = queryKeysToInvalidate(event('member.joined', { member_id: 'm', user_id: 'u', name: 'x', role: 'member' })!)
    expect(keys).toContainEqual(['members', 'fund-1'])
    expect(keys).toContainEqual(['fund', 'fund-1'])
  })
})

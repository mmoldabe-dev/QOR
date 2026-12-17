import { readFileSync } from 'node:fs'
import { describe, expect, it } from 'vitest'
import { FUND_EVENT_TYPES, describeEvent, queryKeysToInvalidate, toFundEvent } from './events'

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
    expect(describeEvent(event('deposit.confirmed', { amount_zat: '150000000' })!)).toBe('Пополнение 1,50 ZEC зачислено')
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

describe('новые события этапов 4 и 5', () => {
  it('описывает копилки, займы, разделение расходов и закрытие', () => {
    expect(describeEvent(event('pot.created', { pot_id: 'p', name: 'Отпуск' })!)).toBe('Создана копилка «Отпуск»')
    expect(describeEvent(event('pot.updated', { pot_id: 'p', status: 'closed' })!)).toBe('Копилка закрыта')
    expect(describeEvent(event('loan.created', { principal_zat: '50000000' })!)).toBe('Выдан заём на 0,50 ZEC')
    expect(describeEvent(event('loan.repayment_recorded', { amount_zat: '20000000', status: 'repaid' })!)).toBe('Заём полностью возвращён')
    expect(describeEvent(event('loan.written_off', { written_off_zat: '30000000' })!)).toBe('Долг по займу списан: 0,30 ZEC')
    expect(describeEvent(event('split.created', { title: 'Ужин', total_zat: '10000000' })!)).toBe('Расход разделён: «Ужин» 0,10 ZEC')
    expect(describeEvent(event('fund.closing', { initiated_by: 'schedule' })!)).toBe('Срок фонда истёк: фонд закрывается')
    expect(describeEvent(event('tx.failed', { reason: 'expired' })!)).toBe('Транзакция не удалась: истёк срок подписи')
  })

  it('не падает на повреждённой сумме', () => {
    expect(describeEvent(event('deposit.confirmed', { amount_zat: '1.5' })!)).toBe('Пополнение зачислено')
  })

  it('обновляет списки фонда и конкретные сущности', () => {
    expect(queryKeysToInvalidate(event('pot.created', { pot_id: 'p-1', name: 'x' })!)).toEqual(
      expect.arrayContaining([['pots', 'fund-1'], ['pot', 'p-1'], ['balance']]),
    )
    expect(queryKeysToInvalidate(event('loan.repayment_recorded', { loan_id: 'l-1', status: 'active' })!)).toEqual(
      expect.arrayContaining([['loans', 'fund-1'], ['loan', 'l-1'], ['loanRepayments', 'l-1'], ['loanGuarantees', 'l-1']]),
    )
    expect(queryKeysToInvalidate(event('guarantee.created', { loan_id: 'l-1' })!)).toContainEqual(['loanGuarantees', 'l-1'])
    expect(queryKeysToInvalidate(event('split.created', { split_id: 's' })!)).toEqual(
      expect.arrayContaining([['splits', 'fund-1'], ['debts', 'fund-1']]),
    )
    expect(queryKeysToInvalidate(event('chat.message', { message_id: 'm' })!)).toEqual([['chat', 'fund-1']])
    expect(queryKeysToInvalidate(event('reminder.due', { event_id: 'e' })!)).toEqual([['calendar', 'fund-1']])
    expect(queryKeysToInvalidate(event('fund.closed', {})!)).toEqual(expect.arrayContaining([['fund', 'fund-1'], ['closing', 'fund-1']]))
  })

  it('не требует поля сущности: без loan_id обновляет только список', () => {
    const keys = queryKeysToInvalidate(event('loan.created', {})!)
    expect(keys).toContainEqual(['loans', 'fund-1'])
    expect(keys.some((key) => key[0] === 'loan')).toBe(false)
  })

  it('keygen.completed обновляет сессию церемонии', () => {
    expect(queryKeysToInvalidate(event('keygen.completed', { keygen_session_id: 'k-1' })!)).toContainEqual(['keygen', 'k-1'])
  })
})

describe('контракт событий', () => {
  it('список типов совпадает с enum envelope.schema.json', () => {
    const envelope = JSON.parse(readFileSync('../api/events/envelope.schema.json', 'utf8')) as {
      properties: { type: { enum: string[] } }
    }
    expect([...FUND_EVENT_TYPES].sort()).toEqual([...envelope.properties.type.enum].sort())
  })

  it('у каждого типа есть текст ленты и запросы для инвалидации', () => {
    for (const type of FUND_EVENT_TYPES) {
      const e = event(type, {})!
      expect(describeEvent(e).length, type).toBeGreaterThan(0)
      expect(queryKeysToInvalidate(e).length, type).toBeGreaterThan(0)
    }
  })
})

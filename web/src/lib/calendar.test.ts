import { describe, expect, it } from 'vitest'
import type { CalendarEntry } from '../api/queries'
import { customEventId, dayKey, entryTarget, groupByDay, gridRange, monthGrid, monthTitle, periodRange, toLocalInput } from './calendar'

const entry = (over: Partial<CalendarEntry>): CalendarEntry => ({
  id: 'custom:11111111-1111-4111-8111-111111111111',
  source: 'custom',
  title: 'Взнос',
  starts_at: new Date(2026, 11, 5, 9, 0).toISOString(),
  visibility: 'fund',
  ...over,
})

describe('monthGrid', () => {
  it('начинается с понедельника и заканчивается воскресеньем', () => {
    // 1 декабря 2026 — вторник
    const weeks = monthGrid(2026, 11)
    expect(weeks).toHaveLength(5)
    expect(weeks[0]![0]!.key).toBe('2026-11-30')
    expect(weeks[0]![0]!.inMonth).toBe(false)
    expect(weeks[0]![1]!.key).toBe('2026-12-01')
    expect(weeks[4]![6]!.key).toBe('2027-01-03')
    expect(weeks.every((w) => w.length === 7)).toBe(true)
  })
  it('шесть недель, когда месяц начинается в конце недели', () => {
    // 1 августа 2026 — суббота, 31 день
    expect(monthGrid(2026, 7)).toHaveLength(6)
  })
  it('февраль с понедельника умещается в четыре недели', () => {
    // 1 февраля 2027 — понедельник, 28 дней
    expect(monthGrid(2027, 1)).toHaveLength(4)
  })
  it('границы запроса покрывают сетку и не превышают 366 дней', () => {
    const { from, to } = gridRange(monthGrid(2026, 11))
    expect(dayKey(from)).toBe('2026-11-30')
    expect(dayKey(to)).toBe('2027-01-04')
  })
})

describe('periodRange', () => {
  it('включает последний день', () => {
    const { range, error } = periodRange('2026-12-01', '2026-12-31')
    expect(error).toBeNull()
    expect(dayKey(range!.to)).toBe('2027-01-01')
  })
  it('отвергает перевёрнутый и слишком длинный период', () => {
    expect(periodRange('2026-12-10', '2026-12-01').error).toMatch(/раньше/)
    expect(periodRange('2026-01-01', '2027-01-02').error).toMatch(/366/)
    expect(periodRange('', '2026-01-01').error).toMatch(/обе/)
  })
  it('год допустим', () => {
    expect(periodRange('2026-01-01', '2026-12-31').error).toBeNull()
  })
})

describe('groupByDay', () => {
  it('группирует по локальному дню и сортирует по времени', () => {
    const map = groupByDay([
      entry({ id: 'custom:b', starts_at: new Date(2026, 11, 5, 18, 0).toISOString() }),
      entry({ id: 'custom:a', starts_at: new Date(2026, 11, 5, 9, 0).toISOString() }),
      entry({ id: 'custom:c', starts_at: new Date(2026, 11, 6, 1, 0).toISOString() }),
    ])
    expect(map.get('2026-12-05')?.map((e) => e.id)).toEqual(['custom:a', 'custom:b'])
    expect(map.get('2026-12-06')).toHaveLength(1)
  })
})

describe('entryTarget и customEventId', () => {
  it('ведёт на заявку, займы и фонд', () => {
    expect(entryTarget(entry({ source: 'proposal', id: 'proposal:p', ref_id: 'p' }), 'f')).toEqual({
      to: '/funds/$fundId/proposals/$proposalId',
      params: { fundId: 'f', proposalId: 'p' },
    })
    expect(entryTarget(entry({ source: 'loan', id: 'loan:l', ref_id: 'l' }), 'f')?.to).toBe('/funds/$fundId/loans')
    expect(entryTarget(entry({ source: 'fund', id: 'fund:f', ref_id: 'f' }), 'f')?.to).toBe('/funds/$fundId')
    expect(entryTarget(entry({}), 'f')).toBeNull()
  })
  it('id своего события берётся из записи', () => {
    expect(customEventId(entry({}))).toBe('11111111-1111-4111-8111-111111111111')
    expect(customEventId(entry({ source: 'loan', id: 'loan:x' }))).toBeNull()
  })
})

describe('мелочи', () => {
  it('заголовок месяца и значение datetime-local', () => {
    expect(monthTitle(2026, 11)).toBe('Декабрь 2026')
    expect(toLocalInput(new Date(2026, 0, 5, 9, 7))).toBe('2026-01-05T09:07')
  })
})

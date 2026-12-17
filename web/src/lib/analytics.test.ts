import { describe, expect, it } from 'vitest'
import { dayKey } from './calendar'
import { isEmptySeries, periodLabel, presetRange, resolveRange, sharePercent, summarize, toChartRows, zatForPlot } from './analytics'

const period = (start: string, inflow: string, outflow: string, fees: string, balance: string) => ({
  period_start: start,
  inflow_zat: inflow,
  outflow_zat: outflow,
  fees_zat: fees,
  balance_zat: balance,
})

describe('presetRange', () => {
  const now = new Date(2026, 11, 18, 15, 30)
  it('7 дней включает сегодня', () => {
    const { from, to } = presetRange('7d', now)
    expect(dayKey(from)).toBe('2026-12-12')
    expect(dayKey(to)).toBe('2026-12-19')
  })
  it('этот месяц начинается с первого числа', () => {
    expect(dayKey(presetRange('month', now).from)).toBe('2026-12-01')
  })
  it('90 дней укладываются в лимит 366', () => {
    const { from, to } = presetRange('90d', now)
    expect(to.getTime() - from.getTime()).toBeLessThanOrEqual(366 * 86_400_000)
  })
})

describe('resolveRange', () => {
  const now = new Date(2026, 11, 18)
  it('свой период валидируется', () => {
    expect(resolveRange('custom', { from: '2026-01-01', to: '2027-06-01' }, now).error).toMatch(/366/)
    expect(resolveRange('custom', { from: '2026-12-01', to: '2026-12-10' }, now).range).not.toBeNull()
  })
})

describe('zatForPlot', () => {
  it('переводит строку zatoshi в число для графика', () => {
    expect(zatForPlot('150000000')).toBe(150_000_000)
    expect(zatForPlot('0')).toBe(0)
  })
})

describe('toChartRows и summarize', () => {
  const series = [
    period('2026-12-01T00:00:00Z', '900000000', '100000000', '20000', '799980000'),
    period('2026-12-02T00:00:00Z', '0', '50000000', '10000', '749970000'),
  ]
  it('сохраняет исходные строки для подписей', () => {
    const rows = toChartRows(series, 'day')
    expect(rows[0]).toMatchObject({ label: '1 дек.', inflow: 900_000_000, outflowZat: '100000000' })
  })
  it('суммирует потоки, остаток берёт с последнего периода', () => {
    expect(summarize(series)).toEqual({ inflow: 900000000n, outflow: 150000000n, fees: 30000n, endBalance: 749970000n })
    expect(summarize([]).endBalance).toBeNull()
  })
  it('распознаёт пустой ряд', () => {
    expect(isEmptySeries([period('2026-12-01T00:00:00Z', '0', '0', '0', '0')])).toBe(true)
    expect(isEmptySeries(series)).toBe(false)
  })
})

describe('periodLabel', () => {
  it('день, неделя, месяц в UTC', () => {
    expect(periodLabel('2026-12-07T00:00:00Z', 'day')).toBe('7 дек.')
    expect(periodLabel('2026-12-07T00:00:00Z', 'week')).toBe('7 дек. – 13 дек.')
    expect(periodLabel('2026-12-01T00:00:00Z', 'month')).toMatch(/дек.*2026/)
  })
})

describe('sharePercent', () => {
  it('доля с точностью до десятой', () => {
    expect(sharePercent(1n, 3n)).toBe(33.3)
    expect(sharePercent(5n, 0n)).toBe(0)
  })
})

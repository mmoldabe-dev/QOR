import { dateLocale, translate } from '../i18n/translate'
import type { AnalyticsBucket } from '../api/queries'
import type { components } from '../api/types.gen'
import { addDays, periodRange, startOfDay } from './calendar'
import { parseZatString } from './money'

type Period = components['schemas']['AnalyticsPeriod']

export type RangePreset = '7d' | '30d' | '90d' | 'month' | 'custom'

export const PRESETS: ReadonlyArray<{ id: RangePreset; label: string; bucket: AnalyticsBucket }> = [
  { id: '7d', label: translate("7 дней"), bucket: 'day' },
  { id: '30d', label: translate("30 дней"), bucket: 'day' },
  { id: '90d', label: translate("90 дней"), bucket: 'week' },
  { id: 'month', label: translate("Этот месяц"), bucket: 'day' },
  { id: 'custom', label: translate("Свой период"), bucket: 'week' },
]

export const BUCKETS: ReadonlyArray<{ id: AnalyticsBucket; label: string }> = [
  { id: 'day', label: translate("По дням") },
  { id: 'week', label: translate("По неделям") },
  { id: 'month', label: translate("По месяцам") },
]

/** Диапазон пресета: границы по локальным суткам, конец включает сегодняшний день. */
export function presetRange(preset: Exclude<RangePreset, 'custom'>, now: Date): { from: Date; to: Date } {
  const today = startOfDay(now)
  const tomorrow = addDays(today, 1)
  switch (preset) {
    case '7d':
      return { from: addDays(today, -6), to: tomorrow }
    case '30d':
      return { from: addDays(today, -29), to: tomorrow }
    case '90d':
      return { from: addDays(today, -89), to: tomorrow }
    case 'month':
      return { from: new Date(today.getFullYear(), today.getMonth(), 1), to: tomorrow }
  }
}

/** Диапазон выбранного пресета или произвольных дат. */
export function resolveRange(
  preset: RangePreset,
  custom: { from: string; to: string },
  now: Date,
): { range: { from: Date; to: Date } | null; error: string | null } {
  if (preset === 'custom') return periodRange(custom.from, custom.to)
  return { range: presetRange(preset, now), error: null }
}

/**
 * zatoshi → число для осей и столбиков. Только для рисования: числа до 2^53 zatoshi (90 млн ZEC)
 * точны, подписи осей и подсказок обратно собираются через bigint из этого числа или из исходной строки.
 */
export function zatForPlot(zat: string): number {
  return Number(parseZatString(zat))
}

const dayFmt = new Intl.DateTimeFormat(dateLocale, { day: 'numeric', month: 'short', timeZone: 'UTC' })
const monthFmt = new Intl.DateTimeFormat(dateLocale, { month: 'short', year: 'numeric', timeZone: 'UTC' })

/** Подпись периода; бэкенд режет периоды по UTC, поэтому и подписи в UTC. */
export function periodLabel(startIso: string, bucket: AnalyticsBucket): string {
  const start = new Date(startIso)
  if (bucket === 'month') return monthFmt.format(start).replace(' г.', '')
  if (bucket === 'week') {
    const end = new Date(start.getTime() + 6 * 86_400_000)
    return `${dayFmt.format(start)} – ${dayFmt.format(end)}`
  }
  return dayFmt.format(start)
}

export type ChartRow = {
  label: string
  start: string
  inflow: number
  outflow: number
  fees: number
  balance: number
  inflowZat: string
  outflowZat: string
  feesZat: string
  balanceZat: string
}

export function toChartRows(series: readonly Period[], bucket: AnalyticsBucket): ChartRow[] {
  return series.map((p) => ({
    label: periodLabel(p.period_start, bucket),
    start: p.period_start,
    inflow: zatForPlot(p.inflow_zat),
    outflow: zatForPlot(p.outflow_zat),
    fees: zatForPlot(p.fees_zat),
    balance: zatForPlot(p.balance_zat),
    inflowZat: p.inflow_zat,
    outflowZat: p.outflow_zat,
    feesZat: p.fees_zat,
    balanceZat: p.balance_zat,
  }))
}

export type AnalyticsTotals = { inflow: bigint; outflow: bigint; fees: bigint; endBalance: bigint | null }

/** Итоги диапазона: суммы потоков и остаток на конец последнего периода. */
export function summarize(series: readonly Period[]): AnalyticsTotals {
  let inflow = 0n
  let outflow = 0n
  let fees = 0n
  for (const p of series) {
    inflow += parseZatString(p.inflow_zat)
    outflow += parseZatString(p.outflow_zat)
    fees += parseZatString(p.fees_zat)
  }
  const last = series[series.length - 1]
  return { inflow, outflow, fees, endBalance: last ? parseZatString(last.balance_zat) : null }
}

/** Доля вклада для полосы: целые проценты, только для ширины. */
export function sharePercent(part: bigint, total: bigint): number {
  if (total <= 0n) return 0
  return Number((part * 1000n) / total) / 10
}

/** Нет ни одного движения денег в диапазоне. */
export function isEmptySeries(series: readonly Period[]): boolean {
  return series.every((p) => p.inflow_zat === '0' && p.outflow_zat === '0' && p.fees_zat === '0')
}

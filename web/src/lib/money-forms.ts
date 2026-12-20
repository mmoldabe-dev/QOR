import { translate } from '../i18n/translate'
import { z } from 'zod'
import { formatZec, parseZecToZat } from './money'

/** Сроки открытого голосования в формах заявок. */
export const VOTING_DURATIONS = [
  { label: translate("24 часа"), hours: 24 },
  { label: translate("3 дня"), hours: 72 },
  { label: translate("7 дней"), hours: 168 },
] as const

export const DEFAULT_VOTING_HOURS = 24

/** Комиссия по умолчанию: 0,0001 ZEC, как в макете «Комиссия (максимум)». */
export const DEFAULT_MAX_FEE_ZAT = 10_000n

/** Конец голосования через N часов от момента `now` (RFC 3339). */
export function votingDeadline(hours: number, now: number = Date.now()): string {
  return new Date(now + hours * 3_600_000).toISOString()
}

/** Положительная сумма в ZEC из поля ввода. */
export const positiveZecField = z
  .string()
  .refine((v) => parseZecToZat(v) !== null, translate("Введите корректную сумму"))
  .refine((v) => (parseZecToZat(v) ?? 0n) > 0n, translate("Сумма должна быть больше нуля"))

/** Сумма в ZEC, ноль допустим (комиссия). */
export const zecFeeField = z.string().refine((v) => parseZecToZat(v) !== null, translate("Введите корректный лимит комиссии"))

/** Необязательная положительная сумма: пустая строка означает «не задана». */
export const optionalPositiveZecField = z
  .string()
  .refine((v) => v.trim() === '' || parseZecToZat(v) !== null, translate("Введите корректную сумму"))
  .refine((v) => v.trim() === '' || (parseZecToZat(v) ?? 0n) > 0n, translate("Сумма должна быть больше нуля"))

export const addressField = z.string().trim().min(8, translate("Адрес Zcash testnet")).max(512, translate("Слишком длинный адрес"))

/** zatoshi → строка для поля ввода: без группировки, без хвостовых нулей. */
export function zatToZecInput(zat: bigint | string): string {
  return formatZec(zat).replaceAll('\u00A0', '').replace('\u2212', '-').replace(/([,.]\d*?)0+$/, '$1').replace(/[,.]$/, '')
}

/** Доля part от total в сотых процента (0…10000), целочисленно и без float. */
export function shareBps(part: bigint | string, total: bigint | string): number {
  const p = BigInt(part)
  const t = BigInt(total)
  if (t <= 0n || p <= 0n) return 0
  const bps = (p * 10_000n) / t
  return Number(bps > 10_000n ? 10_000n : bps)
}

/** Подпись процента для интерфейса: 3333 → «33,3 %». */
export function formatBps(bps: number): string {
  const whole = Math.floor(bps / 100)
  const frac = bps % 100
  return `${whole}${frac === 0 ? '' : `,${String(Math.floor(frac / 10))}`}\u202F%`
}

/** CSS-ширина полосы прогресса по долям. */
export function barWidth(part: bigint | string, total: bigint | string): string {
  return `${shareBps(part, total) / 100}%`
}

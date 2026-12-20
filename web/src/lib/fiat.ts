import { language } from '../i18n/translate'
import { formatZatAmount, ZAT_PER_ZEC } from './money'

const MINOR_PER_KZT = 100n
const decimalSeparator = language === 'en' ? '.' : ','
const MAX_ZAT = 9_223_372_036_854_775_807n

/** Курс как дробь: тенге за 1 ZEC = numerator / denominator (десятичная строка бэкенда без потерь). */
export interface KztRate {
  numerator: bigint
  denominator: bigint
}

const RATE_PATTERN = /^(\d{1,12})(?:\.(\d{1,12}))?$/

/** Разбор десятичной строки курса («18250.37»); пусто, ноль и мусор дают null: тогда тенге не показываем. */
export function parseKztRate(rate: string): KztRate | null {
  const match = RATE_PATTERN.exec(rate.trim())
  if (!match) return null
  const fraction = match[2] ?? ''
  const numerator = BigInt(match[1] + fraction)
  if (numerator === 0n) return null
  return { numerator, denominator: 10n ** BigInt(fraction.length) }
}

function roundedDivide(value: bigint, scale: bigint): bigint {
  const abs = value < 0n ? -value : value
  const rounded = (abs * 2n + scale) / (scale * 2n)
  return value < 0n ? -rounded : rounded
}

/** Целые тенге из zatoshi: округление до ближайшего, половина от нуля. */
export function zatToKzt(zat: bigint, rate: KztRate): bigint {
  return roundedDivide(zat * rate.numerator, ZAT_PER_ZEC * rate.denominator)
}

/** Сотые доли тенге для полей ввода. */
export function zatToKztMinor(zat: bigint, rate: KztRate): bigint {
  return roundedDivide(zat * rate.numerator * MINOR_PER_KZT, ZAT_PER_ZEC * rate.denominator)
}

export function formatKztInput(zat: bigint, rate: KztRate): string {
  const minor = zatToKztMinor(zat, rate)
  const abs = minor < 0n ? -minor : minor
  const fraction = abs % MINOR_PER_KZT
  return `${minor < 0n ? '-' : ''}${abs / MINOR_PER_KZT}${fraction === 0n ? '' : `${decimalSeparator}${fraction.toString().padStart(2, '0')}`}`
}

/** Тенге с запятой или точкой и группировкой пробелами → ближайший zatoshi. */
export function parseKztToZat(input: string, rate: KztRate): bigint | null {
  const match = /^(\d{1,24}|\d{1,3}(?:[ \u00A0\u202F]\d{3}){1,7})(?:[,.](\d{1,2}))?$/.exec(input.trim())
  if (!match?.[1]) return null
  const whole = match[1].replace(/[ \u00A0\u202F]/g, '')
  const minor = BigInt(whole) * MINOR_PER_KZT + BigInt((match[2] ?? '').padEnd(2, '0'))
  const zat = roundedDivide(minor * ZAT_PER_ZEC * rate.denominator, MINOR_PER_KZT * rate.numerator)
  if (zat > MAX_ZAT || (minor > 0n && zat === 0n)) return null
  return zat
}

/** Разряды целого по три неразрывным пробелом. */
function group(digits: string): string {
  return digits.replace(/\B(?=(\d{3})+$)/g, '\u00A0')
}

/**
 * «≈ 123 456 ₸». Ненулевая сумма меньше полутенге показывается как «< 1 ₸», чтобы мелочь не выглядела нулём.
 */
export function formatKztApprox(zat: bigint | string, rate: KztRate): string {
  const value = typeof zat === 'string' ? BigInt(zat) : zat
  const kzt = zatToKzt(value, rate)
  if (kzt === 0n && value !== 0n) return `< 1\u00A0₸`
  const sign = kzt < 0n ? '\u2212' : ''
  return `≈ ${sign}${group((kzt < 0n ? -kzt : kzt).toString())}\u00A0₸`
}

/** Основная подпись суммы. Для формы показываем также сотые доли тенге. */
export function formatKztPrimary(zat: bigint | string, rate: KztRate, fractional = false): string {
  const value = BigInt(zat)
  if (value === 0n) return '0\u00A0₸'
  if (!fractional) return formatKztApprox(value, rate)
  const exact = formatKztInput(value < 0n ? -value : value, rate)
  if (exact === '0') return `< 0${decimalSeparator}01\u00A0₸`
  const [whole, fraction] = exact.split(decimalSeparator)
  return `≈ ${value < 0n ? '−' : ''}${group(whole!)}${fraction ? `${decimalSeparator}${fraction}` : ''}\u00A0₸`
}

export function formatMoneyPrimary(zat: bigint | string, rate?: KztRate, fractional = false): string {
  return rate ? formatKztPrimary(zat, rate, fractional) : formatZatAmount(zat, { trimTrailingZeros: true })
}

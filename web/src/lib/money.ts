/**
 * Деньги в zatoshi: только целые числа и строки. Ни одного float.
 * 1 ZEC = 100_000_000 zatoshi (8 знаков после запятой).
 * Формат отображения — русский: «1 245,90 ZEC» (запятая, тонкий пробел в группах).
 */

export const ZAT_PER_ZEC = 100_000_000n
export const ZEC_DECIMALS = 8

/** Разбивает целую часть по 3 разряда неразрывным пробелом: 1234567 → «1 234 567». */
function groupDigits(digits: string): string {
  let out = ''
  for (let i = 0; i < digits.length; i++) {
    const fromLeft = digits.length - i
    out += digits[i]
    if (fromLeft > 1 && fromLeft % 3 === 1) out += '\u00A0'
  }
  return out
}

/**
 * Строгий разбор суммы в ZEC из ввода пользователя в zatoshi.
 * Принимает «N», «N.N…N» и «N,N…N» (до 8 знаков), без пробелов внутри,
 * без ведущих нулей у целой части (кроме самого «0»). Никаких float.
 */
export function parseZecToZat(input: string): bigint | null {
  const s = input.trim().replace(',', '.')
  if (!/^\d+(\.\d{1,8})?$/.test(s)) return null
  const dot = s.indexOf('.')
  const intPart = dot === -1 ? s : s.slice(0, dot)
  const fracPart = dot === -1 ? '' : s.slice(dot + 1)
  if (intPart.length > 1 && intPart[0] === '0') return null
  const frac = fracPart.padEnd(ZEC_DECIMALS, '0')
  return BigInt(intPart) * ZAT_PER_ZEC + BigInt(frac)
}

/** Разбор строки zatoshi из контракта: ^(0|[1-9][0-9]{0,18})$. */
export function parseZatString(zat: string): bigint {
  if (!/^(0|[1-9][0-9]{0,18})$/.test(zat)) {
    throw new Error(`Некорректная сумма zatoshi: ${JSON.stringify(zat)}`)
  }
  return BigInt(zat)
}

export interface FormatZecOptions {
  /** Убрать конечные нули, оставив минимум два знака как в макетах: 150000000 → «1,50», 10000 → «0,0001». */
  trimTrailingZeros?: boolean
}

/** zatoshi → десятичная строка ZEC с группировкой целой части. Строка из контракта или bigint. */
export function formatZec(zat: bigint | string, options: FormatZecOptions = {}): string {
  const value = typeof zat === 'string' ? parseZatString(zat) : zat
  const negative = value < 0n
  const abs = negative ? -value : value
  const whole = (abs / ZAT_PER_ZEC).toString()
  const frac = (abs % ZAT_PER_ZEC).toString().padStart(ZEC_DECIMALS, '0')
  const fracTrimmed = options.trimTrailingZeros ? frac.replace(/0+$/, '').padEnd(2, '0') : frac
  const sign = negative ? '\u2212' : ''
  const dot = fracTrimmed ? ',' : ''
  return `${sign}${groupDigits(whole)}${dot}${fracTrimmed}`
}

/** Сумма с единицей: «1 245,90 ZEC». */
export function formatZatAmount(zat: bigint | string, options: FormatZecOptions = {}): string {
  return `${formatZec(zat, options)} ZEC`
}

/** Сложить zatoshi из строк контракта и bigint. */
export function sumZat(values: Array<bigint | string>): bigint {
  return values.reduce<bigint>((acc, v) => acc + (typeof v === 'string' ? parseZatString(v) : v), 0n)
}

/** Человекочитаемый порог подписи: threshold=2 при 3 подписантах → «2 из 3». */
export function formatThreshold(threshold: number, signers: number): string {
  return `${threshold} из ${signers}`
}

/**
 * Строка «≈ 387 600 ₽» из макетов. Курс демонстрационный: реальные курсы валют
 * вне MVP (ТЗ раздел 2), в деньгах нигде не участвует — только подпись-подсказка.
 */
export const DEMO_ZEC_RUB = 311

export function formatRubApprox(zat: bigint | string): string {
  const v = typeof zat === 'string' ? parseZatString(zat) : zat
  if (v > 10_000_000_000_000n) return '≈ \u221E ₽'
  const rub = (Number(v) / 1e8) * DEMO_ZEC_RUB
  return `≈ ${new Intl.NumberFormat('ru-RU', { maximumFractionDigits: 0 }).format(rub)} ₽`
}

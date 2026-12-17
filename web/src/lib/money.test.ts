import { describe, expect, it } from 'vitest'
import { formatRubApprox, formatZatAmount, formatZec, parseZatString, parseZecToZat } from './money'

describe('parseZecToZat', () => {
  it('парсит целые и дробные суммы без float', () => {
    expect(parseZecToZat('1')).toBe(100_000_000n)
    expect(parseZecToZat('1.5')).toBe(150_000_000n)
    expect(parseZecToZat('1,5')).toBe(150_000_000n)
    expect(parseZecToZat('0.0001')).toBe(10_000n)
    expect(parseZecToZat('0,00000001')).toBe(1n)
    expect(parseZecToZat('0')).toBe(0n)
    expect(parseZecToZat('12,34567890')).toBe(1_234_567_890n)
  })

  it('отбрасывает пробелы по краям', () => {
    expect(parseZecToZat(' 2,25 ')).toBe(225_000_000n)
  })

  it('отклоняет мусор', () => {
    const bad = ['', '.', '1.', ',5', '1.', '1.234567890', '-1', '01', '00.5', '1e3', '1 5', 'abc', '1.5.6', '+1']
    for (const input of bad) expect(parseZecToZat(input), input).toBeNull()
  })
})

describe('parseZatString', () => {
  it('принимает строки контракта', () => {
    expect(parseZatString('0')).toBe(0n)
    expect(parseZatString('150000000')).toBe(150_000_000n)
    expect(parseZatString('9223372036854775807')).toBe(9_223_372_036_854_775_807n)
  })

  it('отклоняет отрицательные, дробные и пустые', () => {
    expect(() => parseZatString('-1')).toThrow()
    expect(() => parseZatString('1.5')).toThrow()
    expect(() => parseZatString('')).toThrow()
    expect(() => parseZatString('007')).toThrow()
  })
})

describe('formatZec', () => {
  it('форматирует в русском формате с группировкой', () => {
    expect(formatZec(124_590_000_000n)).toBe('1\u00A0245,90000000')
    expect(formatZec(150_000_000n)).toBe('1,50000000')
    expect(formatZec(1_500_000_000_000n)).toBe('15\u00A0000,00000000')
  })

  it('trimTrailingZeros убирает нули, но оставляет два знака', () => {
    expect(formatZec(150_000_000n, { trimTrailingZeros: true })).toBe('1,50')
    expect(formatZec(100_000_000n, { trimTrailingZeros: true })).toBe('1,00')
    expect(formatZec(10_000n, { trimTrailingZeros: true })).toBe('0,0001')
    expect(formatZec(0n, { trimTrailingZeros: true })).toBe('0,00')
    expect(formatZec(124_590_000_000n, { trimTrailingZeros: true })).toBe('1\u00A0245,90')
  })

  it('отрицательные суммы со знаком минус', () => {
    expect(formatZec(-48_000_000_000n, { trimTrailingZeros: true })).toBe('\u2212480,00')
  })

  it('принимает строки контракта', () => {
    expect(formatZec('150000000')).toBe('1,50000000')
    expect(() => formatZec('-1')).toThrow()
  })
})

describe('formatZatAmount', () => {
  it('добавляет единицу', () => {
    expect(formatZatAmount('150000000', { trimTrailingZeros: true })).toBe('1,50 ZEC')
  })
})

describe('formatRubApprox', () => {
  it('демо-курс для подсказки', () => {
    expect(formatRubApprox('100000000')).toBe('≈ 311 ₽')
    expect(formatRubApprox('124590000000')).toBe('≈ 387\u00A0475 ₽')
  })
})

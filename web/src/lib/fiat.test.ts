import { describe, expect, it } from 'vitest'
import { formatKztApprox, formatKztPrimary, parseKztRate, parseKztToZat, zatToKzt } from './fiat'

const rate = (s: string) => {
  const r = parseKztRate(s)
  if (!r) throw new Error('rate')
  return r
}
const NB = '\u00A0'

describe('parseKztRate', () => {
  it('разбирает целый и дробный курс без потерь', () => {
    expect(parseKztRate('20000')).toEqual({ numerator: 20000n, denominator: 1n })
    expect(parseKztRate('18250.37')).toEqual({ numerator: 1825037n, denominator: 100n })
  })
  it('отвергает ноль, пусто, минус, экспоненту и мусор', () => {
    for (const bad of ['', '0', '0.000', '-5', '1e3', 'abc', '1,5', '1.', '.5', '1 000']) expect(parseKztRate(bad)).toBeNull()
  })
})

describe('zatToKzt', () => {
  it('считает ровно и округляет до ближайшего тенге, половина от нуля', () => {
    expect(zatToKzt(100_000_000n, rate('20000'))).toBe(20000n)
    expect(zatToKzt(50_000_000n, rate('1'))).toBe(1n) // 0.5 → 1
    expect(zatToKzt(49_999_999n, rate('1'))).toBe(0n)
    expect(zatToKzt(150_000_000n, rate('18250.37'))).toBe(27376n) // 27375,555 → 27376
    expect(zatToKzt(1n, rate('18250.37'))).toBe(0n)
  })
  it('не теряет точность на больших суммах (выше 2^53)', () => {
    const max = 9_223_372_036_854_775_807n
    // эталон посчитан отдельно точной дробью: 92233720368,54775807 × 18250,37
    expect(zatToKzt(max, rate('18250.37'))).toBe(1683299523202533n)
  })
  it('симметрично для отрицательных', () => {
    expect(zatToKzt(-50_000_000n, rate('1'))).toBe(-1n)
    expect(zatToKzt(-100_000_000n, rate('20000'))).toBe(-20000n)
  })
})

describe('formatKztApprox', () => {
  it('группирует разряды неразрывным пробелом', () => {
    expect(formatKztApprox('124590000000', rate('20000'))).toBe(`≈ 24${NB}918${NB}000${NB}₸`)
    expect(formatKztApprox(0n, rate('20000'))).toBe(`≈ 0${NB}₸`)
  })
  it('мелочь не выглядит нулём', () => {
    expect(formatKztApprox('1', rate('20000'))).toBe(`< 1${NB}₸`)
  })
  it('отрицательное с настоящим минусом', () => {
    expect(formatKztApprox(-100_000_000n, rate('1500.5'))).toBe(`≈ \u22121${NB}501${NB}₸`)
  })
})

describe('ввод суммы в тенге', () => {
  it('переводит сгруппированные суммы и тиыны в zatoshi', () => {
    expect(parseKztToZat('30\u202f000,50', rate('20000'))).toBe(150_002_500n)
    expect(parseKztToZat('1.00', rate('300000'))).toBe(333n)
    expect(formatKztPrimary(150_002_500n, rate('20000'), true)).toBe(`≈ 30${NB}000,50${NB}₸`)
  })

  it('отделяет ноль от ошибочной суммы и отклоняет переполнение', () => {
    expect(parseKztToZat('0', rate('20000'))).toBe(0n)
    for (const value of ['-1', '12 34', '1,234', '123₸', '999999999999999999999999']) {
      expect(parseKztToZat(value, rate('20000'))).toBeNull()
    }
    expect(parseKztToZat('0,01', rate('100000000'))).toBeNull()
  })
})

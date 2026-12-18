import { describe, expect, it } from 'vitest'
import { buildShares, equalShares, formatBps, parsePercentBps, percentShares, remainingText, sumShares } from './splits'

const ids = ['a', 'b', 'c']

describe('equalShares', () => {
  it('остаток по одному первым участникам', () => {
    const shares = equalShares(10_000_000n, ids)
    expect(shares.map((s) => s.shareZat)).toEqual([3_333_334n, 3_333_333n, 3_333_333n])
  })
  it('сумма равна итогу при любом числе участников', () => {
    for (let n = 1; n <= 9; n++) {
      const members = Array.from({ length: n }, (_, i) => String(i))
      expect(sumShares(equalShares(100_000_001n, members))).toBe(100_000_001n)
    }
  })
  it('пустой список', () => {
    expect(equalShares(5n, [])).toEqual([])
  })
})

describe('parsePercentBps', () => {
  it('разбирает до двух знаков', () => {
    expect(parsePercentBps('33,33')).toBe(3333n)
    expect(parsePercentBps('50')).toBe(5000n)
    expect(parsePercentBps('0.5')).toBe(50n)
    expect(parsePercentBps('100')).toBe(10000n)
    expect(parsePercentBps('')).toBe(0n)
  })
  it('отвергает лишнее', () => {
    expect(parsePercentBps('100,01')).toBeNull()
    expect(parsePercentBps('1,234')).toBeNull()
    expect(parsePercentBps('-5')).toBeNull()
    expect(parsePercentBps('abc')).toBeNull()
  })
})

describe('percentShares', () => {
  it('сумма долей равна итогу, остаток по крупнейшим дробным частям', () => {
    const shares = percentShares(100n, [
      { memberId: 'a', bps: 3333n },
      { memberId: 'b', bps: 3333n },
      { memberId: 'c', bps: 3334n },
    ])
    expect(sumShares(shares)).toBe(100n)
    expect(shares.map((s) => s.shareZat)).toEqual([33n, 33n, 34n])
  })
  it('равные остатки: первым в списке', () => {
    const shares = percentShares(1n, [
      { memberId: 'a', bps: 5000n },
      { memberId: 'b', bps: 5000n },
    ])
    expect(shares.map((s) => s.shareZat)).toEqual([1n, 0n])
  })
  it('большие суммы без потери точности', () => {
    const total = 9_007_199_254_740_993n
    const shares = percentShares(total, [
      { memberId: 'a', bps: 3333n },
      { memberId: 'b', bps: 6667n },
    ])
    expect(sumShares(shares)).toBe(total)
  })
})

describe('buildShares', () => {
  const base = { memberIds: ids, selected: new Set<string>(), values: {} }
  it('поровну между всеми', () => {
    const p = buildShares('equal', 10n, base)
    expect(p.problem).toBeNull()
    expect(p.shares.map((s) => s.shareZat)).toEqual([4n, 3n, 3n])
  })
  it('между выбранными в порядке участников', () => {
    const p = buildShares('selected', 10n, { ...base, selected: new Set(['c', 'a']) })
    expect(p.shares).toEqual([
      { memberId: 'a', shareZat: 5n },
      { memberId: 'c', shareZat: 5n },
    ])
    expect(buildShares('selected', 10n, base).problem).toMatch(/хотя бы одного/)
  })
  it('суммами: показывает остаток и ошибки', () => {
    const under = buildShares('exact', 100_000_000n, { ...base, values: { a: '0,4', b: '0,5' } })
    expect(under.problem).toMatch(/меньше/)
    expect(under.remaining).toBe(10_000_000n)
    const over = buildShares('exact', 100_000_000n, { ...base, values: { a: '0,6', b: '0,5' } })
    expect(over.remaining).toBe(-10_000_000n)
    expect(remainingText('exact', over.remaining)).toBe('Превышение на 0,10 ZEC')
    const ok = buildShares('exact', 100_000_000n, { ...base, values: { a: '0,6', b: '0,4' } })
    expect(ok.problem).toBeNull()
    expect(ok.shares).toHaveLength(2)
  })
  it('распределяет остаток округления только при совпадении сумм в тиынах', () => {
    const rate = { numerator: 300_000n, denominator: 1n }
    const input = { ...base, rate, values: { a: '0,00000333', b: '0,00000333' } }
    const rounded = buildShares('exact', 667n, input)
    expect(rounded.problem).toBeNull()
    expect(rounded.shares.map((share) => share.shareZat)).toEqual([334n, 333n])
    expect(buildShares('exact', 1_000n, input).problem).toBe('Суммы долей меньше суммы расхода')
  })

  it('суммами: нечитаемая строка помечается', () => {
    const p = buildShares('exact', 100n, { ...base, values: { a: 'abc' } })
    expect(p.invalid.has('a')).toBe(true)
    expect(p.shares).toEqual([])
  })
  it('процентами: ровно 100', () => {
    const bad = buildShares('percent', 100n, { ...base, values: { a: '50', b: '40' } })
    expect(bad.problem).toMatch(/меньше 100/)
    expect(remainingText('percent', bad.remaining)).toBe('Осталось распределить 10\u00A0%')
    const ok = buildShares('percent', 100n, { ...base, values: { a: '33,33', b: '33,33', c: '33,34' } })
    expect(ok.problem).toBeNull()
    expect(sumShares(ok.shares)).toBe(100n)
  })
  it('без суммы расхода доли не строятся', () => {
    expect(buildShares('equal', null, base).problem).toMatch(/сумму/)
  })
})

describe('formatBps', () => {
  it('целые и дробные', () => {
    expect(formatBps(10000n)).toBe('100\u00A0%')
    expect(formatBps(3333n)).toBe('33,33\u00A0%')
    expect(formatBps(50n)).toBe('0,5\u00A0%')
  })
})

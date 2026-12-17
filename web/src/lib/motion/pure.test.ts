import { describe, expect, it } from 'vitest'
import { easeOutCubic, freshKeys, interpolateBigint, mergeGhosts, removedGhosts, staggerDelay } from './pure'

describe('interpolateBigint', () => {
  it('концы отрезка точны, даже на суммах за пределами безопасного number', () => {
    const from = 9_007_199_254_740_993n
    const to = 21_000_000n * 100_000_000n
    expect(interpolateBigint(from, to, 0)).toBe(from)
    expect(interpolateBigint(from, to, 1)).toBe(to)
    expect(interpolateBigint(from, to, 1.7)).toBe(to)
    expect(interpolateBigint(from, to, Number.NaN)).toBe(from)
  })

  it('идёт монотонно и не выходит за пределы отрезка, вверх и вниз', () => {
    for (const [from, to] of [[0n, 123_456_789n], [500_000_000n, 1n], [-300n, 700n]] as const) {
      let last: bigint = from
      const lo = from < to ? from : to
      const hi = from < to ? to : from
      for (let i = 0; i <= 100; i++) {
        const value = interpolateBigint(from, to, easeOutCubic(i / 100))
        expect(value >= lo && value <= hi).toBe(true)
        if (from < to) expect(value >= last).toBe(true)
        else expect(value <= last).toBe(true)
        last = value
      }
      expect(last).toBe(to)
    }
  })

  it('равные значения возвращаются без изменений', () => {
    expect(interpolateBigint(42n, 42n, 0.5)).toBe(42n)
  })
})

describe('staggerDelay', () => {
  it('растёт линейно и упирается в потолок', () => {
    expect(staggerDelay(0)).toBe(0)
    expect(staggerDelay(3)).toBe(120)
    expect(staggerDelay(50)).toBe(320)
    expect(staggerDelay(-2)).toBe(0)
    expect(staggerDelay(2, 25, 4)).toBe(50)
  })
})

describe('freshKeys', () => {
  it('голова: новые сверху, подгрузка внизу не считается', () => {
    expect(freshKeys(['b', 'c'], ['a', 'b', 'c'], 'head')).toEqual(['a'])
    expect(freshKeys(['b', 'c'], ['b', 'c', 'd', 'e'], 'head')).toEqual([])
  })

  it('хвост: новые снизу, подгрузка старых сверху не считается', () => {
    expect(freshKeys(['a', 'b'], ['a', 'b', 'c'], 'tail')).toEqual(['c'])
    expect(freshKeys(['c', 'd'], ['a', 'b', 'c', 'd'], 'tail')).toEqual([])
  })

  it('первый набор данных — базовая линия, а не «новое»', () => {
    expect(freshKeys([], ['a', 'b'], 'head')).toEqual([])
    expect(freshKeys([], ['a', 'b'], 'tail')).toEqual([])
  })
})

describe('призраки удалённых элементов', () => {
  const key = (s: string) => s
  it('удалённый остаётся на своём месте и помечается уходящим', () => {
    const ghosts = removedGhosts(['a', 'b', 'c'], ['a', 'c'], key)
    expect(ghosts).toEqual([{ item: 'b', index: 1 }])
    expect(mergeGhosts(['a', 'c'], ghosts, key).map((e) => `${e.key}${e.exiting ? '*' : ''}`)).toEqual(['a', 'b*', 'c'])
  })

  it('вернувшийся элемент не дублируется призраком', () => {
    expect(mergeGhosts(['a', 'b'], [{ item: 'b', index: 1 }], key).map((e) => e.key)).toEqual(['a', 'b'])
  })
})

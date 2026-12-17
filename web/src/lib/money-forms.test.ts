import { describe, expect, it } from 'vitest'
import { barWidth, formatBps, shareBps, votingDeadline, zatToZecInput } from './money-forms'

describe('shareBps', () => {
  it('считает целочисленно и ограничивает 100 %', () => {
    expect(shareBps(1n, 3n)).toBe(3333)
    expect(shareBps('50000000', '100000000')).toBe(5000)
    expect(shareBps(200n, 100n)).toBe(10_000)
  })
  it('пустое и отрицательное дают ноль', () => {
    expect(shareBps(0n, 10n)).toBe(0)
    expect(shareBps(5n, 0n)).toBe(0)
    expect(shareBps(-1n, 10n)).toBe(0)
  })
  it('не теряет точность на суммах свыше 2^53', () => {
    expect(shareBps('9007199254740993', '18014398509481986')).toBe(5000)
  })
})

describe('formatBps и barWidth', () => {
  it('формат процента', () => {
    expect(formatBps(3333)).toBe('33,3\u202F%')
    expect(formatBps(10_000)).toBe('100\u202F%')
    expect(formatBps(0)).toBe('0\u202F%')
  })
  it('ширина полосы', () => {
    expect(barWidth(1n, 4n)).toBe('25%')
  })
})

describe('zatToZecInput', () => {
  it('без группировки и нулей на конце', () => {
    expect(zatToZecInput('150000000')).toBe('1,5')
    expect(zatToZecInput(123_456_789_000n)).toBe('1234,56789')
    expect(zatToZecInput('0')).toBe('0')
  })
})

describe('votingDeadline', () => {
  it('прибавляет часы к моменту', () => {
    expect(votingDeadline(24, Date.UTC(2026, 11, 1))).toBe('2026-12-02T00:00:00.000Z')
  })
})

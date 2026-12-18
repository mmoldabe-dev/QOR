import { describe, expect, it } from 'vitest'
import type { components } from '../api/types.gen'
import { equityRows, rawEquity } from './contributions'

type C = components['schemas']['Contribution']
const c = (member_id: string, deposits: string, borrowed: string, paid: string, received: string, net: string): C =>
  ({ member_id, deposits_zat: deposits, borrowed_zat: borrowed, cover_paid_zat: paid, cover_received_zat: received, net_zat: net })

describe('rawEquity', () => {
  it('вклады минус займы плюс покрытие полученное минус покрытие оплаченное', () => {
    expect(rawEquity(c('a', '500', '100', '20', '30', '410'))).toBe(410n)
    expect(rawEquity(c('a', '100', '300', '0', '0', '0'))).toBe(-200n)
  })
})

describe('equityRows', () => {
  it('доли по чистому вкладу, сортировка по убыванию, отсечение нуля помечено', () => {
    const { rows, total } = equityRows([c('a', '100', '300', '0', '0', '0'), c('b', '300', '0', '0', '0', '300'), c('c', '100', '0', '0', '0', '100')])
    expect(total).toBe(400n)
    expect(rows.map((r) => r.contribution.member_id)).toEqual(['b', 'c', 'a'])
    expect(rows.map((r) => r.bps)).toEqual([7500, 2500, 0])
    expect(rows.map((r) => r.clamped)).toEqual([false, false, true])
  })
  it('пустой список', () => {
    expect(equityRows([])).toEqual({ rows: [], total: 0n })
  })
})

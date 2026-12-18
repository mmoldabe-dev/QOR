import { describe, expect, it } from 'vitest'
import { addressHint, shortAddress } from './zcash-address'

const GOOD = `utest1${'q'.repeat(100)}`

describe('addressHint', () => {
  it('пусто — без подсказки, нормальный testnet-адрес — ok', () => {
    expect(addressHint('  ')).toBeNull()
    expect(addressHint(GOOD)?.tone).toBe('ok')
    expect(addressHint(`  ${GOOD}\n`)?.tone).toBe('ok')
  })
  it('ловит адрес основной сети, пробелы внутри, обрезанную и чужую строку', () => {
    expect(addressHint(`u1${'q'.repeat(100)}`)?.text).toMatch(/основной сети/)
    expect(addressHint('utest1abc def')?.text).toMatch(/пробел/)
    expect(addressHint('utest1abc')?.text).toMatch(/обрезан/)
    expect(addressHint('DE89370400440532013000')?.text).toMatch(/utest1/)
  })
})

describe('shortAddress', () => {
  it('сокращает длинный адрес, короткий не трогает', () => {
    expect(shortAddress(GOOD)).toBe('utest1qqqq…qqqqqq')
    expect(shortAddress('utest1abc')).toBe('utest1abc')
  })
})

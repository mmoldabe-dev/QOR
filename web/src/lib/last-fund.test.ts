import { describe, expect, it } from 'vitest'
import { pickChatFundId } from './last-fund'

const funds = [{ id: 'a' }, { id: 'b' }, { id: 'c' }]

describe('pickChatFundId', () => {
  it('явный выбор важнее последнего открытого, последний важнее основного', () => {
    expect(pickChatFundId(funds, 'c', 'b', 'a')).toBe('c')
    expect(pickChatFundId(funds, undefined, 'b', 'a')).toBe('b')
    expect(pickChatFundId(funds, undefined, null, 'a')).toBe('a')
  })
  it('чужой или удалённый фонд пропускается, фондов нет — ничего', () => {
    expect(pickChatFundId(funds, 'zzz', 'yyy', 'a')).toBe('a')
    expect(pickChatFundId([], 'a', 'a', 'a')).toBeUndefined()
  })
})

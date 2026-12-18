import { beforeEach, describe, expect, it } from 'vitest'
import { chatUnread } from './chat-unread'

describe('chatUnread', () => {
  beforeEach(() => chatUnread.reset())

  it('копит по фондам, суммирует и не считает открытый чат', () => {
    chatUnread.record('a')
    chatUnread.record('a')
    chatUnread.record('b')
    expect(chatUnread.getTotal()).toBe(3)
    chatUnread.setActive('a')
    expect(chatUnread.getTotal()).toBe(1)
    chatUnread.record('a')
    expect(chatUnread.getSnapshot().get('a')).toBeUndefined()
    chatUnread.setActive(null)
    chatUnread.record('a')
    expect(chatUnread.getTotal()).toBe(2)
  })
})

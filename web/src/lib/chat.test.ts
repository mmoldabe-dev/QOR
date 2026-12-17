import { describe, expect, it } from 'vitest'
import { bodyLength, dayLabel, groupByDate, mergeMessages, prependMessage, rateLimitResetAt, type ChatMessage } from './chat'

const msg = (id: string, author: string, body: string, createdAt: string): ChatMessage => ({
  id,
  fund_id: 'f',
  author_member_id: author,
  body,
  created_at: createdAt,
})

describe('mergeMessages', () => {
  const newestFirst = [msg('2', 'b', 'второе', '2026-12-18T10:01:00Z'), msg('1', 'a', 'первое', '2026-12-18T10:00:00Z')]

  it('показывает серверные сообщения от старых к новым, неподтверждённые в конце', () => {
    const items = mergeMessages(newestFirst, [{ tempId: 't', body: 'мое', createdAt: '2026-12-18T10:02:00Z' }], 'a')
    expect(items.map((i) => (i.pending ? i.tempId : i.id))).toEqual(['1', '2', 't'])
    expect(items[2]?.pending).toBe(true)
  })

  it('прячет неподтверждённое, когда событие уже принесло то же сообщение автора', () => {
    const real = [msg('9', 'a', 'мое', '2026-12-18T10:02:01Z'), ...newestFirst]
    const items = mergeMessages(real, [{ tempId: 't', body: 'мое', createdAt: '2026-12-18T10:02:00Z' }], 'a')
    expect(items.filter((i) => i.pending)).toHaveLength(0)
    expect(items).toHaveLength(3)
  })

  it('одно серверное сообщение закрывает только одно неподтверждённое с тем же текстом', () => {
    const real = [msg('9', 'a', 'да', '2026-12-18T10:02:01Z')]
    const pending = [
      { tempId: 't1', body: 'да', createdAt: '2026-12-18T10:02:00Z' },
      { tempId: 't2', body: 'да', createdAt: '2026-12-18T10:02:00Z' },
    ]
    const items = mergeMessages(real, pending, 'a')
    expect(items.filter((i) => i.pending)).toHaveLength(1)
  })

  it('чужое сообщение с тем же текстом не закрывает моё', () => {
    const real = [msg('9', 'b', 'мое', '2026-12-18T10:02:01Z')]
    const items = mergeMessages(real, [{ tempId: 't', body: 'мое', createdAt: '2026-12-18T10:02:00Z' }], 'a')
    expect(items.filter((i) => i.pending)).toHaveLength(1)
  })
})

describe('prependMessage', () => {
  const page = (ids: string[]) => ({ items: ids.map((id) => msg(id, 'a', id, '2026-12-18T10:00:00Z')) })
  it('кладёт новое в начало первой страницы', () => {
    const next = prependMessage({ pages: [page(['2']), page(['1'])] }, msg('3', 'a', '3', '2026-12-18T10:05:00Z'))
    expect(next?.pages[0]?.items.map((m) => m.id)).toEqual(['3', '2'])
    expect(next?.pages[1]?.items.map((m) => m.id)).toEqual(['1'])
  })
  it('повтор по id игнорируется', () => {
    const data = { pages: [page(['2']), page(['1'])] }
    expect(prependMessage(data, msg('1', 'a', '1', '2026-12-18T10:00:00Z'))).toBe(data)
  })
  it('без загруженных страниц ничего не делает', () => {
    expect(prependMessage(undefined, msg('1', 'a', '1', '2026-12-18T10:00:00Z'))).toBeUndefined()
  })
})

describe('groupByDate и dayLabel', () => {
  it('режет по локальным суткам', () => {
    const a = new Date(2026, 11, 17, 23, 50).toISOString()
    const b = new Date(2026, 11, 18, 0, 10).toISOString()
    const c = new Date(2026, 11, 18, 9, 0).toISOString()
    const groups = groupByDate([a, b, c], (x) => x)
    expect(groups.map((g) => g.items.length)).toEqual([1, 2])
  })
  it('сегодня, вчера и дата', () => {
    const now = new Date(2026, 11, 18, 12)
    expect(dayLabel(new Date(2026, 11, 18, 1), now)).toBe('Сегодня')
    expect(dayLabel(new Date(2026, 11, 17, 23), now)).toBe('Вчера')
    expect(dayLabel(new Date(2026, 11, 5), now)).toBe('5 декабря')
    expect(dayLabel(new Date(2025, 11, 5), now)).toMatch(/2025/)
  })
})

describe('bodyLength', () => {
  it('считает символы Unicode без пробелов по краям', () => {
    expect(bodyLength('  привет  ')).toBe(6)
    expect(bodyLength('😀😀')).toBe(2)
    expect(bodyLength('   ')).toBe(0)
  })
})

describe('rateLimitResetAt', () => {
  const now = Date.parse('2026-12-18T10:01:00Z')
  it('ждём, пока истечёт самое раннее из сообщений, блокирующих окно', () => {
    const own = Array.from({ length: 30 }, (_, i) => new Date(now - 50_000 + i * 1000).toISOString())
    expect(rateLimitResetAt(own, now)).toBe(now - 50_000 + 60_000)
  })
  it('сообщений больше лимита: освобождается, когда окно опустится ниже 30', () => {
    const own = Array.from({ length: 32 }, (_, i) => new Date(now - 50_000 + i * 1000).toISOString())
    expect(rateLimitResetAt(own, now)).toBe(now - 50_000 + 2000 + 60_000)
  })
  it('точный момент неизвестен: целое окно', () => {
    expect(rateLimitResetAt([], now)).toBe(now + 60_000)
    expect(rateLimitResetAt([new Date(now - 90_000).toISOString()], now)).toBe(now + 60_000)
  })
})

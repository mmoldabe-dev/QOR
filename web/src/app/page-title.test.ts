import { describe, expect, it } from 'vitest'
import { pageTitle } from './page-title'

describe('pageTitle', () => {
  it('корень: лендинг для гостя и «Главная» для вошедшего', () => {
    expect(pageTitle('/', false)).toContain('общие деньги')
    expect(pageTitle('/', true)).toBe('Главная — Zcash Fund')
  })

  it('экран фонда включает название фонда, а новая заявка не путается с карточкой', () => {
    expect(pageTitle('/funds/abc/proposals/new', true, 'Алтай')).toBe('Новая заявка · Алтай — Zcash Fund')
    expect(pageTitle('/funds/abc/proposals/7f', true, 'Алтай')).toBe('Заявка · Алтай — Zcash Fund')
    expect(pageTitle('/funds/new', true)).toBe('Новый фонд — Zcash Fund')
  })

  it('неизвестный путь даёт название бренда', () => {
    expect(pageTitle('/nope', false)).toBe('Zcash Fund')
  })
})

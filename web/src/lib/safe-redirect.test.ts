import { describe, expect, it } from 'vitest'
import { safeRedirect } from './safe-redirect'

describe('safeRedirect', () => {
  it('пропускает путь внутри приложения вместе с параметрами', () => {
    expect(safeRedirect('/funds/abc/pots?x=1#top')).toBe('/funds/abc/pots?x=1#top')
  })

  it('чужие и пустые адреса заменяет на главную', () => {
    expect(safeRedirect(undefined)).toBe('/')
    expect(safeRedirect('https://evil.example')).toBe('/')
    expect(safeRedirect('//evil.example')).toBe('/')
    expect(safeRedirect('/\\evil.example')).toBe('/')
  })
})

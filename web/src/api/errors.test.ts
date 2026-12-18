import { readFileSync } from 'node:fs'
import { describe, expect, it } from 'vitest'
import { ApiError, errorText, isNotFound, problemMessage, toApiError } from './errors'

describe('problemMessage', () => {
  it('знает все машинные коды из примеров OpenAPI', () => {
    const yaml = readFileSync('../api/openapi/openapi.yaml', 'utf8')
    const codes = new Set([...yaml.matchAll(/^\s+code: ([a-z][a-z0-9_]*)$/gm)].map((m) => m[1] as string))
    expect(codes.size).toBeGreaterThan(40)
    for (const code of codes) {
      expect(problemMessage(code), code).not.toBe('Что-то пошло не так')
    }
  })

  it('для неизвестного кода берёт заголовок, затем общий текст', () => {
    expect(problemMessage('future_code', 'Title')).toBe('Title')
    expect(problemMessage('future_code')).toBe('Что-то пошло не так')
  })
})

describe('toApiError', () => {
  it('сохраняет Problem Details с кодом', () => {
    const error = toApiError({ type: 'about:blank', title: 'Conflict', status: 409, code: 'pot_not_empty' }, 409)
    expect(error).toBeInstanceOf(ApiError)
    expect(error.code).toBe('pot_not_empty')
    expect(errorText(error)).toBe('Копилка не пуста: сначала переведите деньги обратно в фонд')
  })

  it('превращает не-JSON ответ прокси в понятную ошибку по статусу', () => {
    expect(toApiError('Bad Gateway', 502).code).toBe('service_unavailable')
    expect(toApiError('', 429).code).toBe('rate_limited')
    expect(toApiError(null, 401).code).toBe('authentication_required')
    expect(errorText(toApiError('<html>', 503))).toBe('Сервис временно недоступен')
  })
})

describe('errorText', () => {
  it('для кода, которого нет в карте, говорит по статусу, а не английским title', () => {
    const conflict = toApiError({ type: 'about:blank', title: 'Conflict', status: 409, code: 'something_new' }, 409)
    expect(errorText(conflict)).toBe('Действие сейчас недоступно: состояние изменилось')
  })

  it('понимает коды, которые бэкенд реально отдаёт', () => {
    expect(errorText(toApiError({ type: 'x', title: 'Conflict', status: 409, code: 'email_taken' }, 409))).toBe('Этот email уже зарегистрирован')
    expect(errorText(toApiError({ type: 'x', title: 'Gone', status: 410, code: 'invite_expired' }, 410))).toBe('Приглашение истекло или уже использовано')
  })

  it('сетевой сбой fetch даёт русский текст', () => {
    expect(errorText(new TypeError('Failed to fetch'))).toBe('Нет связи с сервером. Проверьте соединение и повторите')
  })

  it('прочие ошибки отдаёт как есть', () => {
    expect(errorText(new Error('Свой текст'))).toBe('Свой текст')
    expect(errorText('???')).toBe('Неизвестная ошибка')
  })
})

describe('isNotFound', () => {
  it('различает 404 и прочие ошибки', () => {
    expect(isNotFound(toApiError({ type: 'x', title: 'Not Found', status: 404, code: 'payout_address_not_set' }, 404))).toBe(true)
    expect(isNotFound(toApiError(null, 409))).toBe(false)
    expect(isNotFound(new Error('x'))).toBe(false)
  })
})

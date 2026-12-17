import createClient from 'openapi-fetch'
import type { Middleware } from 'openapi-fetch'
import type { paths } from './types.gen'
import { ApiError, toApiError } from './errors'

export const API_BASE = import.meta.env.VITE_API_BASE_URL ?? '/api/v1'

/** Требование контракта: на изменяющих запросах заголовок X-CSRF-Protection: 1. */
const csrfMiddleware: Middleware = {
  onRequest({ request }) {
    if (request.method !== 'GET') {
      request.headers.set('X-CSRF-Protection', '1')
    }
    return request
  },
}

export const api = createClient<paths>({ baseUrl: API_BASE })
api.use(csrfMiddleware)

/** Достаёт данные или бросает ApiError из Problem (RFC 9457). */
export function unwrap<T>(
  result: { data?: T; error?: unknown; response: Response },
  where: string,
): T {
  const { data, error, response } = result
  if (error !== undefined && error !== null) throw toApiError(error, response.status)
  if (!response.ok || data === undefined || data === null) {
    throw new ApiError(
      { type: 'about:blank', title: where, status: response.status, code: 'invalid_request' },
      response.status,
    )
  }
  return data
}

/** Для ответов без тела (204): бросает ApiError только на ошибке. */
export function unwrapEmpty(result: { error?: unknown; response: Response }): void {
  const { error, response } = result
  if (error !== undefined && error !== null) throw toApiError(error, response.status)
  if (!response.ok) throw toApiError(null, response.status)
}

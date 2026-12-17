import createClient from 'openapi-fetch'
import type { Middleware } from 'openapi-fetch'
import type { paths } from './types.gen'
import { ApiError, type Problem } from './errors'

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
export async function unwrap<T>(
  result: { data?: T; error?: unknown; response: Response },
  where: string,
): Promise<T> {
  const { data, error, response } = result
  if (error !== undefined && error !== null) {
    throw new ApiError(error as Problem, response.status)
  }
  if (data === undefined || data === null) {
    throw new ApiError({ type: 'about:blank', title: where, status: response.status, code: 'invalid_request' }, response.status)
  }
  return data
}

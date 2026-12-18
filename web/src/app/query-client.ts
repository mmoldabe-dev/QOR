import { QueryClient } from '@tanstack/react-query'
import { ApiError } from '../api/errors'

/** Отказ 4xx повтор не лечит: показываем его сразу. */
function retryTransient(failureCount: number, error: unknown): boolean {
  if (error instanceof ApiError && error.status >= 400 && error.status < 500) return false
  return failureCount < 1
}

export const queryClient = new QueryClient({
  defaultOptions: {
    queries: {
      retry: retryTransient,
      staleTime: 10_000,
      refetchOnWindowFocus: true,
    },
    mutations: {
      retry: 0,
    },
  },
})

import type { AnyRouter } from '@tanstack/react-router'
import { ApiError } from '../api/errors'
import { meOptions } from '../api/queries'
import { stopFundSocket } from './fund-socket'
import { queryClient } from './query-client'

/** 401 при живой сессии: она истекла или завершена на другом устройстве. Неверный пароль на входе сюда не относится. */
function isSessionLost(error: unknown): boolean {
  return error instanceof ApiError && error.status === 401 && error.code !== 'invalid_credentials'
}

/**
 * Любой 401 у вошедшего пользователя ведёт на вход с возвратом на текущий экран.
 * Кэш чистим, чтобы следующий пользователь браузера не увидел чужие данные.
 */
export function watchSessionExpiry(router: AnyRouter): void {
  let leaving = false
  const expire = () => {
    // Вошедшим считаем того, чей /me уже загружен: гостевые 401 ожидаемы
    if (leaving || queryClient.getQueryData(meOptions.queryKey) === undefined) return
    leaving = true
    const { href } = router.state.location
    stopFundSocket()
    queryClient.clear()
    void router.navigate({ to: '/login', search: { redirect: href }, replace: true }).finally(() => {
      leaving = false
    })
  }

  queryClient.getQueryCache().subscribe((event) => {
    if (event.type === 'updated' && event.action.type === 'error' && isSessionLost(event.action.error)) expire()
  })
  queryClient.getMutationCache().subscribe((event) => {
    if (event.type === 'updated' && event.action.type === 'error' && isSessionLost(event.action.error)) expire()
  })
}

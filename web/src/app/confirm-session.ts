import { translate } from '../i18n/translate'
import { ApiError } from '../api/errors'
import { fetchCurrentUser, meOptions } from '../api/queries'
import type { components } from '../api/types.gen'
import { clearSigningSession } from '../lib/keys/session'
import { stopFundSocket } from './fund-socket'
import { queryClient } from './query-client'

/** Проверяет новую cookie до перехода и удаляет данные предыдущей сессии. */
export async function confirmSession(user: components['schemas']['User']): Promise<void> {
  stopFundSocket()
  clearSigningSession()
  await queryClient.cancelQueries()
  queryClient.removeQueries()

  const activeUser = await fetchCurrentUser().catch((error: unknown) => {
    if (error instanceof ApiError && error.status === 401) {
      throw new Error(translate("Сессия не сохранилась. Проверьте, что браузер разрешает cookie для этого сайта, и войдите ещё раз."))
    }
    throw error
  })
  if (activeUser.id !== user.id) {
    throw new Error(translate("В браузере открыта другая сессия. Войдите ещё раз."))
  }
  queryClient.setQueryData(meOptions.queryKey, activeUser)
}

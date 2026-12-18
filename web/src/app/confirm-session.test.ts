import { afterEach, describe, expect, it, vi } from 'vitest'
import { ApiError } from '../api/errors'
import { fetchCurrentUser, fundsOptions, meOptions } from '../api/queries'
import { confirmSession } from './confirm-session'
import { queryClient } from './query-client'

vi.mock('./fund-socket', () => ({ stopFundSocket: vi.fn() }))
vi.mock('../api/queries', async (importOriginal) => ({
  ...await importOriginal<typeof import('../api/queries')>(),
  fetchCurrentUser: vi.fn(),
}))

const user = { id: 'new-account', email: 'new@example.test', name: 'Алия' }

afterEach(() => {
  queryClient.clear()
  vi.resetAllMocks()
})

describe('confirmSession', () => {
  it('сохраняет подтверждённого пользователя и удаляет старый кэш', async () => {
    queryClient.setQueryData(fundsOptions.queryKey, { items: [] })
    vi.mocked(fetchCurrentUser).mockResolvedValue(user)

    await confirmSession(user)

    expect(queryClient.getQueryData(meOptions.queryKey)).toEqual(user)
    expect(queryClient.getQueryData(fundsOptions.queryKey)).toBeUndefined()
  })

  it('сообщает об ошибке, когда сервер выдал пользователя, но сессии в браузере нет', async () => {
    queryClient.setQueryData(meOptions.queryKey, { ...user, id: 'previous-account' })
    vi.mocked(fetchCurrentUser).mockRejectedValue(
      new ApiError({ code: 'unauthenticated', status: 401, title: 'Unauthorized', type: 'about:blank' }, 401),
    )

    await expect(confirmSession(user)).rejects.toThrow('Сессия не сохранилась')
    expect(queryClient.getQueryData(meOptions.queryKey)).toBeUndefined()
  })

  it('отклоняет сессию другого аккаунта', async () => {
    vi.mocked(fetchCurrentUser).mockResolvedValue({ ...user, id: 'other-account' })

    await expect(confirmSession(user)).rejects.toThrow('В браузере открыта другая сессия')
    expect(queryClient.getQueryData(meOptions.queryKey)).toBeUndefined()
  })
})

import { createRootRoute, createRoute, Outlet, redirect } from '@tanstack/react-router'
import { ApiError } from '../../api/errors'
import { meOptions } from '../../api/queries'
import { AppShell } from '../../components/layout/shells'
import { usePageTitle } from '../page-title'
import { queryClient } from '../query-client'

function Root() {
  usePageTitle()
  return <Outlet />
}

export const rootRoute = createRootRoute({ component: Root })

/** Разделы только для вошедших: гостя ведём на вход, а не показываем пустой экран с ошибкой. */
const MEMBERS_ONLY = /^\/(?:funds|history|notifications|chat)(?:\/|$)/

/**
 * Оболочка приложения живёт одной на все экраны внутри неё: сайдбар и шапка фонда не пересоздаются
 * при переходах, поэтому не мигают и дают плавный индикатор вкладок. Сессию узнаём до показа,
 * чтобы вошедший не видел лендинг, а гость мигающую панель.
 */
export const shellRoute = createRoute({
  getParentRoute: () => rootRoute,
  id: 'shell',
  beforeLoad: async ({ location }) => {
    // Гость уже известен: не ходим за сессией при каждом переходе
    const state = () => queryClient.getQueryState(meOptions.queryKey)
    if (state()?.status !== 'error') await queryClient.ensureQueryData(meOptions).catch(() => undefined)
    const error = state()?.error
    if (error instanceof ApiError && error.status === 401 && MEMBERS_ONLY.test(location.pathname)) {
      // eslint-disable-next-line @typescript-eslint/only-throw-error -- так работает redirect TanStack Router
      throw redirect({ to: '/login', search: { redirect: location.href } })
    }
  },
  component: AppShell,
})

/** Мутационные страницы требуют сессии; 401 уводит на /login с возвратом. */
export async function requireSession({ location }: { location: { href: string } }): Promise<void> {
  try {
    await queryClient.ensureQueryData(meOptions)
  } catch {
    // eslint-disable-next-line @typescript-eslint/only-throw-error -- так работает redirect TanStack Router
    throw redirect({ to: '/login', search: { redirect: location.href } })
  }
}

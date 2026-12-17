import { createRootRoute, Outlet, redirect } from '@tanstack/react-router'
import { meOptions } from '../../api/queries'
import { usePageTitle } from '../page-title'
import { queryClient } from '../query-client'

function Root() {
  usePageTitle()
  return <Outlet />
}

export const rootRoute = createRootRoute({ component: Root })

/** Мутационные страницы требуют сессии; 401 уводит на /login с возвратом. */
export async function requireSession({ location }: { location: { href: string } }): Promise<void> {
  try {
    await queryClient.ensureQueryData(meOptions)
  } catch {
    // eslint-disable-next-line @typescript-eslint/only-throw-error -- так работает redirect TanStack Router
    throw redirect({ to: '/login', search: { redirect: location.href } })
  }
}

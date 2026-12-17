import { createRootRoute, createRoute, createRouter, redirect } from '@tanstack/react-router'
import { AuthShell, PageShell } from '../components/layout/shells'
import { meOptions } from '../api/queries'
import { queryClient } from './query-client'
import { LoginPage } from '../pages/LoginPage'
import { RegisterPage } from '../pages/RegisterPage'
import { HomePage } from '../pages/WelcomePage'
import { DashboardPage } from '../pages/DashboardPage'
import { FundsPage } from '../pages/FundsPage'
import { NewFundPage } from '../pages/NewFundPage'
import { FundPage } from '../pages/FundPage'
import { NewProposalPage } from '../pages/NewProposalPage'
import { ProposalPage } from '../pages/ProposalPage'
import { AcceptInvitePage } from '../pages/AcceptInvitePage'
import { HistoryPage } from '../pages/HistoryPage'
import { NotificationsPage } from '../pages/NotificationsPage'
import { ProfilePage } from '../pages/ProfilePage'

const rootRoute = createRootRoute({ component: () => <PageShell /> })
/** Мутационные страницы требуют сессии; 401 уводит на /login с возвратом. */
async function requireSession({ location }: { location: { href: string } }): Promise<void> {
  try {
    await queryClient.ensureQueryData(meOptions)
  } catch {
    // eslint-disable-next-line @typescript-eslint/only-throw-error -- так работает redirect TanStack Router
    throw redirect({ to: '/login', search: { redirect: location.href } })
  }
}

/**
 * Первая страница: гостю — приветственный лендинг с описанием проекта и превью,
 * авторизованному — дашборд. Живое демо для гостей — /demo.
 */
const indexRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/',
  component: HomePage,
})

const demoRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/demo',
  component: DashboardPage,
})

const loginRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/login',
  validateSearch: (search: Record<string, unknown>): { redirect?: string } => ({
    redirect: typeof search['redirect'] === 'string' ? search['redirect'] : undefined,
  }),
  component: () => (
    <AuthShell title="Вход" subtitle="Общий кошелёк группы на Zcash testnet">
      <LoginPage />
    </AuthShell>
  ),
})

const registerRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/register',
  component: () => (
    <AuthShell title="Регистрация" subtitle="Пароли хранятся только в виде argon2id-хеша">
      <RegisterPage />
    </AuthShell>
  ),
})

const fundsRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/funds',
  component: FundsPage,
})

const newFundRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/funds/new',
  beforeLoad: requireSession,
  component: NewFundPage,
})

const fundRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/funds/$fundId',
  component: FundPage,
})

const newProposalRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/funds/$fundId/proposals/new',
  beforeLoad: requireSession,
  component: NewProposalPage,
})

const proposalRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/funds/$fundId/proposals/$proposalId',
  component: ProposalPage,
})

const acceptInviteRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/invites/accept',
  validateSearch: (search: Record<string, unknown>): { token?: string } => ({
    token: typeof search['token'] === 'string' ? search['token'] : undefined,
  }),
  beforeLoad: requireSession,
  component: AcceptInvitePage,
})

const historyRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/history',
  component: HistoryPage,
})

const notificationsRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/notifications',
  component: NotificationsPage,
})

const profileRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/profile',
  component: ProfilePage,
})

const routeTree = rootRoute.addChildren([
  indexRoute,
  demoRoute,
  loginRoute,
  registerRoute,
  fundsRoute,
  newFundRoute,
  fundRoute,
  newProposalRoute,
  proposalRoute,
  acceptInviteRoute,
  historyRoute,
  notificationsRoute,
  profileRoute,
])

export const router = createRouter({ routeTree })

declare module '@tanstack/react-router' {
  interface Register {
    router: typeof router
  }
}

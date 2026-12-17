import { createRootRoute, createRoute, createRouter, Outlet, redirect } from '@tanstack/react-router'
import { PageShell } from '../components/layout/shells'
import { meOptions } from '../api/queries'
import { queryClient } from './query-client'
import { LoginPage } from '../pages/LoginPage'
import { RegisterPage } from '../pages/RegisterPage'
import { HomePage } from '../pages/WelcomePage'
import { DashboardPage } from '../pages/DashboardPage'
import { DemoScope } from '../demo/DemoScope'
import { FundsPage } from '../pages/FundsPage'
import { NewFundPage } from '../pages/NewFundPage'
import { FundPage } from '../pages/FundPage'
import { NewProposalPage } from '../pages/NewProposalPage'
import { ProposalPage } from '../pages/ProposalPage'
import { AcceptInvitePage } from '../pages/AcceptInvitePage'
import { HistoryPage } from '../pages/HistoryPage'
import { NotificationsPage } from '../pages/NotificationsPage'
import { ProfilePage } from '../pages/ProfilePage'
import { MembersPage } from '../pages/MembersPage'
import { DepositPage } from '../pages/DepositPage'
import { KeygenPage } from '../pages/KeygenPage'

const rootRoute = createRootRoute({ component: () => <Outlet /> })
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
 * Первая страница: гостю — лендинг «О программе» (своя шапка, без сайдбара),
 * авторизованному — дашборд в оболочке приложения. Живое демо — /demo.
 */
const indexRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/',
  component: HomePage,
})

const demoRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/demo',
  component: () => (
    <PageShell>
      <DemoScope>
        <DashboardPage />
      </DemoScope>
    </PageShell>
  ),
})

const loginRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/login',
  validateSearch: (search: Record<string, unknown>): { redirect?: string } => ({
    redirect: typeof search['redirect'] === 'string' ? search['redirect'] : undefined,
  }),
  component: LoginPage,
})

const registerRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/register',
  validateSearch: (search: Record<string, unknown>): { redirect?: string } => ({
    redirect: typeof search['redirect'] === 'string' ? search['redirect'] : undefined,
  }),
  component: RegisterPage,
})

const fundsRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/funds',
  component: () => (
    <PageShell>
      <FundsPage />
    </PageShell>
  ),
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
  component: () => (
    <PageShell>
      <FundPage />
    </PageShell>
  ),
})

const newProposalRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/funds/$fundId/proposals/new',
  beforeLoad: requireSession,
  component: () => (
    <PageShell>
      <NewProposalPage />
    </PageShell>
  ),
})

const proposalRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/funds/$fundId/proposals/$proposalId',
  component: () => (
    <PageShell>
      <ProposalPage />
    </PageShell>
  ),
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

const membersRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/funds/$fundId/members',
  component: () => (
    <PageShell>
      <MembersPage />
    </PageShell>
  ),
})

const depositRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/funds/$fundId/deposit',
  component: () => (
    <PageShell>
      <DepositPage />
    </PageShell>
  ),
})

const keygenRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/funds/$fundId/keygen',
  beforeLoad: requireSession,
  component: () => (
    <PageShell>
      <KeygenPage />
    </PageShell>
  ),
})

const historyRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/history',
  component: () => (
    <PageShell>
      <HistoryPage />
    </PageShell>
  ),
})

const notificationsRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/notifications',
  component: () => (
    <PageShell>
      <NotificationsPage />
    </PageShell>
  ),
})

const profileRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/profile',
  component: () => (
    <PageShell>
      <ProfilePage />
    </PageShell>
  ),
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
  membersRoute,
  depositRoute,
  keygenRoute,
])

export const router = createRouter({ routeTree })

declare module '@tanstack/react-router' {
  interface Register {
    router: typeof router
  }
}

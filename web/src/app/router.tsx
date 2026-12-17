import { createRoute, createRouter } from '@tanstack/react-router'
import { PageShell } from '../components/layout/shells'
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
import { HistoryPage, HistoryRedirect } from '../pages/HistoryPage'
import { NotificationsPage } from '../pages/NotificationsPage'
import { ProfilePage } from '../pages/ProfilePage'
import { MembersPage } from '../pages/MembersPage'
import { DepositPage } from '../pages/DepositPage'
import { KeygenPage } from '../pages/KeygenPage'
import { moneyRoutes } from './routes/money'
import { isNewProposalKind, type NewProposalKind } from '../lib/proposal-forms'

import { rootRoute, requireSession } from './routes/root'
import { socialRoutes } from './routes/social'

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
  component: () => (
    <PageShell>
      <NewFundPage />
    </PageShell>
  ),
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

/** Предзаполнение формы заявки: вид и связанные копилка/заём. */
type NewProposalSearch = {
  kind?: NewProposalKind
  potId?: string
  direction?: 'to_pot' | 'from_pot'
  sourcePotId?: string
  loanId?: string
}

const newProposalRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/funds/$fundId/proposals/new',
  validateSearch: (search: Record<string, unknown>): NewProposalSearch => ({
    kind: isNewProposalKind(search['kind']) ? search['kind'] : undefined,
    potId: typeof search['potId'] === 'string' ? search['potId'] : undefined,
    direction: search['direction'] === 'to_pot' || search['direction'] === 'from_pot' ? search['direction'] : undefined,
    sourcePotId: typeof search['sourcePotId'] === 'string' ? search['sourcePotId'] : undefined,
    loanId: typeof search['loanId'] === 'string' ? search['loanId'] : undefined,
  }),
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

/** Общая «История»: ведёт в историю первого фонда пользователя. */
const historyRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/history',
  component: () => (
    <PageShell>
      <HistoryRedirect />
    </PageShell>
  ),
})

const fundHistoryRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/funds/$fundId/history',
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
  fundHistoryRoute,
  notificationsRoute,
  profileRoute,
  membersRoute,
  depositRoute,
  keygenRoute,
  ...moneyRoutes,
  ...socialRoutes,
])

export const router = createRouter({ routeTree })

declare module '@tanstack/react-router' {
  interface Register {
    router: typeof router
  }
}

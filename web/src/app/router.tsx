import { createRoute, createRouter, redirect } from '@tanstack/react-router'
import { fundsOptions } from '../api/queries'
import { primaryFund } from '../lib/primary-fund'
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
import { moneyRoutes } from './routes/money'
import { isNewProposalKind, type NewProposalKind } from '../lib/proposal-forms'
import { NotFoundPage } from '../components/ui/not-found'

import { requireSession, rootRoute, shellRoute } from './routes/root'
import { socialRoutes } from './routes/social'

/**
 * Первая страница: гостю — лендинг «О программе» (своя шапка, без сайдбара),
 * авторизованному — дашборд в оболочке приложения. Живое демо — /demo.
 */
const indexRoute = createRoute({
  getParentRoute: () => shellRoute,
  path: '/',
  component: HomePage,
})

const demoRoute = createRoute({
  getParentRoute: () => shellRoute,
  path: '/demo',
  component: () => (
    <DemoScope>
      <DashboardPage />
    </DemoScope>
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
  getParentRoute: () => shellRoute,
  path: '/funds',
  component: FundsPage,
})

const newFundRoute = createRoute({
  getParentRoute: () => shellRoute,
  path: '/funds/new',
  beforeLoad: requireSession,
  component: NewFundPage,
})

const fundRoute = createRoute({
  getParentRoute: () => shellRoute,
  path: '/funds/$fundId',
  component: FundPage,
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
  getParentRoute: () => shellRoute,
  path: '/funds/$fundId/proposals/new',
  validateSearch: (search: Record<string, unknown>): NewProposalSearch => ({
    kind: isNewProposalKind(search['kind']) ? search['kind'] : undefined,
    potId: typeof search['potId'] === 'string' ? search['potId'] : undefined,
    direction: search['direction'] === 'to_pot' || search['direction'] === 'from_pot' ? search['direction'] : undefined,
    sourcePotId: typeof search['sourcePotId'] === 'string' ? search['sourcePotId'] : undefined,
    loanId: typeof search['loanId'] === 'string' ? search['loanId'] : undefined,
  }),
  beforeLoad: requireSession,
  component: NewProposalPage,
})

const proposalRoute = createRoute({
  getParentRoute: () => shellRoute,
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

const membersRoute = createRoute({
  getParentRoute: () => shellRoute,
  path: '/funds/$fundId/members',
  component: MembersPage,
})

const depositRoute = createRoute({
  getParentRoute: () => shellRoute,
  path: '/funds/$fundId/deposit',
  component: DepositPage,
})

const keygenRoute = createRoute({
  getParentRoute: () => shellRoute,
  path: '/funds/$fundId/keygen',
  beforeLoad: requireSession,
  component: KeygenPage,
})

/** Общая «История»: ведёт в историю основного фонда пользователя, ещё до показа экрана. */
const historyRoute = createRoute({
  getParentRoute: () => shellRoute,
  path: '/history',
  beforeLoad: async () => {
    const funds = await queryClient.ensureQueryData(fundsOptions).catch(() => undefined)
    const fund = primaryFund(funds?.items)
    // eslint-disable-next-line @typescript-eslint/only-throw-error -- так работает redirect TanStack Router
    throw fund ? redirect({ to: '/funds/$fundId/history', params: { fundId: fund.id }, replace: true }) : redirect({ to: '/funds', replace: true })
  },
})

const fundHistoryRoute = createRoute({
  getParentRoute: () => shellRoute,
  path: '/funds/$fundId/history',
  component: HistoryPage,
})

const notificationsRoute = createRoute({
  getParentRoute: () => shellRoute,
  path: '/notifications',
  component: NotificationsPage,
})

const profileRoute = createRoute({
  getParentRoute: () => shellRoute,
  path: '/profile',
  component: ProfilePage,
})

/** Любой другой адрес: «не найдено» внутри оболочки, меню остаётся под рукой. */
const notFoundRoute = createRoute({
  getParentRoute: () => shellRoute,
  path: '$',
  component: NotFoundPage,
})

const routeTree = rootRoute.addChildren([
  shellRoute.addChildren([
    indexRoute,
    demoRoute,
    fundsRoute,
    newFundRoute,
    fundRoute,
    newProposalRoute,
    proposalRoute,
    historyRoute,
    fundHistoryRoute,
    notificationsRoute,
    profileRoute,
    membersRoute,
    depositRoute,
    keygenRoute,
    ...moneyRoutes,
    ...socialRoutes,
    notFoundRoute,
  ]),
  loginRoute,
  registerRoute,
  acceptInviteRoute,
])

export const router = createRouter({
  routeTree,
  // Смена страницы идёт через View Transitions API, анимация только у области содержимого (app.css)
  defaultViewTransition: true,
  scrollRestoration: true,
})

declare module '@tanstack/react-router' {
  interface Register {
    router: typeof router
  }
}

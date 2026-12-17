import { createRootRoute, createRoute, createRouter, Outlet, redirect } from '@tanstack/react-router'
import { AppShell } from '../components/layout/shells'
import { meOptions } from '../api/queries'
import { queryClient } from './query-client'
import { LoginPage } from '../pages/LoginPage'
import { RegisterPage } from '../pages/RegisterPage'
import { FundsPage } from '../pages/FundsPage'
import { NewFundPage } from '../pages/NewFundPage'
import { FundPage } from '../pages/FundPage'
import { NewProposalPage } from '../pages/NewProposalPage'
import { ProposalPage } from '../pages/ProposalPage'
import { AcceptInvitePage } from '../pages/AcceptInvitePage'

const rootRoute = createRootRoute({ component: () => <Outlet /> })

/** Все экраны приложения требуют сессии; 401 уводит на /login с возвратом. */
async function requireSession({ location }: { location: { href: string } }): Promise<void> {
  try {
    await queryClient.ensureQueryData(meOptions)
  } catch {
    // eslint-disable-next-line @typescript-eslint/only-throw-error -- так работает redirect TanStack Router
    throw redirect({ to: '/login', search: { redirect: location.href } })
  }
}

const indexRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/',
  beforeLoad: () => {
    // eslint-disable-next-line @typescript-eslint/only-throw-error -- так работает redirect TanStack Router
    throw redirect({ to: '/funds' })
  },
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
  component: RegisterPage,
})

const fundsRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/funds',
  beforeLoad: requireSession,
  component: () => (
    <AppShell>
      <FundsPage />
    </AppShell>
  ),
})

const newFundRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/funds/new',
  beforeLoad: requireSession,
  component: () => (
    <AppShell>
      <NewFundPage />
    </AppShell>
  ),
})

const fundRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/funds/$fundId',
  beforeLoad: requireSession,
  component: () => (
    <AppShell>
      <FundPage />
    </AppShell>
  ),
})

const newProposalRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/funds/$fundId/proposals/new',
  beforeLoad: requireSession,
  component: () => (
    <AppShell>
      <NewProposalPage />
    </AppShell>
  ),
})

const proposalRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/funds/$fundId/proposals/$proposalId',
  beforeLoad: requireSession,
  component: () => (
    <AppShell>
      <ProposalPage />
    </AppShell>
  ),
})

const acceptInviteRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/invites/accept',
  validateSearch: (search: Record<string, unknown>): { token?: string } => ({
    token: typeof search['token'] === 'string' ? search['token'] : undefined,
  }),
  beforeLoad: requireSession,
  component: () => (
    <AppShell>
      <AcceptInvitePage />
    </AppShell>
  ),
})

const routeTree = rootRoute.addChildren([
  indexRoute,
  loginRoute,
  registerRoute,
  fundsRoute,
  newFundRoute,
  fundRoute,
  newProposalRoute,
  proposalRoute,
  acceptInviteRoute,
])

export const router = createRouter({ routeTree })

declare module '@tanstack/react-router' {
  interface Register {
    router: typeof router
  }
}

import { createRoute } from '@tanstack/react-router'
import { PageShell } from '../../components/layout/shells'
import { AnalyticsPage } from '../../pages/AnalyticsPage'
import { CalendarPage } from '../../pages/CalendarPage'
import { ChatPage } from '../../pages/ChatPage'
import { SplitsPage } from '../../pages/SplitsPage'
import { requireSession, rootRoute } from './root'

/** Разделение расходов, календарь, чат и аналитика фонда: страницы в оболочке, нужна сессия. */
const splitsRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/funds/$fundId/splits',
  beforeLoad: requireSession,
  component: () => (
    <PageShell>
      <SplitsPage />
    </PageShell>
  ),
})

const calendarRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/funds/$fundId/calendar',
  beforeLoad: requireSession,
  component: () => (
    <PageShell>
      <CalendarPage />
    </PageShell>
  ),
})

const chatRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/funds/$fundId/chat',
  beforeLoad: requireSession,
  component: () => (
    <PageShell>
      <ChatPage />
    </PageShell>
  ),
})

const analyticsRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/funds/$fundId/analytics',
  beforeLoad: requireSession,
  component: () => (
    <PageShell>
      <AnalyticsPage />
    </PageShell>
  ),
})

export const socialRoutes = [splitsRoute, calendarRoute, chatRoute, analyticsRoute]

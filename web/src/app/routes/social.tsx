import { createRoute } from '@tanstack/react-router'
import { AnalyticsPage } from '../../pages/AnalyticsPage'
import { CalendarPage } from '../../pages/CalendarPage'
import { ChatPage } from '../../pages/ChatPage'
import { SplitsPage } from '../../pages/SplitsPage'
import { requireSession, shellRoute } from './root'

/** Разделение расходов, календарь, чат и аналитика фонда: страницы в оболочке, нужна сессия. */
const splitsRoute = createRoute({
  getParentRoute: () => shellRoute,
  path: '/funds/$fundId/splits',
  beforeLoad: requireSession,
  component: SplitsPage,
})

const calendarRoute = createRoute({
  getParentRoute: () => shellRoute,
  path: '/funds/$fundId/calendar',
  beforeLoad: requireSession,
  component: CalendarPage,
})

const chatRoute = createRoute({
  getParentRoute: () => shellRoute,
  path: '/funds/$fundId/chat',
  beforeLoad: requireSession,
  component: ChatPage,
})

const analyticsRoute = createRoute({
  getParentRoute: () => shellRoute,
  path: '/funds/$fundId/analytics',
  beforeLoad: requireSession,
  component: AnalyticsPage,
})

export const socialRoutes = [splitsRoute, calendarRoute, chatRoute, analyticsRoute]

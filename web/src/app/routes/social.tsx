import { createRoute, redirect } from '@tanstack/react-router'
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

/** Чат живёт в основном меню: выбор фонда внутри, `?fund=` открывает нужный. */
const chatRoute = createRoute({
  getParentRoute: () => shellRoute,
  path: '/chat',
  beforeLoad: requireSession,
  validateSearch: (search: Record<string, unknown>): { fund?: string } => ({
    fund: typeof search['fund'] === 'string' && search['fund'] !== '' ? search['fund'] : undefined,
  }),
  component: ChatPage,
})

/** Старый адрес чата конкретного фонда ведёт на общий экран с этим фондом. */
const fundChatRoute = createRoute({
  getParentRoute: () => shellRoute,
  path: '/funds/$fundId/chat',
  beforeLoad: ({ params }) => {
    // eslint-disable-next-line @typescript-eslint/only-throw-error -- так работает redirect TanStack Router
    throw redirect({ to: '/chat', search: { fund: params.fundId }, replace: true })
  },
})

const analyticsRoute = createRoute({
  getParentRoute: () => shellRoute,
  path: '/funds/$fundId/analytics',
  beforeLoad: requireSession,
  component: AnalyticsPage,
})

export const socialRoutes = [splitsRoute, calendarRoute, chatRoute, fundChatRoute, analyticsRoute]

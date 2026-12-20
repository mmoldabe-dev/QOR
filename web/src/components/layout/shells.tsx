import { translate } from '../../i18n/translate'
import { useMutation, useQuery } from '@tanstack/react-query'
import { Bell, Database, Home, MessageCircle, Plus, User } from 'lucide-react'
import { useEffect } from 'react'
import { Link, Outlet, useNavigate, useRouterState } from '@tanstack/react-router'
import { fundOptions, fundsOptions, meOptions } from '../../api/queries'
import { ApiError } from '../../api/errors'
import { logout } from '../../api/mutations'
import { queryClient } from '../../app/query-client'
import { startFundSocket, stopFundSocket } from '../../app/fund-socket'
import { useFeedCount } from '../../lib/ws/feed'
import { useTotalChatUnread } from '../../lib/chat-unread'
import { rememberFundId } from '../../lib/last-fund'
import { clearSigningSession } from '../../lib/keys/session'
import { ChatDrawer } from '../chat/ChatDrawer'
import { cn } from '../../lib/utils'
import { primaryFund } from '../../lib/primary-fund'
import { FundSectionNav } from './FundSectionNav'
import { Toaster } from '../ui/Toaster'
import { FundUnavailable } from '../ui/not-found'
import { Pulse } from '../ui/motion'

/**
 * Оболочка по макету «Боковое меню»: сайдбар 249px (#FBFCFB, логотип-щит #0F6B45),
 * на мобильных — верхняя панель и нижний таб-бар с зелёным FAB (макет «Главная телефон»).
 */

type NavEntry = { to: '/' | '/funds' | '/notifications' | '/chat' | '/profile'; label: string; icon: typeof Home; exact?: boolean }

const HOME_ITEM: NavEntry = { to: '/', label: translate("Главная"), icon: Home, exact: true }
const FUNDS_ITEM: NavEntry = { to: '/funds', label: translate("Фонды"), icon: Database }
const NOTIFICATIONS_ITEM: NavEntry = { to: '/notifications', label: translate("Уведомления"), icon: Bell }
const PROFILE_ITEM: NavEntry = { to: '/profile', label: translate("Профиль"), icon: User }
const CHAT_ITEM: NavEntry = { to: '/chat', label: translate("Чат"), icon: MessageCircle }

const NAV: NavEntry[] = [HOME_ITEM, FUNDS_ITEM, CHAT_ITEM, NOTIFICATIONS_ITEM]

function BrandMark({ compact = false }: { compact?: boolean }) {
  return (
    <span className="flex items-center gap-3">
      <span className={cn('grid place-items-center bg-[#0F6B45]', compact ? 'size-8 rounded-xl' : 'size-[38px] rounded-xl')}>
        <svg width={compact ? 18 : 22} height={compact ? 18 : 22} viewBox="0 0 24 24" fill="none" stroke="#fff" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" aria-hidden>
          <path d="M12 3 4 6v6c0 5 3.4 8 8 9 4.6-1 8-4 8-9V6z" />
          <path d="m9 12 2 2 4-4" />
        </svg>
      </span>
      <span className={cn('font-extrabold tracking-[-0.01em]', compact ? 'text-[17px]' : 'text-[20px]')}>QOR</span>
    </span>
  )
}

function NavItem({ item, mobile, badge }: { item: NavEntry; mobile?: boolean; badge?: number }) {
  const pathname = useRouterState({ select: (s) => s.location.pathname })
  const active = item.exact ? pathname === item.to : pathname.startsWith(item.to)
  const Icon = item.icon
  return (
    <Link
      to={item.to}
      aria-current={active ? 'page' : undefined}
      className={cn(
        'flex items-center rounded-2xl font-bold text-[#14231C] outline-offset-2 transition-[background-color,color,scale] duration-150 ease-out focus-visible:outline-2 focus-visible:outline-ring active:scale-[0.98]',
        mobile
          ? 'min-h-[52px] flex-1 flex-col justify-center gap-[3px] px-[10px] py-2 text-[11px]'
          : 'min-h-[48px] gap-[14px] px-4 text-base',
        mobile ? (active ? 'text-[#0F6B45]' : 'text-[#3A4A41]') : active ? 'bg-[#DDF0E1]' : 'hover:bg-[#EEF4EF]',
      )}
    >
      <span className="relative grid">
        <Icon className="size-6" strokeWidth={1.8} aria-hidden />
        {mobile && badge !== undefined && badge > 0 && (
          <span className="pop-in absolute -right-2 -top-1.5 min-w-4 rounded-full bg-[#D92D20] px-1 text-center text-[10px] font-bold leading-4 text-white" aria-label={translate("Непрочитанных: {0}", badge)}>
            {Math.min(badge, 9)}
          </span>
        )}
      </span>
      <span>{item.label}</span>
      {!mobile && badge !== undefined && badge > 0 && (
        <Pulse value={badge} className="ml-auto rounded-full bg-[#FFE1DC] px-2 py-[3px] text-[12px] font-bold leading-[1.2] text-[#A5200F]">
          {item.to === '/chat' ? <span aria-label={translate("Непрочитанных: {0}", badge)}>{Math.min(badge, 99)}</span> : Math.min(badge, 9)}
        </Pulse>
      )}
    </Link>
  )
}

function PrivacyCard() {
  return (
    <Link to="/demo" className="lift relative block min-h-[210px] overflow-hidden rounded-[20px] bg-gradient-to-b from-[#EEF7F0] to-[#DCEEE3] px-4 pb-24 pt-[18px]">
      <span className="flex items-center gap-[10px] text-[15px] font-extrabold leading-[1.25]">
        <svg width="26" height="26" viewBox="0 0 24 24" fill="none" stroke="#0F6B45" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round" aria-hidden>
          <path d="M12 3 4 6v6c0 5 3.4 8 8 9 4.6-1 8-4 8-9V6z" />
          <path d="m9 12 2 2 4-4" />
        </svg>
        <span>{translate("Приватность")}<br />{translate("на Zcash")}</span>
      </span>
      <p className="mt-[10px] text-[13px] leading-[1.45] text-[#35463C]">{translate("Ваши платежи и баланс защищены технологией Zcash.")}</p>
      <span className="lnk mt-[10px] text-[13px]">{translate("Подробнее")}<svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round" aria-hidden>
          <path d="M5 12h14M13 6l6 6-6 6" />
        </svg>
      </span>
      <svg viewBox="0 0 200 100" preserveAspectRatio="none" aria-hidden className="absolute inset-x-0 bottom-0 h-[84px] w-full">
        <polygon points="0,100 0,60 40,30 70,55 110,20 160,60 200,40 200,100" fill="#9FCDB4" />
        <polygon points="0,100 0,80 50,60 100,85 150,65 200,85 200,100" fill="#4E9A78" />
      </svg>
    </Link>
  )
}

const FUND_PATH = /^\/funds\/([^/]+)/

/** Область содержимого: смена страницы идёт через View Transitions (app.css, .route-view); ключ — путь. */
function RouteView() {
  const pathname = useRouterState({ select: (s) => s.location.pathname })
  const fundId = FUND_PATH.exec(pathname)?.[1]
  const gated = fundId !== undefined && fundId !== 'new'
  const fundQuery = useQuery({ ...fundOptions(fundId ?? ''), enabled: gated })
  // Чужой или несуществующий фонд: один понятный экран вместо ошибки в каждом разделе
  const unavailable = gated && fundQuery.error instanceof ApiError && [400, 403, 404].includes(fundQuery.error.status)
  return (
    <div key={pathname} className="route-view">
      {unavailable ? <FundUnavailable /> : <Outlet />}
    </div>
  )
}

/** Оболочка всех экранов с меню; гостю на «/» вместо неё показывается лендинг со своей шапкой. */
export function AppShell() {
  const { data: me } = useQuery(meOptions)
  const pathname = useRouterState({ select: (s) => s.location.pathname })
  if (pathname === '/' && !me) return <Outlet />
  return <PageShell />
}

/** Оболочка приложения: сайдбар на десктопе, верхняя панель и таб-бар на мобильных. */
function PageShell() {
  const { data: me } = useQuery(meOptions)
  const feedCount = useFeedCount()
  const chatUnread = useTotalChatUnread()
  const fundsQuery = useQuery(fundsOptions)
  // Сокет нужен только вошедшему: гостю сервер его не откроет
  const signedIn = me !== undefined
  useEffect(() => {
    if (signedIn) startFundSocket()
  }, [signedIn])

  const pathname = useRouterState({ select: (s) => s.location.pathname })
  const inChat = pathname === '/chat' || pathname === '/chat/'
  const routeFundId = FUND_PATH.exec(pathname)?.[1]
  const inFund = routeFundId !== undefined && routeFundId !== 'new'
  const currentFund = useQuery({ ...fundOptions(routeFundId ?? ''), enabled: inFund }).data
  // Последний открытый фонд: по умолчанию в нём открывается чат
  useEffect(() => {
    if (currentFund) rememberFundId(currentFund.id)
  }, [currentFund])

  const firstFund = primaryFund(fundsQuery.data?.items)
  const fabTarget = firstFund
    ? { to: '/funds/$fundId/proposals/new' as const, params: { fundId: firstFund.id } }
    : ({ to: '/funds/new' } as const)

  return (
    <div className="min-h-dvh bg-[#F4F7F4] md:flex">
      <a
        href="#main"
        className="sr-only focus:not-sr-only focus:fixed focus:left-3 focus:top-3 focus:z-50 focus:rounded-xl focus:bg-white focus:px-4 focus:py-3 focus:text-sm focus:font-bold focus:shadow-lg"
      >{translate("К содержимому")}</a>
      {/* Сайдбар — десктоп */}
      <aside className="sticky top-0 hidden h-dvh w-[249px] shrink-0 flex-col gap-8 border-r border-[#E3EAE4] bg-[#FBFCFB] px-4 pb-6 pt-7 md:flex">
        <Link to="/" className="rounded-xl px-2 outline-offset-2 focus-visible:outline-2 focus-visible:outline-ring" aria-label={translate("QOR: главная")}>
          <BrandMark />
        </Link>
        <nav className="flex flex-col gap-1.5" aria-label={translate("Основное меню")}>
          {NAV.map((item) => (
            <NavItem key={item.to} item={item} badge={item.to === '/notifications' ? feedCount : item.to === '/chat' ? chatUnread : undefined} />
          ))}
          <NavItem item={PROFILE_ITEM} />
        </nav>
        <div className="mt-auto">
          <PrivacyCard />
        </div>
      </aside>

      <div className="min-w-0 flex-1">
        {/* Верхняя панель — мобильные */}
        <header className="sticky top-0 z-10 flex h-16 items-center gap-3 bg-[#F4F7F4]/95 px-4 backdrop-blur md:hidden">
          <Link to="/" aria-label={translate("QOR: главная")} className="flex min-h-11 items-center rounded-xl outline-offset-2 focus-visible:outline-2 focus-visible:outline-ring">
            <BrandMark compact />
          </Link>
          <span className="ml-auto flex items-center gap-3">
            <Link
              to="/notifications"
              aria-label={feedCount > 0 ? translate("Уведомления, есть новые") : translate("Уведомления")}
              className="relative grid size-11 place-items-center rounded-full text-[#14231C] outline-offset-0 focus-visible:outline-2 focus-visible:outline-ring"
            >
              <Bell className="size-6" strokeWidth={1.8} aria-hidden />
              {feedCount > 0 && <span className="pop-in absolute right-[9px] top-[8px] size-[9px] rounded-full bg-[#D92D20]" aria-hidden />}
            </Link>
            {me ? (
              <Link to="/profile" aria-label={translate("Профиль")} className="rounded-full outline-offset-2 focus-visible:outline-2 focus-visible:outline-ring">
                <span className="av size-10 bg-[#C26A3D] text-[13px]" aria-hidden>
                  {me.name[0]}
                </span>
              </Link>
            ) : (
              <Link to="/login" className="flex min-h-11 items-center px-1 text-sm font-bold text-[#0F6B45]">{translate("Войти")}</Link>
            )}
          </span>
        </header>

        <main
          id="main"
          tabIndex={-1}
          className={cn(
            'mx-auto min-w-0 max-w-[1240px] px-4 pt-2 outline-none md:px-8 md:pt-7',
            inChat ? 'pb-[calc(69px+max(8px,env(safe-area-inset-bottom)))] md:pb-7' : 'pb-36 md:pb-24',
          )}
        >
          <FundSectionNav />
          <RouteView />
        </main>
      </div>

      {/* Таб-бар с FAB — мобильные */}
      <nav aria-label={translate("Навигация")} className="fixed inset-x-0 bottom-0 z-10 border-t border-[#E3EAE4] bg-white px-3 pb-[max(8px,env(safe-area-inset-bottom))] pt-1 md:hidden">
        <div className="relative mx-auto grid max-w-lg grid-cols-5 items-end">
          <NavItem item={HOME_ITEM} mobile />
          <NavItem item={FUNDS_ITEM} mobile />
          <div className="relative flex min-h-[52px] justify-center">
            <Link
              to={fabTarget.to}
              params={'params' in fabTarget ? fabTarget.params : undefined}
              aria-label={translate("Новая заявка")}
              className="absolute bottom-1 grid size-[60px] place-items-center rounded-full bg-[#0F6B45] text-white shadow-[0_8px_20px_-6px_rgba(15,100,60,0.6)] outline-offset-2 transition-transform duration-150 ease-out focus-visible:outline-2 focus-visible:outline-ring active:scale-95"
            >
              <Plus className="size-[30px]" strokeWidth={2.4} aria-hidden />
            </Link>
          </div>
          <NavItem item={CHAT_ITEM} mobile badge={chatUnread} />
          <NavItem item={PROFILE_ITEM} mobile />
        </div>
      </nav>
      {currentFund && <ChatDrawer key={currentFund.id} fundId={currentFund.id} fundName={currentFund.name} />}
      <Toaster />
    </div>
  )
}

/** Выход из профиля. */
export function useLogout(): () => void {
  const navigate = useNavigate()
  const mutation = useMutation({
    mutationFn: logout,
    onSuccess: () => {
      stopFundSocket()
      clearSigningSession()
      queryClient.clear()
      void navigate({ to: '/login' })
    },
  })
  return () => mutation.mutate()
}



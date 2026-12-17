import { useMutation, useQuery } from '@tanstack/react-query'
import { Bell, Clock3, Home, Layers, Plus, User } from 'lucide-react'
import { useEffect } from 'react'
import type { ReactNode } from 'react'
import { Link, Outlet, useNavigate, useRouterState } from '@tanstack/react-router'
import { fundsOptions, meOptions } from '../../api/queries'
import { logout } from '../../api/mutations'
import { queryClient } from '../../app/query-client'
import { startFundSocket } from '../../app/fund-socket'
import { useFeedCount } from '../../lib/ws/feed'
import { cn } from '../../lib/utils'

/**
 * Оболочка по макету «Боковое меню»: сайдбар 226px (#FBFCFB, логотип-щит #0F6B45),
 * на мобильных — верхняя панель и нижний таб-бар с зелёным FAB (макет «Главная телефон»).
 */

const NAV = [
  { to: '/', label: 'Главная', icon: Home, exact: true },
  { to: '/funds', label: 'Фонды', icon: Layers },
  { to: '/history', label: 'История', icon: Clock3 },
  { to: '/notifications', label: 'Уведомления', icon: Bell },
] as const

function useIsActive(): (to: string, exact?: boolean) => boolean {
  const pathname = useRouterState({ select: (s) => s.location.pathname })
  return (to, exact) => (exact ? pathname === to : pathname.startsWith(to))
}

function BrandMark({ compact = false }: { compact?: boolean }) {
  return (
    <span className="flex items-center gap-3">
      <span className="grid size-[38px] place-items-center rounded-xl bg-[#0F6B45]">
        <svg width="22" height="22" viewBox="0 0 24 24" fill="none" stroke="#fff" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" aria-hidden>
          <path d="M12 3 4 6v6c0 5 3.4 8 8 9 4.6-1 8-4 8-9V6z" />
          <path d="m9 12 2 2 4-4" />
        </svg>
      </span>
      {!compact && <span className="text-[20px] font-extrabold tracking-[-0.01em]">Zcash Fund</span>}
    </span>
  )
}

function NavItem({ item, mobile, badge }: { item: (typeof NAV)[number]; mobile?: boolean; badge?: number }) {
  const pathname = useRouterState({ select: (s) => s.location.pathname })
  const active = 'exact' in item && item.exact ? pathname === item.to : pathname.startsWith(item.to)
  const Icon = item.icon
  return (
    <Link
      to={item.to}
      className={cn(
        'flex items-center gap-[14px] rounded-2xl font-bold text-[#14231C]',
        mobile
          ? 'flex-1 flex-col gap-[3px] px-[10px] py-2 text-[11px] text-[#3A4A41]'
          : 'min-h-[48px] px-4 py-2 text-base',
        active && !mobile && 'bg-accent',
      )}
    >
      <span className="relative">
        <Icon className={mobile ? 'size-6' : 'size-6'} strokeWidth={1.8} />
        {badge !== undefined && badge > 0 && (
          <span
            className={cn(
              'absolute rounded-full bg-[#FFE1DC] px-[8px] py-[3px] text-[12px] font-bold leading-none text-[#A5200F]',
              mobile ? '-right-2 -top-1.5' : 'right-0 -translate-y-1',
            )}
          >
            {Math.min(badge, 9)}
          </span>
        )}
      </span>
      <span>{item.label}</span>
    </Link>
  )
}

function PrivacyCard() {
  return (
    <Link to="/demo" className="relative block overflow-hidden rounded-[20px] bg-gradient-to-b from-[#EEF7F0] to-[#DCEEE3] p-4 pb-24 min-h-[210px]">
      <span className="flex items-center gap-[10px] text-[15px] font-extrabold leading-[1.25]">
        <svg width="26" height="26" viewBox="0 0 24 24" fill="none" stroke="#0F6B45" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round" aria-hidden>
          <path d="M12 3 4 6v6c0 5 3.4 8 8 9 4.6-1 8-4 8-9V6z" />
          <path d="m9 12 2 2 4-4" />
        </svg>
        <span>
          Приватность
          <br />
          на Zcash
        </span>
      </span>
      <p className="mt-[10px] text-[13px] leading-[1.45] text-[#35463C]">
        Ваши платежи и баланс защищены технологией Zcash.
      </p>
      <span className="lnk mt-[10px] text-[13px]">
        Подробнее
        <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round" aria-hidden>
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

/** Оболочка приложения: сайдбар на десктопе, верхняя панель и таб-бар на мобильных. */
export function PageShell({ children }: { children?: ReactNode }) {
  const isActive = useIsActive()
  const { data: me } = useQuery(meOptions)
  const feedCount = useFeedCount()
  const fundsQuery = useQuery(fundsOptions)
  useEffect(() => {
    startFundSocket()
  }, [])

  const firstFund = fundsQuery.data?.items[0]
  const fabTarget = firstFund
    ? { to: '/funds/$fundId/proposals/new' as const, params: { fundId: firstFund.id } }
    : ({ to: '/funds/new' } as const)

  return (
    <div className="min-h-dvh bg-[#F4F7F4] md:flex">
      {/* Сайдбар — десктоп */}
      <aside className="sticky top-0 hidden h-dvh w-[226px] shrink-0 flex-col gap-8 border-r border-[#E3EAE4] bg-[#FBFCFB] px-4 pb-6 pt-7 md:flex">
        <Link to="/" className="px-2">
          <BrandMark />
        </Link>
        <nav className="flex flex-col gap-1.5" aria-label="Основное меню">
          {NAV.map((item) => (
            <NavItem key={item.to} item={item} badge={item.to === '/notifications' ? feedCount : undefined} />
          ))}
          <Link
            to="/profile"
            className={cn(
              'flex min-h-[48px] items-center gap-[14px] rounded-2xl px-4 py-2 text-base font-bold text-[#14231C]',
              isActive('/profile') && 'bg-accent',
            )}
          >
            <User className="size-6" strokeWidth={1.8} />
            <span>Профиль</span>
          </Link>
        </nav>
        <div className="mt-auto">
          <PrivacyCard />
        </div>
      </aside>

      <div className="min-w-0 flex-1">
        {/* Верхняя панель — мобильные */}
        <header className="sticky top-0 z-10 flex h-14 items-center gap-3 border-b border-[#E3EAE4] bg-[#FBFCFB]/90 px-4 backdrop-blur md:hidden">
          <Link to="/">
            <BrandMark compact />
          </Link>
          <span className="ml-auto flex items-center gap-3">
            <Link to="/notifications" className="relative text-[#3A4A41]">
              <Bell className="size-6" strokeWidth={1.8} />
              {feedCount > 0 && (
                <span className="absolute -right-2 -top-1.5 rounded-full bg-[#FFE1DC] px-2 py-0.5 text-[11px] font-bold leading-none text-[#A5200F]">
                  {Math.min(feedCount, 9)}
                </span>
              )}
            </Link>
            {me ? (
              <Link to="/profile">
                <span className="av size-9 bg-[#C26A3D] text-sm">{me.name[0]}</span>
              </Link>
            ) : (
              <Link to="/login" className="text-sm font-bold text-[#0F6B45]">
                Войти
              </Link>
            )}
          </span>
        </header>

        <main className="mx-auto min-w-0 max-w-[1180px] px-4 py-5 pb-28 md:px-8 md:py-7 md:pb-12">{children ?? <Outlet />}</main>
      </div>

      {/* Таб-бар с FAB — мобильные */}
      <nav className="fixed inset-x-0 bottom-0 z-10 border-t border-[#E3EAE4] bg-white px-3 pb-2 pt-1 md:hidden">
        <div className="relative mx-auto grid max-w-lg grid-cols-5 items-end">
          <NavItem item={NAV[0]} mobile />
          <NavItem item={NAV[1]} mobile />
          <div className="relative flex justify-center">
            <Link
              to={fabTarget.to}
              params={'params' in fabTarget ? fabTarget.params : undefined}
              aria-label="Новая заявка"
              className="absolute -top-[26px] grid size-[60px] place-items-center rounded-full bg-[#0F6B45] text-white shadow-[0_8px_20px_-6px_rgba(15,100,60,0.6)]"
            >
              <Plus className="size-[30px]" strokeWidth={2.4} />
            </Link>
          </div>
          <NavItem item={NAV[2]} mobile />
          <Link
            to="/profile"
            className={cn(
              'flex flex-1 flex-col items-center gap-[3px] rounded-2xl px-[10px] py-2 text-[11px] font-bold',
              isActive('/profile') ? 'text-[#0F6B45]' : 'text-[#3A4A41]',
            )}
          >
            <User className="size-6" strokeWidth={1.8} />
            Профиль
          </Link>
        </div>
      </nav>
    </div>
  )
}

/** Выход из профиля. */
export function useLogout(): () => void {
  const navigate = useNavigate()
  const mutation = useMutation({
    mutationFn: logout,
    onSuccess: () => {
      queryClient.clear()
      void navigate({ to: '/login' })
    },
  })
  return () => mutation.mutate()
}

/** Оболочка экранов входа и регистрации. */
export function AuthShell({ title, subtitle, children }: { title: string; subtitle?: string; children: ReactNode }) {
  return (
    <div className="flex min-h-dvh items-center justify-center bg-[#F4F7F4] px-4">
      <div className="w-full max-w-sm">
        <div className="mb-6 flex items-center justify-center gap-3">
          <span className="grid size-[38px] place-items-center rounded-xl bg-[#0F6B45]">
            <svg width="22" height="22" viewBox="0 0 24 24" fill="none" stroke="#fff" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" aria-hidden>
              <path d="M12 3 4 6v6c0 5 3.4 8 8 9 4.6-1 8-4 8-9V6z" />
              <path d="m9 12 2 2 4-4" />
            </svg>
          </span>
          <span className="text-[20px] font-extrabold tracking-[-0.01em]">Zcash Fund</span>
        </div>
        <div className="card p-6 shadow-sm">
          <h1 className="text-xl font-extrabold">{title}</h1>
          {subtitle && <p className="mt-1 text-sm text-muted-foreground">{subtitle}</p>}
          <div className="mt-4">{children}</div>
        </div>
        <p className="mt-4 text-center text-xs text-muted-foreground">
          Первая страница открыта без регистрации: смотрите демо-фонд на тестовых данных.
        </p>
      </div>
    </div>
  )
}

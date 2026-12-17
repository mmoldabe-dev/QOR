import { useMutation, useQuery } from '@tanstack/react-query'
import { Bell, Clock3, Home, Layers, Plus, ShieldCheck, User } from 'lucide-react'
import { useEffect } from 'react'
import type { ReactNode } from 'react'
import { Link, Outlet, useNavigate, useRouterState } from '@tanstack/react-router'
import { meOptions, fundsOptions } from '../../api/queries'
import { logout } from '../../api/mutations'
import { queryClient } from '../../app/query-client'
import { startFundSocket } from '../../app/fund-socket'
import { Avatar } from '../../lib/avatars'
import { useFeedCount } from '../../lib/ws/feed'
import { cn } from '../../lib/utils'

export function BrandMark({ className }: { className?: string }) {
  return (
    <span className={cn('flex items-center gap-2 font-bold', className)}>
      <span className="grid size-8 place-items-center rounded-xl bg-gradient-to-br from-emerald-700 to-emerald-500 text-white">
        <ShieldCheck className="size-5" />
      </span>
      QOR
    </span>
  )
}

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

/** Общая оболочка: сайдбар на десктопе, верхняя панель и таб-бар на мобильных. */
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

  const navItem = (item: (typeof NAV)[number], mobile: boolean) => {
    const active = isActive(item.to, 'exact' in item ? item.exact : false)
    const Icon = item.icon
    const content = (
      <>
        <span className="relative">
          <Icon className={cn('size-5', mobile && 'size-6')} />
          {item.to === '/notifications' && feedCount > 0 && (
            <span className="absolute -right-1.5 -top-1.5 grid min-w-4 place-items-center rounded-full bg-destructive px-1 text-[10px] font-bold text-white">
              {Math.min(feedCount, 9)}
            </span>
          )}
        </span>
        {!mobile && <span>{item.label}</span>}
      </>
    )
    const className = cn(
      'flex items-center gap-3 rounded-xl font-medium transition-colors',
      mobile ? 'flex-col gap-1 px-1 py-1 text-[10px] w-full' : 'px-3 py-2 text-sm',
      active ? 'bg-accent text-accent-foreground' : 'text-muted-foreground hover:bg-muted hover:text-foreground',
    )
    return (
      <Link key={item.to} to={item.to} className={className}>
        {content}
      </Link>
    )
  }

  return (
    <div className="min-h-dvh md:flex">
      {/* Сайдбар — десктоп */}
      <aside className="sticky top-0 hidden h-dvh w-60 shrink-0 flex-col gap-1 border-r bg-card px-3 py-5 md:flex">
        <Link to="/" className="mb-4 px-2">
          <BrandMark />
        </Link>
        {NAV.map((item) => navItem(item, false))}
        <Link
          to="/profile"
          className={cn(
            'flex items-center gap-3 rounded-xl px-3 py-2 text-sm font-medium transition-colors',
            isActive('/profile') ? 'bg-accent text-accent-foreground' : 'text-muted-foreground hover:bg-muted',
          )}
        >
          <User className="size-5" />
          Профиль
        </Link>
        <div className="mt-auto rounded-2xl bg-accent/70 p-3 text-xs">
          <p className="flex items-center gap-1.5 font-semibold text-accent-foreground">
            <ShieldCheck className="size-4" />
            Приватность на Zcash
          </p>
          <p className="mt-1 leading-snug text-muted-foreground">
            Ваши платежи и баланс защищены технологией Zcash. Расход разрешается подписью группы.
          </p>
        </div>
      </aside>

      <div className="min-w-0 flex-1">
        {/* Верхняя панель — мобильные */}
        <header className="sticky top-0 z-10 flex h-14 items-center gap-3 border-b bg-card/90 px-4 backdrop-blur md:hidden">
          <Link to="/">
            <BrandMark className="text-base" />
          </Link>
          <span className="ml-auto flex items-center gap-3">
            <Link to="/notifications" className="relative text-muted-foreground">
              <Bell className="size-5" />
              {feedCount > 0 && (
                <span className="absolute -right-1 -top-1 grid min-w-4 place-items-center rounded-full bg-destructive px-1 text-[10px] font-bold text-white">
                  {Math.min(feedCount, 9)}
                </span>
              )}
            </Link>
            {me ? (
              <Link to="/profile">
                <Avatar name={me.name} size="sm" />
              </Link>
            ) : (
              <Link to="/login" className="text-sm font-medium text-primary">
                Войти
              </Link>
            )}
          </span>
        </header>

        <main className="mx-auto max-w-6xl px-4 py-5 pb-28 md:pb-8">{children ?? <Outlet />}</main>
      </div>

      {/* Таб-бар с FAB — мобильные */}
      <nav className="fixed inset-x-0 bottom-0 z-10 border-t bg-card/95 backdrop-blur md:hidden">
        <div className="relative mx-auto grid max-w-lg grid-cols-5 items-end px-2 pb-2 pt-1">
          {navItem(NAV[0], true)}
          {navItem(NAV[1], true)}
          <div className="relative flex justify-center">
            <Link
              to={fabTarget.to}
              params={'params' in fabTarget ? fabTarget.params : undefined}
              className="absolute -top-6 grid size-14 place-items-center rounded-full bg-primary text-primary-foreground shadow-lg ring-4 ring-background"
              aria-label="Создать расход"
            >
              <Plus className="size-7" />
            </Link>
          </div>
          {navItem(NAV[2], true)}
          <Link
            to="/profile"
            className={cn(
              'flex flex-col items-center gap-1 px-1 py-1 text-[10px] font-medium w-full',
              isActive('/profile') ? 'text-accent-foreground' : 'text-muted-foreground',
            )}
          >
            <User className="size-6" />
            Профиль
          </Link>
        </div>
      </nav>
    </div>
  )
}

/** Экран профиля и мутационные страницы требуют сессии. */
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
    <div className="flex min-h-dvh items-center justify-center px-4">
      <div className="w-full max-w-sm">
        <div className="mb-6 flex items-center justify-center gap-2 text-lg font-bold">
          <span className="grid size-9 place-items-center rounded-xl bg-gradient-to-br from-emerald-700 to-emerald-500 text-white">
            <ShieldCheck className="size-5" />
          </span>
          QOR
        </div>
        <div className="rounded-2xl border bg-card p-6 shadow-sm">
          <h1 className="text-lg font-semibold">{title}</h1>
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

// Совместимость со старыми экранами, использующими AppShell.
export function AppShell({ children }: { children?: ReactNode }) {
  return <PageShell>{children}</PageShell>
}


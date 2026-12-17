import { useMutation, useQuery } from '@tanstack/react-query'
import { LogOut, ShieldCheck } from 'lucide-react'
import { useEffect } from 'react'
import type { ReactNode } from 'react'
import { Outlet, useNavigate } from '@tanstack/react-router'
import { meOptions } from '../../api/queries'
import { logout } from '../../api/mutations'
import { queryClient } from '../../app/query-client'
import { startFundSocket, useWsStatus } from '../../app/fund-socket'
import { Button } from '../ui/button'
import { cn } from '../../lib/utils'

const STATUS_LABEL: Record<string, string> = {
  idle: 'Ожидание',
  connecting: 'Подключение…',
  open: 'Онлайн',
  reconnecting: 'Переподключение…',
  closed: 'Отключено',
}

const STATUS_COLOR: Record<string, string> = {
  idle: 'bg-muted-foreground',
  connecting: 'bg-warning',
  open: 'bg-success',
  reconnecting: 'bg-warning',
  closed: 'bg-destructive',
}

/** Оболочка приложения: шапка, статус WS, выход. */
export function AppShell({ children }: { children?: ReactNode }) {
  const navigate = useNavigate()
  const status = useWsStatus()
  const { data: me } = useQuery(meOptions)
  const logoutMutation = useMutation({
    mutationFn: logout,
    onSuccess: () => {
      queryClient.clear()
      void navigate({ to: '/login' })
    },
  })

  useEffect(() => {
    startFundSocket()
  }, [])

  return (
    <div className="min-h-dvh">
      <header className="sticky top-0 z-10 border-b bg-card/90 backdrop-blur">
        <div className="mx-auto flex h-14 max-w-5xl items-center gap-3 px-4">
          <span className="flex items-center gap-2 font-semibold">
            <ShieldCheck className="size-5 text-accent" />
            QOR
          </span>
          <span className="ml-auto flex items-center gap-2 text-xs text-muted-foreground">
            <span className={cn('size-2 rounded-full', STATUS_COLOR[status] ?? 'bg-muted-foreground')} />
            {STATUS_LABEL[status] ?? status}
          </span>
          {me && <span className="text-sm">{me.name}</span>}
          <Button variant="ghost" size="sm" onClick={() => logoutMutation.mutate()} disabled={logoutMutation.isPending}>
            <LogOut />
            Выйти
          </Button>
        </div>
      </header>
      <main className="mx-auto max-w-5xl px-4 py-6">{children ?? <Outlet />}</main>
    </div>
  )
}

/** Оболочка экранов входа и регистрации. */
export function AuthShell({ title, subtitle, children }: { title: string; subtitle?: string; children: ReactNode }) {
  return (
    <div className="flex min-h-dvh items-center justify-center px-4">
      <div className="w-full max-w-sm">
        <div className="mb-6 flex items-center justify-center gap-2 text-lg font-semibold">
          <ShieldCheck className="size-6 text-accent" />
          QOR
        </div>
        <div className="rounded-xl border bg-card p-6 shadow-sm">
          <h1 className="text-lg font-semibold">{title}</h1>
          {subtitle && <p className="mt-1 text-sm text-muted-foreground">{subtitle}</p>}
          <div className="mt-4">{children}</div>
        </div>
      </div>
    </div>
  )
}

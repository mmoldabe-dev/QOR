import { useState, type MouseEvent, type ReactNode } from 'react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import { balanceOptions, fundOptions, fundsOptions, meOptions, membersOptions, proposalsOptions, transactionsOptions, zecKztRateOptions } from '../api/queries'
import { IDS, demoBalance, demoFund, demoMembers, demoProposals, demoTransactions } from './dataset'

/** Страницы, которые гость может открыть из демо; остальное требует входа. */
const OPEN_PATHS = new Set(['/', '/demo', '/login', '/register'])

/**
 * Свой QueryClient с готовыми данными демо-фонда: гость видит живой дашборд без регистрации
 * и без обращения к API. Клиент отделён от общего, поэтому демо не смешивается с кэшем
 * настоящей сессии. Любой переход вглубь (фонд, заявка, пополнение) ведёт на вход.
 */
function createDemoClient(): QueryClient {
  const client = new QueryClient({
    defaultOptions: {
      queries: { staleTime: Infinity, gcTime: Infinity, retry: false, refetchOnWindowFocus: false, refetchOnReconnect: false },
    },
  })
  // Демо всегда от лица гостя: сессию не запрашиваем
  client.setQueryDefaults(meOptions.queryKey, { enabled: false })
  const fundId = IDS.fund
  client.setQueryData(fundsOptions.queryKey, { items: [demoFund()] })
  client.setQueryData(fundOptions(fundId).queryKey, demoFund())
  client.setQueryData(membersOptions(fundId).queryKey, { items: demoMembers() })
  client.setQueryData(balanceOptions(fundId).queryKey, demoBalance())
  client.setQueryData(proposalsOptions(fundId).queryKey, { items: demoProposals() })
  client.setQueryData(transactionsOptions(fundId).queryKey, { items: demoTransactions() })
  // Демо-курс фиксирован: гость не обращается к API даже за курсом
  client.setQueryData(zecKztRateOptions.queryKey, { rate: '20000', source: 'fallback', updated_at: '2026-01-01T00:00:00Z' })
  return client
}

export function DemoScope({ children }: { children: ReactNode }) {
  const [client] = useState(createDemoClient)
  const navigate = useNavigate()

  const guardLinks = (event: MouseEvent<HTMLDivElement>) => {
    const anchor = (event.target as HTMLElement).closest('a[href]')
    if (!anchor) return
    const href = anchor.getAttribute('href') ?? ''
    if (!href.startsWith('/') || OPEN_PATHS.has(href.split('?')[0] ?? href)) return
    event.preventDefault()
    event.stopPropagation()
    void navigate({ to: '/login', search: { redirect: href } })
  }

  return (
    <QueryClientProvider client={client}>
      <div onClickCapture={guardLinks}>{children}</div>
    </QueryClientProvider>
  )
}

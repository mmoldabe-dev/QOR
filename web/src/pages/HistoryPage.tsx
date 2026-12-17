import { useQuery } from '@tanstack/react-query'
import { fundsOptions, transactionsOptions } from '../api/queries'
import { Card, CardContent, CardHeader, CardTitle } from '../components/ui/card'
import { Skeleton } from '../components/ui/feedback'
import { TransactionRow } from '../components/wallet/TransactionRow'

/** Полная история операций по первому фонду. */
export function HistoryPage() {
  const fundsQuery = useQuery(fundsOptions)
  const fund = fundsQuery.data?.items[0]
  const txQuery = useQuery({ ...transactionsOptions(fund?.id ?? ''), enabled: fund !== undefined })

  return (
    <div className="mx-auto max-w-2xl space-y-4">
      <h1 className="text-xl font-bold">История операций</h1>
      <Card>
        <CardHeader>
          <CardTitle className="text-base">{fund ? fund.name : 'Фонд'}</CardTitle>
        </CardHeader>
        <CardContent className="divide-y pt-0">
          {txQuery.isPending && <Skeleton className="h-32" />}
          {txQuery.data?.items.length === 0 && <p className="py-3 text-sm text-muted-foreground">Операций пока нет.</p>}
          {txQuery.data?.items.map((tx) => (
            <TransactionRow key={tx.txid} tx={tx} />
          ))}
        </CardContent>
      </Card>
    </div>
  )
}

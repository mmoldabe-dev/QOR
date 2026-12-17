import { useQuery } from '@tanstack/react-query'
import { Link, useNavigate } from '@tanstack/react-router'
import { Plus, Users } from 'lucide-react'
import { fundsOptions } from '../api/queries'
import { Badge } from '../components/ui/badge'
import { Button } from '../components/ui/button'
import { Card, CardContent } from '../components/ui/card'
import { Skeleton } from '../components/ui/feedback'
import { FundStatusBadge, FundTypeBadge } from '../components/status/StatusBadge'
import { errorText } from '../api/errors'
import { Alert } from '../components/ui/feedback'

export function FundsPage() {
  const navigate = useNavigate()
  const fundsQuery = useQuery(fundsOptions)

  return (
    <div className="space-y-4">
      <div className="flex items-center justify-between">
        <h1 className="text-xl font-semibold">Фонды</h1>
        <Button onClick={() => void navigate({ to: '/funds/new' })}>
          <Plus />
          Создать фонд
        </Button>
      </div>

      {fundsQuery.isPending && (
        <div className="grid gap-3 sm:grid-cols-2">
          <Skeleton className="h-28" />
          <Skeleton className="h-28" />
        </div>
      )}
      {fundsQuery.isError && <Alert variant="destructive">{errorText(fundsQuery.error)}</Alert>}

      {fundsQuery.data && fundsQuery.data.items.length === 0 && (
        <Card>
          <CardContent className="pt-5 text-center text-sm text-muted-foreground">
            Фондов пока нет. Создайте первый — и пригласите участников по ссылке.
          </CardContent>
        </Card>
      )}

      <div className="grid gap-3 sm:grid-cols-2">
        {fundsQuery.data?.items.map((fund) => (
          <Link key={fund.id} to="/funds/$fundId" params={{ fundId: fund.id }} className="group">
            <Card className="h-full transition-colors group-hover:border-accent">
              <CardContent className="pt-5">
                <div className="flex items-start justify-between gap-2">
                  <h2 className="font-semibold">{fund.name}</h2>
                  <FundStatusBadge status={fund.status} />
                </div>
                <div className="mt-3 flex flex-wrap items-center gap-2">
                  <FundTypeBadge type={fund.type} />
                  <Badge tone="neutral">
                    <Users className="size-3" />
                    Порог {fund.threshold} подписей
                  </Badge>
                </div>
                <p className="mt-2 text-xs text-muted-foreground">Ваша роль: {fund.my_role}</p>
              </CardContent>
            </Card>
          </Link>
        ))}
      </div>
    </div>
  )
}

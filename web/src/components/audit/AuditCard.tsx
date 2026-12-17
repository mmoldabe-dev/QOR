import { useMutation } from '@tanstack/react-query'
import { ScrollText } from 'lucide-react'
import { verifyAudit, type AuditVerification } from '../../api/queries'
import { errorText } from '../../api/errors'
import { Button } from '../ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '../ui/card'

/**
 * Проверка целостности журнала действий (GET /funds/{id}/audit/verify).
 * Сервер пересчитывает цепочку хешей: подделка записей видна сразу.
 */
export function AuditCard({ fundId }: { fundId: string }) {
  const mutation = useMutation<AuditVerification, Error>({ mutationFn: () => verifyAudit(fundId) })
  const result = mutation.data

  return (
    <Card>
      <CardHeader>
        <CardTitle className="flex items-center gap-2 text-base">
          <ScrollText className="size-4 text-primary" />
          Журнал действий
        </CardTitle>
        <p className="text-sm text-muted-foreground">Все действия фонда сцеплены хешами — незаметно изменить историю нельзя.</p>
      </CardHeader>
      <CardContent className="space-y-2 pt-0">
        <Button variant="outline" size="sm" onClick={() => mutation.mutate()} disabled={mutation.isPending}>
          {mutation.isPending ? 'Проверяем…' : 'Проверить целостность'}
        </Button>
        {result && result.valid && (
          <p className="text-sm text-success">Цепочка хешей целостна: {result.entries} записей.</p>
        )}
        {result && !result.valid && (
          <p className="text-sm text-destructive">Нарушение цепочки с записи #{result.broken_seq}.</p>
        )}
        {mutation.isError && <p className="text-sm text-destructive">{errorText(mutation.error)}</p>}
      </CardContent>
    </Card>
  )
}

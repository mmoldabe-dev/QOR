import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useNavigate, useSearch } from '@tanstack/react-router'
import { useState } from 'react'
import { acceptInvite } from '../api/mutations'
import { freshIdempotencyKey } from '../api/idempotency'
import { errorText } from '../api/errors'
import { Alert, Spinner } from '../components/ui/feedback'
import { Button } from '../components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '../components/ui/card'
import { Input, Label } from '../components/ui/input'

/** Принятие приглашения по ссылке /invites/accept?token=… */
export function AcceptInvitePage() {
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  const search = useSearch({ from: '/invites/accept' })
  const [token, setToken] = useState(search.token ?? '')

  const mutation = useMutation({
    mutationFn: (value: string) => acceptInvite(value, freshIdempotencyKey()),
    onSuccess: async (accepted) => {
      await queryClient.invalidateQueries({ queryKey: ['funds'] })
      void navigate({ to: '/funds/$fundId', params: { fundId: accepted.fund_id } })
    },
  })

  return (
    <div className="mx-auto max-w-md space-y-4">
      <h1 className="text-xl font-semibold">Приглашение в фонд</h1>
      <Card>
        <CardHeader>
          <CardTitle>Токен приглашения</CardTitle>
        </CardHeader>
        <CardContent className="space-y-3">
          <div className="space-y-1.5">
            <Label htmlFor="token">Токен</Label>
            <Input id="token" className="mono text-xs" value={token} onChange={(e) => setToken(e.target.value)} />
          </div>
          <Button onClick={() => mutation.mutate(token)} disabled={mutation.isPending || !token}>
            {mutation.isPending && <Spinner />}
            Принять приглашение
          </Button>
          {mutation.isError && <Alert variant="destructive">{errorText(mutation.error)}</Alert>}
          <p className="text-xs text-muted-foreground">
            Токен одноразовый. После вступления подписантом можно стать на следующей церемонии ключа.
          </p>
        </CardContent>
      </Card>
    </div>
  )
}

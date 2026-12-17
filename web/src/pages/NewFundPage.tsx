import { useMutation } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import { useForm } from 'react-hook-form'
import { zodResolver } from '@hookform/resolvers/zod'
import { Alert, Spinner } from '../components/ui/feedback'
import { Button } from '../components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '../components/ui/card'
import { Input, Label, NativeSelect } from '../components/ui/input'
import { createFund } from '../api/mutations'
import { freshIdempotencyKey } from '../api/idempotency'
import { errorText } from '../api/errors'
import { queryClient } from '../app/query-client'
import { createFundFormSchema, localToIso } from '../lib/form-schemas'
import type { z } from 'zod'

const FUND_TYPE_LABELS = { permanent: 'Постоянный', temporary: 'Временный', family: 'Семейный' } as const

type FundFormInput = z.input<typeof createFundFormSchema>
type FundFormOutput = z.output<typeof createFundFormSchema>

export function NewFundPage() {
  const navigate = useNavigate()
  const form = useForm<FundFormInput, unknown, FundFormOutput>({
    resolver: zodResolver(createFundFormSchema),
    defaultValues: { name: '', type: 'permanent', threshold: 2, endsAt: '' },
  })
  const mutation = useMutation({
    mutationFn: (values: FundFormOutput) =>
      createFund(
        {
          name: values.name,
          type: values.type,
          threshold: values.threshold,
          ends_at: localToIso(values.endsAt ?? ''),
        },
        freshIdempotencyKey(),
      ),
    onSuccess: async (fund) => {
      await queryClient.invalidateQueries({ queryKey: ['funds'] })
      void navigate({ to: '/funds/$fundId', params: { fundId: fund.id } })
    },
  })

  return (
    <div className="mx-auto max-w-md space-y-4">
      <h1 className="text-xl font-semibold">Новый фонд</h1>
      <Card>
        <CardHeader>
          <CardTitle>Параметры</CardTitle>
        </CardHeader>
        <CardContent>
          <form onSubmit={form.handleSubmit((values) => mutation.mutate(values))} className="space-y-3">
            <div className="space-y-1.5">
              <Label htmlFor="name">Название</Label>
              <Input id="name" placeholder="Поездка в Бурабай" {...form.register('name')} />
              {form.formState.errors.name && <p className="text-xs text-destructive">{form.formState.errors.name.message}</p>}
            </div>
            <div className="grid grid-cols-2 gap-3">
              <div className="space-y-1.5">
                <Label htmlFor="type">Тип</Label>
                <NativeSelect id="type" {...form.register('type')}>
                  {Object.entries(FUND_TYPE_LABELS).map(([value, label]) => (
                    <option key={value} value={value}>
                      {label}
                    </option>
                  ))}
                </NativeSelect>
              </div>
              <div className="space-y-1.5">
                <Label htmlFor="threshold">Порог подписей</Label>
                <Input id="threshold" type="number" min={2} {...form.register('threshold')} />
                {form.formState.errors.threshold && (
                  <p className="text-xs text-destructive">{form.formState.errors.threshold.message}</p>
                )}
              </div>
            </div>
            <div className="space-y-1.5">
              <Label htmlFor="endsAt">Дата окончания (для временного фонда)</Label>
              <Input id="endsAt" type="datetime-local" {...form.register('endsAt')} />
            </div>
            <p className="text-xs text-muted-foreground">
              Точный состав подписантов фиксируется в церемонии создания ключа (2 из 3 по умолчанию).
            </p>
            {mutation.isError && <Alert variant="destructive">{errorText(mutation.error)}</Alert>}
            <Button type="submit" className="w-full" disabled={mutation.isPending}>
              {mutation.isPending && <Spinner />}
              Создать фонд
            </Button>
          </form>
        </CardContent>
      </Card>
    </div>
  )
}

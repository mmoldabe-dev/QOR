import { useMutation, useQuery } from '@tanstack/react-query'
import { useNavigate, useParams } from '@tanstack/react-router'
import { useForm } from 'react-hook-form'
import { zodResolver } from '@hookform/resolvers/zod'
import { Alert, Spinner } from '../components/ui/feedback'
import { Button } from '../components/ui/button'
import { Card, CardContent } from '../components/ui/card'
import { Input, Label, Textarea } from '../components/ui/input'
import { Amount } from '../components/money/Amount'
import { balanceOptions } from '../api/queries'
import { createProposal } from '../api/mutations'
import { freshIdempotencyKey } from '../api/idempotency'
import { errorText } from '../api/errors'
import { queryClient } from '../app/query-client'
import { localToIso, proposalFormSchema, type ProposalFormValues } from '../lib/form-schemas'
import { parseZecToZat } from '../lib/money'

const FEE_DEFAULT = '0.0001'
// Дефолт срока голосования считается при загрузке модуля, не в рендере
const DEFAULT_EXPIRES_AT = new Date(Date.now() + 7 * 24 * 3600 * 1000).toISOString().slice(0, 16)

export function NewProposalPage() {
  const { fundId } = useParams({ from: '/funds/$fundId' })
  const navigate = useNavigate()
  const balanceQuery = useQuery(balanceOptions(fundId))

  const form = useForm<ProposalFormValues>({
    resolver: zodResolver(proposalFormSchema),
    defaultValues: {
      amount: '',
      maxFee: FEE_DEFAULT,
      recipient: '',
      purpose: '',
      expiresAt: DEFAULT_EXPIRES_AT,
    },
  })

  const mutation = useMutation({
    mutationFn: (values: ProposalFormValues) =>
      createProposal(
        fundId,
        {
          kind: 'spend',
          amount_zat: parseZecToZat(values.amount)!.toString(),
          max_fee_zat: parseZecToZat(values.maxFee)!.toString(),
          recipient: values.recipient,
          purpose: values.purpose,
          expires_at: localToIso(values.expiresAt)!,
        },
        freshIdempotencyKey(),
      ),
    onSuccess: async (proposal) => {
      await queryClient.invalidateQueries({ queryKey: ['proposals', fundId] })
      void navigate({
        to: '/funds/$fundId/proposals/$proposalId',
        params: { fundId, proposalId: proposal.id },
      })
    },
  })

  return (
    <div className="mx-auto max-w-md space-y-4">
      <h1 className="text-xl font-semibold">Новая заявка на расход</h1>
      {balanceQuery.data && (
        <p className="text-sm text-muted-foreground">
          Доступно: <Amount zat={balanceQuery.data.available_zat} className="font-medium" />
        </p>
      )}
      <Card>
        <CardContent className="pt-5">
          <form onSubmit={form.handleSubmit((values) => mutation.mutate(values))} className="space-y-3">
            <div className="grid grid-cols-2 gap-3">
              <div className="space-y-1.5">
                <Label htmlFor="amount">Сумма, ZEC</Label>
                <Input id="amount" inputMode="decimal" placeholder="1.5" {...form.register('amount')} />
                {form.formState.errors.amount && <p className="text-xs text-destructive">{form.formState.errors.amount.message}</p>}
              </div>
              <div className="space-y-1.5">
                <Label htmlFor="maxFee">Лимит комиссии, ZEC</Label>
                <Input id="maxFee" inputMode="decimal" {...form.register('maxFee')} />
                {form.formState.errors.maxFee && <p className="text-xs text-destructive">{form.formState.errors.maxFee.message}</p>}
              </div>
            </div>
            <div className="space-y-1.5">
              <Label htmlFor="recipient">Адрес получателя (testnet)</Label>
              <Input id="recipient" className="mono text-xs" placeholder="utest1…" {...form.register('recipient')} />
              {form.formState.errors.recipient && (
                <p className="text-xs text-destructive">{form.formState.errors.recipient.message}</p>
              )}
            </div>
            <div className="space-y-1.5">
              <Label htmlFor="purpose">Цель расхода</Label>
              <Textarea id="purpose" placeholder="Аренда квартиры на январь" {...form.register('purpose')} />
              {form.formState.errors.purpose && <p className="text-xs text-destructive">{form.formState.errors.purpose.message}</p>}
            </div>
            <div className="space-y-1.5">
              <Label htmlFor="expiresAt">Голосование до</Label>
              <Input id="expiresAt" type="datetime-local" {...form.register('expiresAt')} />
              {form.formState.errors.expiresAt && (
                <p className="text-xs text-destructive">{form.formState.errors.expiresAt.message}</p>
              )}
            </div>
            {mutation.isError && <Alert variant="destructive">{errorText(mutation.error)}</Alert>}
            <Button type="submit" className="w-full" disabled={mutation.isPending || balanceQuery.isPending}>
              {mutation.isPending ? <Spinner /> : null}
              Вынести на голосование
            </Button>
          </form>
        </CardContent>
      </Card>
    </div>
  )
}

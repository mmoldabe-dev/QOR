import { translate } from '../../i18n/translate'
import { formatMoneyPrimary } from '../../lib/fiat'
import { useKztRate } from '../../lib/use-kzt-rate'
import { FormMoneyInput } from '../money/MoneyInput'
import { useMutation, useQuery } from '@tanstack/react-query'
import { zodResolver } from '@hookform/resolvers/zod'
import { ArrowRight } from 'lucide-react'
import { useMemo, useState } from 'react'
import { useForm, useWatch } from 'react-hook-form'
import { z } from 'zod'
import { debtsOptions } from '../../api/queries'
import { recordDebtSettlement } from '../../api/mutations'
import { freshIdempotencyKey } from '../../api/idempotency'
import { errorText } from '../../api/errors'
import { queryClient } from '../../app/query-client'
import { Avatar } from '../../lib/avatars'
import { canWriteFinance, type FundMembers } from '../../lib/members'
import { parseZecToZat, parseZatString } from '../../lib/money'
import { zatToInputValue } from '../../lib/money-input'
import { Amount } from '../money/Amount'
import { Alert, Skeleton, Spinner } from '../ui/feedback'
import { Swap } from '../ui/motion'
import { Loadable } from '../ui/states'
import { useExitingItems } from '../../lib/motion/hooks'
import { Modal } from '../ui/modal'

type Settlement = { fromMemberId: string }

const settleSchema = z.object({
  fromMemberId: z.string().min(1, translate("Выберите должника")),
  amount: z
    .string()
    .refine((v) => parseZecToZat(v) !== null, translate("Введите корректную сумму"))
    .refine((v) => (parseZecToZat(v) ?? 0n) > 0n, translate("Сумма должна быть больше нуля")),
})

/** Расчёт записывает кредитор: сколько ему вернули вне фонда. */
function SettleDialog({
  fundId,
  directory,
  owes,
  myOwed,
  initial,
  onClose,
}: {
  fundId: string
  directory: FundMembers
  owes: ReadonlyMap<string, bigint>
  myOwed: bigint
  initial: Settlement | null
  onClose: () => void
}) {
  const debtors = directory.members.filter((m) => m.id !== directory.me?.id && (owes.get(m.id) ?? 0n) > 0n)
  const firstDebtor = initial?.fromMemberId ?? debtors[0]?.id ?? ''
  const maxFor = (id: string): bigint => {
    const debt = owes.get(id) ?? 0n
    return debt < myOwed ? debt : myOwed
  }
  const form = useForm({
    resolver: zodResolver(settleSchema),
    defaultValues: { fromMemberId: firstDebtor, amount: firstDebtor ? zatToInputValue(maxFor(firstDebtor)) : '' },
  })
  const fromId = useWatch({ control: form.control, name: 'fromMemberId' })
  const max = maxFor(fromId)
  const rate = useKztRate()

  const mutation = useMutation({
    mutationFn: (input: z.output<typeof settleSchema>) =>
      recordDebtSettlement(fundId, { from_member_id: input.fromMemberId, amount_zat: parseZecToZat(input.amount)!.toString() }, freshIdempotencyKey()),
    onSuccess: async () => {
      await Promise.all([
        queryClient.invalidateQueries({ queryKey: ['debts', fundId] }),
        queryClient.invalidateQueries({ queryKey: ['splits', fundId] }),
      ])
      onClose()
    },
  })
  const amountError = form.formState.errors.amount?.message

  return (
    <form
      noValidate
      onSubmit={form.handleSubmit((input) => {
        const zat = parseZecToZat(input.amount)!
        if (zat > maxFor(input.fromMemberId)) {
          form.setError('amount', { message: translate("Не больше {0}: столько сейчас должен этот участник", formatMoneyPrimary(maxFor(input.fromMemberId), rate)) })
          return
        }
        mutation.mutate(input)
      })}
    >
      <p className="mut -mt-1 mb-4 text-[14px] leading-[1.5]">{translate("Вы отмечаете, что вам вернули долг вне QOR (наличными, в банке, как договорились). Деньги по блокчейну не двигаются и баланс фонда не меняется: это только запись в учёте. Запись нельзя изменить.")}</p>
      <label className="l" htmlFor="settle-from">{translate("Кто вернул деньги")}</label>
      <select
        id="settle-from"
        className="f appearance-none"
        {...form.register('fromMemberId', {
          onChange: (e: { target: { value: string } }) => form.setValue('amount', zatToInputValue(maxFor(e.target.value))),
        })}
      >
        {debtors.map((m) => (
          <option key={m.id} value={m.id}>
            {m.name}
          </option>
        ))}
      </select>
      <label className="l mt-4" htmlFor="settle-amount">{translate("Сумма")}</label>
      <FormMoneyInput id="settle-amount" control={form.control} name="amount" className="tabular font-bold" autoComplete="off" aria-describedby="settle-hint" />
      <p id="settle-hint" className="mut mt-1.5 text-[13px]">{translate("Не больше ")}<Amount zat={max} fiat="inline" size="sm" />{translate(": столько должен этот участник и столько должны вам.")}</p>
      {amountError && <p className="shake mt-1 text-xs text-destructive">{amountError}</p>}
      {mutation.isError && (
        <Alert variant="destructive" className="mt-4">
          {errorText(mutation.error)}
        </Alert>
      )}
      <div className="mt-6 flex flex-wrap justify-end gap-3">
        <button type="button" onClick={onClose} className="btn btn-bo">{translate("Отмена")}</button>
        <button type="submit" disabled={mutation.isPending} className="btn btn-bg">
          {mutation.isPending && <Spinner className="text-white" />}{translate("Записать расчёт")}</button>
      </div>
    </form>
  )
}

/** Сальдо участников и минимальные переводы; кредитор записывает расчёт. */
export function DebtsCard({ fundId, directory }: { fundId: string; directory: FundMembers }) {
  const debtsQuery = useQuery(debtsOptions(fundId))
  const [settling, setSettling] = useState<Settlement | null | 'open'>(null)
  const { me, members, nameOf } = directory

  const { owes, owed } = useMemo(() => {
    const owesMap = new Map<string, bigint>()
    const owedMap = new Map<string, bigint>()
    for (const b of debtsQuery.data?.balances ?? []) {
      owesMap.set(b.member_id, parseZatString(b.owes_zat))
      owedMap.set(b.member_id, parseZatString(b.owed_zat))
    }
    return { owes: owesMap, owed: owedMap }
  }, [debtsQuery.data])

  const myOwed = me ? (owed.get(me.id) ?? 0n) : 0n
  const canRecord = canWriteFinance(me?.role)
  const hasDebtors = members.some((m) => m.id !== me?.id && (owes.get(m.id) ?? 0n) > 0n)
  const openSettle = (from?: string) => {
    setSettling(from ? { fromMemberId: from } : 'open')
  }

  const allEven = members.every((m) => (owes.get(m.id) ?? 0n) === 0n && (owed.get(m.id) ?? 0n) === 0n)
  const transfers = useExitingItems(debtsQuery.data?.transfers ?? [], (t) => `${t.from_member_id}-${t.to_member_id}`)

  let reason: string | null = null
  if (!canRecord) reason = translate("Ограниченный участник не записывает расчёты: он только смотрит долги.")
  else if (myOwed === 0n) reason = translate("Расчёт записывает тот, кому должны: сейчас вам никто не должен.")
  else if (!hasDebtors) reason = translate("Должников нет.")

  return (
    <section className="card !p-[24px_28px]" aria-labelledby="debts-title">
      <h2 id="debts-title" className="text-xl font-extrabold">{translate("Долги")}</h2>
      <p className="mut mt-1.5 text-[14px]">{translate("Сальдо по всем разделённым расходам и записанным расчётам.")}</p>

      {debtsQuery.isError && (
        <Alert variant="destructive" className="mt-4">
          {errorText(debtsQuery.error)}{' '}
          <button type="button" className="lnk" onClick={() => void debtsQuery.refetch()}>{translate("Повторить")}</button>
        </Alert>
      )}

      <Loadable pending={debtsQuery.isPending} skeleton={<Skeleton className="mt-4 h-40 rounded-[16px]" />}>
        {() => debtsQuery.data && (
        <>
          <ul className="stagger-fade mt-3 list-none p-0" aria-label={translate("Сальдо участников")}>
            {members.map((m) => {
              const o = owed.get(m.id) ?? 0n
              const w = owes.get(m.id) ?? 0n
              return (
                <li key={m.id} className="row sep flex-wrap gap-x-3 gap-y-1.5 py-3">
                  <Avatar name={m.name} size="sm" />
                  <span className="min-w-[96px] flex-1 truncate text-[15px] font-bold">
                    {m.name}
                    {m.id === me?.id && <span className="mut font-medium">{translate(" (вы)")}</span>}
                  </span>
                  {o > 0n ? (
                    <Swap value={`owed-${o}`} className="pill whitespace-normal">{translate("Ему должны ")}<Amount fiat="inline" zat={o} className="text-[13px] font-bold" />
                    </Swap>
                  ) : w > 0n ? (
                    <Swap value={`owes-${w}`} className="pill pill-warn">{translate("Должен ")}<Amount fiat="inline" zat={w} className="text-[13px] font-bold" />
                    </Swap>
                  ) : (
                    <Swap value="even" className="pill !bg-[#ECEFEC] !text-[#3A4A41]">{translate("Квиты")}</Swap>
                  )}
                </li>
              )
            })}
          </ul>

          <h3 className="mt-5 text-[16px] font-extrabold">{translate("Как рассчитаться")}</h3>
          <p className="mut mt-1 text-[13px] leading-[1.5]">{translate("Минимум переводов между людьми, чтобы все стали квитами. Переводите вне QOR, затем кредитор записывает расчёт.")}</p>
          {debtsQuery.data.transfers.length === 0 && transfers.length === 0 ? (
            <p className="mut mt-2 text-[14px] leading-[1.55]">
              {allEven
                ? translate("Долгов пока нет. Они появятся, когда вы разделите расход через форму «Разделить расход»: оплатил один, а доли записаны на всех. Тогда здесь будет видно, кто кому сколько должен.")
                : translate("Все в расчёте: возвращать ничего не нужно.")}
            </p>
          ) : (
            <ul className="mt-1 list-none p-0" aria-label={translate("Минимальные переводы")}>
              {transfers.map(({ item: t, key, exiting }) => (
                <li key={key} className="presence" data-exiting={exiting}>
                  <div className="presence-inner row sep flex-wrap gap-x-3 gap-y-1 py-3 text-[14px]">
                  <span className="font-bold">{nameOf(t.from_member_id)}</span>
                  <ArrowRight className="size-4 flex-none text-[#5B6B62]" aria-label={translate("платит")} />
                  <span className="font-bold">{nameOf(t.to_member_id)}</span>
                  <Amount zat={t.amount_zat} className="ml-auto text-[14px] font-extrabold" />
                  {canRecord && t.to_member_id === me?.id && (
                    <button type="button" className="lnk w-full justify-end" onClick={() => openSettle(t.from_member_id)}>{translate("Записать, что вернули")}</button>
                  )}
                  </div>
                </li>
              ))}
            </ul>
          )}

          <button
            type="button"
            onClick={() => openSettle()}
            disabled={reason !== null}
            className="btn btn-bo mt-4 w-full !min-h-[48px]"
          >{translate("Записать расчёт")}</button>
          {reason && <p className="mut mt-2 text-[13px] leading-[1.5]">{reason}</p>}
        </>
        )}
      </Loadable>

      <Modal open={settling !== null} onClose={() => setSettling(null)} title={translate("Записать расчёт")}>
        {settling !== null && (
          <SettleDialog
            fundId={fundId}
            directory={directory}
            owes={owes}
            myOwed={myOwed}
            initial={settling === 'open' ? null : settling}
            onClose={() => setSettling(null)}
          />
        )}
      </Modal>
    </section>
  )
}

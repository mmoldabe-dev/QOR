import { translate } from '../../i18n/translate'
import { FormMoneyInput, MoneyInput } from '../money/MoneyInput'
import { useMutation } from '@tanstack/react-query'
import { zodResolver } from '@hookform/resolvers/zod'
import { useEffect, useMemo, useState } from 'react'
import { useForm, useWatch } from 'react-hook-form'
import { z } from 'zod'
import { createSplit } from '../../api/mutations'
import { freshIdempotencyKey } from '../../api/idempotency'
import { errorText } from '../../api/errors'
import { queryClient } from '../../app/query-client'
import { Avatar } from '../../lib/avatars'
import type { FundMembers } from '../../lib/members'
import { parseZecToZat } from '../../lib/money'
import { buildShares, remainingText, sumShares, type SplitMode } from '../../lib/splits'
import { cn } from '../../lib/utils'
import { useKztRate } from '../../lib/use-kzt-rate'
import { Amount } from '../money/Amount'
import { Alert, Spinner } from '../ui/feedback'

const MODES: ReadonlyArray<{ id: SplitMode; label: string; hint: string }> = [
  { id: 'equal', label: translate("Поровну"), hint: translate("Сумма делится поровну между всеми участниками фонда.") },
  { id: 'exact', label: translate("Суммами"), hint: translate("Укажите, сколько приходится на каждого. Сумма долей должна равняться расходу.") },
  { id: 'percent', label: translate("Процентами"), hint: translate("Доли в процентах, всего 100. Остаток в zatoshi достаётся самым большим дробным частям.") },
  { id: 'selected', label: translate("Между выбранными"), hint: translate("Поровну, но только между отмеченными участниками.") },
]

const formSchema = z.object({
  title: z.string().trim().min(1, translate("Введите название расхода")).max(200, translate("Не больше 200 символов")),
  amount: z
    .string()
    .refine((v) => parseZecToZat(v) !== null, translate("Введите корректную сумму"))
    .refine((v) => (parseZecToZat(v) ?? 0n) > 0n, translate("Сумма должна быть больше нуля")),
  payerId: z.string().min(1, translate("Выберите плательщика")),
})

/** Форма «Разделить расход»: четыре режима, живое превью долей и остаток до нуля. */
export function SplitForm({ fundId, directory }: { fundId: string; directory: FundMembers }) {
  const { members, me } = directory
  const form = useForm({ resolver: zodResolver(formSchema), defaultValues: { title: '', amount: '', payerId: '' } })
  const [mode, setMode] = useState<SplitMode>('equal')
  const [selected, setSelected] = useState<ReadonlySet<string> | null>(null)
  const [amounts, setAmounts] = useState<Record<string, string>>({})
  const [percentages, setPercentages] = useState<Record<string, string>>({})
  const rate = useKztRate()
  const values = mode === 'exact' ? amounts : percentages
  const [done, setDone] = useState(false)

  useEffect(() => {
    if (me && !form.getValues('payerId')) form.setValue('payerId', me.id)
  }, [me, form])

  const memberIds = useMemo(() => members.map((m) => m.id), [members])
  const selectedSet = useMemo(() => selected ?? new Set(memberIds), [selected, memberIds])
  const amountText = useWatch({ control: form.control, name: 'amount' })
  const total = parseZecToZat(amountText || '0')
  const totalZat = total !== null && total > 0n ? total : null
  const preview = useMemo(
    () => buildShares(mode, totalZat, { memberIds, selected: selectedSet, values, rate }),
    [mode, totalZat, memberIds, selectedSet, values, rate],
  )
  const shareOf = useMemo(() => new Map(preview.shares.map((s) => [s.memberId, s.shareZat])), [preview.shares])
  const remaining = remainingText(mode, preview.remaining, rate)

  const mutation = useMutation({
    mutationFn: (input: z.output<typeof formSchema>) => {
      const body = { title: input.title.trim(), total_zat: totalZat!.toString(), paid_by_member_id: input.payerId }
      return createSplit(
        fundId,
        mode === 'equal' || mode === 'selected'
          ? { ...body, member_ids: preview.shares.map((s) => s.memberId) }
          : { ...body, shares: preview.shares.map((s) => ({ member_id: s.memberId, share_zat: s.shareZat.toString() })) },
        freshIdempotencyKey(),
      )
    },
    onSuccess: async () => {
      form.reset({ title: '', amount: '', payerId: me?.id ?? '' })
      setAmounts({})
      setPercentages({})
      setDone(true)
      await Promise.all([
        queryClient.invalidateQueries({ queryKey: ['splits', fundId] }),
        queryClient.invalidateQueries({ queryKey: ['debts', fundId] }),
      ])
    },
  })

  const errors = form.formState.errors
  const modeHint = MODES.find((m) => m.id === mode)?.hint

  return (
    <form
      onSubmit={form.handleSubmit((input) => {
        if (preview.problem === null) mutation.mutate(input)
      })}
      onChange={() => {
        if (done) setDone(false)
      }}
      className="card min-w-0 !p-[24px_28px_28px]"
      aria-labelledby="split-form-title"
      noValidate
    >
      <h2 id="split-form-title" className="text-xl font-extrabold">{translate("Разделить расход")}</h2>
      <p className="mut mt-1.5 text-[14px]">{translate("Деньги фонда не двигаются: это учёт долгов между участниками.")}</p>

      <div className="mt-5 grid gap-4 sm:grid-cols-[1fr_190px]">
        <div>
          <label className="l" htmlFor="split-title">{translate("Название")}</label>
          <input id="split-title" className="f" placeholder={translate("Ужин в кафе")} autoComplete="off" {...form.register('title')} />
          {errors.title && <p className="shake mt-1 text-xs text-destructive">{errors.title.message}</p>}
        </div>
        <div>
          <label className="l" htmlFor="split-amount">{translate("Сумма")}</label>
          <FormMoneyInput id="split-amount" control={form.control} name="amount" className="tabular font-bold" placeholder="0,00" autoComplete="off" />
          {errors.amount && <p className="shake mt-1 text-xs text-destructive">{errors.amount.message}</p>}
        </div>
      </div>

      <div className="mt-4">
        <label className="l" htmlFor="split-payer">{translate("Кто заплатил")}</label>
        <select id="split-payer" className="f appearance-none" {...form.register('payerId')}>
          {members.map((m) => (
            <option key={m.id} value={m.id}>
              {m.name}
              {m.id === me?.id ? translate(" (вы)") : ''}
            </option>
          ))}
        </select>
        {errors.payerId && <p className="shake mt-1 text-xs text-destructive">{errors.payerId.message}</p>}
      </div>

      <div className="mt-5">
        <span className="l" id="split-mode-label">{translate("Как разделить")}</span>
        <div role="radiogroup" aria-labelledby="split-mode-label" className="grid grid-cols-2 gap-1.5 rounded-[16px] bg-[#F1F5F2] p-1.5 sm:grid-cols-4">
          {MODES.map((m) => (
            <button
              key={m.id}
              type="button"
              role="radio"
              aria-checked={mode === m.id}
              onClick={() => setMode(m.id)}
              className={cn(
                'min-h-[40px] rounded-[12px] px-2 text-[13px] font-bold transition-[background-color,color,box-shadow] duration-200 focus-visible:outline-2 focus-visible:outline-[#13804A]',
                mode === m.id ? 'bg-white text-[#13683A] shadow-sm' : 'text-[#3A4A41] hover:bg-white/60',
              )}
            >
              {m.label}
            </button>
          ))}
        </div>
        <p className="mut mt-2 text-[13px] leading-[1.5]">{modeHint}</p>
      </div>

      <ul className="mt-3 list-none p-0" aria-label={translate("Доли участников")}>
        {members.map((m) => {
          const share = shareOf.get(m.id)
          const isInvalid = preview.invalid.has(m.id)
          return (
            <li key={m.id} className="row sep flex-wrap gap-3 py-2.5">
              {mode === 'selected' && (
                <input
                  type="checkbox"
                  id={`split-pick-${m.id}`}
                  className="check"
                  checked={selectedSet.has(m.id)}
                  onChange={(e) => {
                    const next = new Set(selectedSet)
                    if (e.target.checked) next.add(m.id)
                    else next.delete(m.id)
                    setSelected(next)
                  }}
                />
              )}
              <Avatar name={m.name} size="sm" />
              <label htmlFor={mode === 'selected' ? `split-pick-${m.id}` : `split-val-${m.id}`} className="min-w-0 flex-[1_1_120px] truncate text-[15px] font-bold">
                {m.name}
                {m.id === me?.id && <span className="mut font-medium">{translate(" (вы)")}</span>}
              </label>
              {mode === 'exact' && (
                <MoneyInput
                  id={`split-val-${m.id}`}
                  className={cn('!h-10 !w-[120px] text-right', isInvalid && '!border-destructive')}
                  placeholder="0"
                  aria-label={translate("Сумма: {0}", m.name)}
                  aria-invalid={isInvalid}
                  value={values[m.id] ?? ''}
                  showConversion={false}
                  onChange={(value) => setAmounts((prev) => ({ ...prev, [m.id]: value }))}
                />
              )}
              {mode === 'percent' && (
                <div className="flex items-center gap-1.5">
                  <input
                    id={`split-val-${m.id}`}
                    className={cn('f tabular !h-10 !w-[110px] text-right', isInvalid && '!border-destructive')}
                    inputMode="decimal"
                    placeholder="0"
                    aria-label={translate("Процент: {0}", m.name)}
                    aria-invalid={isInvalid}
                    value={values[m.id] ?? ''}
                    onChange={(e) => setPercentages((prev) => ({ ...prev, [m.id]: e.target.value }))}
                  />
                  <span className="mut text-[13px]">%</span>
                </div>
              )}
              <span className="w-[130px] text-right text-[14px] font-bold" data-testid={`split-share-${m.id}`}>
                {share !== undefined && share > 0n ? <Amount zat={share} className="text-[14px] font-bold" /> : <span className="mut font-medium">—</span>}
              </span>
            </li>
          )
        })}
      </ul>

      <div className="sep row mt-1 flex-wrap justify-between gap-2 pt-3 text-[14px]" aria-live="polite">
        <span className="mut">{translate("Итого по долям")}</span>
        <b className="tabular">
          <Amount fiat="inline" zat={sumShares(preview.shares)} className="text-[14px]" />{translate(" из ")}{totalZat === null ? '—' : <Amount fiat="inline" zat={totalZat} className="text-[14px]" />}
        </b>
      </div>
      {remaining && (
        <p
          data-testid="split-remaining"
          className={cn('mt-2 rounded-xl px-3 py-2 text-[13px] font-bold', preview.remaining === 0n ? 'bg-[#DDF3E4] text-[#13683A]' : 'bg-[#FDE6D2] text-[#B54708]')}
        >
          {remaining}
        </p>
      )}

      {mutation.isError && (
        <Alert variant="destructive" className="mt-4">
          {errorText(mutation.error)}
        </Alert>
      )}
      {done && (
        <p role="status" className="mt-4 rounded-xl bg-[#DDF3E4] px-3 py-2 text-[14px] font-bold text-[#13683A]">{translate("Расход разделён, долги пересчитаны")}</p>
      )}
      {preview.problem && form.formState.submitCount > 0 && (
        <p role="alert" className="shake mt-3 text-[13px] font-bold text-destructive">
          {preview.problem}
        </p>
      )}
      <button type="submit" disabled={mutation.isPending} className="btn btn-bg mt-5 w-full !min-h-[52px] !text-base">
        {mutation.isPending && <Spinner className="text-white" />}{translate("Записать расход")}</button>
    </form>
  )
}

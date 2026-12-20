import { translate } from '../../i18n/translate'
import { useInfiniteQuery, useQuery } from '@tanstack/react-query'
import { zodResolver } from '@hookform/resolvers/zod'
import { useForm } from 'react-hook-form'
import type { components } from '../../api/types.gen'
import { createLoanProposal, createLoanWriteoffProposal, createPotTransferProposal, createReimbursementProposal, createSpendProposal } from '../../api/mutations'
import { balanceOptions, flattenPages, loansInfiniteOptions, membersOptions, potsInfiniteOptions } from '../../api/queries'
import { DEFAULT_MAX_FEE_ZAT, DEFAULT_VOTING_HOURS, zatToZecInput } from '../../lib/money-forms'
import { parseZecToZat } from '../../lib/money'
import { formatMoneyPrimary } from '../../lib/fiat'
import { useKztRate } from '../../lib/use-kzt-rate'
import {
  buildLoanInput,
  buildPotTransferInput,
  buildReimbursementInput,
  buildSpendInput,
  buildWriteoffInput,
  loanFormSchema,
  potTransferFormSchema,
  reimbursementFormSchema,
  spendFormSchema,
  writeoffFormSchema,
  type LoanFormValues,
  type PotTransferFormValues,
  type ReimbursementFormValues,
  type SpendFormValues,
  type WriteoffFormValues,
} from '../../lib/proposal-forms'
import { POT_DIRECTION_META, type PotDirection } from '../../lib/statuses'
import { cn } from '../../lib/utils'
import { Amount } from '../money/Amount'
import { FormMoneyInput, MoneyInput } from '../money/MoneyInput'
import { RecipientField } from './RecipientField'
import { ListSkeleton, Note } from '../ui/states'
import { DurationSelect, Field, FormFrame, ServerError, SubmitButton, SummaryRow, ThresholdCard } from './form-parts'
import { serverFieldError, useCreateProposal } from './form-helpers'

/** Сумма в строке итога наследует её размер. */
function Zat({ zat }: { zat: bigint | string }) {
  return <Amount zat={zat} fractional className="block !text-[1em]" />
}

const DEFAULT_FEE_INPUT = zatToZecInput(DEFAULT_MAX_FEE_ZAT)

function useActivePots(fundId: string) {
  const query = useInfiniteQuery(potsInfiniteOptions(fundId))
  return { pots: flattenPages(query.data).filter((p) => p.status === 'active'), ready: !query.isPending }
}

type ActiveLoan = components['schemas']['Loan']
type ActivePot = ReturnType<typeof useActivePots>['pots'][number]

/** Предзаполненный select работает, только если варианты уже загружены к первому рендеру формы. */
function Preloaded({ ready, children }: { ready: boolean; children: React.ReactNode }) {
  return ready ? <>{children}</> : <ListSkeleton rows={1} className="h-64" />
}

// ——— Расход ———

export function SpendForm(props: { fundId: string; initialPotId?: string }) {
  const { pots, ready } = useActivePots(props.fundId)
  return (
    <Preloaded ready={ready}>
      <SpendFormBody {...props} pots={pots} />
    </Preloaded>
  )
}

function SpendFormBody({ fundId, initialPotId, pots }: { fundId: string; initialPotId?: string; pots: ActivePot[] }) {
  const rate = useKztRate()
  const balance = useQuery(balanceOptions(fundId)).data
  const form = useForm<SpendFormValues>({
    resolver: zodResolver(spendFormSchema),
    defaultValues: { recipient: '', amount: '', maxFee: DEFAULT_FEE_INPUT, sourcePotId: initialPotId ?? '', purpose: '', hours: String(DEFAULT_VOTING_HOURS) },
  })
  const [amount, maxFee, sourcePotId, recipient] = form.watch(['amount', 'maxFee', 'sourcePotId', 'recipient'])
  const pickRecipient = (address: string) => form.setValue('recipient', address, { shouldValidate: true, shouldDirty: true })
  const mutation = useCreateProposal(fundId, (key) => createSpendProposal(fundId, buildSpendInput(form.getValues()), key))

  const sourcePot = pots.find((p) => p.id === sourcePotId)
  const available = sourcePot ? BigInt(sourcePot.balance_zat) : balance ? BigInt(balance.available_zat) : 0n
  const amountZat = parseZecToZat(amount || '0') ?? 0n
  const feeZat = parseZecToZat(maxFee || '0') ?? 0n
  const reserved = amountZat + feeZat
  const errors = form.formState.errors

  return (
    <FormFrame
      title={translate("Новая заявка на расход")}
      intro={translate("Перевод на внешний адрес Zcash. Деньги уйдут только после голосования и подписи порогом участников.")}
      onSubmit={() => {
        mutation.reset()
        void form.handleSubmit(() => mutation.mutate())()
      }}
      aside={
        <>
          <div className="card">
            <h2 className="text-[18px] font-extrabold">{translate("Итог")}</h2>
            <SummaryRow label={sourcePot ? translate("В копилке «{0}»", sourcePot.name) : translate("Доступно")}><Zat zat={available} /></SummaryRow>
            <SummaryRow label={translate("Сумма")}><Zat zat={amountZat} /></SummaryRow>
            <SummaryRow label={translate("Комиссия (максимум)")}><Zat zat={feeZat} /></SummaryRow>
            <SummaryRow label={translate("Будет зарезервировано")} strong>
              <Zat zat={reserved} />
            </SummaryRow>
          </div>
          {reserved > available && (
            <Note tone="warn">{translate("Сейчас ")}{sourcePot ? translate("в копилке") : translate("в фонде")}{translate(" не хватает средств. Заявку можно создать: после голосования она получит статус «Недостаточно средств» и дождётся пополнения.")}</Note>
          )}
          <ThresholdCard fundId={fundId}>{translate("Сумма заморозится до решения. Если заявку отклонят или срок истечёт, деньги вернутся на доступный баланс.")}</ThresholdCard>
        </>
      }
    >
      <RecipientField fundId={fundId} value={recipient} registration={form.register('recipient')} onPick={pickRecipient} error={errors.recipient?.message ?? serverFieldError(mutation.error, 'invalid_recipient')} />
      <Field
        id="amount"
        label={translate("Сумма")}
        error={errors.amount?.message}
        action={
          <button type="button" className="lnk !text-[13px]" onClick={() => form.setValue('amount', zatToZecInput(available > feeZat ? available - feeZat : 0n), { shouldValidate: true })}>{translate("Весь баланс")}</button>
        }
      >
        <FormMoneyInput id="amount" control={form.control} name="amount" className="!h-14 !text-[22px] font-extrabold" placeholder="0,00" />
      </Field>
      <Field id="maxFee" label={translate("Лимит комиссии")} error={errors.maxFee?.message} hint={translate("Заявка зарезервирует сумму плюс этот лимит; неиспользованное вернётся.")}>
        <FormMoneyInput id="maxFee" control={form.control} name="maxFee" />
      </Field>
      {pots.length > 0 && (
        <Field id="sourcePotId" label={translate("Списать из копилки")} hint={translate("Без выбора деньги берутся из свободного остатка фонда.")}>
          <select id="sourcePotId" className="f appearance-none" {...form.register('sourcePotId')}>
            <option value="">{translate("Из свободного остатка")}</option>
            {pots.map((p) => (
              <option key={p.id} value={p.id}>
                {p.name} · {formatMoneyPrimary(p.balance_zat, rate)}
              </option>
            ))}
          </select>
        </Field>
      )}
      <Field id="purpose" label={translate("Комментарий")} error={errors.purpose?.message}>
        <input id="purpose" className="f" placeholder={translate("Проживание (гостевой дом)")} {...form.register('purpose')} />
      </Field>
      <DurationSelect registration={form.register('hours')} />
      <ServerError error={mutation.error} fieldCodes={['invalid_recipient']} />
      <SubmitButton pending={mutation.isPending} success={mutation.isSuccess}>{translate("Создать заявку")}</SubmitButton>
    </FormFrame>
  )
}

// ——— Перенос в копилку и из неё ———

type PotTransferProps = { fundId: string; fixedPotId?: string; initialPotId?: string; initialDirection?: PotDirection }

export function PotTransferForm(props: PotTransferProps) {
  const { pots, ready } = useActivePots(props.fundId)
  return (
    <Preloaded ready={ready}>
      <PotTransferFormBody {...props} pots={pots} />
    </Preloaded>
  )
}

function PotTransferFormBody({ fundId, fixedPotId, initialPotId, initialDirection, pots }: PotTransferProps & { pots: ActivePot[] }) {
  const rate = useKztRate()
  const balance = useQuery(balanceOptions(fundId)).data
  const form = useForm<PotTransferFormValues>({
    resolver: zodResolver(potTransferFormSchema),
    defaultValues: { potId: fixedPotId ?? initialPotId ?? '', direction: initialDirection ?? 'to_pot', amount: '', purpose: '', hours: String(DEFAULT_VOTING_HOURS) },
  })
  const [potId, direction, amount] = form.watch(['potId', 'direction', 'amount'])
  const mutation = useCreateProposal(fundId, (key) => createPotTransferProposal(fundId, buildPotTransferInput(form.getValues()), key))

  const pot = pots.find((p) => p.id === potId)
  const fundAvailable = balance ? BigInt(balance.available_zat) : 0n
  const potBalance = pot ? BigInt(pot.balance_zat) : 0n
  const max = direction === 'to_pot' ? fundAvailable : potBalance
  const errors = form.formState.errors
  const amountZat = parseZecToZat(amount || '0') ?? 0n

  return (
    <FormFrame
      title={translate("Перенос денег")}
      intro={translate("Внутренний перевод между свободным остатком фонда и копилкой. Сетевой транзакции нет: после набора голосов деньги переносятся сразу.")}
      onSubmit={() => {
        mutation.reset()
        void form.handleSubmit(() => mutation.mutate())()
      }}
      aside={
        <>
          <div className="card">
            <h2 className="text-[18px] font-extrabold">{translate("Итог")}</h2>
            <SummaryRow label={translate("Свободно в фонде")}><Zat zat={fundAvailable} /></SummaryRow>
            <SummaryRow label={pot ? translate("В копилке «{0}»", pot.name) : translate("В копилке")}><Zat zat={potBalance} /></SummaryRow>
            <SummaryRow label={translate("Переносится")} strong>
              <Zat zat={amountZat} />
            </SummaryRow>
          </div>
          {amountZat > max && (
            <Note tone="warn">
              {direction === 'to_pot' ? translate("Свободного остатка фонда меньше этой суммы.") : translate("В копилке меньше этой суммы.")}{translate(" Заявку можно создать, но она будет ждать средств.")}</Note>
          )}
          <ThresholdCard fundId={fundId}>{translate("Перенос выполняется после набора порога голосов. Подпись ключом не нужна: деньги не покидают фонд.")}</ThresholdCard>
        </>
      }
    >
      {fixedPotId === undefined && (
        <Field id="potId" label={translate("Копилка")} error={errors.potId?.message}>
          <select id="potId" className="f appearance-none" {...form.register('potId')}>
            <option value="">{translate("Выберите копилку")}</option>
            {pots.map((p) => (
              <option key={p.id} value={p.id}>
                {p.name} · {formatMoneyPrimary(p.balance_zat, rate)}
              </option>
            ))}
          </select>
        </Field>
      )}
      <Field id="direction" label={translate("Направление")}>
        <div role="radiogroup" aria-label={translate("Направление переноса")} className="grid grid-cols-2 gap-2">
          {(['to_pot', 'from_pot'] as const).map((d) => (
            <button
              key={d}
              type="button"
              role="radio"
              aria-checked={direction === d}
              onClick={() => form.setValue('direction', d)}
              className={cn('btn !min-h-[48px]', direction === d ? 'btn-bg' : 'btn-bo')}
            >
              {POT_DIRECTION_META[d].label}
            </button>
          ))}
        </div>
      </Field>
      <Field
        id="amount"
        label={translate("Сумма")}
        error={errors.amount?.message}
        action={
          <button type="button" className="lnk !text-[13px]" onClick={() => form.setValue('amount', zatToZecInput(max), { shouldValidate: true })}>{translate("Максимум")}</button>
        }
      >
        <FormMoneyInput id="amount" control={form.control} name="amount" className="!h-14 !text-[22px] font-extrabold" placeholder="0,00" />
      </Field>
      <Field id="purpose" label={translate("Комментарий")} error={errors.purpose?.message}>
        <input id="purpose" className="f" placeholder={translate("Откладываем на билеты")} {...form.register('purpose')} />
      </Field>
      <DurationSelect registration={form.register('hours')} />
      <ServerError error={mutation.error} />
      <SubmitButton pending={mutation.isPending} success={mutation.isSuccess}>{translate("Создать заявку на перенос")}</SubmitButton>
    </FormFrame>
  )
}

// ——— Заём ———

export function LoanForm({ fundId }: { fundId: string }) {
  const balance = useQuery(balanceOptions(fundId)).data
  const members = useQuery(membersOptions(fundId)).data?.items ?? []
  const form = useForm<LoanFormValues>({
    resolver: zodResolver(loanFormSchema),
    defaultValues: { borrowerMemberId: '', recipient: '', amount: '', maxFee: DEFAULT_FEE_INPUT, dueDate: '', purpose: '', hours: String(DEFAULT_VOTING_HOURS) },
  })
  const [amount, maxFee, recipient] = form.watch(['amount', 'maxFee', 'recipient'])
  const pickRecipient = (address: string) => form.setValue('recipient', address, { shouldValidate: true, shouldDirty: true })
  const mutation = useCreateProposal(fundId, (key) => createLoanProposal(fundId, buildLoanInput(form.getValues()), key))
  const available = balance ? BigInt(balance.available_zat) : 0n
  const amountZat = parseZecToZat(amount || '0') ?? 0n
  const feeZat = parseZecToZat(maxFee || '0') ?? 0n
  const errors = form.formState.errors

  return (
    <FormFrame
      title={translate("Новая заявка на заём")}
      intro={translate("Фонд переводит деньги участнику. После подтверждения сетью создаётся заём: долг заёмщика учитывается в фонде, пока он не вернёт деньги.")}
      onSubmit={() => {
        mutation.reset()
        void form.handleSubmit(() => mutation.mutate())()
      }}
      aside={
        <>
          <div className="card">
            <h2 className="text-[18px] font-extrabold">{translate("Итог")}</h2>
            <SummaryRow label={translate("Доступно")}><Zat zat={available} /></SummaryRow>
            <SummaryRow label={translate("Сумма займа")}><Zat zat={amountZat} /></SummaryRow>
            <SummaryRow label={translate("Комиссия (максимум)")}><Zat zat={feeZat} /></SummaryRow>
            <SummaryRow label={translate("Будет зарезервировано")} strong>
              <Zat zat={amountZat + feeZat} />
            </SummaryRow>
          </div>
          <ThresholdCard fundId={fundId}>{translate("Нужен порог голосов и подпись. Возврат заёмщик делает обычным пополнением на свой адрес фонда, а владелец, админ или он сам засчитывает пополнение в погашение на странице займа. Другие участники могут дать гарантию.")}</ThresholdCard>
        </>
      }
    >
      <Field id="borrowerMemberId" label={translate("Заёмщик")} error={errors.borrowerMemberId?.message}>
        <select id="borrowerMemberId" className="f appearance-none" {...form.register('borrowerMemberId')}>
          <option value="">{translate("Выберите участника")}</option>
          {members.map((m) => (
            <option key={m.id} value={m.id}>
              {m.name}
            </option>
          ))}
        </select>
      </Field>
      <RecipientField fundId={fundId} value={recipient} registration={form.register('recipient')} onPick={pickRecipient} error={errors.recipient?.message ?? serverFieldError(mutation.error, 'invalid_recipient')} />
      <Field id="amount" label={translate("Сумма")} error={errors.amount?.message}>
        <FormMoneyInput id="amount" control={form.control} name="amount" className="!h-14 !text-[22px] font-extrabold" placeholder="0,00" />
      </Field>
      <Field id="maxFee" label={translate("Лимит комиссии")} error={errors.maxFee?.message}>
        <FormMoneyInput id="maxFee" control={form.control} name="maxFee" />
      </Field>
      <Field id="dueDate" label={translate("Вернуть до (необязательно)")} error={errors.dueDate?.message}>
        <input id="dueDate" type="date" className="f" {...form.register('dueDate')} />
      </Field>
      <Field id="purpose" label={translate("Комментарий")} error={errors.purpose?.message}>
        <input id="purpose" className="f" placeholder={translate("До зарплаты")} {...form.register('purpose')} />
      </Field>
      <DurationSelect registration={form.register('hours')} />
      <ServerError error={mutation.error} fieldCodes={['invalid_recipient']} />
      <SubmitButton pending={mutation.isPending} success={mutation.isSuccess}>{translate("Создать заявку на заём")}</SubmitButton>
    </FormFrame>
  )
}

// ——— Возмещение ———

export function ReimbursementForm({ fundId }: { fundId: string }) {
  const balance = useQuery(balanceOptions(fundId)).data
  const form = useForm<ReimbursementFormValues>({
    resolver: zodResolver(reimbursementFormSchema),
    defaultValues: { recipient: '', amount: '', maxFee: DEFAULT_FEE_INPUT, purpose: '', hours: String(DEFAULT_VOTING_HOURS) },
  })
  const [amount, maxFee, recipient] = form.watch(['amount', 'maxFee', 'recipient'])
  const pickRecipient = (address: string) => form.setValue('recipient', address, { shouldValidate: true, shouldDirty: true })
  const mutation = useCreateProposal(fundId, (key) => createReimbursementProposal(fundId, buildReimbursementInput(form.getValues()), key))
  const available = balance ? BigInt(balance.available_zat) : 0n
  const amountZat = parseZecToZat(amount || '0') ?? 0n
  const feeZat = parseZecToZat(maxFee || '0') ?? 0n
  const errors = form.formState.errors

  return (
    <FormFrame
      title={translate("Возмещение")}
      intro={translate("Вы заплатили за общее из своих денег и просите фонд вернуть их. Получатель только вы, как автор заявки.")}
      onSubmit={() => {
        mutation.reset()
        void form.handleSubmit(() => mutation.mutate())()
      }}
      aside={
        <>
          <div className="card">
            <h2 className="text-[18px] font-extrabold">{translate("Итог")}</h2>
            <SummaryRow label={translate("Доступно")}><Zat zat={available} /></SummaryRow>
            <SummaryRow label={translate("К возмещению")}><Zat zat={amountZat} /></SummaryRow>
            <SummaryRow label={translate("Комиссия (максимум)")}><Zat zat={feeZat} /></SummaryRow>
            <SummaryRow label={translate("Будет зарезервировано")} strong>
              <Zat zat={amountZat + feeZat} />
            </SummaryRow>
          </div>
          <ThresholdCard fundId={fundId}>{translate("Участники голосуют за возмещение, затем подписывают перевод на ваш адрес. В комментарии опишите, что именно вы оплатили.")}</ThresholdCard>
        </>
      }
    >
      <Field id="purpose" label={translate("Что вы оплатили")} error={errors.purpose?.message}>
        <input id="purpose" className="f" placeholder={translate("Продукты для поездки")} {...form.register('purpose')} />
      </Field>
      <Field id="amount" label={translate("Сумма")} error={errors.amount?.message}>
        <FormMoneyInput id="amount" control={form.control} name="amount" className="!h-14 !text-[22px] font-extrabold" placeholder="0,00" />
      </Field>
      <RecipientField fundId={fundId} label={translate("Ваш адрес Zcash testnet")} value={recipient} registration={form.register('recipient')} onPick={pickRecipient} error={errors.recipient?.message ?? serverFieldError(mutation.error, 'invalid_recipient')} />
      <Field id="maxFee" label={translate("Лимит комиссии")} error={errors.maxFee?.message}>
        <FormMoneyInput id="maxFee" control={form.control} name="maxFee" />
      </Field>
      <DurationSelect registration={form.register('hours')} />
      <ServerError error={mutation.error} fieldCodes={['invalid_recipient']} />
      <SubmitButton pending={mutation.isPending} success={mutation.isSuccess}>{translate("Создать заявку на возмещение")}</SubmitButton>
    </FormFrame>
  )
}

// ——— Списание долга ———

export function WriteoffForm(props: { fundId: string; initialLoanId?: string }) {
  const loansQuery = useInfiniteQuery(loansInfiniteOptions(props.fundId))
  const activeLoans = flattenPages(loansQuery.data).filter((l) => l.status === 'active')
  return (
    <Preloaded ready={!loansQuery.isPending}>
      <WriteoffFormBody {...props} activeLoans={activeLoans} />
    </Preloaded>
  )
}

function WriteoffFormBody({ fundId, initialLoanId, activeLoans }: { fundId: string; initialLoanId?: string; activeLoans: ActiveLoan[] }) {
  const rate = useKztRate()
  const members = useQuery(membersOptions(fundId)).data?.items ?? []
  const form = useForm<WriteoffFormValues>({
    resolver: zodResolver(writeoffFormSchema),
    defaultValues: { loanId: initialLoanId ?? '', purpose: '', hours: String(DEFAULT_VOTING_HOURS) },
  })
  const loanId = form.watch('loanId')
  const loan = activeLoans.find((l) => l.id === loanId)
  const mutation = useCreateProposal(fundId, (key) => {
    if (!loan) throw new Error(translate("Заём не выбран"))
    return createLoanWriteoffProposal(fundId, buildWriteoffInput(form.getValues(), loan.outstanding_zat), key)
  })
  const nameOf = (id: string) => members.find((m) => m.id === id)?.name ?? translate("Участник")
  const errors = form.formState.errors

  return (
    <FormFrame
      title={translate("Списание долга")}
      intro={translate("Фонд прощает остаток долга по займу. Сумма равна остатку и не редактируется.")}
      onSubmit={() => {
        mutation.reset()
        void form.handleSubmit(() => mutation.mutate())()
      }}
      aside={
        <>
          <div className="card">
            <h2 className="text-[18px] font-extrabold">{translate("Что будет")}</h2>
            <SummaryRow label={translate("Остаток долга")}>{loan ? <Zat zat={loan.outstanding_zat} /> : '—'}</SummaryRow>
            <SummaryRow label={translate("Заёмщик")}>{loan ? nameOf(loan.borrower_member_id) : '—'}</SummaryRow>
          </div>
          <ThresholdCard fundId={fundId}>{translate("Подпись ключом не нужна: после набора порога голосов остаток списывается сразу. Если по займу есть гарантии, они покрывают потерю в порядке выдачи.")}</ThresholdCard>
        </>
      }
    >
      <Field id="loanId" label={translate("Заём")} error={errors.loanId?.message}>
        <select id="loanId" className="f appearance-none" {...form.register('loanId')}>
          <option value="">{translate("Выберите заём")}</option>
          {activeLoans.map((l) => (
            <option key={l.id} value={l.id}>
              {nameOf(l.borrower_member_id)}{translate(" · остаток ")}{formatMoneyPrimary(l.outstanding_zat, rate)}
            </option>
          ))}
        </select>
      </Field>
      {activeLoans.length === 0 && <p className="mut mt-2 text-[13px]">{translate("Действующих займов нет: списывать нечего.")}</p>}
      <Field id="amount" label={translate("Сумма списания")} hint={translate("Равна остатку долга по займу.")}>
        <MoneyInput id="amount" readOnly value={loan ? zatToZecInput(loan.outstanding_zat) : ''} placeholder={translate("Выберите заём")} />
      </Field>
      <Field id="purpose" label={translate("Причина")} error={errors.purpose?.message}>
        <input id="purpose" className="f" placeholder={translate("Заёмщик не сможет вернуть")} {...form.register('purpose')} />
      </Field>
      <DurationSelect registration={form.register('hours')} />
      <ServerError error={mutation.error} />
      <SubmitButton pending={mutation.isPending} success={mutation.isSuccess} disabled={!loan}>{translate("Создать заявку на списание")}</SubmitButton>
    </FormFrame>
  )
}

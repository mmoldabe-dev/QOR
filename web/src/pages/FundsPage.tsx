import { dateLocale, translate } from '../i18n/translate'
import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { Plus, Users } from 'lucide-react'
import { balanceOptions, fundsOptions, membersOptions } from '../api/queries'
import type { components } from '../api/types.gen'
import { Alert, Skeleton } from '../components/ui/feedback'
import { errorText } from '../api/errors'
import { Amount } from '../components/money/Amount'
import { sumZat } from '../lib/money'
import { pluralMembers } from '../lib/plural'
import { FundAvatar } from '../components/fund/FundAvatar'
import { cn } from '../lib/utils'

type Fund = components['schemas']['Fund']

/** Экран «Фонды» — карточки фондов по макету: аватар 64px, баланс, участники, статус. */

function FundStatusPill({ status }: { status: Fund['status'] }) {
  const label =
    status === 'active' ? translate("Активен") : status === 'keygen' ? translate("Ожидает ключ") : status === 'closing' ? translate("Закрывается") : translate("Закрыт")
  const cls =
    status === 'active'
      ? 'bg-accent text-[#13683A]'
      : status === 'keygen' || status === 'closing'
        ? 'bg-[#FDEBD0] text-[#8A4B05]'
        : 'bg-[#ECEFEC] text-[#5B6B62]'
  return <span className={cn('pill', cls)}>{label}</span>
}

function FundCardItem({ fund }: { fund: Fund }) {
  const balanceQuery = useQuery({ ...balanceOptions(fund.id), retry: false, enabled: fund.status !== 'keygen' })
  const membersQuery = useQuery(membersOptions(fund.id))
  const total = balanceQuery.data
    ? sumZat([
        balanceQuery.data.available_zat,
        balanceQuery.data.pots_zat,
        balanceQuery.data.outgoing_hold_zat,
        balanceQuery.data.guarantee_hold_zat,
      ])
    : null
  const typeLabel = FUND_TYPE_LABELS[fund.type]
  const membersCount = membersQuery.data?.items.length

  return (
    <Link to="/funds/$fundId" params={{ fundId: fund.id }} className="card block !p-[22px] max-w-[420px] flex-[1_1_300px]">
      <div className="row gap-4">
        <FundAvatar type={fund.type} className="size-16 rounded-[18px]" />
        <div className="min-w-0">
          <h2 className="truncate text-xl font-extrabold">{fund.name}</h2>
          <p className="mut mt-1 text-[14px]">
            {typeLabel}
            {fund.ends_at && translate(" · до {0}", new Date(fund.ends_at).toLocaleDateString(dateLocale, { day: 'numeric', month: 'short' }).replace('.', ''))}
          </p>
        </div>
      </div>
      <div className="sep mb-4 mt-[18px]" />
      <div className="mut text-[13px]">{translate("Баланс")}</div>
      {balanceQuery.isLoading ? (
        <Skeleton className="mt-1 h-8 w-40" />
      ) : balanceQuery.isError || total === null ? (
        <div className="mt-0.5 text-xl font-extrabold tracking-[-0.02em] text-muted-foreground">—</div>
      ) : (
        <Amount zat={total} className="mt-0.5 block text-[28px] font-extrabold tracking-[-0.02em]" />
      )}
      <div className="row mt-4 flex-wrap justify-between gap-2">
        <span className="mut flex items-center gap-1.5 text-[14px]">
          <Users className="size-[18px]" strokeWidth={1.8} />
          {membersCount === undefined ? '…' : membersCount} {pluralMembers(membersCount ?? 0)}
        </span>
        <FundStatusPill status={fund.status} />
      </div>
    </Link>
  )
}

const FUND_TYPE_LABELS = { permanent: translate("Постоянный"), temporary: translate("Временный"), family: translate("Семейный") } as const

/** Экран «Фонды» — разметка по макету. */
export function FundsPage() {
  const fundsQuery = useQuery(fundsOptions)

  return (
    <div>
      <div className="row mb-[26px] flex-wrap justify-between gap-4">
        <div>
          <h1 className="text-[30px] font-extrabold tracking-[-0.02em]">{translate("Фонды")}</h1>
          <p className="mut mt-1.5 text-[15px]">{translate("Все фонды, в которых вы участвуете")}</p>
        </div>
        <Link to="/funds/new" className="btn btn-bg">
          <Plus className="size-5" strokeWidth={2.2} aria-hidden />{translate("Новый фонд")}</Link>
      </div>

      {fundsQuery.isPending && (
        <div className="flex flex-wrap gap-5">
          <Skeleton className="h-52 w-full max-w-[420px] flex-[1_1_300px]" />
          <Skeleton className="h-52 w-full max-w-[420px] flex-[1_1_300px]" />
        </div>
      )}
      {fundsQuery.isError && <Alert variant="destructive">{errorText(fundsQuery.error)}</Alert>}

      {fundsQuery.data?.items.length === 0 && (
        <div className="card p-8 text-center">
          <p className="text-base font-bold">{translate("Фондов пока нет")}</p>
          <p className="mx-auto mt-2 max-w-sm text-sm text-muted-foreground">{translate("Создайте общий фонд и пригласите участников — траты пойдут только по подписи группы.")}</p>
        </div>
      )}

      {fundsQuery.data && fundsQuery.data.items.length > 0 && (
        <div className="flex flex-wrap gap-5">
          {fundsQuery.data.items.map((fund) => (
            <FundCardItem key={fund.id} fund={fund} />
          ))}
          <Link
            to="/funds/new"
            className="grid min-h-[246px] max-w-[420px] flex-[1_1_300px] place-items-center rounded-[20px] border-2 border-dashed border-[#BFD0C5] p-5 text-center text-[17px] font-extrabold text-[#13683A] outline-offset-2 focus-visible:outline-2 focus-visible:outline-ring"
          >
            <span>
              <span className="mx-auto mb-3 grid size-[52px] place-items-center rounded-full bg-accent">
                <Plus className="size-6" strokeWidth={2} aria-hidden />
              </span>{translate("Создать новый фонд")}</span>
          </Link>
        </div>
      )}
    </div>
  )
}

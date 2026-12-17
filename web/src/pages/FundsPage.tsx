import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { Plus, Users } from 'lucide-react'
import { balanceOptions, fundsOptions, membersOptions } from '../api/queries'
import type { components } from '../api/types.gen'
import { Alert, Skeleton } from '../components/ui/feedback'
import { errorText } from '../api/errors'
import { formatZec, sumZat } from '../lib/money'
import { cn } from '../lib/utils'

type Fund = components['schemas']['Fund']

/** Экран «Фонды» — карточки фондов по макету: аватар 64px, баланс, участники, статус. */

function FundStatusPill({ status }: { status: Fund['status'] }) {
  const label =
    status === 'active' ? 'Активен' : status === 'keygen' ? 'Создание ключа' : status === 'closing' ? 'Закрывается' : 'Закрыт'
  const cls =
    status === 'active'
      ? 'bg-accent text-[#13683A]'
      : status === 'keygen' || status === 'closing'
        ? 'pill-soft'
        : 'bg-[#ECEFEC] text-[#5B6B62]'
  return <span className={cn('pill', cls)}>{label}</span>
}

function FundCardItem({ fund }: { fund: Fund }) {
  const balanceQuery = useQuery({ ...balanceOptions(fund.id), retry: false })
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
        <span aria-hidden className="relative size-16 flex-none overflow-hidden rounded-[18px] bg-gradient-to-br from-[#9CC8E6] via-[#DCEBF4] to-white">
          <svg viewBox="0 0 72 72" width="100%" height="100%" className="absolute inset-0">
            <polygon points="0,72 22,30 34,44 48,22 72,60 72,72" fill="#4F7F9A" />
            <polygon points="22,30 15,42 22,38 28,44" fill="#fff" />
            <polygon points="48,22 40,36 48,32 54,38" fill="#fff" />
            <polygon points="0,72 0,58 14,50 30,72" fill="#2E6B4F" />
            <polygon points="30,72 50,56 72,66 72,72" fill="#2E6B4F" />
          </svg>
        </span>
        <div className="min-w-0">
          <h2 className="truncate text-xl font-extrabold">{fund.name}</h2>
          <p className="mut mt-1 text-[14px]">
            {typeLabel}
            {fund.ends_at && ` · до ${new Date(fund.ends_at).toLocaleDateString('ru-RU', { day: 'numeric', month: 'short' })}`}
          </p>
        </div>
      </div>
      <div className="sep my-[18px]" />
      <div className="mut text-[13px]">Баланс</div>
      {balanceQuery.isPending ? (
        <Skeleton className="mt-1 h-8 w-40" />
      ) : balanceQuery.isError || total === null ? (
        <div className="mt-0.5 text-xl font-extrabold tracking-[-0.02em] text-muted-foreground">—</div>
      ) : (
        <div className="mt-0.5 text-[28px] font-extrabold leading-none tracking-[-0.02em]">{formatZec(total, { trimTrailingZeros: true })} ZEC</div>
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

function pluralMembers(count: number): string {
  const mod10 = count % 10
  const mod100 = count % 100
  if (mod10 === 1 && mod100 !== 11) return 'участник'
  if (mod10 >= 2 && mod10 <= 4 && (mod100 < 12 || mod100 > 14)) return 'участника'
  return 'участников'
}

const FUND_TYPE_LABELS = { permanent: 'Постоянный', temporary: 'Временный', family: 'Семейный' } as const

/** Экран «Фонды» — разметка по макету. */
export function FundsPage() {
  const fundsQuery = useQuery(fundsOptions)

  return (
    <div>
      <div className="row mb-[26px] flex-wrap justify-between gap-4">
        <div>
          <h1 className="text-[30px] font-extrabold tracking-[-0.02em]">Фонды</h1>
          <p className="mut mt-1.5 text-[15px]">Все фонды, в которых вы участвуете</p>
        </div>
        <Link to="/funds/new" className="btn btn-bg">
          <Plus className="size-5" strokeWidth={2.2} />
          Новый фонд
        </Link>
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
          <p className="text-base font-bold">Фондов пока нет</p>
          <p className="mx-auto mt-2 max-w-sm text-sm text-muted-foreground">
            Создайте общий фонд и пригласите участников — траты пойдут только по подписи группы.
          </p>
        </div>
      )}

      <div className="flex flex-wrap gap-5">
        {fundsQuery.data?.items.map((fund) => (
          <FundCardItem key={fund.id} fund={fund} />
        ))}
      </div>
    </div>
  )
}

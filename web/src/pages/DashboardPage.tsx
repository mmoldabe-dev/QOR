import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { BedDouble, Check, ChevronRight, CirclePlus, Info, MountainSnow, ShoppingCart, Sparkles, Target, TrainFront } from 'lucide-react'
import type { ComponentType } from 'react'
import { balanceOptions, fundsOptions, membersOptions, proposalsOptions, transactionsOptions, meOptions } from '../api/queries'
import { VoteButtonsInline } from '../components/proposal/VoteButtonsInline'
import { Skeleton } from '../components/ui/feedback'
import { ExitItem, Reveal, Swap } from '../components/ui/motion'
import { Loadable } from '../components/ui/states'
import { BarFill } from '../components/money/ProgressBar'
import { Amount } from '../components/money/Amount'
import { useCountUp, useExitingItems, useFreshKeys } from '../lib/motion/hooks'
import { Avatar } from '../lib/avatars'
import { formatDateShort, formatDayTime } from '../lib/dates'
import { formatRubApprox, formatZec, sumZat } from '../lib/money'
import { FundHeader } from '../components/fund/FundHeader'
import type { components } from '../api/types.gen'
import { primaryFund } from '../lib/primary-fund'
import { cn } from '../lib/utils'

type Fund = components['schemas']['Fund']

/**
 * Главная страница — дашборд фонда, разметка по макету «Главная: Поездка в горы».
 * Гостям открыта: живое демо на тестовых данных, действия требуют входа.
 */

const APPROVAL_ICONS: ComponentType<{ className?: string; strokeWidth?: number }>[] = [BedDouble, MountainSnow, ShoppingCart, TrainFront]

/** Подпись суммы в рублях (демо-курс из макета, в деньгах не участвует). */
function Rub({ zat }: { zat: string }) {
  return <span className="mut mt-0.5 block text-[13px] max-md:text-[11px]">{formatRubApprox(zat)}</span>
}

function DashboardSkeleton() {
  return (
    <div className="space-y-6">
      <Skeleton className="h-[76px] rounded-[22px] md:h-[72px]" />
      <div className="flex flex-wrap items-start gap-6">
        <div className="min-w-0 flex-[1_1_560px] space-y-[22px]">
          <Skeleton className="h-56 rounded-[26px]" />
          <Skeleton className="h-40 rounded-[20px]" />
          <Skeleton className="h-52 rounded-[20px]" />
        </div>
        <div className="flex w-full min-w-[260px] flex-col gap-[18px] max-md:hidden lg:w-[320px] lg:flex-none">
          <Skeleton className="h-36 rounded-[20px]" />
          <Skeleton className="h-20 rounded-[20px]" />
          <Skeleton className="h-36 rounded-[20px]" />
        </div>
      </div>
    </div>
  )
}

export function DashboardPage() {
  const meQuery = useQuery(meOptions)
  const guest = !meQuery.data
  const fundsQuery = useQuery(fundsOptions)

  return (
    <Loadable pending={fundsQuery.isPending} skeleton={<DashboardSkeleton />}>
      {() => <DashboardContent guest={guest} funds={fundsQuery.data?.items} failed={fundsQuery.isError} />}
    </Loadable>
  )
}

function DashboardContent({ guest, funds, failed }: { guest: boolean; funds: Fund[] | undefined; failed: boolean }) {
  if (failed && guest) {
    return <GuestLanding />
  }

  const fund = primaryFund(funds)
  if (!fund) {
    return (
      <div className="card enter mx-auto max-w-xl p-8 text-center">
        <p className="text-lg font-extrabold">Фондов пока нет</p>
        <p className="mx-auto mt-2 max-w-sm text-sm text-muted-foreground">
          Создайте общий фонд, пригласите участников по ссылке — и решайте траты коллективной подписью.
        </p>
        <Link to="/funds/new" className="btn btn-bg mx-auto mt-4">
          Создать фонд
        </Link>
      </div>
    )
  }

  return (
    <div className="space-y-6">
      {guest && (
        <Reveal>
          <GuestBanner />
        </Reveal>
      )}
      <Reveal>
        <FundHeader fundId={fund.id} heading="h1" />
      </Reveal>
      <div className="flex flex-wrap items-start gap-6">
        <div className="stagger min-w-0 flex-[1_1_560px] space-y-[22px]">
          <BalanceCard fundId={fund.id} guest={guest} status={fund.status} canPropose={fund.my_role !== 'restricted'} />
          <ApprovalsCard fundId={fund.id} guest={guest} />
          <RecentCard fundId={fund.id} />
        </div>
        <aside className="stagger flex w-full min-w-[260px] flex-col gap-[18px] max-md:min-w-0 max-md:flex-row max-md:gap-3 lg:w-[320px] lg:flex-none">
          <MembersCardCompact fundId={fund.id} />
          <ZcashCard />
          <GoalCard fundId={fund.id} kind={fund.type} startsAt={fund.created_at} endsAt={fund.ends_at ?? null} />
        </aside>
      </div>
    </div>
  )
}

function GuestBanner() {
  return (
    <div className="row flex-wrap rounded-[20px] border border-[#CFE6D6] bg-[#DDF3E4] px-4 py-3 text-sm">
      <Sparkles className="size-4 text-[#0F6B45]" />
      <span className="text-[#13683A]">Демо на тестовых данных Zcash testnet. Войдите, чтобы создавать фонды и голосовать.</span>
      <Link to="/login" className="btn btn-bg ml-auto min-h-10 px-4 text-sm">
        Войти
      </Link>
    </div>
  )
}

function GuestLanding() {
  return (
    <div className="mx-auto max-w-xl space-y-5 py-10 text-center">
      <p className="text-3xl font-extrabold leading-tight md:text-4xl">Общие деньги группы — под коллективной подписью</p>
      <p className="text-muted-foreground">
        Фонд на Zcash testnet: порог подписей m-из-n, доли ключей только в браузерах участников.
        Ни создатель, ни сервер не потратят деньги в одиночку.
      </p>
      <div className="flex justify-center gap-3">
        <Link to="/login" className="btn btn-bg">
          Войти
        </Link>
        <Link to="/register" className="btn btn-bo">
          Создать аккаунт
        </Link>
      </div>
    </div>
  )
}

function BalanceCard({ fundId, guest, status, canPropose }: { fundId: string; guest: boolean; status: Fund['status']; canPropose: boolean }) {
  const balanceQuery = useQuery({ ...balanceOptions(fundId), enabled: status !== 'keygen' })
  const b = balanceQuery.data
  const active = status === 'active'

  return (
    <section
      className="relative overflow-hidden rounded-[24px] p-5 text-white md:rounded-[26px] md:p-[30px_32px]"
      style={{ background: 'linear-gradient(120deg,#0C4A37,#13634A 60%,#1B7458)' }}
    >
      <svg viewBox="0 0 400 200" preserveAspectRatio="xMaxYMax slice" aria-hidden className="absolute bottom-0 right-0 h-full w-[64%]">
        <polygon points="110,200 250,50 300,105 345,62 400,135 400,200" fill="#2F8A6C" opacity=".55" />
        <polygon points="190,200 320,95 400,165 400,200" fill="#48A184" opacity=".5" />
        <polygon points="250,50 233,84 250,76 264,92 278,78 300,105" fill="#fff" opacity=".4" />
      </svg>
      <div className="relative">
        <div className="row gap-2 text-[16px] font-semibold opacity-90">
          Общий баланс фонда
          <Info className="size-[18px] opacity-80" strokeWidth={1.8} aria-hidden />
        </div>
        {balanceQuery.isLoading ? (
          <Skeleton className="mt-2 h-14 w-72 bg-white/20" />
        ) : balanceQuery.isError || !b ? (
          <p className="mt-2 text-white/85">Кошелёк фонда ещё не создан — пройдите церемонию ключа.</p>
        ) : (
          <BalanceFigures total={sumZat([b.available_zat, b.pots_zat, b.outgoing_hold_zat, b.guarantee_hold_zat])} available={b.available_zat} />
        )}

        <div className="mt-5 flex gap-2 md:mt-[26px] md:flex-wrap md:gap-[14px]">
          {active && (
            <>
              <Link to="/funds/$fundId/deposit" params={{ fundId }} className="btn btn-bs min-h-[52px] min-w-[190px] max-md:flex-1 max-md:min-h-[62px] max-md:min-w-0 max-md:flex-col max-md:gap-0.5 max-md:px-1.5 max-md:text-[14px]">
                <svg width="20" height="20" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2.2" strokeLinecap="round" strokeLinejoin="round" aria-hidden>
                  <path d="M12 5v14M5 12h14" />
                </svg>
                Пополнить
              </Link>
              {guest ? (
                <Link to="/login" search={{ redirect: '/' }} className="btn btn-bw min-h-[52px] min-w-[190px] max-md:flex-1 max-md:min-h-[62px] max-md:min-w-0 max-md:flex-col max-md:gap-0.5 max-md:px-1.5 max-md:text-[14px]">
                  <svg width="20" height="20" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" aria-hidden>
                    <path d="M7 17 17 7M8 7h9v9" />
                  </svg>
                  Отправить
                </Link>
              ) : canPropose ? (
                <Link to="/funds/$fundId/proposals/new" params={{ fundId }} className="btn btn-bw min-h-[52px] min-w-[190px] max-md:flex-1 max-md:min-h-[62px] max-md:min-w-0 max-md:flex-col max-md:gap-0.5 max-md:px-1.5 max-md:text-[14px]">
                  <svg width="20" height="20" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" aria-hidden>
                    <path d="M7 17 17 7M8 7h9v9" />
                  </svg>
                  Отправить
                </Link>
              ) : null}
            </>
          )}
          <Link to="/funds/$fundId" params={{ fundId }} className="btn btn-bw min-h-[52px] min-w-[190px] max-md:flex-1 max-md:min-h-[62px] max-md:min-w-0 max-md:flex-col max-md:gap-0.5 max-md:px-1.5 max-md:text-[14px]">
            <svg width="20" height="20" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round" aria-hidden>
              <circle cx="5" cy="12" r="1" />
              <circle cx="12" cy="12" r="1" />
              <circle cx="19" cy="12" r="1" />
            </svg>
            Ещё
            <ChevronRight className="size-[18px] max-md:hidden" strokeWidth={1.8} aria-hidden />
          </Link>
        </div>

      </div>
    </section>
  )
}

/** Итог и «доступно»: при изменении баланса числа докручиваются, рубли идут за ними. */
function BalanceFigures({ total, available }: { total: bigint; available: string }) {
  const shown = useCountUp(total)
  return (
    <>
      <div className="mt-1.5 text-[38px] font-extrabold tracking-[-0.02em] tabular-nums md:text-[56px] md:tracking-[-0.025em]">
        {formatZec(shown, { trimTrailingZeros: true })} ZEC
      </div>
      <div className="mt-1 text-[15px] font-medium opacity-85 md:text-[17px]">
        {formatRubApprox(shown)}
        <span className="ml-3 opacity-75">
          Доступно <Amount zat={available} withUnit={false} animate className="!text-[1em]" />
        </span>
      </div>
    </>
  )
}

const RECENT_ICONS = [ShoppingCart, TrainFront]

function short(zat: string): string {
  return formatZec(zat, { trimTrailingZeros: true })
}

function ApprovalsCard({ fundId, guest }: { fundId: string; guest: boolean }) {
  const proposalsQuery = useQuery(proposalsOptions(fundId))
  const membersQuery = useQuery(membersOptions(fundId))
  const voting = (proposalsQuery.data?.items ?? []).filter((p) => p.status === 'voting').slice(0, 3)
  const fresh = useFreshKeys(voting.map((p) => p.id), 'head', proposalsQuery.isSuccess)
  const rows = useExitingItems(voting, (p) => p.id)
  const nameOf = (memberId: string) => membersQuery.data?.items.find((m) => m.id === memberId)?.name ?? 'Участник'
  const myUserId = useQuery(meOptions).data?.id
  const canVote = membersQuery.data?.items.some((m) => m.user_id === myUserId && m.is_signer) === true

  return (
    <section className="card !p-[14px_14px_4px] md:!p-[22px_24px_8px]" style={{ background: '#FFF6EF', borderColor: '#F6DFCF' }}>
      <div className="row flex-wrap justify-between">
        <div className="row gap-3 max-md:gap-2">
          <span className="text-[#B54708] max-md:[&>svg]:size-5">
            <svg width="26" height="26" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round" aria-hidden>
              <circle cx="12" cy="12" r="9" />
              <path d="M12 7v5l3 2" />
            </svg>
          </span>
          <h2 className="text-xl font-extrabold max-md:text-[17px]">Расходы на одобрении</h2>
          {voting.length > 0 && (
            <span className="rounded-lg bg-[#FFD9D2] px-[9px] py-0.5 text-[14px] font-extrabold text-[#A5200F]">{voting.length}</span>
          )}
        </div>
        <Link to="/funds/$fundId/proposals" params={{ fundId }} className="lnk max-md:hidden">
          Смотреть все
          <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round" aria-hidden>
            <path d="M5 12h14M13 6l6 6-6 6" />
          </svg>
        </Link>
      </div>
      {voting.length === 0 ? (
        <p className="py-3 text-sm text-muted-foreground">Нет расходов на голосовании. Трата появляется только после заявки.</p>
      ) : (
        rows.map(({ item: p, key, exiting }, index) => {
          const Icon = APPROVAL_ICONS[index % APPROVAL_ICONS.length] as ComponentType<{ className?: string; strokeWidth?: number }>
          return (
            <ExitItem key={key} exiting={exiting} className={cn(fresh.has(p.id) && 'enter flash')}>
              {index > 0 && <div className="sep" />}
              <div className="row flex-wrap py-[14px] max-md:flex-nowrap max-md:gap-3 max-md:py-[11px]">
                <div className="ic max-md:!size-[42px] max-md:!rounded-xl" style={{ background: '#FDE6D2', color: '#B54708' }}>
                  <Icon className="size-6" strokeWidth={1.8} />
                </div>
                <div className="min-w-0 flex-[1_1_180px]">
                  <Link
                    to="/funds/$fundId/proposals/$proposalId"
                    params={{ fundId, proposalId: p.id }}
                    className="block truncate text-base font-bold hover:underline max-md:overflow-visible max-md:whitespace-normal max-md:text-clip max-md:text-sm"
                  >
                    {p.purpose}
                  </Link>
                  <div className="mut mt-[3px] text-[14px] max-md:mt-0.5 max-md:text-xs">
                    {nameOf(p.author_member_id)} · {formatDayTime(p.created_at)}
                  </div>
                </div>
                <div className="flex-none text-right">
                  <div className="text-[17px] font-extrabold text-[#14231C] max-md:text-sm">{'\u2212'}{short(p.amount_zat)} ZEC</div>
                  <Rub zat={p.amount_zat} />
                </div>
                {(guest || (canVote && !p.votes.my_decision)) && <VoteButtonsInline fundId={fundId} proposalId={p.id} version={p.version} guest={guest} />}
              </div>
            </ExitItem>
          )
        })
      )}
    </section>
  )
}

function RecentCard({ fundId }: { fundId: string }) {
  const txQuery = useQuery(transactionsOptions(fundId))
  const proposalsQuery = useQuery(proposalsOptions(fundId))
  const items = txQuery.data?.items.slice(0, 4) ?? []
  const fresh = useFreshKeys(items.map((tx) => tx.txid), 'head', txQuery.isSuccess)
  return (
    <section className="card !p-[14px_14px_4px] md:!p-[22px_24px_8px]">
      <div className="row mb-1.5 flex-wrap justify-between">
        <h2 className="text-xl font-extrabold max-md:text-[17px]">Недавние траты</h2>
        <Link to="/funds/$fundId/history" params={{ fundId }} className="lnk">
          <span className="max-md:hidden">Смотреть всю историю</span>
          <span className="md:hidden">История</span>
          <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round" aria-hidden>
            <path d="M5 12h14M13 6l6 6-6 6" />
          </svg>
        </Link>
      </div>
      {items.length === 0 && <p className="py-3 text-sm text-muted-foreground">Операций пока нет.</p>}
      {items.map((tx, index) => {
        const incoming = tx.direction === 'incoming'
        const proposal = proposalsQuery.data?.items.find((p) => p.txid === tx.txid)
        const Icon = incoming ? CirclePlus : RECENT_ICONS[index % 2] ?? ShoppingCart
        const chip =
          incoming && tx.status !== 'pending'
            ? 'Пополнение'
            : tx.status === 'confirmed'
              ? 'Оплачено'
              : tx.status === 'pending'
                ? 'Ожидает'
                : 'Ошибка'
        const chipClass = tx.status === 'pending' ? 'pill pill-soft' : tx.status === 'failed' ? 'pill pill-warn' : 'pill'
        return (
          <div key={tx.txid} className={cn('row sep flex-wrap py-[14px] max-md:flex-nowrap max-md:gap-3 max-md:py-[11px]', fresh.has(tx.txid) && 'enter flash')}>
            <div className="ic max-md:!size-[42px] max-md:!rounded-xl" style={incoming ? { background: '#DDF3E4', color: '#13683A' } : { background: '#E9F0EE', color: '#3A5A50' }}>
              <Icon className="size-6" strokeWidth={1.8} />
            </div>
            <div className="min-w-0 flex-[1_1_180px]">
              <div className="truncate text-base font-bold max-md:overflow-visible max-md:whitespace-normal max-md:text-clip max-md:text-sm">
                {proposal ? proposal.purpose : incoming ? 'Пополнение фонда' : 'Расход фонда'}
              </div>
              <div className="mut mt-[3px] text-[14px] max-md:mt-0.5 max-md:text-xs">
                {proposal ? formatDayTime(proposal.created_at) : `${formatDayTime(tx.detected_at)}${tx.status === 'pending' ? ` · ${tx.confirmations} подтв.` : ''}`}
              </div>
            </div>
            <div className="flex-none text-right">
              <div className={cn('text-[17px] font-extrabold text-[#14231C] max-md:text-sm', incoming && 'text-[#13804A]')}>
                {incoming ? '+' : '\u2212'}
                {short(tx.amount_zat)} ZEC
              </div>
              <Rub zat={tx.amount_zat} />
            </div>
            <Swap value={chip} className={cn(chipClass, 'min-w-[104px] justify-center max-md:h-[26px] max-md:min-w-0 max-md:px-2 max-md:text-[11px]')}>
              <Check className="size-[14px]" strokeWidth={2.6} aria-hidden />
              {chip === 'Пополнение' ? (
                <>
                  <span className="max-md:hidden">Пополнение</span>
                  <span className="md:hidden">Пополн.</span>
                </>
              ) : (
                chip
              )}
            </Swap>
          </div>
        )
      })}
    </section>
  )
}

function MembersCardCompact({ fundId }: { fundId: string }) {
  const membersQuery = useQuery(membersOptions(fundId))
  const members = membersQuery.data?.items ?? []
  const hidden = Math.max(0, members.length - 3)
  return (
    <section className="card max-md:min-w-0 max-md:flex-1 max-md:!p-[14px]">
      <div className="row justify-between">
        <h2 className="text-xl font-extrabold max-md:text-base">Участники ({members.length})</h2>
        <Link to="/funds/$fundId/members" params={{ fundId }} className="lnk max-md:min-w-10 max-md:justify-end" aria-label="Управлять участниками">
          <span className="max-md:hidden">Управлять</span>
          <ChevronRight className="size-5 md:hidden" strokeWidth={1.8} aria-hidden />
        </Link>
      </div>
      <div className="stagger mt-[18px] flex flex-wrap gap-[10px] max-md:mt-3 max-md:gap-0">
        {members.slice(0, 5).map((m, index) => (
          <Avatar key={m.id} name={m.name} size="lg" className={cn('max-md:-ml-2 max-md:!size-[34px] max-md:!text-[11px] max-md:first:ml-0', index >= 3 && 'max-md:hidden')} />
        ))}
        {hidden > 0 && (
          <span aria-hidden className="-ml-2 hidden size-[34px] place-items-center rounded-full bg-[#EEF2EF] text-[11px] font-bold text-[#3A4A41] max-md:grid">
            +{hidden}
          </span>
        )}
        <Link
          to="/funds/$fundId/members"
          params={{ fundId }}
          aria-label="Пригласить участника"
          className="grid size-12 place-items-center rounded-full bg-[#EEF2EF] text-[#3A4A41] outline-offset-2 focus-visible:outline-2 focus-visible:outline-ring max-md:hidden"
        >
          <svg width="22" height="22" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round" aria-hidden>
            <path d="M12 5v14M5 12h14" />
          </svg>
        </Link>
      </div>
    </section>
  )
}

function ZcashCard() {
  return (
    <section className="card row max-md:hidden">
      <div
        aria-hidden
        className="grid size-12 shrink-0 place-items-center rounded-full border-[3px] border-[#F4B728] bg-[#14231C] text-[21px] font-extrabold text-[#F4B728]"
      >
        Z
      </div>
      <div className="min-w-0 flex-1">
        <div className="flex items-center gap-1.5 text-base font-extrabold">
          Работает на Zcash
          <Info className="size-4 flex-none text-[#5B6B62]" strokeWidth={1.8} aria-hidden />
        </div>
        <p className="mut mt-0.5 text-[14px]">Приватные и безопасные платежи</p>
      </div>
      <span aria-hidden className="grid size-10 shrink-0 place-items-center rounded-full bg-[#D7F0DE] text-[#13683A]">
        <Check className="size-5" strokeWidth={2.6} />
      </span>
    </section>
  )
}

function GoalCard({
  fundId,
  kind,
  startsAt,
  endsAt,
}: {
  fundId: string
  kind: 'permanent' | 'temporary' | 'family'
  startsAt: string
  endsAt: string | null
}) {
  const membersQuery = useQuery(membersOptions(fundId))
  const signers = membersQuery.data?.items.filter((m) => m.is_signer).length ?? 0
  const fund = useQuery(fundsOptions).data?.items.find((f) => f.id === fundId)

  if (kind !== 'temporary' || !endsAt) {
    return (
      <section className="card max-md:min-w-0 max-md:flex-1 max-md:!p-[14px]">
        <div className="row items-start gap-3">
          <span className="text-[#5B6B62]">
            <Target className="size-[30px]" strokeWidth={1.8} aria-hidden />
          </span>
          <div>
            <h2 className="text-xl font-extrabold max-md:text-base">Правила фонда</h2>
            <p className="mut mt-1 text-[14px]">Каждая трата — по подписи группы</p>
          </div>
        </div>
        <p className="mt-3 text-sm text-muted-foreground">
          Порог подписи: <b className="text-[#14231C]">{fund?.threshold ?? 2}</b>
          {signers > 0 && <> из {signers} подписантов</>}. Доля ключа каждого участника — только в его браузере.
        </p>
      </section>
    )
  }

  const start = new Date(startsAt).getTime()
  const end = new Date(endsAt).getTime()
  const now = NOW_AT_LOAD
  const progress = Math.min(100, Math.max(4, Math.round(((now - start) / (end - start)) * 100)))
  const daysLeft = Math.max(0, Math.ceil((end - now) / 86_400_000))
  const totalDays = Math.max(1, Math.round((end - start) / 86_400_000))
  const daysPassed = Math.min(totalDays, totalDays - daysLeft)

  return (
    <section className="card max-md:min-w-0 max-md:flex-1 max-md:!p-[14px]">
      <div className="row items-start gap-3">
        <span className="text-[#5B6B62]">
          <Target className="size-[30px]" strokeWidth={1.8} aria-hidden />
        </span>
        <div>
          <h2 className="text-xl font-extrabold max-md:text-base">Цель фонда</h2>
          <p className="mut mt-1 text-[14px]">
            {fund?.name} · {formatDateShort(startsAt)} – {formatDateShort(endsAt)}
          </p>
        </div>
      </div>
      <div role="img" aria-label={`Прошло ${progress} процентов срока`} className="mt-[18px] h-3 overflow-hidden rounded-full bg-[#E6ECE7]">
        <BarFill percent={progress} />
      </div>
      <div className="row justify-between mt-3 text-[14px]">
        <span>
          <b>{daysPassed}</b> из {totalDays} дней
        </span>
        <b>{progress}%</b>
      </div>
    </section>
  )
}

// Время открытия страницы: прогресс срока статичен, чтобы не звать Date.now в рендере
const NOW_AT_LOAD = Date.now()

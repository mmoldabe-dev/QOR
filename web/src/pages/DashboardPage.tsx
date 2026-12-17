import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { BedDouble, Check, ChevronRight, CirclePlus, Copy, Info, MountainSnow, ShoppingCart, Sparkles, Target, TrainFront } from 'lucide-react'
import { useState, type ComponentType } from 'react'
import QRCode from 'react-qr-code'
import { balanceOptions, depositAddressOptions, fundsOptions, membersOptions, proposalsOptions, transactionsOptions, meOptions } from '../api/queries'
import { VoteButtonsInline } from '../components/proposal/VoteButtonsInline'
import { Skeleton } from '../components/ui/feedback'
import { Avatar } from '../lib/avatars'
import { formatDateShort, formatDateTime } from '../lib/dates'
import { formatRubApprox, formatZec, sumZat } from '../lib/money'
import { FUND_TYPE_META } from '../lib/statuses'
import { useCopyFeedback } from '../lib/use-copy'
import { cn } from '../lib/utils'

/**
 * Главная страница — дашборд фонда, разметка по макету «Главная: Поездка в горы».
 * Гостям открыта: живое демо на тестовых данных, действия требуют входа.
 */

const APPROVAL_ICONS: ComponentType<{ className?: string; strokeWidth?: number }>[] = [BedDouble, MountainSnow, ShoppingCart, TrainFront]

/** Подпись суммы в рублях (демо-курс из макета, в деньгах не участвует). */
function Rub({ zat }: { zat: string }) {
  return <span className="mut mt-0.5 block text-[13px]">{formatRubApprox(zat)}</span>
}

export function DashboardPage() {
  const meQuery = useQuery(meOptions)
  const guest = !meQuery.data
  const fundsQuery = useQuery(fundsOptions)

  if (fundsQuery.isPending) {
    return (
      <div className="space-y-4">
        <Skeleton className="h-16" />
        <Skeleton className="h-56" />
        <Skeleton className="h-40" />
      </div>
    )
  }

  if (fundsQuery.isError && guest) {
    return <GuestLanding />
  }

  const fund = fundsQuery.data?.items[0]
  if (!fund) {
    return (
      <div className="card mx-auto max-w-xl p-8 text-center">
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
      {guest && <GuestBanner />}
      <FundHeader fundId={fund.id} name={fund.name} type={fund.type} />
      <div className="flex flex-wrap items-start gap-6">
        <div className="min-w-0 flex-[1_1_560px] space-y-[22px]">
          <BalanceCard fundId={fund.id} guest={guest} />
          <ApprovalsCard fundId={fund.id} guest={guest} />
          <RecentCard fundId={fund.id} />
        </div>        <aside className="flex w-full min-w-[260px] flex-col gap-[18px] lg:w-[320px] lg:flex-none">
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
      <Link to="/login" className="btn btn-bg ml-auto min-h-[36px] px-4 text-sm">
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

/** Аватар фонда: 72px, небо с горами — как в макете. */
function FundAvatar() {
  return (
    <div aria-hidden className="relative size-[72px] flex-none overflow-hidden rounded-[20px] bg-gradient-to-b from-[#9CC8E6] from-0% via-[#DCEBF4] via-55% to-white">
      <svg viewBox="0 0 72 72" width="100%" height="100%" className="absolute inset-0">
        <polygon points="0,72 22,30 34,44 48,22 72,60 72,72" fill="#4F7F9A" />
        <polygon points="22,30 15,42 22,38 28,44" fill="#fff" />
        <polygon points="48,22 40,36 48,32 54,38" fill="#fff" />
        <polygon points="0,72 0,58 14,50 30,72" fill="#2E6B4F" />
        <polygon points="30,72 50,56 72,66 72,72" fill="#2E6B4F" />
      </svg>
    </div>
  )
}

function FundHeader({ fundId, name, type }: { fundId: string; name: string; type: 'permanent' | 'temporary' | 'family' }) {
  const membersQuery = useQuery(membersOptions(fundId))
  const typeLabel = FUND_TYPE_META[type].label.replace(/ый$/, 'ый').toLowerCase()
  return (
    <header className="mb-6 flex flex-wrap items-center gap-4">
      <FundAvatar />
      <div>
        <Link to="/funds/$fundId" params={{ fundId }} className="flex items-center gap-2">
          <h2 className="text-[30px] font-extrabold leading-tight tracking-[-0.02em]">{name}</h2>
          <ChevronRight className="size-6 text-[#3A4A41]" strokeWidth={1.8} />
        </Link>
        <p className="mut mt-1 text-[15px]">
          {typeLabel === 'семейный' ? 'Семейный фонд' : `${typeLabel[0]?.toUpperCase()}${typeLabel.slice(1)} фонд`} ·{' '}
          {membersQuery.data?.items.length ?? '…'} участников
        </p>
      </div>
    </header>
  )
}

function BalanceCard({ fundId, guest }: { fundId: string; guest: boolean }) {
  const [showAddress, setShowAddress] = useState(false)
  const { copied, copy } = useCopyFeedback()
  const balanceQuery = useQuery(balanceOptions(fundId))
  const addressQuery = useQuery({ ...depositAddressOptions(fundId), enabled: showAddress })
  const b = balanceQuery.data

  return (
    <section
      className="relative overflow-hidden rounded-[26px] p-[30px_32px] text-white"
      style={{ background: 'linear-gradient(120deg,#0C4A37,#13634A 60%,#1B7458)' }}
    >
      <svg viewBox="0 0 400 200" preserveAspectRatio="xMaxYMax slice" aria-hidden className="absolute bottom-0 right-0 h-full w-2/3">
        <polygon points="110,200 250,50 300,105 345,62 400,135 400,200" fill="#2F8A6C" opacity=".55" />
        <polygon points="190,200 320,95 400,165 400,200" fill="#48A184" opacity=".5" />
        <polygon points="250,50 233,84 250,76 264,92 278,78 300,105" fill="#fff" opacity=".4" />
      </svg>
      <div className="relative">
        <div className="row gap-2 text-[16px] font-semibold opacity-90">
          Общий баланс фонда
          <Info className="size-[18px] opacity-80" strokeWidth={1.8} />
        </div>
        {balanceQuery.isPending ? (
          <Skeleton className="mt-2 h-14 w-72 bg-white/20" />
        ) : balanceQuery.isError || !b ? (
          <p className="mt-2 text-white/85">Кошелёк фонда ещё не создан — пройдите церемонию ключа.</p>
        ) : (
          <>
            <div className="mt-1.5 text-[40px] font-extrabold leading-none tracking-[-0.025em] md:text-[56px]">
              {formatZec(sumZat([b.available_zat, b.pots_zat, b.outgoing_hold_zat, b.guarantee_hold_zat]), { trimTrailingZeros: true })} ZEC
            </div>
            <div className="mt-1 text-[17px] font-medium opacity-85">
              {formatRubApprox(sumZat([b.available_zat, b.pots_zat, b.outgoing_hold_zat, b.guarantee_hold_zat]))}
              <span className="ml-3 opacity-75">Доступно {short(b.available_zat)}</span>
            </div>
          </>
        )}

        <div className="mt-[26px] flex flex-wrap gap-[14px]">
          <button type="button" onClick={() => setShowAddress((v) => !v)} className="btn btn-bs min-h-[52px] min-w-[150px] flex-1">
            <svg width="20" height="20" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2.2" strokeLinecap="round" strokeLinejoin="round" aria-hidden>
              <path d="M12 5v14M5 12h14" />
            </svg>
            Пополнить
          </button>
          {guest ? (
            <Link to="/login" search={{ redirect: '/' }} className="btn btn-bw min-h-[52px] min-w-[150px] flex-1">
              <svg width="20" height="20" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" aria-hidden>
                <path d="M7 17 17 7M8 7h9v9" />
              </svg>
              Отправить
            </Link>
          ) : (
            <Link to="/funds/$fundId/proposals/new" params={{ fundId }} className="btn btn-bw min-h-[52px] min-w-[150px] flex-1">
              <svg width="20" height="20" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" aria-hidden>
                <path d="M7 17 17 7M8 7h9v9" />
              </svg>
              Отправить
            </Link>
          )}
          <Link to="/funds/$fundId" params={{ fundId }} className="btn btn-bw min-h-[52px] min-w-[150px] flex-1">
            <svg width="20" height="20" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round" aria-hidden>
              <circle cx="5" cy="12" r="1" />
              <circle cx="12" cy="12" r="1" />
              <circle cx="19" cy="12" r="1" />
            </svg>
            Ещё
            <ChevronRight className="size-[18px]" strokeWidth={1.8} />
          </Link>
        </div>

        {showAddress && (
          <div className="row mt-4 rounded-2xl bg-white/10 p-3">
            {addressQuery.data ? (
              <>
                <div className="rounded-lg bg-white p-1.5">
                  <QRCode value={addressQuery.data.address} size={72} bgColor="#ffffff" fgColor="#0C4A37" />
                </div>
                <div className="min-w-0">
                  <p className="mono break-all text-[11px] text-white/90">{addressQuery.data.address}</p>
                  <button
                    type="button"
                    onClick={() => void copy(addressQuery.data.address)}
                    className="mt-1.5 flex items-center gap-1 text-xs font-medium text-white/80 hover:text-white"
                  >
                    {copied ? <Check className="size-3.5" /> : <Copy className="size-3.5" />}
                    {copied ? 'Скопировано' : 'Копировать адрес'}
                  </button>
                </div>
              </>
            ) : (
              <p className="text-sm text-white/80">Загружаем адрес…</p>
            )}
          </div>
        )}
      </div>
    </section>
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
  const nameOf = (memberId: string) => membersQuery.data?.items.find((m) => m.id === memberId)?.name ?? 'Участник'

  return (
    <section className="card" style={{ background: '#FFF6EF', borderColor: '#F6DFCF', padding: '22px 24px 8px' }}>
      <div className="row flex-wrap justify-between">
        <div className="row gap-3">
          <span className="text-[#B54708]">
            <svg width="26" height="26" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round" aria-hidden>
              <circle cx="12" cy="12" r="9" />
              <path d="M12 7v5l3 2" />
            </svg>
          </span>
          <h2 className="text-xl font-extrabold">Расходы на одобрении</h2>
          {voting.length > 0 && (
            <span className="rounded-lg bg-[#FFD9D2] px-[9px] py-0.5 text-[14px] font-extrabold text-[#A5200F]">{voting.length}</span>
          )}
        </div>
        <Link to="/funds/$fundId" params={{ fundId }} className="lnk">
          Смотреть все
          <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round" aria-hidden>
            <path d="M5 12h14M13 6l6 6-6 6" />
          </svg>
        </Link>
      </div>
      {voting.length === 0 ? (
        <p className="py-3 text-sm text-muted-foreground">Нет расходов на голосовании. Трата появляется только после заявки.</p>
      ) : (
        voting.map((p, index) => {
          const Icon = APPROVAL_ICONS[index % APPROVAL_ICONS.length] as ComponentType<{ className?: string; strokeWidth?: number }>
          return (
            <div key={p.id}>
              <div className="sep my-0" />
              <div className="row flex-wrap py-[14px]">
                <div className="ic" style={{ background: '#FDE6D2', color: '#B54708' }}>
                  <Icon className="size-6" strokeWidth={1.8} />
                </div>
                <div className="min-w-0 flex-[1_1_180px]">
                  <Link
                    to="/funds/$fundId/proposals/$proposalId"
                    params={{ fundId, proposalId: p.id }}
                    className="block truncate text-base font-bold hover:underline"
                  >
                    {p.purpose}
                  </Link>
                  <div className="mut mt-[3px] text-[14px]">
                    {nameOf(p.author_member_id)} · {formatDateTime(p.created_at)}
                  </div>
                </div>
                <div className="flex-none text-right">
                  <div className="text-[17px] font-extrabold text-[#14231C]">{'\u2212'}{short(p.amount_zat)} ZEC</div>
                  <Rub zat={p.amount_zat} />
                </div>
                <VoteButtonsInline fundId={fundId} proposalId={p.id} version={p.version} guest={guest} />
              </div>
            </div>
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
  return (
    <section className="card" style={{ padding: '22px 24px 8px' }}>
      <div className="row flex-wrap justify-between">
        <h2 className="text-xl font-extrabold">Недавние траты</h2>
        <Link to="/history" className="lnk">
          Смотреть всю историю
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
          <div key={tx.txid} className="row sep flex-wrap py-[14px]">
            <div className="ic" style={incoming ? { background: '#DDF3E4', color: '#13683A' } : { background: '#E9F0EE', color: '#3A5A50' }}>
              <Icon className="size-6" strokeWidth={1.8} />
            </div>
            <div className="min-w-0 flex-[1_1_180px]">
              <div className="truncate text-base font-bold">
                {proposal ? proposal.purpose : incoming ? 'Пополнение фонда' : 'Расход фонда'}
              </div>
              <div className="mut mt-[3px] text-[14px]">
                {proposal ? formatDateTime(proposal.created_at) : `${formatDateShort(tx.detected_at)} · ${tx.confirmations} подтв.`}
              </div>
            </div>
            <div className="flex-none text-right">
              <div className={cn('text-[17px] font-extrabold text-[#14231C]', incoming && 'text-[#13804A]')}>
                {incoming ? '+' : '\u2212'}
                {short(tx.amount_zat)} ZEC
              </div>
              <Rub zat={tx.amount_zat} />
            </div>
            <span className={cn(chipClass, 'min-w-[104px] justify-center')}>
              <Check className="size-[14px]" strokeWidth={2.6} />
              {chip}
            </span>
          </div>
        )
      })}
    </section>
  )
}

function MembersCardCompact({ fundId }: { fundId: string }) {
  const membersQuery = useQuery(membersOptions(fundId))
  const members = membersQuery.data?.items ?? []
  return (
    <section className="card">
      <div className="row justify-between">
        <h2 className="text-xl font-extrabold">Участники ({members.length})</h2>
        <Link to="/funds/$fundId" params={{ fundId }} className="lnk">
          Управлять
        </Link>
      </div>
      <div className="mt-[18px] flex flex-wrap gap-[10px]">
        {members.slice(0, 5).map((m) => (
          <Avatar key={m.id} name={m.name} size="lg" />
        ))}
        <Link
          to="/funds/$fundId"
          params={{ fundId }}
          aria-label="Пригласить участника"
          className="grid size-12 place-items-center rounded-full bg-[#EEF2EF] text-[#3A4A41]"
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
    <section className="card row">
      <div
        aria-hidden
        className="grid size-12 shrink-0 place-items-center rounded-full border-[3px] border-[#F4B728] bg-[#14231C] text-[21px] font-extrabold text-[#F4B728]"
      >
        Z
      </div>
      <div className="min-w-0 flex-1">
        <div className="flex items-center gap-1.5 text-base font-extrabold">
          Работает на Zcash
          <Info className="size-4 text-[#5B6B62]" strokeWidth={1.8} />
        </div>
        <p className="mut mt-0.5 text-[14px]">Приватные и безопасные платежи</p>
      </div>
      <Check className="size-5 shrink-0 text-[#13804A]" strokeWidth={2.4} />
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
      <section className="card">
        <div className="row">
          <span className="ic" style={{ background: '#DDF3E4', color: '#13683A' }}>
            <Target className="size-6" strokeWidth={1.8} />
          </span>
          <div>
            <h2 className="text-xl font-extrabold">Правила фонда</h2>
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
    <section className="card">
      <div className="row">
        <span className="ic" style={{ background: '#DDF3E4', color: '#13683A' }}>
          <Target className="size-6" strokeWidth={1.8} />
        </span>
        <div>
          <h2 className="text-xl font-extrabold">Цель фонда</h2>
          <p className="mut mt-1 text-[14px]">
            {fund?.name} · {formatDateShort(startsAt)} – {formatDateShort(endsAt)}
          </p>
        </div>
      </div>
      <div role="img" aria-label={`Прошло ${progress} процентов срока`} className="mt-[18px] h-3 overflow-hidden rounded-full bg-[#E6ECE7]">
        <div className="h-full rounded-full bg-[#13804A]" style={{ width: `${progress}%` }} />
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

import { useQuery } from '@tanstack/react-query'
import { Check, ChevronRight, Clock3, Copy, Info, Link2, Sparkles, Target } from 'lucide-react'
import QRCode from 'react-qr-code'
import { useState } from 'react'
import { Link } from '@tanstack/react-router'
import { balanceOptions, depositAddressOptions, fundsOptions, membersOptions, proposalsOptions, transactionsOptions, meOptions } from '../api/queries'
import { Amount } from '../components/money/Amount'
import { VoteButtonsInline } from '../components/proposal/VoteButtonsInline'
import { Badge } from '../components/ui/badge'
import { Button } from '../components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '../components/ui/card'
import { Skeleton } from '../components/ui/feedback'
import { Avatar } from '../lib/avatars'
import { formatDateShort, formatDateTime } from '../lib/dates'
import { formatZec, sumZat } from '../lib/money'
import { FUND_TYPE_META } from '../lib/statuses'
import { useCopyFeedback } from '../lib/use-copy'
import { TransactionRow } from '../components/wallet/TransactionRow'

// Время открытия страницы: для прогресс-бара срока фонда, чтобы не звать Date.now в рендере
const NOW_AT_LOAD = Date.now()

/**
 * Главная страница: дашборд фонда по макету. Открыта гостям — демо на тестовых
 * данных без регистрации; действия требуют входа.
 */
export function DashboardPage() {
  const meQuery = useQuery(meOptions)
  // Гость — пока не доказано обратное: pending-состояние не должно открывать действия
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
      <Card>
        <CardContent className="flex flex-col items-center gap-3 p-8 text-center">
          <p className="text-lg font-semibold">Фондов пока нет</p>
          <p className="max-w-sm text-sm text-muted-foreground">
            Создайте общий фонд, пригласите участников по ссылке — и решайте траты коллективной подписью.
          </p>
          <Link to="/funds/new">
            <Button>Создать фонд</Button>
          </Link>
        </CardContent>
      </Card>
    )
  }

  return (
    <div className="space-y-5">
      {guest && <GuestBanner />}
      <FundHeader fundId={fund.id} name={fund.name} type={fund.type} />
      <div className="grid gap-5 lg:grid-cols-[minmax(0,1fr)_300px]">
        <div className="min-w-0 space-y-5">
          <BalanceCard fundId={fund.id} guest={guest} />
          <ApprovalsCard fundId={fund.id} guest={guest} />
          <RecentCard fundId={fund.id} />
        </div>
        <div className="space-y-5">
          <MembersCardCompact fundId={fund.id} />
          <ZcashCard />
          <GoalCard
            fundId={fund.id}
            kind={fund.type}
            startsAt={fund.created_at}
            endsAt={fund.ends_at ?? null}
            threshold={fund.threshold}
          />
        </div>
      </div>
    </div>
  )
}

function GuestBanner() {
  return (
    <div className="flex flex-wrap items-center gap-3 rounded-2xl border border-emerald-200 bg-accent px-4 py-3 text-sm">
      <Sparkles className="size-4 text-primary" />
      <span className="text-accent-foreground">Демо на тестовых данных Zcash testnet. Войдите, чтобы создавать фонды и голосовать.</span>
      <Link to="/login" className="ml-auto">
        <Button size="sm">Войти</Button>
      </Link>
    </div>
  )
}

function GuestLanding() {
  return (
    <div className="mx-auto max-w-xl space-y-5 py-10 text-center">
      <p className="text-3xl font-bold md:text-4xl">Общие деньги группы — под коллективной подписью</p>
      <p className="text-muted-foreground">
        Фонд на Zcash testnet: порог подписей m-из-n, доли ключей только в браузерах участников.
        Ни создатель, ни сервер не потратят деньги в одиночку.
      </p>
      <div className="flex justify-center gap-3">
        <Link to="/login">
          <Button size="lg">Войти</Button>
        </Link>
        <Link to="/register">
          <Button size="lg" variant="outline">
            Создать аккаунт
          </Button>
        </Link>
      </div>
    </div>
  )
}

function FundHeader({ fundId, name, type }: { fundId: string; name: string; type: 'permanent' | 'temporary' | 'family' }) {
  const membersQuery = useQuery(membersOptions(fundId))
  return (
    <Link to="/funds/$fundId" params={{ fundId }} className="group flex items-center gap-3">
      <span className="grid size-12 shrink-0 place-items-center rounded-2xl bg-gradient-to-br from-emerald-800 to-emerald-500 text-white">
        <svg viewBox="0 0 24 24" className="size-7 fill-current" aria-hidden>
          <path d="M3 19 9 7l4 8 2.5-4L21 19H3z" />
        </svg>
      </span>
      <div className="min-w-0">
        <h1 className="truncate text-2xl font-bold leading-tight">{name}</h1>
        <p className="text-sm text-muted-foreground">
          {FUND_TYPE_META[type].label} фонд · {membersQuery.data?.items.length ?? '…'} участников
        </p>
      </div>
      <ChevronRight className="ml-auto size-5 shrink-0 text-muted-foreground transition-transform group-hover:translate-x-0.5" />
    </Link>
  )
}

function BalanceCard({ fundId, guest }: { fundId: string; guest: boolean }) {
  const [showAddress, setShowAddress] = useState(false)
  const { copied, copy } = useCopyFeedback()
  const balanceQuery = useQuery(balanceOptions(fundId))
  const addressQuery = useQuery({ ...depositAddressOptions(fundId), enabled: showAddress })
  const b = balanceQuery.data

  return (
    <Card className="relative overflow-hidden border-0 bg-gradient-to-br from-[#0b3d2e] via-[#116245] to-[#1c7a4e] text-white shadow-md">
      <svg viewBox="0 0 400 120" className="pointer-events-none absolute inset-x-0 bottom-0 h-24 w-full text-white/10" aria-hidden>
        <path d="M0 120 60 60l40 34 50-58 60 64 45-40 65 60 45-28 35 28v60H0z" fill="currentColor" />
        <path d="M180 120l60-52 45 36 40-30 55 46H180z" fill="currentColor" opacity="0.7" />
      </svg>
      <CardContent className="relative space-y-4 p-6">
        <div className="flex items-center justify-between gap-2">
          <p className="flex items-center gap-1.5 text-sm text-white/80">
            Общий баланс фонда
            <Info className="size-3.5 text-white/60" />
          </p>
          <span className="flex items-center gap-1.5 rounded-full bg-white/15 px-2.5 py-1 text-xs font-semibold">
            <span className="grid size-5 place-items-center rounded-full bg-amber-400 text-[10px] font-bold text-amber-950">Z</span>
            Zcash
          </span>
        </div>

        {balanceQuery.isPending ? (
          <Skeleton className="h-12 w-64 bg-white/20" />
        ) : balanceQuery.isError || !b ? (
          <p className="text-sm text-white/80">Кошелёк фонда ещё не создан — пройдите церемонию ключа.</p>
        ) : (
          <>
            <Amount zat={sumZat([b.available_zat, b.pots_zat, b.outgoing_hold_zat, b.guarantee_hold_zat])} size="xl" />
            <p className="text-xs text-white/75 tabular">
              Доступно {formatShort(b.available_zat)} · В копилках {formatShort(b.pots_zat)} · Ожидает{' '}
              {formatShort(b.pending_incoming_zat)}
            </p>
          </>
        )}

        <div className="grid grid-cols-3 gap-1.5 text-xs font-semibold sm:text-sm">
          <button
            type="button"
            onClick={() => setShowAddress((v) => !v)}
            className="flex items-center justify-center gap-1.5 rounded-xl bg-white/15 py-2.5 transition-colors hover:bg-white/25 sm:gap-2"
          >
            <Link2 className="size-4" />
            Пополнить
          </button>
          {guest ? (
            <Link
              to="/login"
              search={{ redirect: '/' }}
              className="flex items-center justify-center gap-2 rounded-xl bg-primary py-2.5 transition-colors hover:bg-primary/90"
            >
              Отправить
            </Link>
          ) : (
            <Link
              to="/funds/$fundId/proposals/new"
              params={{ fundId }}
              className="flex items-center justify-center gap-2 rounded-xl bg-primary py-2.5 transition-colors hover:bg-primary/90"
            >
              Отправить
            </Link>
          )}
          <Link
            to="/funds/$fundId"
            params={{ fundId }}
            className="flex items-center justify-center gap-2 rounded-xl bg-white/15 py-2.5 transition-colors hover:bg-white/25"
          >
            Ещё
          </Link>
        </div>

        {showAddress && (
          <div className="flex items-center gap-3 rounded-xl bg-white/10 p-3">
            {addressQuery.data ? (
              <>
                <div className="rounded-lg bg-white p-1.5">
                  <QrPlaceholder value={addressQuery.data.address} />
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
      </CardContent>
    </Card>
  )
}

function formatShort(zat: string): string {
  return formatZec(zat, { trimTrailingZeros: true })
}

/** Локальный QR без внешних сервисов — svg от react-qr-code. */
function QrPlaceholder({ value }: { value: string }) {
  return <QRCode value={value} size={72} bgColor="#ffffff" fgColor="#0b3d2e" />
}

function ApprovalsCard({ fundId, guest }: { fundId: string; guest: boolean }) {
  const proposalsQuery = useQuery(proposalsOptions(fundId))
  const membersQuery = useQuery(membersOptions(fundId))
  const voting = (proposalsQuery.data?.items ?? []).filter((p) => p.status === 'voting').slice(0, 3)
  const nameOf = (memberId: string) =>
    membersQuery.data?.items.find((m) => m.id === memberId)?.name ?? 'Участник'

  return (
    <Card>
      <CardHeader className="flex-row items-center gap-2">
        <CardTitle className="flex items-center gap-2 text-base">
          <Clock3 className="size-4 text-primary" />
          Расходы на одобрении
        </CardTitle>
        {voting.length > 0 && <Badge tone="destructive">{voting.length}</Badge>}
        <Link to="/funds/$fundId" params={{ fundId }} className="ml-auto text-xs font-medium text-primary hover:underline">
          Все
        </Link>
      </CardHeader>
      <CardContent className="pt-0">
        {voting.length === 0 ? (
          <p className="py-3 text-sm text-muted-foreground">Нет расходов на голосовании. Трата появляется только после заявки.</p>
        ) : (
          <div className="divide-y">
            {voting.map((p) => (
              <div key={p.id} className="flex items-center gap-3 py-2.5">
                <div className="min-w-0 flex-1">
                  <Link
                    to="/funds/$fundId/proposals/$proposalId"
                    params={{ fundId, proposalId: p.id }}
                    className="block truncate text-sm font-medium hover:text-primary"
                  >
                    {p.purpose}
                  </Link>
                  <p className="truncate text-xs text-muted-foreground">
                    {nameOf(p.author_member_id)} · {formatDateTime(p.created_at)}
                  </p>
                </div>
                <span className="tabular text-sm font-semibold">
                  {'\u2212'}
                  <Amount zat={p.amount_zat} withUnit={false} className="ml-0.5" />
                  <span className="ml-1 text-xs font-normal text-muted-foreground">ZEC</span>
                </span>
                <VoteButtonsInline proposalId={p.id} version={p.version} guest={guest} />
              </div>
            ))}
          </div>
        )}
      </CardContent>
    </Card>
  )
}

function RecentCard({ fundId }: { fundId: string }) {
  const txQuery = useQuery(transactionsOptions(fundId))
  const proposalsQuery = useQuery(proposalsOptions(fundId))
  const items = txQuery.data?.items.slice(0, 4) ?? []
  return (
    <Card>
      <CardHeader className="flex-row items-center">
        <CardTitle className="text-base">Недавние траты</CardTitle>
        <Link to="/history" className="ml-auto text-xs font-medium text-primary hover:underline">
          История
        </Link>
      </CardHeader>
      <CardContent className="divide-y pt-0">
        {items.length === 0 && <p className="py-3 text-sm text-muted-foreground">Операций пока нет.</p>}
        {items.map((tx) => {
          const proposal = proposalsQuery.data?.items.find((p) => p.txid === tx.txid)
          return (
            <TransactionRow
              key={tx.txid}
              tx={tx}
              title={proposal ? proposal.purpose : undefined}
              subtitle={
                tx.status === 'pending'
                  ? 'Ожидает подтверждений'
                  : proposal
                    ? `${formatDateTime(proposal.created_at)}`
                    : undefined
              }
            />
          )
        })}
      </CardContent>
    </Card>
  )
}

function MembersCardCompact({ fundId }: { fundId: string }) {
  const membersQuery = useQuery(membersOptions(fundId))
  const members = membersQuery.data?.items ?? []
  return (
    <Card>
      <CardHeader className="flex-row items-center">
        <CardTitle className="text-base">Участники ({members.length})</CardTitle>
        <Link to="/funds/$fundId" params={{ fundId }} className="ml-auto text-xs font-medium text-primary hover:underline">
          Управлять
        </Link>
      </CardHeader>
      <CardContent className="pt-0">
        <div className="flex items-center">
          {members.slice(0, 3).map((m) => (
            <Avatar key={m.id} name={m.name} className="-ml-2 first:ml-0" />
          ))}
          {members.length > 3 && (
            <span className="-ml-2 grid size-9 place-items-center rounded-full bg-muted text-xs font-semibold ring-2 ring-white">
              +{members.length - 3}
            </span>
          )}
          <Link to="/funds/$fundId" params={{ fundId }} className="ml-auto">
            <Button variant="outline" size="icon" aria-label="Все участники">
              <ChevronRight className="size-4" />
            </Button>
          </Link>
        </div>
      </CardContent>
    </Card>
  )
}

function ZcashCard() {
  return (
    <Card>
      <CardContent className="flex items-center gap-3 p-4">
        <span className="grid size-10 shrink-0 place-items-center rounded-full bg-amber-400 text-lg font-bold text-amber-950">Z</span>
        <div className="min-w-0">
          <p className="text-sm font-semibold">Работает на Zcash</p>
          <p className="text-xs text-muted-foreground">Приватные и безопасные платежи</p>
        </div>
        <Check className="ml-auto size-5 text-success" />
      </CardContent>
    </Card>
  )
}

function GoalCard({
  fundId,
  kind,
  startsAt,
  endsAt,
  threshold,
}: {
  fundId: string
  kind: 'permanent' | 'temporary' | 'family'
  startsAt: string
  endsAt: string | null
  threshold: number
}) {
  const membersQuery = useQuery(membersOptions(fundId))
  const signers = membersQuery.data?.items.filter((m) => m.is_signer).length ?? 0

  if (kind !== 'temporary' || !endsAt) {
    return (
      <Card>
        <CardHeader>
          <CardTitle className="flex items-center gap-2 text-base">
            <Target className="size-4 text-primary" />
            Правила фонда
          </CardTitle>
        </CardHeader>
        <CardContent className="pt-0 text-sm text-muted-foreground">
          <p>
            Порог подписи: <span className="font-semibold text-foreground">{threshold}</span>
            {signers > 0 && <> из {signers} подписантов</>}
          </p>
          <p className="mt-1">Каждая трата — заявка и коллективная подпись на устройствах.</p>
        </CardContent>
      </Card>
    )
  }

  const start = new Date(startsAt).getTime()
  const end = new Date(endsAt).getTime()
  // Дата фиксируется при загрузке модуля: прогресс срока на дашборде статичен
  const progress = Math.min(100, Math.max(4, Math.round(((NOW_AT_LOAD - start) / (end - start)) * 100)))
  const daysLeft = Math.max(0, Math.ceil((end - NOW_AT_LOAD) / 86_400_000))

  return (
    <Card>
      <CardHeader>
        <CardTitle className="flex items-center gap-2 text-base">
          <Target className="size-4 text-primary" />
          Цель фонда
        </CardTitle>
        <p className="text-sm text-muted-foreground">
          {formatDateShort(startsAt)} – {formatDateShort(endsAt)}
        </p>
      </CardHeader>
      <CardContent className="space-y-2 pt-0">
        <div className="h-2.5 overflow-hidden rounded-full bg-muted">
          <div className="h-full rounded-full bg-success transition-all" style={{ width: `${progress}%` }} />
        </div>
        <p className="flex justify-between text-xs text-muted-foreground">
          <span>{progress}% срока</span>
          <span>осталось {daysLeft} дн</span>
        </p>
      </CardContent>
    </Card>
  )
}

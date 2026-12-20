import { translate } from '../i18n/translate'
import { useKztRate } from '../lib/use-kzt-rate'
import { useMutation, useQuery } from '@tanstack/react-query'
import { Link, useParams } from '@tanstack/react-router'
import { ArrowDownLeft, ArrowUpRight, ExternalLink, Plus } from 'lucide-react'
import QRCode from 'react-qr-code'
import { balanceOptions, depositAddressOptions, keygenSessionOptions, membersOptions, proposalsOptions, transactionsOptions, fundOptions, meOptions } from '../api/queries'
import { startKeygen } from '../api/mutations'
import { freshIdempotencyKey } from '../api/idempotency'
import { queryClient } from '../app/query-client'
import { Amount } from '../components/money/Amount'
import { CopyGlyph, Pulse, Swap } from '../components/ui/motion'
import { DetailSkeleton, Loadable } from '../components/ui/states'
import { useFreshKeys } from '../lib/motion/hooks'
import { cn } from '../lib/utils'
import { KeygenStatusBadge, ProposalStatusBadge } from '../components/status/StatusBadge'
import { Badge } from '../components/ui/badge'
import { Button } from '../components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '../components/ui/card'
import { Alert, Skeleton, Spinner } from '../components/ui/feedback'
import { errorText } from '../api/errors'
import { explorerTxUrl, formatDateTime, shortTxid, timeLeft } from '../lib/dates'
import { formatThreshold } from '../lib/money'
import { proposalKindLabel } from '../lib/proposals'
import { ROLE_META } from '../lib/statuses'
import { Avatar } from '../lib/avatars'
import { useCopyFeedback } from '../lib/use-copy'
import { useFundFeed } from '../lib/ws/feed'
import { describeEvent } from '../lib/ws/events'

/** Экран фонда. Для статусе keygen показывает панель церемонии создания ключа. */
export function FundPage() {
  const { fundId } = useParams({ from: '/shell/funds/$fundId' })
  const fundQuery = useQuery(fundOptions(fundId))

  return (
    <Loadable pending={fundQuery.isPending} skeleton={<DetailSkeleton blocks={[160, 280, 280]} />}>
      {() => {
        if (!fundQuery.isSuccess) return <Alert variant="destructive">{errorText(fundQuery.error)}</Alert>
        const fund = fundQuery.data
        return (
          <div className="stagger space-y-5">
            <h1 className="sr-only">{fund.name}{translate(": обзор")}</h1>

            {fund.status === 'keygen' ? (
              <KeygenPanel fundId={fund.id} keygenSessionId={fund.keygen_session_id ?? null} threshold={fund.threshold} isOwner={fund.my_role === 'owner'} />
            ) : (
              <>
                <BalanceCard fundId={fund.id} />
                <div className="stagger no-enter grid gap-5 lg:grid-cols-2 [&>*]:min-w-0">
                  {fund.status === 'active' && <DepositCard fundId={fund.id} />}
                  <MembersCard fundId={fund.id} threshold={fund.threshold} />
                  <ProposalsCard fundId={fund.id} />
                  <TransactionsCard fundId={fund.id} />
                  <FeedCard fundId={fund.id} />
                </div>
              </>
            )}
          </div>
        )
      }}
    </Loadable>
  )
}

type StatTarget = '/funds/$fundId/pots' | '/funds/$fundId/loans' | '/funds/$fundId/proposals'

function Stat({ label, zat, fundId, to }: { label: string; zat: string; fundId: string; to?: StatTarget }) {
  const body = (
    <>
      <p className="mut text-[13px]">{label}</p>
      <Amount zat={zat} size="md" animate className="mt-0.5 block text-base font-extrabold" />
    </>
  )
  if (!to) return <div className="rounded-2xl bg-[#F4F7F4] px-4 py-3">{body}</div>
  return (
    <Link to={to} params={{ fundId }} className="lift block rounded-2xl bg-[#F4F7F4] px-4 py-3 transition-colors hover:bg-accent">
      {body}
    </Link>
  )
}

function BalanceCard({ fundId }: { fundId: string }) {
  const balanceQuery = useQuery(balanceOptions(fundId))
  return (
    <Loadable pending={balanceQuery.isPending} skeleton={<Skeleton className="h-36 rounded-[20px]" />}>
      {() => {
        if (!balanceQuery.isSuccess) return <Alert variant="destructive">{errorText(balanceQuery.error)}</Alert>
        const b = balanceQuery.data
        return (
          <Card>
            <CardHeader>
              <CardTitle>{translate("Баланс")}</CardTitle>
            </CardHeader>
            <CardContent className="space-y-4">
              <Amount zat={b.available_zat} size="lg" animate />
              <div className="grid grid-cols-2 gap-3 lg:grid-cols-4">
                <Stat label={translate("В копилках")} zat={b.pots_zat} fundId={fundId} to="/funds/$fundId/pots" />
                <Stat label={translate("Резерв под выплаты")} zat={b.outgoing_hold_zat} fundId={fundId} to="/funds/$fundId/proposals" />
                <Stat label={translate("Гарантии")} zat={b.guarantee_hold_zat} fundId={fundId} to="/funds/$fundId/loans" />
                <Stat label={translate("Ожидает подтверждений")} zat={b.pending_incoming_zat} fundId={fundId} />
              </div>
            </CardContent>
          </Card>
        )
      }}
    </Loadable>
  )
}

function DepositCard({ fundId }: { fundId: string }) {
  const { copied, copy } = useCopyFeedback()
  const addressQuery = useQuery(depositAddressOptions(fundId))
  return (
    <Card>
      <CardHeader>
        <CardTitle>{translate("Мой адрес пополнения")}</CardTitle>
        <p className="mut text-sm">{translate("Переводите тестовые ZEC на этот адрес — они появятся в балансе после подтверждений.")}</p>
        <Link to="/funds/$fundId/deposit" params={{ fundId }} className="lnk">{translate("Открыть страницу пополнения")}</Link>
      </CardHeader>
      <CardContent className="flex flex-wrap items-start gap-4">
        {addressQuery.isPending && <Skeleton className="size-28" />}
        {addressQuery.isError && <Alert variant="destructive">{errorText(addressQuery.error)}</Alert>}
        {addressQuery.data && (
          <>
            <span className="flex-none rounded-2xl border border-[#E3EAE4] bg-white p-2.5">
              <QRCode value={addressQuery.data.address} size={112} bgColor="#ffffff" fgColor="#14231C" />
            </span>
            <div className="min-w-0 space-y-2">
              <p className="mono break-all text-[13px] font-semibold">{addressQuery.data.address}</p>
              <div className="flex gap-2">
                <Button variant="outline" size="sm" onClick={() => void copy(addressQuery.data.address)}>
                  <CopyGlyph copied={copied} />
                  {copied ? translate("Скопировано") : translate("Копировать")}
                </Button>
                <Badge tone="warning">testnet</Badge>
              </div>
            </div>
          </>
        )}
      </CardContent>
    </Card>
  )
}

function MembersCard({ fundId, threshold }: { fundId: string; threshold: number }) {
  const meQuery = useQuery(meOptions)
  const membersQuery = useQuery(membersOptions(fundId))
  const signers = membersQuery.data?.items.filter((m) => m.is_signer).length ?? 0
  return (
    <Card>
      <CardHeader>
        <CardTitle>{translate("Участники")}</CardTitle>
        <p className="mut text-sm">{translate("Подпись: ")}{formatThreshold(threshold, signers || threshold)}</p>
        <Link to="/funds/$fundId/members" params={{ fundId }} className="lnk">{translate("Управлять составом")}</Link>
      </CardHeader>
      <CardContent className="stagger-fade">
        {membersQuery.data?.items.map((member) => (
          <div key={member.id} className="row sep flex-wrap gap-2.5 py-2.5 text-[15px]">
            <Avatar name={member.name} size="sm" />
            <span className="min-w-0 flex-1 font-bold">
              {member.name}
              {member.user_id === meQuery.data?.id && <span className="mut ml-1.5 text-[13px] font-normal">{translate("— это вы")}</span>}
            </span>
            {member.is_signer && <Badge tone="accent">{translate("подписант")}</Badge>}
            <Badge tone={member.role === 'restricted' ? 'warning' : member.role === 'admin' ? 'info' : member.role === 'owner' ? 'success' : 'neutral'}>{ROLE_META[member.role].label}</Badge>
          </div>
        ))}
      </CardContent>
    </Card>
  )
}

const TX_STATUS_TONE = { pending: 'warning', confirmed: 'success', failed: 'destructive' } as const
const TX_STATUS_LABEL = { pending: translate("Ожидает"), confirmed: translate("Подтверждена"), failed: translate("Отклонена") } as const

function TransactionsCard({ fundId }: { fundId: string }) {
  const txQuery = useQuery(transactionsOptions(fundId))
  const fresh = useFreshKeys((txQuery.data?.items ?? []).map((tx) => tx.txid), 'head', txQuery.isSuccess)
  return (
    <Card>
      <CardHeader>
        <CardTitle>{translate("Транзакции")}</CardTitle>
      </CardHeader>
      <CardContent className="stagger-fade">
        {txQuery.data?.items.length === 0 && <p className="mut text-sm">{translate("Пока ничего не переводили.")}</p>}
        {txQuery.data?.items.map((tx) => (
          <div key={tx.txid} className={cn('row sep flex-wrap gap-2.5 py-3 text-[15px]', fresh.has(tx.txid) && 'flash')}>
            {tx.direction === 'incoming' ? (
              <ArrowDownLeft className="size-5 text-success" aria-hidden />
            ) : (
              <ArrowUpRight className="size-5 text-destructive" aria-hidden />
            )}
            <Amount zat={tx.amount_zat} className="shrink-0 font-extrabold" />
            <Swap value={tx.status} className="inline-flex">
              <Badge tone={TX_STATUS_TONE[tx.status]}>{TX_STATUS_LABEL[tx.status]}</Badge>
            </Swap>
            {tx.status === 'pending' && <span className="mut text-[13px]">{tx.confirmations}{translate(" подтв.")}</span>}
            <a
              href={explorerTxUrl(tx.txid)}
              target="_blank"
              rel="noreferrer"
              className="mono mut ml-auto py-2.5 text-[13px] hover:underline"
            >
              {shortTxid(tx.txid)}
              <ExternalLink className="ml-1 inline size-3" />
            </a>
          </div>
        ))}
      </CardContent>
    </Card>
  )
}

function ProposalsCard({ fundId }: { fundId: string }) {
  const proposalsQuery = useQuery(proposalsOptions(fundId))
  const fresh = useFreshKeys((proposalsQuery.data?.items ?? []).map((p) => p.id), 'head', proposalsQuery.isSuccess)
  return (
    <Card>
      <CardHeader className="flex-row items-center justify-between">
        <CardTitle>{translate("Заявки")}</CardTitle>
        <Link to="/funds/$fundId/proposals/new" params={{ fundId }} className="btn btn-bo ml-auto !min-h-10">
          <Plus className="size-[18px]" aria-hidden />{translate("Новая заявка")}</Link>
      </CardHeader>
      <CardContent className="stagger-fade">
        {proposalsQuery.data?.items.length === 0 && (
          <p className="mut text-sm">{translate("Заявок нет. Расход появляется только после голосования.")}</p>
        )}
        {proposalsQuery.data?.items.map((proposal) => (
          <Link
            key={proposal.id}
            to="/funds/$fundId/proposals/$proposalId"
            params={{ fundId, proposalId: proposal.id }}
            className={cn('sep block py-3 outline-offset-0 transition-colors duration-150 hover:bg-[#F7FBF8]', fresh.has(proposal.id) && 'flash')}
          >
            <div className="flex items-center gap-2.5 text-[15px]">
              <Amount zat={proposal.amount_zat} className="shrink-0 font-extrabold" />
              <span className="mut truncate">
                {proposalKindLabel(proposal)}: {proposal.purpose}
              </span>
              <span className="ml-auto flex shrink-0 items-center gap-2">
                <ProposalStatusBadge status={proposal.status} />
                <Badge tone="neutral">
                  <Pulse value={proposal.votes.approvals}>{proposal.votes.approvals}</Pulse>/{proposal.votes.threshold}
                </Badge>
              </span>
            </div>
          </Link>
        ))}
      </CardContent>
    </Card>
  )
}

function FeedCard({ fundId }: { fundId: string }) {
  const rate = useKztRate()
  const feed = useFundFeed(fundId)
  const fresh = useFreshKeys(feed.map((e) => e.id), 'head')
  return (
    <Card>
      <CardHeader>
        <CardTitle>{translate("Лента событий")}</CardTitle>
        <p className="mut text-sm">{translate("Приходит в реальном времени по WebSocket.")}</p>
      </CardHeader>
      <CardContent>
        {feed.length === 0 && <p className="mut text-sm">{translate("События появятся здесь: голоса, пополнения, статусы транзакций.")}</p>}
        {feed.map((event) => (
          <div key={event.id} className={cn('sep flex flex-wrap gap-x-3 gap-y-0.5 py-2.5 text-[14px]', fresh.has(event.id) && 'enter flash')}>
            <span className="mut text-[13px]">{formatDateTime(event.occurred_at)}</span>
            <span>{describeEvent(event, rate)}</span>
          </div>
        ))}
      </CardContent>
    </Card>
  )
}

/** Панель церемонии DKG: запуск владельцем и переход к раундам. */
function KeygenPanel({ fundId, keygenSessionId, threshold, isOwner }: { fundId: string; keygenSessionId: string | null; threshold: number; isOwner: boolean }) {
  const membersQuery = useQuery(membersOptions(fundId))
  const sessionQuery = useQuery({ ...keygenSessionOptions(keygenSessionId ?? ''), enabled: keygenSessionId !== null })
  // Право подписи у всех, кроме ограниченных участников
  const signers = (membersQuery.data?.items ?? []).filter((m) => m.role !== 'restricted')
  const nameOf = (memberId: string) => membersQuery.data?.items.find((m) => m.id === memberId)?.name ?? translate("Участник")
  const startMutation = useMutation({
    mutationFn: () => startKeygen(fundId, { member_ids: signers.map((m) => m.id) }, freshIdempotencyKey()),
    onSuccess: async () => {
      await queryClient.invalidateQueries({ queryKey: ['fund', fundId] })
      void queryClient.invalidateQueries({ queryKey: ['funds'] })
    },
  })

  return (
    <Card>
      <CardHeader>
        <CardTitle>{translate("Создание ключа фонда")}</CardTitle>
        <p className="mut text-sm">{translate("Доля ключа каждого участника живёт только в его браузере. Порог: ")}{threshold}{translate(" подписей.")}</p>
      </CardHeader>
      <CardContent className="space-y-3">
        {keygenSessionId === null ? (
          <div className="space-y-3">
            <Alert>
              {isOwner
                ? translate("Церемония ещё не начата. Пригласите участников, затем запустите создание ключа.")
                : translate("Владелец ещё не запустил создание ключа. Когда он начнёт, здесь появится переход к церемонии.")}
            </Alert>
            {isOwner && (
              <>
                <button type="button" className="btn btn-bg" onClick={() => startMutation.mutate()} disabled={startMutation.isPending || signers.length < 2}>
                  {startMutation.isPending && <Spinner className="text-white" />}{translate("Запустить церемонию")}</button>
                {signers.length < 2 && <p className="mut text-[13px]">{translate("Нужно минимум два участника: пригласите по ссылке.")}</p>}
              </>
            )}
            {startMutation.isError && <Alert variant="destructive">{errorText(startMutation.error)}</Alert>}
          </div>
        ) : sessionQuery.data ? (
          <div className="space-y-3">
            <div className="flex items-center gap-2">
              <KeygenStatusBadge status={sessionQuery.data.status} />
              {timeLeft(sessionQuery.data.expires_at) && (
                <span className="mut text-sm">{translate("истекает через ")}{timeLeft(sessionQuery.data.expires_at)}</span>
              )}
            </div>
            <div className="space-y-1.5">
              {sessionQuery.data.participants.map((p) => (
                <div key={p.member_id} className="flex items-center gap-2 text-sm">
                  <span>{nameOf(p.member_id)}</span>
                  {p.round1_package ? <Badge tone="success">{translate("раунд 1 ✓")}</Badge> : <Badge tone="neutral">{translate("ждём раунд 1")}</Badge>}
                </div>
              ))}
            </div>
            <Link to="/funds/$fundId/keygen" params={{ fundId }} className="btn btn-bg">{translate("Перейти к церемонии")}</Link>
          </div>
        ) : sessionQuery.isError ? (
          <Alert variant="destructive">{errorText(sessionQuery.error)}</Alert>
        ) : (
          <Skeleton className="h-40" />
        )}
      </CardContent>
    </Card>
  )
}

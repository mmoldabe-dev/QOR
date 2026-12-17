import { useMutation, useQuery } from '@tanstack/react-query'
import { Link, useParams } from '@tanstack/react-router'
import { ArrowDownLeft, ArrowUpRight, Check, Copy, ExternalLink, Plus } from 'lucide-react'
import QRCode from 'react-qr-code'
import { balanceOptions, depositAddressOptions, keygenSessionOptions, membersOptions, proposalsOptions, transactionsOptions, fundOptions, meOptions } from '../api/queries'
import { startKeygen } from '../api/mutations'
import { freshIdempotencyKey } from '../api/idempotency'
import { queryClient } from '../app/query-client'
import { Amount } from '../components/money/Amount'
import { AuditCard } from '../components/audit/AuditCard'
import { FundStatusBadge, FundTypeBadge, KeygenStatusBadge, ProposalStatusBadge } from '../components/status/StatusBadge'
import { Badge } from '../components/ui/badge'
import { Button } from '../components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '../components/ui/card'
import { Alert, Skeleton, Spinner } from '../components/ui/feedback'
import { errorText } from '../api/errors'
import { explorerTxUrl, formatDateTime, shortTxid, timeLeft } from '../lib/dates'
import { formatThreshold } from '../lib/money'
import { proposalKindLabel } from '../lib/proposals'
import { ROLE_META } from '../lib/statuses'
import { useCopyFeedback } from '../lib/use-copy'
import { useFundFeed } from '../lib/ws/feed'
import { describeEvent } from '../lib/ws/events'

/** Экран фонда. Для статусе keygen показывает панель церемонии создания ключа. */
export function FundPage() {
  const { fundId } = useParams({ from: '/funds/$fundId' })
  const fundQuery = useQuery(fundOptions(fundId))

  if (fundQuery.isPending) return <Skeleton className="h-64" />
  if (fundQuery.isError) return <Alert variant="destructive">{errorText(fundQuery.error)}</Alert>

  const fund = fundQuery.data
  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-center gap-2">
        <h1 className="text-xl font-semibold">{fund.name}</h1>
        <FundStatusBadge status={fund.status} />
        <FundTypeBadge type={fund.type} />
        {fund.ends_at && <span className="text-sm text-muted-foreground">до {formatDateTime(fund.ends_at)}</span>}
      </div>

      {fund.status === 'keygen' ? (
        <KeygenPanel fundId={fund.id} keygenSessionId={fund.keygen_session_id ?? null} threshold={fund.threshold} isOwner={fund.my_role === 'owner'} />
      ) : (
        <>
          <BalanceCard fundId={fund.id} />
          <div className="grid gap-4 lg:grid-cols-2 [&>*]:min-w-0">
            <DepositCard fundId={fund.id} />
            <MembersCard fundId={fund.id} threshold={fund.threshold} />
            <AuditCard fundId={fund.id} />
            <ProposalsCard fundId={fund.id} />
            <TransactionsCard fundId={fund.id} />
            <FeedCard fundId={fund.id} />
          </div>
        </>
      )}
    </div>
  )
}

type StatTarget = '/funds/$fundId/pots' | '/funds/$fundId/loans' | '/funds/$fundId/proposals'

function Stat({ label, zat, fundId, to }: { label: string; zat: string; fundId: string; to?: StatTarget }) {
  const body = (
    <>
      <p className="text-xs text-muted-foreground">{label}</p>
      <Amount zat={zat} size="md" className="font-medium" />
    </>
  )
  if (!to) return <div className="rounded-lg bg-muted px-3 py-2">{body}</div>
  return (
    <Link to={to} params={{ fundId }} className="block rounded-lg bg-muted px-3 py-2 transition-colors hover:bg-accent">
      {body}
    </Link>
  )
}

function BalanceCard({ fundId }: { fundId: string }) {
  const balanceQuery = useQuery(balanceOptions(fundId))
  if (balanceQuery.isPending) return <Skeleton className="h-36" />
  if (balanceQuery.isError) return <Alert variant="destructive">{errorText(balanceQuery.error)}</Alert>
  const b = balanceQuery.data
  return (
    <Card>
      <CardHeader>
        <CardTitle>Баланс</CardTitle>
      </CardHeader>
      <CardContent className="space-y-3">
        <Amount zat={b.available_zat} size="lg" />
        <div className="grid grid-cols-2 gap-2 sm:grid-cols-4">
          <Stat label="В копилках" zat={b.pots_zat} fundId={fundId} to="/funds/$fundId/pots" />
          <Stat label="Резерв под выплаты" zat={b.outgoing_hold_zat} fundId={fundId} to="/funds/$fundId/proposals" />
          <Stat label="Гарантии" zat={b.guarantee_hold_zat} fundId={fundId} to="/funds/$fundId/loans" />
          <Stat label="Ожидает подтверждений" zat={b.pending_incoming_zat} fundId={fundId} />
        </div>
      </CardContent>
    </Card>
  )
}

function DepositCard({ fundId }: { fundId: string }) {
  const { copied, copy } = useCopyFeedback()
  const addressQuery = useQuery(depositAddressOptions(fundId))
  return (
    <Card>
      <CardHeader>
        <CardTitle>Мой адрес пополнения</CardTitle>
        <p className="text-sm text-muted-foreground">Переводите тестовые ZEC на этот адрес — они появятся в балансе после подтверждений.</p>
        <Link to="/funds/$fundId/deposit" params={{ fundId }} className="lnk text-sm">
          Открыть страницу пополнения
        </Link>
      </CardHeader>
      <CardContent className="flex items-start gap-4">
        {addressQuery.isPending && <Skeleton className="size-28" />}
        {addressQuery.isError && <Alert variant="destructive">{errorText(addressQuery.error)}</Alert>}
        {addressQuery.data && (
          <>
            <QRCode value={addressQuery.data.address} size={112} bgColor="#ffffff" fgColor="#18181b" />
            <div className="min-w-0 space-y-2">
              <p className="mono break-all text-xs">{addressQuery.data.address}</p>
              <div className="flex gap-2">
                <Button variant="outline" size="sm" onClick={() => void copy(addressQuery.data.address)}>
                  {copied ? <Check /> : <Copy />}
                  {copied ? 'Скопировано' : 'Копировать'}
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
        <CardTitle>Участники</CardTitle>
        <p className="text-sm text-muted-foreground">Подпись: {formatThreshold(threshold, signers || threshold)}</p>
        <Link to="/funds/$fundId/members" params={{ fundId }} className="lnk text-sm">
          Управлять составом
        </Link>
      </CardHeader>
      <CardContent className="space-y-2">
        {membersQuery.data?.items.map((member) => (
          <div key={member.id} className="flex items-center gap-2 text-sm">
            <span>{member.name}</span>
            <Badge tone="neutral">{ROLE_META[member.role].label}</Badge>
            {member.is_signer && <Badge tone="accent">подписант</Badge>}
            {member.user_id === meQuery.data?.id && <span className="text-xs text-muted-foreground">— это вы</span>}
          </div>
        ))}
      </CardContent>
    </Card>
  )
}

const TX_STATUS_TONE = { pending: 'warning', confirmed: 'success', failed: 'destructive' } as const
const TX_STATUS_LABEL = { pending: 'Ожидает', confirmed: 'Подтверждена', failed: 'Отклонена' } as const

function TransactionsCard({ fundId }: { fundId: string }) {
  const txQuery = useQuery(transactionsOptions(fundId))
  return (
    <Card>
      <CardHeader>
        <CardTitle>Транзакции</CardTitle>
      </CardHeader>
      <CardContent className="space-y-2">
        {txQuery.data?.items.length === 0 && <p className="text-sm text-muted-foreground">Пока ничего не переводили.</p>}
        {txQuery.data?.items.map((tx) => (
          <div key={tx.txid} className="flex items-center gap-3 text-sm">
            {tx.direction === 'incoming' ? (
              <ArrowDownLeft className="size-4 text-success" />
            ) : (
              <ArrowUpRight className="size-4 text-destructive" />
            )}
            <Amount zat={tx.amount_zat} className="font-medium" />
            <Badge tone={TX_STATUS_TONE[tx.status]}>{TX_STATUS_LABEL[tx.status]}</Badge>
            {tx.status === 'pending' && <span className="text-xs text-muted-foreground">{tx.confirmations} подтв.</span>}
            <a
              href={explorerTxUrl(tx.txid)}
              target="_blank"
              rel="noreferrer"
              className="mono ml-auto text-xs text-muted-foreground hover:text-accent"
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
  return (
    <Card>
      <CardHeader className="flex-row items-center justify-between">
        <CardTitle>Заявки</CardTitle>
        <Link to="/funds/$fundId/proposals/new" params={{ fundId }} className="ml-auto">
          <Button variant="outline" size="sm">
            <Plus />
            Новая заявка
          </Button>
        </Link>
      </CardHeader>
      <CardContent className="space-y-2">
        {proposalsQuery.data?.items.length === 0 && (
          <p className="text-sm text-muted-foreground">Заявок нет. Расход появляется только после голосования.</p>
        )}
        {proposalsQuery.data?.items.map((proposal) => (
          <Link
            key={proposal.id}
            to="/funds/$fundId/proposals/$proposalId"
            params={{ fundId, proposalId: proposal.id }}
            className="block rounded-lg px-2 py-1.5 hover:bg-muted"
          >
            <div className="flex items-center gap-2 text-sm">
              <Amount zat={proposal.amount_zat} className="font-medium" />
              <span className="truncate text-muted-foreground">
                {proposalKindLabel(proposal)}: {proposal.purpose}
              </span>
              <span className="ml-auto flex shrink-0 items-center gap-2">
                <ProposalStatusBadge status={proposal.status} />
                <Badge tone="neutral">
                  {proposal.votes.approvals}/{proposal.votes.threshold}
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
  const feed = useFundFeed(fundId)
  return (
    <Card>
      <CardHeader>
        <CardTitle>Лента событий</CardTitle>
        <p className="text-sm text-muted-foreground">Приходит в реальном времени по WebSocket.</p>
      </CardHeader>
      <CardContent className="space-y-1.5">
        {feed.length === 0 && <p className="text-sm text-muted-foreground">События появятся здесь: голоса, пополнения, статусы транзакций.</p>}
        {feed.map((event) => (
          <div key={event.id} className="flex gap-2 text-sm">
            <span className="text-xs text-muted-foreground">{formatDateTime(event.occurred_at)}</span>
            <span>{describeEvent(event)}</span>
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
  const nameOf = (memberId: string) => membersQuery.data?.items.find((m) => m.id === memberId)?.name ?? 'Участник'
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
        <CardTitle>Создание ключа фонда</CardTitle>
        <p className="text-sm text-muted-foreground">
          Доля ключа каждого участника живёт только в его браузере. Порог: {threshold} подписей.
        </p>
      </CardHeader>
      <CardContent className="space-y-3">
        {keygenSessionId === null ? (
          <div className="space-y-3">
            <Alert>
              {isOwner
                ? 'Церемония ещё не начата. Пригласите участников, затем запустите создание ключа.'
                : 'Владелец ещё не запустил создание ключа. Когда он начнёт, здесь появится переход к церемонии.'}
            </Alert>
            {isOwner && (
              <>
                <Button onClick={() => startMutation.mutate()} disabled={startMutation.isPending || signers.length < 2}>
                  {startMutation.isPending && <Spinner />}
                  Запустить церемонию
                </Button>
                {signers.length < 2 && <p className="text-xs text-muted-foreground">Нужно минимум два участника: пригласите по ссылке.</p>}
              </>
            )}
            {startMutation.isError && <Alert variant="destructive">{errorText(startMutation.error)}</Alert>}
          </div>
        ) : sessionQuery.data ? (
          <div className="space-y-3">
            <div className="flex items-center gap-2">
              <KeygenStatusBadge status={sessionQuery.data.status} />
              {timeLeft(sessionQuery.data.expires_at) && (
                <span className="text-sm text-muted-foreground">истекает через {timeLeft(sessionQuery.data.expires_at)}</span>
              )}
            </div>
            <div className="space-y-1.5">
              {sessionQuery.data.participants.map((p) => (
                <div key={p.member_id} className="flex items-center gap-2 text-sm">
                  <span>{nameOf(p.member_id)}</span>
                  {p.round1_package ? <Badge tone="success">раунд 1 ✓</Badge> : <Badge tone="neutral">ждём раунд 1</Badge>}
                </div>
              ))}
            </div>
            <Link to="/funds/$fundId/keygen" params={{ fundId }} className="btn btn-bg">
              Перейти к церемонии
            </Link>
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

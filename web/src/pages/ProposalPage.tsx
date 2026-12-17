import { useMutation, useQuery } from '@tanstack/react-query'
import { Link, useParams } from '@tanstack/react-router'
import { ArrowLeft, ExternalLink, ThumbsDown, ThumbsUp, X } from 'lucide-react'
import { meOptions, membersOptions, proposalOptions, signingSessionOptions, signingPackageOptions } from '../api/queries'
import { cancelProposal, castVote, submitCommitment, submitSignatureShare } from '../api/mutations'
import { freshIdempotencyKey } from '../api/idempotency'
import { queryClient } from '../app/query-client'
import { Amount } from '../components/money/Amount'
import { ProposalStatusBadge, SigningStatusBadge } from '../components/status/StatusBadge'
import { Badge } from '../components/ui/badge'
import { Button } from '../components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '../components/ui/card'
import { Alert, Skeleton } from '../components/ui/feedback'
import { errorText } from '../api/errors'
import { explorerTxUrl, formatDateTime, shortTxid, timeLeft } from '../lib/dates'
import { getKeyShareOrDemo, putNonces, takeNonces } from '../lib/keys/vault'
import { loadSigner } from '../lib/signer/signer'

export function ProposalPage() {
  const { fundId, proposalId } = useParams({ from: '/funds/$fundId/proposals/$proposalId' })
  const proposalQuery = useQuery(proposalOptions(proposalId))
  const meQuery = useQuery(meOptions)
  const membersQuery = useQuery(membersOptions(fundId))

  if (proposalQuery.isPending) return <Skeleton className="h-72" />
  if (proposalQuery.isError) return <Alert variant="destructive">{errorText(proposalQuery.error)}</Alert>

  const proposal = proposalQuery.data
  const myMember = membersQuery.data?.items.find((m) => m.user_id === meQuery.data?.id)
  const isAuthor = myMember !== undefined && proposal.author_member_id === myMember.id
  const canVote = proposal.status === 'voting'

  return (
    <div className="mx-auto max-w-2xl space-y-4">
      <Link to="/funds/$fundId" params={{ fundId }} className="flex items-center gap-1 text-sm text-muted-foreground hover:text-accent">
        <ArrowLeft className="size-4" />
        К фонду
      </Link>

      <div className="flex flex-wrap items-center gap-2">
        <h1 className="text-xl font-semibold">Заявка</h1>
        <ProposalStatusBadge status={proposal.status} />
        <Badge tone="neutral">v{proposal.version}</Badge>
      </div>

      <Card>
        <CardHeader>
          <CardTitle className="flex items-center justify-between">
            <Amount zat={proposal.amount_zat} size="lg" />
            <span className="text-sm font-normal text-muted-foreground">лимит комиссии: <Amount zat={proposal.max_fee_zat} /></span>
          </CardTitle>
        </CardHeader>
        <CardContent className="space-y-2 text-sm">
          <p><span className="text-muted-foreground">Цель:</span> {proposal.purpose}</p>
          <p className="break-all"><span className="text-muted-foreground">Получатель:</span> <span className="mono text-xs">{proposal.recipient}</span></p>
          <p>
            <span className="text-muted-foreground">Голосование до</span> {formatDateTime(proposal.expires_at)}
            {timeLeft(proposal.expires_at) && <> (осталось {timeLeft(proposal.expires_at)})</>}
          </p>
          {proposal.txid && (
            <a href={explorerTxUrl(proposal.txid)} target="_blank" rel="noreferrer" className="inline-flex items-center gap-1 text-accent hover:underline">
              Транзакция {shortTxid(proposal.txid)}
              <ExternalLink className="size-3.5" />
            </a>
          )}
        </CardContent>
      </Card>

      <VotesSection fundId={fundId} proposalId={proposalId} isAuthor={isAuthor} canVote={canVote} version={proposal.version} />

      {(proposal.status === 'approved' || proposal.status === 'signing') && proposal.signing_session_id && (
        <SigningSection fundId={fundId} proposalId={proposalId} sessionId={proposal.signing_session_id} />
      )}

      {proposal.status === 'broadcast' && <Alert>Транзакция отправлена в сеть. Ждём подтверждений…</Alert>}
      {proposal.status === 'confirmed' && <Alert>Расход подтверждён сетью. Проверьте ленту фонда.</Alert>}
      {proposal.status === 'failed' && <Alert variant="destructive">Отправка не удалась, резерв возвращён в доступный баланс.</Alert>}
    </div>
  )
}

function VotesSection({ fundId, proposalId, isAuthor, canVote, version }: { fundId: string; proposalId: string; isAuthor: boolean; canVote: boolean; version: number }) {
  const proposalQuery = useQuery(proposalOptions(proposalId))
  const proposal = proposalQuery.data
  const invalidate = async () => {
    await queryClient.invalidateQueries({ queryKey: ['proposal', proposalId] })
    void queryClient.invalidateQueries({ queryKey: ['proposals'] })
    void queryClient.invalidateQueries({ queryKey: ['balance'] })
  }

  const approveMutation = useMutation({
    mutationFn: async () => {
      // Голос «за» = commitment, созданный на устройстве; nonces сохраняются до подписи
      const signer = await loadSigner()
      const keyShare = await getKeyShareOrDemo(fundId)
      const { nonces, commitment } = await signer.createCommitment(keyShare)
      await putNonces(fundId, proposalId, version, nonces)
      return castVote(proposalId, { decision: 'approve', commitment, proposal_version: version }, freshIdempotencyKey())
    },
    onSuccess: invalidate,
  })
  const rejectMutation = useMutation({
    mutationFn: () => castVote(proposalId, { decision: 'reject', proposal_version: version }, freshIdempotencyKey()),
    onSuccess: invalidate,
  })
  const cancelMutation = useMutation({
    mutationFn: () => cancelProposal(proposalId, version, freshIdempotencyKey()),
    onSuccess: invalidate,
  })

  if (!proposal) return <Skeleton className="h-40" />
  const votes = proposal.votes
  const approvePct = Math.round((votes.approvals / votes.eligible) * 100)
  const rejectPct = Math.round((votes.rejections / votes.eligible) * 100)

  return (
    <Card>
      <CardHeader>
        <CardTitle>Голосование</CardTitle>
        <p className="text-sm text-muted-foreground">
          «Разрешить» — это голос «за» и частичная подпись транзакции на вашем устройстве. Подпись не покидает браузер.
        </p>
      </CardHeader>
      <CardContent className="space-y-3">
        <div className="space-y-1.5">
          <div className="flex justify-between text-sm">
            <span className="text-success">За: {votes.approvals}</span>
            <span className="text-muted-foreground">порог {votes.threshold} из {votes.eligible}</span>
            <span className="text-destructive">Против: {votes.rejections}</span>
          </div>
          <div className="flex h-2 overflow-hidden rounded-full bg-muted">
            <div className="bg-success" style={{ width: `${approvePct}%` }} />
            <div className="bg-destructive" style={{ width: `${rejectPct}%` }} />
          </div>
        </div>

        {votes.my_decision && (
          <p className="text-sm text-muted-foreground">Вы уже голосовали: {votes.my_decision === 'approve' ? '«за»' : '«против»'}.</p>
        )}

        {canVote && (
          <div className="flex flex-wrap gap-2">
            <Button
              onClick={() => approveMutation.mutate()}
              disabled={approveMutation.isPending || votes.my_decision !== undefined}
            >
              <ThumbsUp />
              Разрешить
            </Button>
            <Button
              variant="outline"
              onClick={() => rejectMutation.mutate()}
              disabled={rejectMutation.isPending || votes.my_decision !== undefined}
            >
              <ThumbsDown />
              Против
            </Button>
            {isAuthor && (
              <Button variant="ghost" onClick={() => cancelMutation.mutate()} disabled={cancelMutation.isPending}>
                <X />
                Отменить заявку
              </Button>
            )}
          </div>
        )}

        {approveMutation.isError && <Alert variant="destructive">{errorText(approveMutation.error)}</Alert>}
        {rejectMutation.isError && <Alert variant="destructive">{errorText(rejectMutation.error)}</Alert>}
        {cancelMutation.isError && <Alert variant="destructive">{errorText(cancelMutation.error)}</Alert>}
        <p className="text-xs text-muted-foreground">Демо: пока signer-wasm не подключён, commitment создаёт демо-реализация на устройстве с тем же интерфейсом.</p>
      </CardContent>
    </Card>
  )
}

function SigningSection({ fundId, proposalId, sessionId }: { fundId: string; proposalId: string; sessionId: string }) {
  const sessionQuery = useQuery(signingSessionOptions(sessionId))
  const invalidateProposal = async () => {
    await queryClient.invalidateQueries({ queryKey: ['proposal'] })
    void queryClient.invalidateQueries({ queryKey: ['signing', sessionId] })
    void queryClient.invalidateQueries({ queryKey: ['transactions'] })
    void queryClient.invalidateQueries({ queryKey: ['balance'] })
  }

  const commitmentMutation = useMutation({
    mutationFn: async () => {
      const signer = await loadSigner()
      const keyShare = await getKeyShareOrDemo(fundId)
      const { nonces, commitment } = await signer.createCommitment(keyShare)
      await putNonces(fundId, proposalId, session.proposal_version, nonces)
      return submitCommitment(sessionId, { commitment }, freshIdempotencyKey())
    },
    onSuccess: invalidateProposal,
  })

  const shareMutation = useMutation({
    mutationFn: async () => {
      // Пакет отдаёт zcash-svc; браузер проверяет PCZT против заявки и подписывает
      const signer = await loadSigner()
      const keyShare = await getKeyShareOrDemo(fundId)
      const pkg = await queryClient.fetchQuery(signingPackageOptions(sessionId))
      const nonces = await takeNonces(fundId, proposalId, session.proposal_version)
      if (!nonces) {
        throw new Error('Nonces не найдены: сессия подписи для этого устройства потеряна')
      }
      const { signatureShare } = await signer.sign({
        keyShare,
        nonces,
        package: pkg.package,
        verificationPayload: pkg.verification_payload,
        approved: {
          network: 'testnet',
          outputs: [{ address: pkg.intent.recipient, amountZat: pkg.intent.amount_zat }],
          maxFeeZat: pkg.intent.max_fee_zat,
        },
      })
      return submitSignatureShare(sessionId, { signature_share: signatureShare }, freshIdempotencyKey())
    },
    onSuccess: invalidateProposal,
  })

  if (sessionQuery.isPending) return <Skeleton className="h-32" />
  if (sessionQuery.isError) return <Alert variant="destructive">{errorText(sessionQuery.error)}</Alert>
  const session = sessionQuery.data

  return (
    <Card>
      <CardHeader>
        <CardTitle>Подпись транзакции</CardTitle>
        <div className="flex items-center gap-2">
          <SigningStatusBadge status={session.status} />
          {timeLeft(session.deadline) && <span className="text-sm text-muted-foreground">дедлайн через {timeLeft(session.deadline)}</span>}
        </div>
      </CardHeader>
      <CardContent className="space-y-3 text-sm">
        <p>
          Получатель: <span className="mono text-xs">{session.intent.recipient}</span>, сумма{' '}
          <Amount zat={session.intent.amount_zat} />
        </p>
        {session.status === 'collecting_commitments' && (
          <div className="space-y-2">
            <Alert>Порог набран. Подтвердите участие в подписи — это второй шаг вашего «разрешить».</Alert>
            <Button onClick={() => commitmentMutation.mutate()} disabled={commitmentMutation.isPending || session.my_commitment_submitted}>
              {session.my_commitment_submitted ? 'Commitment отправлен' : 'Отправить commitment'}
            </Button>
            {commitmentMutation.isError && <Alert variant="destructive">{errorText(commitmentMutation.error)}</Alert>}
          </div>
        )}
        {session.status === 'collecting_shares' && (
          <div className="space-y-2">
            <Alert>Пакет подписи готов. Проверьте сумму и получателя, затем подпишите на устройстве.</Alert>
            <Button onClick={() => shareMutation.mutate()} disabled={shareMutation.isPending || session.my_share_submitted}>
              {session.my_share_submitted ? 'Подпись отправлена' : 'Подписать на устройстве'}
            </Button>
            {shareMutation.isError && <Alert variant="destructive">{errorText(shareMutation.error)}</Alert>}
          </div>
        )}
        {session.status === 'broadcast' && <p className="text-muted-foreground">Подписи собраны, транзакция в сети.</p>}
      </CardContent>
    </Card>
  )
}

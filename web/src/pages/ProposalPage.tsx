import { translate } from '../i18n/translate'
import { useMutation, useQuery } from '@tanstack/react-query'
import { Link, useParams } from '@tanstack/react-router'
import { BedDouble, Check, Clock3, KeyRound } from 'lucide-react'
import { BackLabel } from '../components/layout/PageHeader'
import { loanOptions, meOptions, membersOptions, potOptions, proposalOptions, signingSessionOptions, signingPackageOptions } from '../api/queries'
import { cancelProposal, castVote, submitCommitment, submitSignatureShare } from '../api/mutations'
import { freshIdempotencyKey } from '../api/idempotency'
import { queryClient } from '../app/query-client'
import { getKeyShareOrDemo, putNonces, takeNonces } from '../lib/keys/vault'
import { isDemoSigner, loadSigner } from '../lib/signer/signer'
import { getPendingShare, setPendingShare, settlePendingShare } from '../lib/keys/pending-share'
import { Avatar } from '../lib/avatars'
import { explorerTxUrl, formatDateTime, formatDayTime, timeLeft } from '../lib/dates'
import { errorText, isNotFound } from '../api/errors'
import { KeyShareGate } from '../components/keys/KeyShare'
import { ProposalStatusBadge } from '../components/status/StatusBadge'
import { Amount } from '../components/money/Amount'
import { BarFill } from '../components/money/ProgressBar'
import { Skeleton } from '../components/ui/feedback'
import { Pulse, SuccessCheck, Swap } from '../components/ui/motion'
import { EntityNotFound } from '../components/ui/not-found'
import { ErrorState, Loadable } from '../components/ui/states'
import { useFreshKeys } from '../lib/motion/hooks'
import { intentOutputs, kindNeedsSignature, outputsMatch, proposalKindLabel, proposalOutputs } from '../lib/proposals'
import type { components } from '../api/types.gen'
import { useFundFeed } from '../lib/ws/feed'
import { cn } from '../lib/utils'

type Proposal = components['schemas']['Proposal']
type Member = components['schemas']['Member']

const SIGNED_STAGES = [translate("Голосование"), translate("Подписание"), translate("Отправка"), translate("Подтверждено")] as const
// Переносы в копилку и списание долга подписи в сети не требуют
const UNSIGNED_STAGES = [translate("Голосование"), translate("Выполнено")] as const

function stageOf(status: string, signed: boolean): number {
  switch (status) {
    case 'approved':
    case 'signing':
      return 1
    case 'broadcast':
      return 2
    case 'confirmed':
      return signed ? 3 : 1
    default:
      return 0
  }
}

/** Итог для заявок, которые не дошли до сети. */
const CLOSED_TEXT: Partial<Record<Proposal['status'], { title: string; text: string }>> = {
  insufficient_funds: {
    title: translate("Не хватает средств"),
    text: translate("Голоса собраны, но свободного остатка мало. Пополните фонд: проверка повторится до конца срока голосования."),
  },
  rejected: { title: translate("Заявка отклонена"), text: translate("Порог голосов «за» недостижим. Деньги не списаны.") },
  cancelled: { title: translate("Заявка отменена"), text: translate("Автор отменил заявку. Деньги не списаны.") },
  expired: { title: translate("Голосование истекло"), text: translate("Порог не набран за отведённое время. Деньги не списаны.") },
  failed: { title: translate("Транзакция не удалась"), text: translate("Сеть не приняла транзакцию или подпись не собралась. Резерв возвращён в фонд.") },
}

/** Что сказать после подтверждения: у каждого вида заявки своё действие. */
const CONFIRMED_TEXT: Record<Proposal['kind'], { title: string; text: string }> = {
  spend: { title: translate("Расход подтверждён"), text: translate("Транзакция подтверждена сетью Zcash. Резерв списан окончательно.") },
  pot_transfer: { title: translate("Перевод выполнен"), text: translate("Деньги перенесены внутри фонда, сетевая транзакция не нужна.") },
  loan: { title: translate("Заём выдан"), text: translate("Транзакция подтверждена сетью. Долг заёмщика учтён в займах фонда.") },
  reimbursement: { title: translate("Возмещение выплачено"), text: translate("Транзакция подтверждена сетью Zcash.") },
  loan_writeoff: { title: translate("Долг списан"), text: translate("Остаток долга списан, гарантии покрыли потерю в порядке выдачи.") },
  closing: { title: translate("Выплата подтверждена"), text: translate("Деньги выплачены участникам, фонд закрыт.") },
}

/** Экран «Заявка» — разметка по макету: степпер этапов, карточка заявки, голоса по участникам, ваш голос. */
export function ProposalPage() {
  const { fundId, proposalId } = useParams({ from: '/shell/funds/$fundId/proposals/$proposalId' })
  const proposalQuery = useQuery(proposalOptions(proposalId))
  return (
    <Loadable pending={proposalQuery.isPending} skeleton={<ProposalSkeleton />}>
      {() => {
        if (proposalQuery.isSuccess && proposalQuery.data.fund_id === fundId) {
          return <ProposalView fundId={fundId} proposalId={proposalId} proposal={proposalQuery.data} />
        }
        if (proposalQuery.isSuccess || isNotFound(proposalQuery.error)) return <EntityNotFound fundId={fundId} title={translate("Заявка не найдена")} />
        return <ErrorState error={proposalQuery.error} onRetry={() => void proposalQuery.refetch()} />
      }}
    </Loadable>
  )
}

function ProposalSkeleton() {
  return (
    <div className="flex flex-wrap items-start gap-6">
      <div className="flex min-w-0 flex-[1_1_520px] flex-col gap-5">
        <Skeleton className="h-72 rounded-[20px]" />
        <Skeleton className="h-56 rounded-[20px]" />
      </div>
      <div className="flex w-full min-w-[280px] flex-col gap-[18px] lg:w-[360px] lg:flex-none">
        <Skeleton className="h-40 rounded-[20px]" />
        <Skeleton className="h-48 rounded-[20px]" />
      </div>
    </div>
  )
}

function ProposalView({ fundId, proposalId, proposal }: { fundId: string; proposalId: string; proposal: Proposal }) {
  const meQuery = useQuery(meOptions)
  const membersQuery = useQuery(membersOptions(fundId))
  const feed = useFundFeed(fundId)
  const signed = kindNeedsSignature(proposal.kind)
  const stages = signed ? SIGNED_STAGES : UNSIGNED_STAGES
  const stage = stageOf(proposal.status, signed)
  const myMember = membersQuery.data?.items.find((m) => m.user_id === meQuery.data?.id)
  const isAuthor = myMember !== undefined && proposal.author_member_id === myMember.id
  const canVote = myMember?.is_signer === true
  const memberVotes = feed.filter((e) => e.type === 'vote.cast' && e.data['proposal_id'] === proposalId)
  const authorMember = membersQuery.data?.items.find((m) => m.id === proposal.author_member_id)

  return (
    <div>
      <Link to="/funds/$fundId/proposals" params={{ fundId }} className="lnk enter-fade -mt-2 mb-[18px]">
        <BackLabel>{translate("К заявкам")}</BackLabel>
      </Link>
      <div className="flex flex-wrap items-start gap-6">
        <div className="stagger flex min-w-0 flex-[1_1_520px] flex-col gap-5">
          <div className="card !p-[26px_28px]">
            {/* Степпер этапов */}
            <div className="flex flex-wrap gap-2.5">
              {stages.map((label, index) => {
                const filled = index < stage || proposal.status === 'confirmed'
                const current = index === stage && proposal.status !== 'confirmed'
                return (
                  <div key={label} className="min-w-[110px] flex-[1_1_130px]">
                    <div
                      className="h-1.5 rounded-full transition-[background-color,opacity] duration-300 ease-out"
                      style={current ? { background: '#13804A', opacity: 0.45 } : { background: filled ? '#13804A' : '#D5DED7' }}
                    />
                    <div className={cn('mt-2 text-[13px] font-bold', filled || current ? 'text-[#14231C]' : 'text-[#5B6B62]')}>
                      {label}
                    </div>
                  </div>
                )
              })}
            </div>

            <div className="row mt-6 flex-wrap justify-between gap-3">
              <div className="row gap-[14px]">
                <div className="ic size-[52px]" style={{ background: '#FDE6D2', color: '#B54708' }}>
                  <BedDouble className="size-[26px]" strokeWidth={1.8} aria-hidden />
                </div>
                <div>
                  <h1 className="text-2xl font-extrabold tracking-[-0.01em]">{proposal.purpose}</h1>
                  <p className="mut mt-1 flex flex-wrap items-center gap-x-2 text-[14px]">
                    <span>{proposalKindLabel(proposal)}</span>
                    <span>·</span>
                    <span>{translate("Создал ")}{authorMember?.name ?? translate("участник")} · {formatDayTime(proposal.created_at)}
                    </span>
                    <ProposalStatusBadge status={proposal.status} />
                  </p>
                </div>
              </div>
              <div className="text-right">
                <Amount zat={signed ? -BigInt(proposal.amount_zat) : proposal.amount_zat} className="text-[28px] font-extrabold" />
              </div>
            </div>

            <ProposalDetails proposal={proposal} members={membersQuery.data?.items ?? []} />
          </div>
          <VotesCard proposalId={proposalId} memberVotes={memberVotes} myMember={myMember} />
        </div>
        <aside className="stagger flex w-full min-w-[280px] flex-col gap-[18px] lg:w-[360px] lg:flex-none">
          {canVote && (proposal.status === 'voting' || (signed && proposal.signing_session_id !== undefined && (proposal.status === 'approved' || proposal.status === 'signing'))) && (
            <KeyShareGate fundId={fundId} />
          )}
          <YourVoteCard
            fundId={fundId}
            proposalId={proposalId}
            version={proposal.version}
            status={proposal.status}
            kind={proposal.kind}
            myDecision={proposal.votes.my_decision}
            isAuthor={isAuthor}
            canVote={canVote}
          />
          {signed && proposal.status === 'voting' && (
            <div className="card">
              <div className="row gap-2.5 text-base font-extrabold">
                <KeyRound className="size-[22px] text-[#3A4A41]" strokeWidth={1.8} aria-hidden />{translate("Подписание")}</div>
              <p className="mut mt-2 text-[14px] leading-[1.55]">{translate("Начнётся после одобрения. Подписывают выбранные участники, ключи остаются в их браузерах.")}</p>
            </div>
          )}
          {signed && (proposal.status === 'approved' || proposal.status === 'signing') && proposal.signing_session_id && (
            <SigningCard fundId={fundId} proposal={proposal} sessionId={proposal.signing_session_id} />
          )}
          <MembersHistoryCard proposalId={proposalId} feed={feed} />
        </aside>
      </div>
    </div>
  )
}

function VotesCard({
  proposalId,
  memberVotes,
  myMember,
}: {
  proposalId: string
  memberVotes: ReturnType<typeof useFundFeed>
  myMember?: { id: string; name: string; user_id: string }
}) {
  const proposalQuery = useQuery(proposalOptions(proposalId))
  const membersQuery = useQuery(membersOptions(proposalQuery.data?.fund_id ?? ''))
  const votes = proposalQuery.data?.votes
  if (!votes) return null

  const decisionByMember = new Map<string, 'approve' | 'reject'>()
  for (const event of memberVotes) {
    decisionByMember.set(String(event.data['member_id']), event.data['decision'] === 'reject' ? 'reject' : 'approve')
  }
  if (votes.my_decision && myMember) decisionByMember.set(myMember.id, votes.my_decision)

  const approvedCount = votes.approvals
  const progress = Math.min(100, Math.round((votes.approvals / Math.max(votes.threshold, 1)) * 100))
  // Сервер отдаёт только счётчики: «ждём голос» честно показывать, когда известны все отданные голоса
  const canShowPending = proposalQuery.data?.status === 'voting' && decisionByMember.size >= votes.approvals + votes.rejections

  return (
    <section className="card !p-[24px_28px_10px]">
      <div className="row justify-between">
        <h2 className="text-xl font-extrabold">{translate("Голоса")}</h2>
        <b className="text-[#13683A]">
          <Pulse value={approvedCount}>{approvedCount}</Pulse>{translate(" из ")}{votes.threshold}{translate(" нужных")}</b>
      </div>
      <div
        role="img"
        aria-label={translate("Собрано {0} голосов из {1}", approvedCount, votes.threshold)}
        className="mt-[14px] h-2.5 overflow-hidden rounded-full bg-[#E6ECE7]"
      >
        <BarFill percent={progress} />
      </div>
      <div className="mt-2.5">
        {(membersQuery.data?.items ?? []).filter((member) => member.is_signer).map((member) => {
          const decision = decisionByMember.get(member.id)
          return (
            <div key={member.id} className="row sep flex-wrap py-[13px]">
              <Avatar name={member.name} size="sm" className="!h-10 !w-10 !text-[13px]" />
              <div className="min-w-0 flex-[1_1_140px] text-[15px] font-bold">
                {member.name}
                {member.id === proposalQuery.data?.author_member_id && translate(" (автор)")}
              </div>
              {decision ? (
                <Swap value={decision} className="pill">
                  <Check className="size-[14px]" strokeWidth={2.4} />
                  {decision === 'approve' ? translate("Одобрил") : translate("Отклонил")}
                </Swap>
              ) : (
                canShowPending && (
                  <Swap value="wait" className="pill bg-[#ECEFEC] text-[#3A4A41]">
                    <Clock3 className="size-[14px]" strokeWidth={2.4} />{translate("Ждём голос")}</Swap>
                )
              )}
            </div>
          )
        })}
      </div>
    </section>
  )
}

function MembersHistoryCard({ proposalId, feed }: { proposalId: string; feed: ReturnType<typeof useFundFeed> }) {
  const events = feed
    .filter((e) => e.data['proposal_id'] === proposalId)
    .slice(0, 8)
    .reverse()
  const fresh = useFreshKeys(events.map((e) => e.id), 'tail')
  const labels: Record<string, string> = {
    'proposal.created': translate("Заявка создана"),
    'vote.cast': translate("Голос отдан"),
    'proposal.approved': translate("Заявка одобрена"),
    'proposal.rejected': translate("Заявка отклонена"),
    'signing.package_ready': translate("Пакет подписи готов"),
    'tx.broadcast': translate("Транзакция отправлена"),
    'tx.confirmed': translate("Транзакция подтверждена"),
    'tx.failed': translate("Транзакция не удалась"),
  }
  return (
    <section className="card">
      <h2 className="text-base font-extrabold">{translate("История заявки")}</h2>
      <ol className="mt-[14px] flex list-none flex-col gap-[14px] p-0 text-[14px]">
        {events.length === 0 && <li className="mut">{translate("События появятся здесь по мере голосования.")}</li>}
        {events.map((event) => (
          <li key={event.id} className={cn('row flex items-start gap-3', fresh.has(event.id) && 'enter')}>
            <span
              className={cn(
                'mt-1.5 size-2.5 flex-none rounded-full',
                event.type === 'tx.failed' || event.type === 'proposal.rejected' ? 'bg-[#A5200F]' : 'bg-[#13804A]',
              )}
            />
            <span>
              <b>{labels[event.type] ?? event.type}</b>
              <br />
              <span className="mut">{formatDayTime(event.occurred_at)}</span>
            </span>
          </li>
        ))}
      </ol>
    </section>
  )
}

function YourVoteCard(props: Parameters<typeof YourVoteCardBody>[0]) {
  // Смена этапа заявки (голосование → порог набран → подтверждена) проявляется, а не мигает
  return (
    <Swap as="div" value={props.status}>
      <YourVoteCardBody {...props} />
    </Swap>
  )
}

function YourVoteCardBody({
  fundId,
  proposalId,
  version,
  status,
  kind,
  myDecision,
  isAuthor,
  canVote,
}: {
  fundId: string
  proposalId: string
  version: number
  status: Proposal['status']
  kind: Proposal['kind']
  myDecision?: 'approve' | 'reject'
  isAuthor: boolean
  canVote: boolean
}) {
  const invalidate = async () => {
    await queryClient.invalidateQueries({ queryKey: ['proposal', proposalId] })
    void queryClient.invalidateQueries({ queryKey: ['proposals'] })
    void queryClient.invalidateQueries({ queryKey: ['balance'] })
  }

  const approveMutation = useMutation({
    mutationFn: async () => {
      const signer = await loadSigner()
      const keyShare = await getKeyShareOrDemo(fundId, isDemoSigner)
      const { nonces, commitment } = await signer.createCommitment(keyShare)
      await putNonces(fundId, proposalId, version, nonces)
      return castVote(proposalId, { decision: 'approve', commitment, proposal_version: version }, freshIdempotencyKey())
    },
    onSuccess: invalidate,
    onError: invalidate,
  })
  const rejectMutation = useMutation({
    mutationFn: () => castVote(proposalId, { decision: 'reject', proposal_version: version }, freshIdempotencyKey()),
    onSuccess: invalidate,
    onError: invalidate,
  })
  const cancelMutation = useMutation({
    mutationFn: () => cancelProposal(proposalId, version, freshIdempotencyKey()),
    onSuccess: invalidate,
    onError: invalidate,
  })

  if (status !== 'voting') {
    if (status === 'approved' || status === 'signing')
      return (
        <div className="card" style={{ background: '#FFF6EF', borderColor: '#F6DFCF' }}>
          <h2 className="text-[18px] font-extrabold">{translate("Порог набран")}</h2>
          <p className="mt-1.5 text-[14px] leading-[1.5] text-[#5A3A12]">{translate("Голоса собраны. Идёт сбор подписей на устройствах выбранных участников.")}</p>
        </div>
      )
    if (status === 'confirmed')
      return (
        <div className="card">
          <h2 className="text-[18px] font-extrabold text-[#13683A]">{CONFIRMED_TEXT[kind].title}</h2>
          <p className="mut mt-1.5 text-[14px]">{CONFIRMED_TEXT[kind].text}</p>
        </div>
      )
    const closed = CLOSED_TEXT[status]
    if (!closed) return null
    return (
      <div className="card">
        <h2 className="text-[18px] font-extrabold">{closed.title}</h2>
        <p className="mut mt-1.5 text-[14px]">{closed.text}</p>
      </div>
    )
  }

  return (
    <div className="card" style={{ background: '#FFF6EF', borderColor: '#F6DFCF' }}>
      <h2 className="flex items-center gap-2 text-[18px] font-extrabold">{translate("Ваш голос")}{myDecision && <SuccessCheck label={translate("Голос принят")} />}
      </h2>
      <p className="mt-1.5 text-[14px] leading-[1.5] text-[#5A3A12]">
        {myDecision
          ? translate("Вы уже голосовали. Решение нельзя изменить.")
          : canVote
            ? translate("Вы ещё не голосовали. Решение нельзя изменить.")
            : translate("Голосуют только подписанты фонда. Вы видите заявку без права голоса.")}
      </p>
      {!myDecision && canVote && (
        <div className="mt-4 flex gap-2.5">
          <button
            type="button"
            onClick={() => approveMutation.mutate()}
            disabled={approveMutation.isPending}
            className="btn btn-bg min-h-[50px] flex-1"
          >
            <Check className="size-5" strokeWidth={2.4} />{translate("Одобрить")}</button>
          <button
            type="button"
            onClick={() => rejectMutation.mutate()}
            disabled={rejectMutation.isPending}
            className="btn btn-bo min-h-[50px] flex-1"
          >
            <svg width="20" height="20" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2.2" strokeLinecap="round" aria-hidden>
              <path d="M6 6l12 12M18 6 6 18" />
            </svg>{translate("Отклонить")}</button>
        </div>
      )}
      {approveMutation.isError && <p className="shake mt-2 text-sm text-destructive">{errorText(approveMutation.error)}</p>}
      {rejectMutation.isError && <p className="shake mt-2 text-sm text-destructive">{errorText(rejectMutation.error)}</p>}
      {isAuthor && (
        <button
          type="button"
          onClick={() => cancelMutation.mutate()}
          disabled={cancelMutation.isPending}
          className="lnk mt-3 !text-[13px]"
        >{translate("Отменить заявку")}</button>
      )}
      {cancelMutation.isError && <p className="shake mt-2 text-sm text-destructive">{errorText(cancelMutation.error)}</p>}
    </div>
  )
}

function SigningCard({ fundId, proposal, sessionId }: { fundId: string; proposal: Proposal; sessionId: string }) {
  const proposalId = proposal.id
  const sessionQuery = useQuery(signingSessionOptions(sessionId))
  const commitmentMutation = useMutation({
    mutationFn: async () => {
      const signer = await loadSigner()
      const keyShare = await getKeyShareOrDemo(fundId, isDemoSigner)
      const { nonces, commitment } = await signer.createCommitment(keyShare)
      await putNonces(fundId, proposalId, session.proposal_version, nonces)
      return submitCommitment(sessionId, { commitment }, freshIdempotencyKey())
    },
    onSuccess: async () => {
      await queryClient.invalidateQueries({ queryKey: ['proposal', proposalId] })
      void queryClient.invalidateQueries({ queryKey: ['signing', sessionId] })
    },
  })
  const shareMutation = useMutation({
    mutationFn: async () => {
      let ready = getPendingShare(sessionId)
      if (!ready) {
        const signer = await loadSigner()
        const keyShare = await getKeyShareOrDemo(fundId, isDemoSigner)
        const pkg = await queryClient.fetchQuery(signingPackageOptions(sessionId))
        // Подписываем то, что участник видел в заявке, а не то, что прислал сервер
        const outputs = proposalOutputs(proposal)
        const maxFeeZat = proposal.max_fee_zat
        if (maxFeeZat === undefined || maxFeeZat !== pkg.intent.max_fee_zat || !outputsMatch(outputs, intentOutputs(pkg.intent))) {
          throw new Error(translate("Пакет подписи не совпадает с заявкой: подпись отменена"))
        }
        const nonces = await takeNonces(fundId, proposalId, session.proposal_version)
        if (!nonces) throw new Error(translate("Данные этой сессии подписи не найдены"))
        const { signatureShare } = await signer.sign({
          keyShare, nonces, package: pkg.package, verificationPayload: pkg.verification_payload,
          approved: { network: 'testnet', outputs, maxFeeZat },
        }).finally(() => nonces.fill(0))
        ready = { signatureShare, idempotencyKey: freshIdempotencyKey() }
        setPendingShare(sessionId, ready.signatureShare, ready.idempotencyKey)
      }
      try {
        const result = await submitSignatureShare(sessionId, { signature_share: ready.signatureShare }, ready.idempotencyKey)
        settlePendingShare(sessionId)
        return result
      } catch (error) {
        settlePendingShare(sessionId, error)
        throw error
      }
    },
    onSuccess: async () => {
      await queryClient.invalidateQueries({ queryKey: ['proposal', proposalId] })
      void queryClient.invalidateQueries({ queryKey: ['signing', sessionId] })
      void queryClient.invalidateQueries({ queryKey: ['balance'] })
    },
  })

  if (sessionQuery.isPending) return <Skeleton className="h-32 rounded-[20px]" />
  if (sessionQuery.isError) return <div className="card text-destructive">{errorText(sessionQuery.error)}</div>
  const session = sessionQuery.data

  return (
    <div className="card">
      <div className="row gap-2.5 text-base font-extrabold">
        <svg width="22" height="22" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round" aria-hidden>
          <circle cx="8" cy="15" r="4" />
          <path d="m11 12 9-9M16 7l3 3M14 9l2 2" />
        </svg>{translate("Подписание")}</div>
      <p className="mut mt-2 text-[14px] leading-[1.55]">
        {session.status === 'collecting_commitments' && translate("Подтвердите участие: пакет собирается из commitments выбранных подписантов.")}
        {session.status === 'collecting_shares' && translate("Пакет готов. Подпишите на устройстве — ключ не покидает браузер.")}
        {session.status === 'broadcast' && translate("Подписи собраны, транзакция в сети.")}
        {session.status === 'failed' && translate("Сессия не удалась.")}
        {!['collecting_commitments', 'collecting_shares', 'broadcast', 'failed'].includes(session.status) && translate("Ожидание…")}
      </p>
      {session.status === 'collecting_commitments' && (
        <button type="button" onClick={() => commitmentMutation.mutate()} disabled={commitmentMutation.isPending || session.my_commitment_submitted} className="btn btn-bg mt-3 w-full">
          {session.my_commitment_submitted ? translate("Commitment отправлен") : translate("Отправить commitment")}
        </button>
      )}
      {session.status === 'collecting_shares' && (
        <button type="button" onClick={() => shareMutation.mutate()} disabled={shareMutation.isPending || session.my_share_submitted} className="btn btn-bg mt-3 w-full">
          {session.my_share_submitted ? translate("Подпись отправлена") : translate("Подписать на устройстве")}
        </button>
      )}
      {commitmentMutation.isError && <p className="shake mt-2 text-sm text-destructive">{errorText(commitmentMutation.error)}</p>}
      {shareMutation.isError && <p className="shake mt-2 text-sm text-destructive">{errorText(shareMutation.error)}</p>}
    </div>
  )
}

function DetailRow({ label, children }: { label: string; children: React.ReactNode }) {
  return (
    <div className="row sep flex-wrap items-start justify-between gap-5 py-[13px] text-[15px]">
      <span className="mut flex-none">{label}</span>
      <span className="min-w-0 text-right">{children}</span>
    </div>
  )
}

/** Поля заявки по виду: адрес и комиссия, выходы выплаты, копилка, заёмщик, заём. */
function ProposalDetails({ proposal, members }: { proposal: Proposal; members: Member[] }) {
  const potId = proposal.pot_id ?? proposal.source_pot_id
  const potQuery = useQuery({ ...potOptions(potId ?? ''), enabled: potId !== undefined })
  const loanQuery = useQuery({ ...loanOptions(proposal.loan_id ?? ''), enabled: proposal.loan_id !== undefined })
  const nameOf = (memberId: string) => members.find((m) => m.id === memberId)?.name ?? translate("Участник")
  const outputs = proposalOutputs(proposal)

  return (
    <div className="mt-3">
      {outputs.length === 1 && outputs[0] && (
        <DetailRow label={translate("Получатель")}>
          <b className="mono break-all text-[13px]">{outputs[0].address}</b>
        </DetailRow>
      )}
      {outputs.length > 1 &&
        proposal.outputs?.map((output) => (
          <DetailRow key={output.member_id} label={nameOf(output.member_id)}>
            <b className="mono break-all text-[13px]">{output.address}</b>
            <Amount zat={output.amount_zat} fiat="inline" className="mut block text-[13px]" />
          </DetailRow>
        ))}
      {proposal.kind === 'pot_transfer' && (
        <DetailRow label={translate("Копилка")}>
          <b>
            {proposalKindLabel(proposal)}
            {potQuery.data && ` «${potQuery.data.name}»`}
          </b>
        </DetailRow>
      )}
      {proposal.kind === 'spend' && potId && (
        <DetailRow label={translate("Источник")}>
          <b>{potQuery.data ? translate("Копилка «{0}»", potQuery.data.name) : translate("Копилка")}</b>
        </DetailRow>
      )}
      {proposal.kind === 'loan' && proposal.borrower_member_id && (
        <DetailRow label={translate("Заёмщик")}>
          <b>{nameOf(proposal.borrower_member_id)}</b>
        </DetailRow>
      )}
      {proposal.kind === 'loan' && proposal.due_at && (
        <DetailRow label={translate("Вернуть до")}>
          <b>{formatDateTime(proposal.due_at)}</b>
        </DetailRow>
      )}
      {proposal.kind === 'reimbursement' && (
        <DetailRow label={translate("Получатель возмещения")}>
          <b>{nameOf(proposal.payee_member_id ?? proposal.author_member_id)}</b>
        </DetailRow>
      )}
      {proposal.kind === 'loan_writeoff' && (
        <DetailRow label={translate("Заём")}>
          <b>
            {loanQuery.data ? (
              <>
                {nameOf(loanQuery.data.borrower_member_id)}{translate(", остаток ")}<Amount zat={loanQuery.data.outstanding_zat} fiat="inline" className="text-base font-bold" />
              </>
            ) : (
              translate("Заём фонда")
            )}
          </b>
        </DetailRow>
      )}
      {proposal.max_fee_zat !== undefined && (
        <DetailRow label={translate("Комиссия (максимум)")}>
          <Amount zat={proposal.max_fee_zat} fiat="inline" className="text-base font-bold" />
        </DetailRow>
      )}
      <DetailRow label={translate("Голосование до")}>
        <b>
          {formatDayTime(proposal.expires_at)}
          {timeLeft(proposal.expires_at) && <span className="mut ml-2 font-normal">{translate("(осталось ")}{timeLeft(proposal.expires_at)})</span>}
        </b>
      </DetailRow>
      {proposal.txid && (
        <DetailRow label={translate("Транзакция")}>
          <a
            href={explorerTxUrl(proposal.txid)}
            target="_blank"
            rel="noreferrer"
            className="mono break-all text-[13px] text-[#13683A] hover:underline"
          >
            {proposal.txid}
          </a>
        </DetailRow>
      )}
    </div>
  )
}

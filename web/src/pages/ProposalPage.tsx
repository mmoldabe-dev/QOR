import { useMutation, useQuery } from '@tanstack/react-query'
import { useParams } from '@tanstack/react-router'
import { BedDouble, Check, Clock3 } from 'lucide-react'
import { meOptions, membersOptions, proposalOptions, signingSessionOptions, signingPackageOptions } from '../api/queries'
import { cancelProposal, castVote, submitCommitment, submitSignatureShare } from '../api/mutations'
import { freshIdempotencyKey } from '../api/idempotency'
import { queryClient } from '../app/query-client'
import { getKeyShareOrDemo, putNonces, takeNonces } from '../lib/keys/vault'
import { loadSigner } from '../lib/signer/signer'
import { Avatar } from '../lib/avatars'
import { formatDateTime, timeLeft } from '../lib/dates'
import { formatRubApprox, formatZec } from '../lib/money'
import { useFundFeed } from '../lib/ws/feed'
import { cn } from '../lib/utils'

const STAGES = ['Голосование', 'Подписание', 'Отправка', 'Подтверждено'] as const

function stageOf(status: string): number {
  switch (status) {
    case 'voting':
    case 'insufficient_funds':
      return 0
    case 'approved':
    case 'signing':
      return 1
    case 'broadcast':
      return 2
    case 'confirmed':
      return 3
    default:
      return 0
  }
}

/** Экран «Заявка» — разметка по макету: степпер этапов, карточка заявки, голоса по участникам, ваш голос. */
export function ProposalPage() {
  const { fundId, proposalId } = useParams({ from: '/funds/$fundId/proposals/$proposalId' })
  const proposalQuery = useQuery(proposalOptions(proposalId))
  const meQuery = useQuery(meOptions)
  const membersQuery = useQuery(membersOptions(fundId))
  const feed = useFundFeed(fundId)

  if (proposalQuery.isPending) return <div className="card h-72" />
  if (proposalQuery.isError) return <div className="card text-destructive">{proposalQuery.error.message}</div>

  const proposal = proposalQuery.data
  const stage = stageOf(proposal.status)
  const myMember = membersQuery.data?.items.find((m) => m.user_id === meQuery.data?.id)
  const isAuthor = myMember !== undefined && proposal.author_member_id === myMember.id
  const memberVotes = feed.filter((e) => e.type === 'vote.cast' && e.data['proposal_id'] === proposalId)
  const authorMember = membersQuery.data?.items.find((m) => m.id === proposal.author_member_id)

  return (
    <div className="space-y-[18px]">
      {/* Степпер этапов */}
      <div className="card !p-[26px_28px]">
        <div className="flex flex-wrap gap-2.5">
          {STAGES.map((label, index) => {
            const filled = index < stage || proposal.status === 'confirmed'
            const current = index === stage && proposal.status !== 'confirmed'
            return (
              <div key={label} className="min-w-[110px] flex-[1_1_130px]">
                <div
                  className="h-1.5 rounded-full"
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
              <BedDouble className="size-[26px]" strokeWidth={1.8} />
            </div>
            <div>
              <h1 className="text-2xl font-extrabold tracking-[-0.01em]">{proposal.purpose}</h1>
              <p className="mut mt-1 text-[14px]">
                Создал {authorMember?.name ?? 'участник'} · {formatDateTime(proposal.created_at)}
              </p>
            </div>
          </div>
          <div className="text-right">
            <div className="text-[28px] font-extrabold">{'\u2212'}{formatZec(proposal.amount_zat, { trimTrailingZeros: true })} ZEC</div>
            <div className="mut text-[14px]">{formatRubApprox(proposal.amount_zat)}</div>
          </div>
        </div>

        <div className="mt-3">
          <div className="row sep flex-wrap items-start justify-between gap-5 py-[13px] text-[15px]">
            <span className="mut flex-none">Получатель</span>
            <b className="mono min-w-0 break-all text-right text-[13px]">{proposal.recipient}</b>
          </div>
          <div className="row sep flex-wrap items-start justify-between gap-5 py-[13px] text-[15px]">
            <span className="mut flex-none">Комиссия (максимум)</span>
            <b>{formatZec(proposal.max_fee_zat, { trimTrailingZeros: true })} ZEC</b>
          </div>
          <div className="row sep flex-wrap items-start justify-between gap-5 py-[13px] text-[15px]">
            <span className="mut flex-none">Голосование до</span>
            <b>
              {formatDateTime(proposal.expires_at)}
              {timeLeft(proposal.expires_at) && <span className="mut ml-2 font-normal">(осталось {timeLeft(proposal.expires_at)})</span>}
            </b>
          </div>
          {proposal.txid && (
            <div className="row sep flex-wrap items-start justify-between gap-5 py-[13px] text-[15px]">
              <span className="mut flex-none">Транзакция</span>
              <a
                href={`https://explorer.testnet.zec.rocks/tx/${proposal.txid}`}
                target="_blank"
                rel="noreferrer"
                className="mono break-all text-right text-[13px] text-[#13683A] hover:underline"
              >
                {proposal.txid}
              </a>
            </div>
          )}
        </div>
      </div>

      <div className="flex flex-wrap items-start gap-[18px]">
        <div className="min-w-0 flex-[1_1_560px] space-y-[18px]">
          <VotesCard proposalId={proposalId} memberVotes={memberVotes} myMember={myMember} />
          <MembersHistoryCard proposalId={proposalId} feed={feed} />
        </div>
        <aside className="flex w-full min-w-[280px] flex-col gap-[18px] lg:w-[360px] lg:flex-none">
          <YourVoteCard
            fundId={fundId}
            proposalId={proposalId}
            version={proposal.version}
            status={proposal.status}
            myDecision={proposal.votes.my_decision}
            isAuthor={isAuthor}
          />
          {(proposal.status === 'approved' || proposal.status === 'signing') && proposal.signing_session_id && (
            <SigningCard fundId={fundId} proposalId={proposalId} sessionId={proposal.signing_session_id} />
          )}
          {isAuthor && proposal.status === 'voting' && <CancelCard proposalId={proposalId} version={proposal.version} />}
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
  const progress = Math.round((votes.approvals / Math.max(votes.eligible, 1)) * 100)

  return (
    <section className="card !p-[24px_28px_10px]">
      <div className="row justify-between">
        <h2 className="text-xl font-extrabold">Голоса</h2>
        <b className="text-[#13683A]">
          {approvedCount} из {votes.threshold} нужных
        </b>
      </div>
      <div
        role="img"
        aria-label={`Собрано ${approvedCount} голосов из ${votes.threshold}`}
        className="mt-[14px] h-2.5 overflow-hidden rounded-full bg-[#E6ECE7]"
      >
        <div className="h-full rounded-full bg-[#13804A]" style={{ width: `${progress}%` }} />
      </div>
      <div className="mt-2.5">
        {(membersQuery.data?.items ?? []).map((member) => {
          const decision = decisionByMember.get(member.id)
          return (
            <div key={member.id} className="row sep flex-wrap py-[13px]">
              <Avatar name={member.name} size="sm" className="!h-10 !w-10 !text-[13px]" />
              <div className="min-w-0 flex-[1_1_140px] text-[15px] font-bold">
                {member.name}
                {member.id === proposalQuery.data?.author_member_id && ' (автор)'}
              </div>
              {decision ? (
                <span className="pill">
                  <Check className="size-[14px]" strokeWidth={2.4} />
                  {decision === 'approve' ? 'Одобрил' : 'Отклонил'}
                </span>
              ) : (
                <span className="pill bg-[#ECEFEC] text-[#3A4A41]">
                  <Clock3 className="size-[14px]" strokeWidth={2.4} />
                  Ждём голос
                </span>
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
  const labels: Record<string, string> = {
    'proposal.created': 'Заявка создана',
    'vote.cast': 'Голос отдан',
    'proposal.approved': 'Заявка одобрена',
    'proposal.rejected': 'Заявка отклонена',
    'signing.package_ready': 'Пакет подписи готов',
    'tx.broadcast': 'Транзакция отправлена',
    'tx.confirmed': 'Транзакция подтверждена',
    'tx.failed': 'Транзакция не удалась',
  }
  return (
    <section className="card">
      <h2 className="text-base font-extrabold">История заявки</h2>
      <ol className="mt-[14px] flex list-none flex-col gap-[14px] p-0 text-[14px]">
        {events.length === 0 && <li className="mut">События появятся здесь по мере голосования.</li>}
        {events.map((event) => (
          <li key={event.id} className="row flex items-start gap-3">
            <span
              className={cn(
                'mt-1.5 size-2.5 flex-none rounded-full',
                event.type === 'tx.failed' || event.type === 'proposal.rejected' ? 'bg-[#A5200F]' : 'bg-[#13804A]',
              )}
            />
            <span>
              <b>{labels[event.type] ?? event.type}</b>
              <br />
              <span className="mut">{formatDateTime(event.occurred_at)}</span>
            </span>
          </li>
        ))}
      </ol>
    </section>
  )
}

function YourVoteCard({
  fundId,
  proposalId,
  version,
  status,
  myDecision,
  isAuthor,
}: {
  fundId: string
  proposalId: string
  version: number
  status: string
  myDecision?: 'approve' | 'reject'
  isAuthor: boolean
}) {
  const invalidate = async () => {
    await queryClient.invalidateQueries({ queryKey: ['proposal', proposalId] })
    void queryClient.invalidateQueries({ queryKey: ['proposals'] })
    void queryClient.invalidateQueries({ queryKey: ['balance'] })
  }

  const approveMutation = useMutation({
    mutationFn: async () => {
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

  if (status !== 'voting') {
    if (status === 'approved' || status === 'signing')
      return (
        <div className="card" style={{ background: '#FFF6EF', borderColor: '#F6DFCF' }}>
          <h2 className="text-[18px] font-extrabold">Порог набран</h2>
          <p className="mt-1.5 text-[14px] leading-[1.5] text-[#5A3A12]">
            Голоса собраны. Идёт сбор подписей на устройствах выбранных участников.
          </p>
        </div>
      )
    if (status === 'confirmed')
      return (
        <div className="card">
          <h2 className="text-[18px] font-extrabold text-[#13683A]">Расход подтверждён</h2>
          <p className="mut mt-1.5 text-[14px]">Транзакция подтверждена сетью Zcash. Резерв списан окончательно.</p>
        </div>
      )
    return null
  }

  return (
    <div className="card" style={{ background: '#FFF6EF', borderColor: '#F6DFCF' }}>
      <h2 className="text-[18px] font-extrabold">Ваш голос</h2>
      <p className="mt-1.5 text-[14px] leading-[1.5] text-[#5A3A12]">
        {myDecision ? 'Вы уже голосовали. Решение нельзя изменить.' : 'Вы ещё не голосовали. Решение нельзя изменить.'}
      </p>
      {!myDecision && (
        <div className="mt-4 flex gap-2.5">
          <button
            type="button"
            onClick={() => approveMutation.mutate()}
            disabled={approveMutation.isPending}
            className="btn btn-bg min-h-[50px] flex-1"
          >
            <Check className="size-5" strokeWidth={2.4} />
            Одобрить
          </button>
          <button
            type="button"
            onClick={() => rejectMutation.mutate()}
            disabled={rejectMutation.isPending}
            className="btn btn-bo min-h-[50px] flex-1"
          >
            <svg width="20" height="20" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2.2" strokeLinecap="round" aria-hidden>
              <path d="M6 6l12 12M18 6 6 18" />
            </svg>
            Отклонить
          </button>
        </div>
      )}
      {approveMutation.isError && <p className="mt-2 text-sm text-destructive">{approveMutation.error.message}</p>}
      {rejectMutation.isError && <p className="mt-2 text-sm text-destructive">{rejectMutation.error.message}</p>}
      {isAuthor && (
        <button
          type="button"
          onClick={() => cancelMutation.mutate()}
          disabled={cancelMutation.isPending}
          className="lnk mt-3 !text-[13px]"
        >
          Отменить заявку
        </button>
      )}
      {cancelMutation.isError && <p className="mt-2 text-sm text-destructive">{cancelMutation.error.message}</p>}
    </div>
  )
}

function SigningCard({ fundId, proposalId, sessionId }: { fundId: string; proposalId: string; sessionId: string }) {
  const sessionQuery = useQuery(signingSessionOptions(sessionId))
  const commitmentMutation = useMutation({
    mutationFn: async () => {
      const signer = await loadSigner()
      const keyShare = await getKeyShareOrDemo(fundId)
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
      const signer = await loadSigner()
      const keyShare = await getKeyShareOrDemo(fundId)
      const pkg = await queryClient.fetchQuery(signingPackageOptions(sessionId))
      const nonces = await takeNonces(fundId, proposalId, session.proposal_version)
      if (!nonces) throw new Error('Nonces не найдены: сессия подписи потеряна')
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
    onSuccess: async () => {
      await queryClient.invalidateQueries({ queryKey: ['proposal', proposalId] })
      void queryClient.invalidateQueries({ queryKey: ['signing', sessionId] })
      void queryClient.invalidateQueries({ queryKey: ['balance'] })
    },
  })

  if (sessionQuery.isPending) return <div className="card h-32" />
  if (sessionQuery.isError) return <div className="card text-destructive">{sessionQuery.error.message}</div>
  const session = sessionQuery.data

  return (
    <div className="card">
      <div className="row gap-2.5 text-base font-extrabold">
        <svg width="22" height="22" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round" aria-hidden>
          <circle cx="8" cy="15" r="4" />
          <path d="m11 12 9-9M16 7l3 3M14 9l2 2" />
        </svg>
        Подписание
      </div>
      <p className="mut mt-2 text-[14px] leading-[1.55]">
        {session.status === 'collecting_commitments' && 'Подтвердите участие: пакет собирается из commitments выбранных подписантов.'}
        {session.status === 'collecting_shares' && 'Пакет готов. Подпишите на устройстве — ключ не покидает браузер.'}
        {session.status === 'broadcast' && 'Подписи собраны, транзакция в сети.'}
        {session.status === 'failed' && 'Сессия не удалась.'}
        {!['collecting_commitments', 'collecting_shares', 'broadcast', 'failed'].includes(session.status) && 'Ожидание…'}
      </p>
      {session.status === 'collecting_commitments' && (
        <button type="button" onClick={() => commitmentMutation.mutate()} disabled={commitmentMutation.isPending || session.my_commitment_submitted} className="btn btn-bg mt-3 w-full">
          {session.my_commitment_submitted ? 'Commitment отправлен' : 'Отправить commitment'}
        </button>
      )}
      {session.status === 'collecting_shares' && (
        <button type="button" onClick={() => shareMutation.mutate()} disabled={shareMutation.isPending || session.my_share_submitted} className="btn btn-bg mt-3 w-full">
          {session.my_share_submitted ? 'Подпись отправлена' : 'Подписать на устройстве'}
        </button>
      )}
      {commitmentMutation.isError && <p className="mt-2 text-sm text-destructive">{commitmentMutation.error.message}</p>}
      {shareMutation.isError && <p className="mt-2 text-sm text-destructive">{shareMutation.error.message}</p>}
    </div>
  )
}

function CancelCard({ proposalId, version }: { proposalId: string; version: number }) {
  const mutation = useMutation({
    mutationFn: () => cancelProposal(proposalId, version, freshIdempotencyKey()),
    onSuccess: async () => {
      await queryClient.invalidateQueries({ queryKey: ['proposal', proposalId] })
    },
  })
  return (
    <button type="button" onClick={() => mutation.mutate()} disabled={mutation.isPending} className="lnk w-full !justify-center !text-[13px]">
      {mutation.isPending ? 'Отменяем…' : 'Отменить заявку'}
    </button>
  )
}

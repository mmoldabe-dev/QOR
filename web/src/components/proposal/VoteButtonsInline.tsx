import { useMutation, useQueryClient } from '@tanstack/react-query'
import { Check, X } from 'lucide-react'
import { useLocation, useNavigate } from '@tanstack/react-router'
import { errorText } from '../../api/errors'
import { castVote } from '../../api/mutations'
import { freshIdempotencyKey } from '../../api/idempotency'
import { getKeyShareOrDemo, putNonces } from '../../lib/keys/vault'
import { loadSigner } from '../../lib/signer/signer'
import { cn } from '../../lib/utils'

/**
 * Инлайн-голосование по макету: ✓ = голос «за» + commitment (создаётся на устройстве),
 * ✗ = против. Гость уходит на вход. После голоса карточки обновляются по WS и инвалидации.
 */
export function VoteButtonsInline({
  fundId,
  proposalId,
  version,
  guest,
  className,
}: {
  fundId: string
  proposalId: string
  version: number
  guest: boolean
  className?: string
}) {
  const navigate = useNavigate()
  const location = useLocation()
  const queryClientRef = useQueryClient()

  const vote = useMutation({
    mutationFn: async (decision: 'approve' | 'reject') => {
      if (decision === 'approve') {
        // Голос «за» = commitment, созданный на устройстве (signer.d.ts)
        const signer = await loadSigner()
        const keyShare = await getKeyShareOrDemo(fundId)
        const { nonces, commitment } = await signer.createCommitment(keyShare)
        await putNonces(fundId, proposalId, version, nonces)
        return castVote(
          proposalId,
          { decision: 'approve', commitment, proposal_version: version },
          freshIdempotencyKey(),
        )
      }
      return castVote(proposalId, { decision: 'reject', proposal_version: version }, freshIdempotencyKey())
    },
    onSuccess: async () => {
      await queryClientRef.invalidateQueries({ queryKey: ['proposals'] })
      void queryClientRef.invalidateQueries({ queryKey: ['balance'] })
    },
  })

  const act = (decision: 'approve' | 'reject') => {
    if (guest) {
      void navigate({ to: '/login', search: { redirect: location.href } })
      return
    }
    vote.mutate(decision)
  }

  return (
    <>
      <span className={cn('row shrink-0', className)} style={{ gap: 10 }}>
        <button
          type="button"
          aria-label="Одобрить"
          title="Разрешить: голос «за» и подпись на устройстве"
          onClick={() => act('approve')}
          disabled={vote.isPending}
          style={{ width: 56, height: 44, borderRadius: 14, background: '#D7F0DE', color: '#13683A', display: 'grid', placeItems: 'center' }}
        >
          <Check className="size-6" strokeWidth={2.4} />
        </button>
        <button
          type="button"
          aria-label="Отклонить"
          title="Против"
          onClick={() => act('reject')}
          disabled={vote.isPending}
          style={{ width: 56, height: 44, borderRadius: 14, background: '#ECEFEC', color: '#3A4A41', display: 'grid', placeItems: 'center' }}
        >
          <X className="size-[22px]" strokeWidth={2.2} />
        </button>
      </span>
      {vote.isError && (
        <span role="alert" className="basis-full text-right text-[13px] text-destructive">
          {errorText(vote.error)}
        </span>
      )}
    </>
  )
}

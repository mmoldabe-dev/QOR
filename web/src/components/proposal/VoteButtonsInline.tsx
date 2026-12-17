import { useMutation, useQueryClient } from '@tanstack/react-query'
import { Check, X } from 'lucide-react'
import { useLocation, useNavigate } from '@tanstack/react-router'
import { castVote } from '../../api/mutations'
import { freshIdempotencyKey } from '../../api/idempotency'
import { signerStub } from '../../lib/signer-stub'
import { cn } from '../../lib/utils'

/**
 * Инлайн-голосование как в макете: ✓ = голос «за» + commitment, ✗ = против.
 * Гость уходит на вход. После голоса карточки обновляются по WS и инвалидации.
 */
export function VoteButtonsInline({
  proposalId,
  version,
  guest,
  className,
}: {
  proposalId: string
  version: number
  guest: boolean
  className?: string
}) {
  const navigate = useNavigate()
  const location = useLocation()
  const queryClientRef = useQueryClient()

  const vote = useMutation({
    mutationFn: (decision: 'approve' | 'reject') =>
      castVote(
        proposalId,
        decision === 'approve'
          ? { decision: 'approve', commitment: signerStub.makeCommitment(), proposal_version: version }
          : { decision: 'reject', proposal_version: version },
        freshIdempotencyKey(),
      ),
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
    <span className={cn('flex shrink-0 gap-1.5', className)}>
      <button
        type="button"
        aria-label="Разрешить"
        title="Разрешить: голос «за» и подпись на устройстве"
        onClick={() => act('approve')}
        disabled={vote.isPending}
        className="grid size-8 place-items-center rounded-full bg-success/15 text-success transition-colors hover:bg-success/25 disabled:opacity-50"
      >
        <Check className="size-4" />
      </button>
      <button
        type="button"
        aria-label="Против"
        title="Против"
        onClick={() => act('reject')}
        disabled={vote.isPending}
        className="grid size-8 place-items-center rounded-full bg-destructive/10 text-destructive transition-colors hover:bg-destructive/20 disabled:opacity-50"
      >
        <X className="size-4" />
      </button>
    </span>
  )
}

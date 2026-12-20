import { translate } from '../../i18n/translate'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { Check, X } from 'lucide-react'
import { useLocation, useNavigate } from '@tanstack/react-router'
import { errorText } from '../../api/errors'
import { castVote } from '../../api/mutations'
import { freshIdempotencyKey } from '../../api/idempotency'
import { getKeyShareOrDemo, putNonces } from '../../lib/keys/vault'
import { isDemoSigner, loadSigner } from '../../lib/signer/signer'
import { cn } from '../../lib/utils'
import { Spinner } from '../ui/feedback'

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
        const keyShare = await getKeyShareOrDemo(fundId, isDemoSigner)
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

  const deciding = vote.isPending ? vote.variables : null

  const act = (decision: 'approve' | 'reject') => {
    if (guest) {
      void navigate({ to: '/login', search: { redirect: location.href } })
      return
    }
    vote.mutate(decision)
  }

  return (
    <>
      <span className={cn('row shrink-0 !gap-2.5 max-md:!gap-1.5', className)}>
        <button
          type="button"
          aria-label={translate("Одобрить")}
          title={translate("Разрешить: голос «за» и подпись на устройстве")}
          onClick={() => act('approve')}
          disabled={vote.isPending}
          className="grid h-11 w-14 place-items-center rounded-[14px] bg-[#D7F0DE] text-[#13683A] outline-offset-2 transition-[scale,opacity,filter] duration-150 hover:brightness-95 active:scale-95 focus-visible:outline-2 focus-visible:outline-ring disabled:opacity-60 max-md:size-10 max-md:rounded-xl"
        >
          {deciding === 'approve' ? <Spinner className="size-6 text-[#13683A] max-md:size-5" /> : <Check className="size-6 max-md:size-5" strokeWidth={2.4} aria-hidden />}
        </button>
        <button
          type="button"
          aria-label={translate("Отклонить")}
          title={translate("Против")}
          onClick={() => act('reject')}
          disabled={vote.isPending}
          className="grid h-11 w-14 place-items-center rounded-[14px] bg-[#ECEFEC] text-[#3A4A41] outline-offset-2 transition-[scale,opacity,filter] duration-150 hover:brightness-95 active:scale-95 focus-visible:outline-2 focus-visible:outline-ring disabled:opacity-60 max-md:size-10 max-md:rounded-xl"
        >
          {deciding === 'reject' ? <Spinner className="size-[22px] text-[#3A4A41] max-md:size-5" /> : <X className="size-[22px] max-md:size-5" strokeWidth={2.2} aria-hidden />}
        </button>
      </span>
      {vote.isError && (
        <span role="alert" className="shake basis-full text-right text-[13px] text-destructive">
          {errorText(vote.error)}
        </span>
      )}
    </>
  )
}

import { useMutation } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import { ApiError, errorText } from '../../api/errors'
import { freshIdempotencyKey } from '../../api/idempotency'
import type { components } from '../../api/types.gen'
import { queryClient } from '../../app/query-client'

type Proposal = components['schemas']['Proposal']

/** Создание заявки: после успеха обновляет связанные списки и открывает заявку. */
export function useCreateProposal(fundId: string, create: (idempotencyKey: string) => Promise<Proposal>) {
  const navigate = useNavigate()
  return useMutation({
    mutationFn: () => create(freshIdempotencyKey()),
    onSuccess: async (proposal) => {
      await Promise.all([
        queryClient.invalidateQueries({ queryKey: ['proposals', fundId] }),
        queryClient.invalidateQueries({ queryKey: ['balance', fundId] }),
        queryClient.invalidateQueries({ queryKey: ['pots', fundId] }),
      ])
      void navigate({ to: '/funds/$fundId/proposals/$proposalId', params: { fundId, proposalId: proposal.id } })
    },
  })
}

export function serverFieldError(error: unknown, code: string): string | undefined {
  return error instanceof ApiError && error.code === code ? errorText(error) : undefined
}


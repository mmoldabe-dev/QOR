import { translate } from '../i18n/translate'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { Link, useNavigate, useSearch } from '@tanstack/react-router'
import { useState } from 'react'
import { acceptInvite } from '../api/mutations'
import { freshIdempotencyKey } from '../api/idempotency'
import { ApiError, errorText, problemMessage } from '../api/errors'
import { Alert, Spinner } from '../components/ui/feedback'

/** Экран «Приглашение в фонд» — по макету: центрированная карточка с аватаром фонда. */
export function AcceptInvitePage() {
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  const search = useSearch({ from: '/invites/accept' })
  const [token] = useState(search.token ?? '')

  const mutation = useMutation({
    mutationFn: (value: string) => acceptInvite(value, freshIdempotencyKey()),
    onSuccess: async (accepted) => {
      await queryClient.invalidateQueries({ queryKey: ['funds'] })
      void navigate({ to: '/funds/$fundId', params: { fundId: accepted.fund_id } })
    },
  })

  return (
    <div className="grid min-h-dvh place-items-center bg-[#F4F7F4] px-6 py-10" style={{ background: 'linear-gradient(#EAF4EC,#F4F7F4)' }}>
      <div className="enter w-full max-w-[460px] text-center">
        <Link to="/" className="inline-flex min-h-11 items-center">
          <span className="row gap-3">
            <span aria-hidden className="grid size-[38px] place-items-center rounded-xl bg-[#0F6B45]">
              <svg width="22" height="22" viewBox="0 0 24 24" fill="none" stroke="#fff" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round">
                <path d="M12 3 4 6v6c0 5 3.4 8 8 9 4.6-1 8-4 8-9V6z" />
                <path d="m9 12 2 2 4-4" />
              </svg>
            </span>
            <span className="text-[20px] font-extrabold tracking-[-0.01em]">QOR</span>
          </span>
        </Link>

        <div className="card mt-7 !p-[36px_32px]">
          <div className="flex justify-center">
            <span aria-hidden className="relative size-24 flex-none overflow-hidden rounded-[28px] bg-gradient-to-b from-[#9CC8E6] via-[#DCEBF4] to-white">
              <svg viewBox="0 0 72 72" width="100%" height="100%" className="absolute inset-0">
                <polygon points="0,72 22,30 34,44 48,22 72,60 72,72" fill="#4F7F9A" />
                <polygon points="22,30 15,42 22,38 28,44" fill="#fff" />
                <polygon points="48,22 40,36 48,32 54,38" fill="#fff" />
                <polygon points="0,72 0,58 14,50 30,72" fill="#2E6B4F" />
                <polygon points="30,72 50,56 72,66 72,72" fill="#2E6B4F" />
              </svg>
            </span>
          </div>
          <p className="mut mt-[22px] text-[15px]">{translate("Вас приглашают в общий фонд")}</p>
          <h1 className="mt-1.5 text-[30px] font-extrabold tracking-[-0.02em]">{translate("Приглашение в фонд")}</h1>
          <div className="mt-4 flex flex-wrap justify-center gap-2">
            <span className="pill">{translate("Роль: участник")}</span>
            <span className="pill bg-[#EEF2EF] text-[#3A4A41]">{translate("Одноразовая ссылка")}</span>
          </div>
          <p className="mut mt-5 text-[14px] leading-[1.55]">{translate("После принятия вы сможете смотреть баланс, голосовать за расходы и создавать заявки. Чтобы стать подписантом, нужно пройти церемонию создания ключа.")}</p>
          <button
            type="button"
            onClick={() => mutation.mutate(token)}
            disabled={mutation.isPending || !token}
            className="btn btn-bg mt-[26px] w-full !min-h-[52px]"
          >
            {mutation.isPending && <Spinner />}{translate("Принять приглашение")}</button>
          <Link to="/" className="btn btn-bo mt-2.5 w-full !min-h-[52px]">{translate("Не сейчас")}</Link>
          {mutation.isError && (
            <Alert variant="destructive" className="mt-4">
              {mutation.error instanceof ApiError && (mutation.error.status === 404 || mutation.error.status === 410)
                ? problemMessage('invite_unavailable')
                : errorText(mutation.error)}
            </Alert>
          )}
          {!token && <p className="mut mt-4 text-[13px]">{translate("Ссылка неполная: в адресе нет токена приглашения.")}</p>}
        </div>
      </div>
    </div>
  )
}

import { useMutation, useQuery } from '@tanstack/react-query'
import { Link, useParams } from '@tanstack/react-router'
import { useState } from 'react'
import { Check, Clock3 } from 'lucide-react'
import { fundOptions, keygenSessionOptions } from '../api/queries'
import { keygenFinalize, keygenRound1, keygenRound2 } from '../api/mutations'
import { freshIdempotencyKey } from '../api/idempotency'
import { errorText } from '../api/errors'
import { queryClient } from '../app/query-client'
import { Avatar } from '../lib/avatars'
import { loadSigner } from '../lib/signer/signer'
import { downloadBackup, saveKeyShare } from '../lib/keys/vault'
import { Alert, Spinner } from '../components/ui/feedback'
import { cn } from '../lib/utils'

const STAGES = ['Приглашения', 'Раунд 1', 'Раунд 2', 'Готово'] as const

/** Экран «Создание ключа» — церемония DKG по макету: степпер, участники, действия раундов. */
export function KeygenPage() {
  const { fundId } = useParams({ from: '/funds/$fundId/keygen' })
  const fundQuery = useQuery(fundOptions(fundId))
  const fund = fundQuery.data
  const sessionQuery = useQuery({
    ...keygenSessionOptions(fund?.keygen_session_id ?? ''),
    enabled: fund?.keygen_session_id !== undefined && fund?.keygen_session_id !== null,
  })
  const [password, setPassword] = useState('')
  const [error, setError] = useState<string | null>(null)

  const session = sessionQuery.data
  const stage = session ? (session.status === 'completed' ? 4 : session.status === 'finalizing' || session.status === 'registering_wallet' ? 3 : session.status === 'round2' ? 3 : session.status === 'round1' ? 2 : 1) : 1

  const runRound = async (
    action: () => Promise<unknown>,
    invalidateKeys: string[][],
  ) => {
    try {
      setError(null)
      await action()
      for (const key of invalidateKeys) {
        await queryClient.invalidateQueries({ queryKey: [...key] })
      }
    } catch (e) {
      setError(errorText(e))
    }
  }

  const round1Mutation = useMutation({
    mutationFn: async () => {
      if (!session) throw new Error('Нет сессии')
      const signer = await loadSigner()
      const result = await signer.keygenRound1({
        keygenSessionId: session.id,
        fundId: session.fund_id,
        threshold: session.threshold,
        myMemberId: session.participants[0]?.member_id ?? '',
        participants: session.participants.map((p) => ({ memberId: p.member_id, identifier: p.identifier })),
      })
      return runRound(
        () => keygenRound1(session.id, { public_package: result.publicPackage, transport_public_key: result.transportPublicKey }, freshIdempotencyKey()),
        [['keygen', session.id], ['fund', session.fund_id]],
      )
    },
  })

  const round2Mutation = useMutation({
    mutationFn: async () => {
      if (!session) throw new Error('Нет сессии')
      const signer = await loadSigner()
      const result = await signer.keygenRound2({
        state: new Uint8Array(),
        participants: session.participants.map((p) => ({
          memberId: p.member_id,
          identifier: p.identifier,
          round1Package: p.round1_package ?? '',
          transportPublicKey: p.transport_public_key ?? '',
        })),
      })
      return runRound(
        () =>
          keygenRound2(
            session.id,
            { packages: result.packages.map((p) => ({ recipient_member_id: p.recipientMemberId, encrypted_package: p.encryptedPackage })) },
            freshIdempotencyKey(),
          ),
        [['keygen', session.id]],
      )
    },
  })

  const finalizeMutation = useMutation({
    mutationFn: async () => {
      if (!session) throw new Error('Нет сессии')
      const signer = await loadSigner()
      const result = await signer.keygenFinalize({ state: new Uint8Array(), received: session.my_received_packages.map((p) => ({ senderMemberId: p.sender_member_id, encryptedPackage: p.encrypted_package })) })
      // Доля ключа шифруется паролем и сохраняется в этом браузере (этап 2)
      if (password.length < 12) {
        throw new Error('Пароль для доли ключа: минимум 12 символов')
      }
      await saveKeyShare(session.fund_id, result.keyShare, password)
      return runRound(
        () => keygenFinalize(session.id, { group_public_package: result.groupPublicPackage }, freshIdempotencyKey()),
        [['keygen', session.id], ['fund', session.fund_id], ['funds']],
      )
    },
    onError: (e) => setError(errorText(e)),
  })

  const pending = round1Mutation.isPending || round2Mutation.isPending || finalizeMutation.isPending

  return (
    <div>
      <Link to="/funds/$fundId" params={{ fundId }} className="row mb-6 items-center gap-4">
        <span aria-hidden className="relative size-[72px] flex-none overflow-hidden rounded-[20px] bg-gradient-to-b from-[#9CC8E6] via-[#DCEBF4] to-white">
          <svg viewBox="0 0 72 72" width="100%" height="100%" className="absolute inset-0">
            <polygon points="0,72 22,30 34,44 48,22 72,60 72,72" fill="#4F7F9A" />
            <polygon points="22,30 15,42 22,38 28,44" fill="#fff" />
            <polygon points="48,22 40,36 48,32 54,38" fill="#fff" />
            <polygon points="0,72 0,58 14,50 30,72" fill="#2E6B4F" />
            <polygon points="30,72 50,56 72,66 72,72" fill="#2E6B4F" />
          </svg>
        </span>
        <div>
          <h2 className="text-[30px] font-extrabold tracking-[-0.02em]">{fund?.name ?? 'Фонд'}</h2>
          <p className="mut mt-1 text-[15px]">Ожидает создания ключа</p>
        </div>
        <ChevronRightLazy />
      </Link>

      <div className="flex flex-wrap items-start gap-6">
        <div className="card min-w-0 flex-[1_1_480px] p-7">
          <div className="flex flex-wrap gap-2.5">
            {STAGES.map((label, index) => {
              const filled = index < stage
              const current = index === stage - 1
              return (
                <div key={label} className="min-w-[100px] flex-[1_1_120px]">
                  <div
                    className="h-1.5 rounded-full"
                    style={current ? { background: '#13804A' } : { background: filled ? '#13804A' : '#D5DED7' }}
                  />
                  <div className={cn('mt-2 text-[13px] font-bold', filled || current ? 'text-[#14231C]' : 'text-[#5B6B62]')}>
                    {index + 1}. {label}
                  </div>
                </div>
              )
            })}
          </div>

          <h2 className="mt-7 text-[22px] font-extrabold">Создание ключа: {session?.status === 'completed' ? 'завершено' : `раунд ${stage}`}</h2>
          <p className="mut mt-2 text-[15px] leading-[1.55]">
            Каждый участник создаёт свою долю ключа в браузере и отправляет открытую часть.
            Секретная доля остаётся только у вас.
          </p>

          <div className="mt-3">
            {(session?.participants ?? []).map((p) => {
              const sent = p.round1_package !== undefined
              return (
                <div key={p.member_id} className="row sep flex-wrap py-[14px]">
                  <Avatar name={p.member_id} size="md" className="!h-11 !w-11 !text-[14px]" />
                  <div className="min-w-0 flex-[1_1_180px] text-base font-bold">{p.member_id.slice(0, 8)}…</div>
                  <span className={cn('pill', sent ? '' : 'bg-[#ECEFEC] text-[#3A4A41]')}>
                    {sent ? (
                      <>
                        <Check className="size-[14px]" strokeWidth={2.4} />
                        Отправлено
                      </>
                    ) : (
                      <>
                        <Clock3 className="size-[14px]" strokeWidth={2.4} />
                        Ожидает
                      </>
                    )}
                  </span>
                </div>
              )
            })}
          </div>

          {session && session.status !== 'completed' && (
            <div className="mt-5 space-y-3">
              {session.status === 'round1' && (
                <button type="button" className="btn btn-bg w-full !min-h-[50px]" onClick={() => void round1Mutation.mutateAsync()} disabled={pending}>
                  {round1Mutation.isPending && <Spinner />}
                  Отправить пакет раунда 1
                </button>
              )}
              {session.status === 'round2' && (
                <button type="button" className="btn btn-bg w-full !min-h-[50px]" onClick={() => void round2Mutation.mutateAsync()} disabled={pending}>
                  {round2Mutation.isPending && <Spinner />}
                  Отправить пакеты раунда 2
                </button>
              )}
              {(session.status === 'finalizing' || session.status === 'registering_wallet') && (
                <div className="space-y-3">
                  <div>
                    <label className="l" htmlFor="share-password">
                      Пароль доли ключа (минимум 12 символов)
                    </label>
                    <input
                      id="share-password"
                      type="password"
                      className="f"
                      placeholder="Придумайте пароль для шифрования доли"
                      value={password}
                      onChange={(e) => setPassword(e.target.value)}
                    />
                  </div>
                  <button type="button" className="btn btn-bg w-full !min-h-[50px]" onClick={() => void finalizeMutation.mutateAsync()} disabled={pending || password.length < 12}>
                    {finalizeMutation.isPending && <Spinner />}
                    Завершить церемонию и сохранить долю
                  </button>
                </div>
              )}
            </div>
          )}

          {session?.status === 'completed' && (
            <div className="mt-5 space-y-3">
              <div className="row gap-2.5 rounded-2xl border border-[#CDE6D5] bg-[#F0F9F3] p-4 text-[15px] font-bold text-[#0F5C3A]">
                <Check className="size-5" strokeWidth={2.4} />
                Ключ создан, фонд активен. Доля сохранена в этом браузере.
              </div>
              <div className="flex flex-wrap gap-3">
                <button type="button" onClick={() => void downloadBackup(session.fund_id, fund?.name)} className="btn btn-bo">
                  Скачать бэкап доли
                </button>
                <Link to="/funds/$fundId" params={{ fundId }} className="btn btn-bg">
                  Открыть фонд
                </Link>
              </div>
              <p className="mut text-[13px]">Бэкап содержит зашифрованную долю. Nonces в него не входят. Храните файл в безопасном месте.</p>
            </div>
          )}

          {!session && fund?.status === 'keygen' && (
            <Alert>Церемония ещё не начата. Запустите её на экране фонда.</Alert>
          )}

          {error && <Alert variant="destructive" className="mt-4">{error}</Alert>}
        </div>
      </div>
    </div>
  )
}

function ChevronRightLazy() {
  return (
    <svg width="24" height="24" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round" aria-hidden className="text-[#3A4A41]">
      <path d="m6 9 6 6 6-6" />
    </svg>
  )
}

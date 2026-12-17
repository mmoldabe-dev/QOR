import { useMutation, useQuery } from '@tanstack/react-query'
import { Link, useParams } from '@tanstack/react-router'
import { useState } from 'react'
import { Check, Clock3 } from 'lucide-react'
import { fundOptions, keygenSessionOptions, meOptions, membersOptions } from '../api/queries'
import { keygenFinalize, keygenRound1, keygenRound2 } from '../api/mutations'
import { freshIdempotencyKey } from '../api/idempotency'
import { errorText } from '../api/errors'
import { queryClient } from '../app/query-client'
import { Avatar } from '../lib/avatars'
import { loadSigner } from '../lib/signer/signer'
import { downloadBackup, saveKeyShare, unlockKeyShare } from '../lib/keys/vault'
import { clearKeygenState, getKeygenState, setKeygenState } from '../lib/keys/keygen-state'
import { Alert, Spinner } from '../components/ui/feedback'
import { SuccessCheck, Swap } from '../components/ui/motion'
import { cn } from '../lib/utils'

const STAGES = ['Приглашения', 'Раунд 1', 'Раунд 2', 'Готово'] as const

/** Экран «Создание ключа» — церемония DKG по макету: степпер, участники, действия раундов. */
export function KeygenPage() {
  const { fundId } = useParams({ from: '/shell/funds/$fundId/keygen' })
  const fundQuery = useQuery(fundOptions(fundId))
  const fund = fundQuery.data
  const sessionQuery = useQuery({
    ...keygenSessionOptions(fund?.keygen_session_id ?? ''),
    enabled: fund?.keygen_session_id !== undefined && fund?.keygen_session_id !== null,
  })
  const meQuery = useQuery(meOptions)
  const membersQuery = useQuery(membersOptions(fundId))
  const [password, setPassword] = useState('')
  const [error, setError] = useState<string | null>(null)

  const session = sessionQuery.data
  const members = membersQuery.data?.items ?? []
  const myMember = members.find((m) => m.user_id === meQuery.data?.id)
  const nameOf = (memberId: string) => members.find((m) => m.id === memberId)?.name ?? 'Участник'
  // После завершения фонд active и сессию уже не отдаёт: готовность читаем по статусу фонда
  const done = session?.status === 'completed' || (fund !== undefined && fund.status !== 'keygen')
  const stage = done ? 4 : session ? (session.status === 'finalizing' || session.status === 'registering_wallet' ? 3 : session.status === 'round2' ? 3 : session.status === 'round1' ? 2 : 1) : 1

  /** true, если сервер принял шаг: только тогда промежуточное состояние можно стереть. */
  const runRound = async (action: () => Promise<unknown>, invalidateKeys: string[][]): Promise<boolean> => {
    try {
      setError(null)
      await action()
      for (const key of invalidateKeys) {
        await queryClient.invalidateQueries({ queryKey: [...key] })
      }
      return true
    } catch (e) {
      setError(errorText(e))
      return false
    }
  }

  const round1Mutation = useMutation({
    mutationFn: async () => {
      if (!session || !myMember) throw new Error('Нет сессии')
      const signer = await loadSigner()
      const result = await signer.keygenRound1({
        keygenSessionId: session.id,
        fundId: session.fund_id,
        threshold: session.threshold,
        myMemberId: myMember.id,
        participants: session.participants.map((p) => ({ memberId: p.member_id, identifier: p.identifier })),
      })
      setKeygenState(session.id, result.state)
      return runRound(
        () => keygenRound1(session.id, { public_package: result.publicPackage, transport_public_key: result.transportPublicKey }, freshIdempotencyKey()),
        [['keygen', session.id], ['fund', session.fund_id]],
      )
    },
    onError: (e) => setError(errorText(e)),
  })

  const round2Mutation = useMutation({
    mutationFn: async () => {
      if (!session) throw new Error('Нет сессии')
      const state = getKeygenState(session.id)
      if (!state) throw new Error('Состояние раунда 1 потеряно после перезагрузки страницы: попросите владельца перезапустить церемонию')
      const signer = await loadSigner()
      const result = await signer.keygenRound2({
        state,
        participants: session.participants.map((p) => ({
          memberId: p.member_id,
          identifier: p.identifier,
          round1Package: p.round1_package ?? '',
          transportPublicKey: p.transport_public_key ?? '',
        })),
      })
      setKeygenState(session.id, result.state)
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
    onError: (e) => setError(errorText(e)),
  })

  const finalizeMutation = useMutation({
    mutationFn: async () => {
      if (!session) throw new Error('Нет сессии')
      if (password.length < 12) {
        throw new Error('Пароль для доли ключа: минимум 12 символов')
      }
      const state = getKeygenState(session.id)
      if (!state) throw new Error('Состояние церемонии потеряно после перезагрузки страницы: попросите владельца перезапустить церемонию')
      const signer = await loadSigner()
      const result = await signer.keygenFinalize({
        state,
        received: session.my_received_packages.map((p) => ({ senderMemberId: p.sender_member_id, encryptedPackage: p.encrypted_package })),
      })
      // Доля шифруется паролем и сохраняется в этом браузере до отправки результата на сервер
      await saveKeyShare(session.fund_id, result.keyShare, password)
      await unlockKeyShare(session.fund_id, password)
      const accepted = await runRound(
        () => keygenFinalize(session.id, { group_public_package: result.groupPublicPackage }, freshIdempotencyKey()),
        [['keygen', session.id], ['fund', session.fund_id], ['funds']],
      )
      if (accepted) clearKeygenState(session.id)
    },
    onError: (e) => setError(errorText(e)),
  })

  const pending = round1Mutation.isPending || round2Mutation.isPending || finalizeMutation.isPending

  return (
    <div>
      <div className="flex flex-wrap items-start gap-6">
        <div className="card enter min-w-0 flex-[1_1_480px] p-7">
          <div className="flex flex-wrap gap-2.5">
            {STAGES.map((label, index) => {
              const filled = index < stage
              const current = index === stage - 1
              return (
                <div key={label} className="min-w-[100px] flex-[1_1_120px]">
                  <div
                    className="h-1.5 rounded-full transition-[background-color] duration-300 ease-out"
                    style={current ? { background: '#13804A' } : { background: filled ? '#13804A' : '#D5DED7' }}
                  />
                  <div className={cn('mt-2 text-[13px] font-bold', filled || current ? 'text-[#14231C]' : 'text-[#5B6B62]')}>
                    {index + 1}. {label}
                  </div>
                </div>
              )
            })}
          </div>

          <h2 className="mt-7 text-[22px] font-extrabold">Создание ключа: {done ? 'завершено' : `раунд ${stage}`}</h2>
          <p className="mut mt-2 text-[15px] leading-[1.55]">
            Каждый участник создаёт свою долю ключа в браузере и отправляет открытую часть.
            Секретная доля остаётся только у вас.
          </p>

          <div className="mt-3">
            {(session?.participants ?? []).map((p) => {
              const sent = p.round1_package !== undefined
              return (
                <div key={p.member_id} className="row sep flex-wrap py-[14px]">
                  <Avatar name={nameOf(p.member_id)} size="md" className="!h-11 !w-11 !text-[14px]" />
                  <div className="min-w-0 flex-[1_1_180px] text-base font-bold">
                    {nameOf(p.member_id)}
                    {p.member_id === myMember?.id && ' (вы)'}
                  </div>
                  <Swap value={sent} className={cn('pill', sent ? '' : 'bg-[#ECEFEC] text-[#3A4A41]')}>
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
                  </Swap>
                </div>
              )
            })}
          </div>

          {session && !done && (
            <div className="mt-5 space-y-3">
              {session.status === 'round1' && !session.my_round1_submitted && (
                <button type="button" className="btn btn-bg w-full !min-h-[50px]" onClick={() => void round1Mutation.mutateAsync()} disabled={pending}>
                  {round1Mutation.isPending && <Spinner />}
                  Отправить пакет раунда 1
                </button>
              )}
              {session.status === 'round2' && !session.my_round2_submitted && (
                <button type="button" className="btn btn-bg w-full !min-h-[50px]" onClick={() => void round2Mutation.mutateAsync()} disabled={pending}>
                  {round2Mutation.isPending && <Spinner />}
                  Отправить пакеты раунда 2
                </button>
              )}
              {((session.status === 'round1' && session.my_round1_submitted) ||
                (session.status === 'round2' && session.my_round2_submitted) ||
                (session.status === 'finalizing' && session.my_finalized) ||
                session.status === 'registering_wallet') && (
                <Alert>
                  {session.status === 'registering_wallet' ? 'Все подтвердили результат, создаём кошелёк фонда…' : 'Ваша часть готова. Ждём остальных участников.'}
                </Alert>
              )}
              {(session.status === 'finalizing' && !session.my_finalized) && (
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

          {done && (
            <div className="enter mt-5 space-y-3">
              <div className="row gap-2.5 rounded-2xl border border-[#CDE6D5] bg-[#F0F9F3] p-4 text-[15px] font-bold text-[#0F5C3A]">
                <SuccessCheck className="size-6 flex-none" label="Ключ создан" />
                Ключ создан, фонд активен. Доля сохранена в этом браузере.
              </div>
              <div className="flex flex-wrap gap-3">
                <button type="button" onClick={() => void downloadBackup(fundId, fund?.name)} className="btn btn-bo">
                  Скачать бэкап доли
                </button>
                <Link to="/funds/$fundId" params={{ fundId }} className="btn btn-bg">
                  Открыть фонд
                </Link>
              </div>
              <p className="mut text-[13px]">Бэкап содержит зашифрованную долю. Nonces в него не входят. Храните файл в безопасном месте.</p>
            </div>
          )}

          {!session && !done && (
            <Alert>Церемония ещё не начата. Запустите её на экране фонда.</Alert>
          )}

          {error && <Alert variant="destructive" className="mt-4">{error}</Alert>}
        </div>
      </div>
    </div>
  )
}

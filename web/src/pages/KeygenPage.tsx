import { translate } from '../i18n/translate'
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
import { isDemoSigner, loadSigner } from '../lib/signer/signer'
import { downloadBackup, saveKeyShare, unlockKeyShare } from '../lib/keys/vault'
import { acknowledgeBackup, clearBackupAcknowledgement, isBackupAcknowledged } from '../lib/keys/backup-ack'
import { KeyShareWarning } from '../components/keys/KeyShareWarning'
import { useFreshKeyShareStatus } from '../components/keys/KeyShare'
import { beginKeygenProgress, clearKeygenState, getKeygenProgress, replaceKeygenState } from '../lib/keys/keygen-state'
import { Alert, Spinner } from '../components/ui/feedback'
import { SuccessCheck, Swap } from '../components/ui/motion'
import { cn } from '../lib/utils'

const STAGES = [translate("Приглашения"), translate("Раунд 1"), translate("Раунд 2"), translate("Готово")] as const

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
  const [passwordRepeat, setPasswordRepeat] = useState('')
  const [understood, setUnderstood] = useState(false)
  const [comparedSessionId, setComparedSessionId] = useState<string>()
  const [backupDownloaded, setBackupDownloaded] = useState(false)
  const [backupAck, setBackupAck] = useState(() => isBackupAcknowledged(fundId))
  const shareStatus = useFreshKeyShareStatus(fundId)
  const [error, setError] = useState<string | null>(null)

  const session = sessionQuery.data
  const progress = session && getKeygenProgress(session.id)
  const safetyCode = progress?.round2?.payload.safetyCode
  const codeCompared = session !== undefined && comparedSessionId === session.id
  const readyToSubmit = progress?.finalize !== undefined && (isDemoSigner || backupAck)
  const members = membersQuery.data?.items ?? []
  const myMember = members.find((m) => m.user_id === meQuery.data?.id)
  const nameOf = (memberId: string) => members.find((m) => m.id === memberId)?.name ?? translate("Участник")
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
      if (!session || !myMember) throw new Error(translate("Нет сессии"))
      const local = getKeygenProgress(session.id) ?? beginKeygenProgress(session.id)
      if (!local.round1) {
        const signer = await loadSigner()
        const { state, ...payload } = await signer.keygenRound1({
          keygenSessionId: session.id,
          fundId: session.fund_id,
          threshold: session.threshold,
          myMemberId: myMember.id,
          participants: session.participants.map((p) => ({ memberId: p.member_id, identifier: p.identifier })),
        })
        replaceKeygenState(local, state)
        local.round1 = { payload, requestId: freshIdempotencyKey() }
      }
      const { payload, requestId } = local.round1
      return runRound(
        () => keygenRound1(session.id, { public_package: payload.publicPackage, transport_public_key: payload.transportPublicKey }, requestId),
        [['keygen', session.id], ['fund', session.fund_id]],
      )
    },
    onError: (e) => setError(errorText(e)),
  })

  const round2Mutation = useMutation({
    mutationFn: async () => {
      if (!session) throw new Error(translate("Нет сессии"))
      const local = getKeygenProgress(session.id)
      if (!local?.state) throw new Error(translate("Состояние раунда 1 потеряно после перезагрузки страницы: попросите владельца перезапустить церемонию"))
      if (!local.round2) {
        const signer = await loadSigner()
        const { state, ...payload } = await signer.keygenRound2({
          state: local.state,
          participants: session.participants.map((p) => ({
            memberId: p.member_id,
            identifier: p.identifier,
            round1Package: p.round1_package ?? '',
            transportPublicKey: p.transport_public_key ?? '',
          })),
        })
        replaceKeygenState(local, state)
        local.round2 = { payload, requestId: freshIdempotencyKey() }
      }
      const { payload, requestId } = local.round2
      return runRound(
        () => keygenRound2(session.id, {
          packages: payload.packages.map((p) => ({ recipient_member_id: p.recipientMemberId, encrypted_package: p.encryptedPackage })),
        }, requestId),
        [['keygen', session.id]],
      )
    },
    onError: (e) => setError(errorText(e)),
  })

  const finalizeMutation = useMutation({
    mutationFn: async () => {
      if (!session) throw new Error(translate("Нет сессии"))
      const local = getKeygenProgress(session.id)
      const lostState = translate("Состояние церемонии потеряно после перезагрузки страницы: попросите владельца перезапустить церемонию")
      if (!local) throw new Error(lostState)
      setError(null)
      if (!local.finalize) {
        const state = local.state
        if (!state) throw new Error(lostState)
        if (!isDemoSigner && (!local.round2?.payload.safetyCode || !codeCompared)) throw new Error(translate("Сначала сверьте код безопасности"))
        if (password.length < 12) throw new Error(translate("Пароль для доли ключа: минимум 12 символов"))
        if (password !== passwordRepeat) throw new Error(translate("Пароли не совпадают"))
        const signer = await loadSigner()
        const result = await signer.keygenFinalize({
          state,
          received: session.my_received_packages.map((p) => ({ senderMemberId: p.sender_member_id, encryptedPackage: p.encrypted_package })),
        })
        try {
          await saveKeyShare(session.fund_id, result.keyShare, password)
          await unlockKeyShare(session.fund_id, password)
        } finally {
          result.keyShare.fill(0)
        }
        local.finalize = { groupPublicPackage: result.groupPublicPackage, requestId: freshIdempotencyKey() }
        state.fill(0)
        delete local.state
        clearBackupAcknowledgement(session.fund_id)
        setBackupAck(false)
        setBackupDownloaded(false)
        setPassword('')
        setPasswordRepeat('')
        if (!isDemoSigner) return
      }
      if (!isDemoSigner && !backupAck) throw new Error(translate("Сохраните резервную копию доли"))
      const { groupPublicPackage, requestId } = local.finalize
      const accepted = await runRound(
        () => keygenFinalize(session.id, { group_public_package: groupPublicPackage }, requestId),
        [['keygen', session.id], ['fund', session.fund_id], ['funds']],
      )
      if (accepted) clearKeygenState(session.id)
    },
    onError: (e) => setError(errorText(e)),
  })

  const passwordMismatch = passwordRepeat.length > 0 && password !== passwordRepeat
  const passwordReady = password.length >= 12 && password === passwordRepeat && understood && (isDemoSigner || codeCompared)
  // Бэкап требуем, пока доля лежит в этом браузере и подтверждения ещё не было
  const backupRequired = shareStatus !== 'none' && !backupAck
  const pending = round1Mutation.isPending || round2Mutation.isPending || finalizeMutation.isPending

  const backupPanel = (
    <section className="rounded-2xl border border-[#F6DFCF] bg-[#FFF6EF] p-4" aria-labelledby="backup-title">
      <h3 id="backup-title" className="text-[16px] font-extrabold text-[#8A4B05]">{translate("Сохраните бэкап доли")}</h3>
      <p className="mt-1 text-[14px] leading-[1.55] text-[#5A3A12]">{translate("Если очистить данные браузера или сменить устройство, доля пропадёт, а бэкап-файл вернёт её. Файл зашифрован вашим паролем: без пароля он бесполезен, а с паролем может вернуть долю, поэтому храните его в надёжном месте.")}</p>
      <button
        type="button"
        className="btn btn-bo mt-3"
        onClick={() => {
          void downloadBackup(fundId, fund?.name).then(() => setBackupDownloaded(true)).catch((err: unknown) => setError(errorText(err)))
        }}
      >{translate("Скачать бэкап доли")}</button>
      {!backupAck && (
        <label className="mt-3 flex cursor-pointer items-start gap-2.5 text-[14px] leading-[1.5]">
          <input
            id="backup-saved"
            type="checkbox"
            className="mt-1 size-4 flex-none accent-[#13804A]"
            disabled={!backupDownloaded}
            onChange={(e) => {
              if (!e.target.checked) return
              acknowledgeBackup(fundId)
              setBackupAck(true)
            }}
          />
          <span className={cn(!backupDownloaded && 'text-[#5B6B62]')}>{translate("Я скачал бэкап и сохранил его в надёжном месте")}{backupDownloaded ? '' : translate(" (сначала скачайте файл)")}.</span>
        </label>
      )}
    </section>
  )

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

          <h2 className="mt-7 text-[22px] font-extrabold">{translate("Создание ключа: ")}{done ? translate("завершено") : translate("раунд {0}", stage)}</h2>
          <p className="mut mt-2 text-[15px] leading-[1.55]">{translate("Каждый участник создаёт свою долю ключа в браузере и отправляет открытую часть. Секретная доля остаётся только у вас.")}</p>

          <div className="mt-3">
            {(session?.participants ?? []).map((p) => {
              const sent = p.round1_package !== undefined
              return (
                <div key={p.member_id} className="row sep flex-wrap py-[14px]">
                  <Avatar name={nameOf(p.member_id)} size="md" className="!h-11 !w-11 !text-[14px]" />
                  <div className="min-w-0 flex-[1_1_180px] text-base font-bold">
                    {nameOf(p.member_id)}
                    {p.member_id === myMember?.id && translate(" (вы)")}
                  </div>
                  <Swap value={sent} className={cn('pill', sent ? '' : 'bg-[#ECEFEC] text-[#3A4A41]')}>
                    {sent ? (
                      <>
                        <Check className="size-[14px]" strokeWidth={2.4} />{translate("Отправлено")}</>
                    ) : (
                      <>
                        <Clock3 className="size-[14px]" strokeWidth={2.4} />{translate("Ожидает")}</>
                    )}
                  </Swap>
                </div>
              )
            })}
          </div>

          {session && !done && (
            <div className="mt-5 space-y-3">
              {session.status === 'round1' && !session.my_round1_submitted && (
                <button type="button" className="btn btn-bg w-full !min-h-[50px]" onClick={() => round1Mutation.mutate()} disabled={pending}>
                  {round1Mutation.isPending && <Spinner />}{translate("Отправить пакет раунда 1")}</button>
              )}
              {session.status === 'round2' && !session.my_round2_submitted && (
                <button type="button" className="btn btn-bg w-full !min-h-[50px]" onClick={() => round2Mutation.mutate()} disabled={pending}>
                  {round2Mutation.isPending && <Spinner />}{translate("Отправить пакеты раунда 2")}</button>
              )}
              {((session.status === 'round1' && session.my_round1_submitted) ||
                (session.status === 'round2' && session.my_round2_submitted) ||
                (session.status === 'finalizing' && session.my_finalized) ||
                session.status === 'registering_wallet') && (
                <Alert>
                  {session.status === 'registering_wallet' ? translate("Все подтвердили результат, создаём кошелёк фонда…") : translate("Ваша часть готова. Ждём остальных участников.")}
                </Alert>
              )}
              {!isDemoSigner && safetyCode && (
                <section className="rounded-2xl border border-[#CDE6D5] bg-[#F0F9F3] p-4" aria-labelledby="safety-code-title">
                  <h3 id="safety-code-title" className="font-extrabold">{translate("Код безопасности фонда")}</h3>
                  <p className="mono mt-1 break-words text-lg font-bold" data-testid="fund-safety-code">{safetyCode}</p>
                  <p className="mut mt-1 text-sm">{translate("Сверьте код с остальными подписантами голосом или через доверенный мессенджер.")}</p>
                  {!progress?.finalize && (
                    <label className="mt-3 flex items-start gap-2.5 text-sm">
                      <input type="checkbox" className="mt-0.5 size-4 accent-[#13804A]" checked={codeCompared} onChange={(e) => setComparedSessionId(e.target.checked ? session.id : undefined)} />{translate("У всех подписантов совпал код")}</label>
                  )}
                </section>
              )}
              {session.status === 'finalizing' && !session.my_finalized && !isDemoSigner && progress?.finalize && (
                <>
                  {backupPanel}
                  <button type="button" className="btn btn-bg w-full" disabled={pending || !readyToSubmit} onClick={() => finalizeMutation.mutate()}>
                    {finalizeMutation.isPending && <Spinner />}{translate("Завершить церемонию")}</button>
                </>
              )}
              {(session.status === 'finalizing' && !session.my_finalized && (isDemoSigner || !progress?.finalize)) && (
                <div className="space-y-3">
                  <KeyShareWarning variant="full" />
                  <div>
                    <label className="l" htmlFor="share-password">{translate("Пароль доли ключа (минимум 12 символов)")}</label>
                    <input
                      id="share-password"
                      type="password"
                      autoComplete="new-password"
                      className="f"
                      placeholder={translate("Придумайте пароль для шифрования доли")}
                      value={password}
                      onChange={(e) => setPassword(e.target.value)}
                    />
                  </div>
                  <div>
                    <label className="l" htmlFor="share-password-repeat">{translate("Повторите пароль")}</label>
                    <input
                      id="share-password-repeat"
                      type="password"
                      autoComplete="new-password"
                      className="f"
                      aria-invalid={passwordMismatch}
                      aria-describedby={passwordMismatch ? 'share-password-mismatch' : undefined}
                      value={passwordRepeat}
                      onChange={(e) => setPasswordRepeat(e.target.value)}
                    />
                    {passwordMismatch && (
                      <p id="share-password-mismatch" role="alert" className="mt-1 text-xs text-destructive">{translate("Пароли не совпадают")}</p>
                    )}
                  </div>
                  <label className="flex cursor-pointer items-start gap-2.5 text-[14px] leading-[1.5]">
                    <input id="share-understood" type="checkbox" className="mt-1 size-4 flex-none accent-[#13804A]" checked={understood} onChange={(e) => setUnderstood(e.target.checked)} />
                    <span>{translate("Я понимаю, что для восстановления доли без пароля нужен заранее сохранённый комплект из файла и кода.")}</span>
                  </label>
                  <button type="button" className="btn btn-bg w-full !min-h-[50px]" onClick={() => finalizeMutation.mutate()} disabled={pending || !passwordReady}>
                    {finalizeMutation.isPending && <Spinner />}
                    {isDemoSigner ? translate("Завершить церемонию и сохранить долю") : translate("Сохранить долю ключа")}
                  </button>
                </div>
              )}
            </div>
          )}

          {done && (
            <div className="enter mt-5 space-y-3">
              <div className="row gap-2.5 rounded-2xl border border-[#CDE6D5] bg-[#F0F9F3] p-4 text-[15px] font-bold text-[#0F5C3A]">
                <SuccessCheck className="size-6 flex-none" label={translate("Ключ создан")} />{translate("Ключ создан, фонд активен. Доля сохранена в этом браузере.")}</div>
              {shareStatus !== 'none' && backupPanel}
              <div className="flex flex-wrap gap-3">
                {backupRequired ? (
                  <button type="button" className="btn btn-bg" disabled title={translate("Сначала скачайте бэкап и подтвердите, что сохранили его")}>{translate("Открыть фонд")}</button>
                ) : (
                  <Link to="/funds/$fundId" params={{ fundId }} className="btn btn-bg">{translate("Открыть фонд")}</Link>
                )}
              </div>
              <KeyShareWarning />
            </div>
          )}

          {!session && !done && (
            <Alert>{translate("Церемония ещё не начата. Запустите её на экране фонда.")}</Alert>
          )}

          {error && <Alert variant="destructive" className="mt-4">{error}</Alert>}
        </div>
      </div>
    </div>
  )
}

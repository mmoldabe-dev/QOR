import { translate } from '../../i18n/translate'
import { zodResolver } from '@hookform/resolvers/zod'
import { useEffect, useState } from 'react'
import { useForm } from 'react-hook-form'
import { errorText } from '../../api/errors'
import { unlockPasswordFormSchema, type UnlockPasswordFormValues } from '../../lib/form-schemas'
import { importBackup, lockKeyShare, refreshKeyShareStatus, unlockKeyShare, useKeyShareStatus, type KeyShareStatus } from '../../lib/keys/vault'
import { Alert, Spinner } from '../ui/feedback'
import { PasswordRepeatField } from '../ui/PasswordRepeatField'
import { KeyShareWarning } from './KeyShareWarning'
import { ExitItem } from '../ui/motion'
import { useDelayedUnmount } from '../../lib/motion/hooks'

/** Статус доли фонда с актуальным чтением из IndexedDB при показе. */
export function useFreshKeyShareStatus(fundId: string): KeyShareStatus {
  useEffect(() => {
    void refreshKeyShareStatus(fundId)
  }, [fundId])
  return useKeyShareStatus(fundId)
}

/** Форма разблокировки доли паролем; нужна после перезагрузки страницы перед голосом и подписью. */
export function UnlockKeyShare({ fundId, warning = true }: { fundId: string; warning?: boolean }) {
  const form = useForm<UnlockPasswordFormValues>({
    resolver: zodResolver(unlockPasswordFormSchema),
    defaultValues: { password: '', passwordRepeat: '' },
  })
  const [error, setError] = useState<string | null>(null)
  const { errors, isSubmitting } = form.formState

  const submit = async ({ password }: UnlockPasswordFormValues) => {
    setError(null)
    try {
      await unlockKeyShare(fundId, password)
      form.reset()
    } catch (e) {
      setError(errorText(e))
    }
  }

  return (
    <form className="space-y-2" noValidate onSubmit={form.handleSubmit(submit)}>
      <label className="l" htmlFor={`unlock-${fundId}`}>{translate("Пароль доли ключа")}</label>
      <input
        id={`unlock-${fundId}`}
        type="password"
        autoComplete="current-password"
        className="f"
        aria-invalid={Boolean(errors.password)}
        aria-describedby={errors.password ? `unlock-error-${fundId}` : undefined}
        {...form.register('password', { deps: 'passwordRepeat' })}
      />
      {errors.password && <p id={`unlock-error-${fundId}`} role="alert" className="mt-1 text-xs text-destructive">{errors.password.message}</p>}
      <PasswordRepeatField
        id={`repeat-unlock-${fundId}`}
        autoComplete="current-password"
        registration={form.register('passwordRepeat')}
        error={errors.passwordRepeat?.message}
      />
      <button type="submit" className="btn btn-bo w-full" disabled={isSubmitting}>
        {isSubmitting && <Spinner />}{translate("Разблокировать долю")}</button>
      {error && <Alert variant="destructive">{error}</Alert>}
      {warning && <KeyShareWarning className="!mt-3" />}
    </form>
  )
}

/** Карточка, которая просит разблокировать долю, когда она сохранена, но закрыта. */
export function KeyShareGate({ fundId }: { fundId: string }) {
  const status = useFreshKeyShareStatus(fundId)
  // После разблокировки карточка сворачивается, а не исчезает рывком
  const { mounted, closing } = useDelayedUnmount(status === 'locked')
  if (!mounted) return null
  return (
    <ExitItem exiting={closing}>
      <div className="card">
        <h2 className="text-[18px] font-extrabold">{translate("Разблокируйте долю ключа")}</h2>
        <p className="mut mt-1.5 mb-3 text-[14px] leading-[1.5]">{translate("Доля хранится в этом браузере зашифрованной. Введите пароль, который задали при создании ключа, чтобы голосовать и подписывать.")}</p>
        <UnlockKeyShare fundId={fundId} />
      </div>
    </ExitItem>
  )
}

/** Действия над долей на экране профиля: разблокировать, заблокировать, импортировать бэкап. */
export function KeyShareActions({ fundId }: { fundId: string }) {
  const status = useFreshKeyShareStatus(fundId)
  const [error, setError] = useState<string | null>(null)

  const importFile = async (file: File) => {
    setError(null)
    try {
      await importBackup(fundId, await file.text())
    } catch (e) {
      setError(errorText(e))
    }
  }

  return (
    <div className="w-full space-y-2 pb-3">
      {status === 'locked' && <UnlockKeyShare fundId={fundId} warning={false} />}
      {status === 'unlocked' && (
        <button type="button" className="btn btn-bo !min-h-[38px] !px-[14px] !text-[14px]" onClick={() => lockKeyShare(fundId)}>{translate("Заблокировать")}</button>
      )}
      {status === 'none' && (
        <label className="btn btn-bo !min-h-[38px] cursor-pointer !px-[14px] !text-[14px]">{translate("Импортировать бэкап")}<input
            type="file"
            accept="application/json,.json"
            className="sr-only"
            onChange={(event) => {
              const file = event.target.files?.[0]
              if (file) void importFile(file)
              event.target.value = ''
            }}
          />
        </label>
      )}
      {error && <Alert variant="destructive">{error}</Alert>}
    </div>
  )
}

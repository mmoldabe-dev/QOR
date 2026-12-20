import { translate } from '../../i18n/translate'
import { zodResolver } from '@hookform/resolvers/zod'
import { useId, useState } from 'react'
import { useForm } from 'react-hook-form'
import { errorText } from '../../api/errors'
import { recoveryPasswordFormSchema, type RecoveryPasswordFormValues } from '../../lib/form-schemas'
import { downloadRecoveryBackup, MAX_RECOVERY_BYTES, restoreRecoveryBackup } from '../../lib/keys/vault'
import { Alert, Spinner } from '../ui/feedback'
import { Modal } from '../ui/modal'
import { PasswordRepeatField } from '../ui/PasswordRepeatField'

export function RecoveryKeyShareActions({ fundId, userId, unlocked }: { fundId: string; userId: string; unlocked: boolean }) {
  const id = useId()
  const [mode, setMode] = useState<'export' | 'restore' | null>(null)
  const [code, setCode] = useState<string>()
  const [file, setFile] = useState<File>()
  const [error, setError] = useState<string>()
  const [notice, setNotice] = useState('')
  const [exporting, setExporting] = useState(false)
  const form = useForm<RecoveryPasswordFormValues>({
    resolver: zodResolver(recoveryPasswordFormSchema),
    defaultValues: { code: '', password: '', passwordRepeat: '' },
  })
  const { errors, isSubmitting } = form.formState

  const close = () => {
    setMode(null)
    setCode(undefined)
    setFile(undefined)
    setError(undefined)
    form.reset()
  }

  const download = async () => {
    setExporting(true)
    setError(undefined)
    try {
      setCode(await downloadRecoveryBackup(fundId, userId))
    } catch (err) {
      setError(errorText(err))
    } finally {
      setExporting(false)
    }
  }

  const restore = async (input: RecoveryPasswordFormValues) => {
    if (!file || file.size > MAX_RECOVERY_BYTES) {
      setError(file ? translate("Файл восстановления слишком большой") : translate("Выберите файл восстановления"))
      return
    }
    setError(undefined)
    try {
      await restoreRecoveryBackup(fundId, userId, await file.text(), input.code, input.password)
      close()
      setNotice(translate("Доля восстановлена. Разблокируйте её новым паролем."))
    } catch (err) {
      setError(errorText(err))
    }
  }

  return (
    <div className="w-full pb-3">
      <div className="flex flex-wrap gap-x-3 gap-y-2">
        {unlocked && <button type="button" className="lnk" onClick={() => setMode('export')}>{translate("Создать комплект восстановления")}</button>}
        <button type="button" className="lnk" onClick={() => setMode('restore')}>{translate("Восстановить долю")}</button>
      </div>
      {notice && <p role="status" className="mt-2 text-sm text-[#0F6B45]">{notice}</p>}
      <Modal open={mode !== null} onClose={() => { if (!isSubmitting && !exporting) close() }} title={mode === 'export' ? translate("Комплект восстановления") : translate("Восстановить долю")}>
        {mode === 'export' && (
          <div className="space-y-3">
            <p className="text-sm">{translate("Сохраните файл и код в разных местах. Вместе они позволят восстановить долю и задать новый пароль.")}</p>
            {code ? (
              <p className="rounded-lg bg-[#F4F7F4] p-3 text-sm">{translate("Код восстановления")}<code className="mono mt-1 block break-all select-all font-bold">{code}</code>
              </p>
            ) : (
              <button type="button" className="btn btn-bg" onClick={() => void download()} disabled={exporting}>
                {exporting && <Spinner />}{translate("Скачать файл и показать код")}</button>
            )}
          </div>
        )}
        {mode === 'restore' && (
          <form className="space-y-3" noValidate onSubmit={form.handleSubmit(restore)}>
            <div>
              <label className="l" htmlFor={`${id}-file`}>{translate("Файл восстановления")}</label>
              <input id={`${id}-file`} className="f" type="file" accept="application/json,.json" onChange={(e) => setFile(e.target.files?.[0])} />
            </div>
            <div>
              <label className="l" htmlFor={`${id}-code`}>{translate("Код восстановления")}</label>
              <input id={`${id}-code`} className="f mono" type="password" autoComplete="off" spellCheck={false} {...form.register('code')} />
              {errors.code && <p role="alert" className="mt-1 text-xs text-destructive">{errors.code.message}</p>}
            </div>
            <div>
              <label className="l" htmlFor={`${id}-password`}>{translate("Новый пароль доли")}</label>
              <input id={`${id}-password`} className="f" type="password" autoComplete="new-password" {...form.register('password', { deps: 'passwordRepeat' })} />
              {errors.password && <p role="alert" className="mt-1 text-xs text-destructive">{errors.password.message}</p>}
            </div>
            <PasswordRepeatField id={`${id}-repeat`} autoComplete="new-password" registration={form.register('passwordRepeat')} error={errors.passwordRepeat?.message} />
            <button type="submit" className="btn btn-bg" disabled={isSubmitting}>
              {isSubmitting && <Spinner />}{translate("Восстановить долю")}</button>
          </form>
        )}
        {error && <Alert variant="destructive" className="mt-3">{error}</Alert>}
      </Modal>
    </div>
  )
}

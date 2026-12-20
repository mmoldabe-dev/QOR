import { translate } from '../../i18n/translate'
import type { UseFormRegisterReturn } from 'react-hook-form'

export function PasswordRepeatField({ id, autoComplete, registration, error, className }: {
  id: string
  autoComplete: 'current-password' | 'new-password'
  registration: UseFormRegisterReturn
  error?: string
  className?: string
}) {
  const errorId = `${id}-error`
  return (
    <div className={className}>
      <label className="l" htmlFor={id}>{translate("Повторите пароль")}</label>
      <input
        id={id}
        className="f"
        type="password"
        autoComplete={autoComplete}
        aria-invalid={Boolean(error)}
        aria-describedby={error ? errorId : undefined}
        {...registration}
      />
      {error && <p id={errorId} role="alert" className="shake mt-1 text-xs text-destructive">{error}</p>}
    </div>
  )
}

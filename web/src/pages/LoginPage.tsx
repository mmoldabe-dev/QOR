import { translate } from '../i18n/translate'
import { useMutation } from '@tanstack/react-query'
import { Link, useNavigate, useSearch } from '@tanstack/react-router'
import { useForm } from 'react-hook-form'
import { zodResolver } from '@hookform/resolvers/zod'
import { Alert, Spinner } from '../components/ui/feedback'
import { PasswordRepeatField } from '../components/ui/PasswordRepeatField'
import { login } from '../api/mutations'
import { errorText } from '../api/errors'
import { confirmSession } from '../app/confirm-session'
import { safeRedirect } from '../lib/safe-redirect'
import { loginFormSchema, type LoginFormValues } from '../lib/form-schemas'
import { AuthSidePanel } from '../components/layout/AuthLayout'

/** Экран «Вход» — разметка по макету: градиентная панель слева, форма в карточке справа. */
export function LoginPage() {
  const navigate = useNavigate()
  const search = useSearch({ from: '/login' })
  const redirect = safeRedirect(search.redirect)

  const form = useForm<LoginFormValues>({
    resolver: zodResolver(loginFormSchema),
    defaultValues: { email: '', password: '', passwordRepeat: '' },
  })
  const mutation = useMutation({
    mutationFn: async (credentials: Parameters<typeof login>[0]) => confirmSession(await login(credentials)),
    onSuccess: () => navigate({ to: redirect, replace: true }),
  })

  return (
    <AuthSidePanel heading={translate("С возвращением")} text={translate("Войдите, чтобы голосовать за расходы и следить за балансом общих фондов.")}>
      <div className="card w-full max-w-[420px] !p-8">
        <h1 className="text-[28px] font-extrabold tracking-[-0.02em]">{translate("Вход")}</h1>
        <p className="mut mt-1.5 text-[15px]">{translate("Введите почту и пароль")}</p>
        <form onSubmit={form.handleSubmit(({ email, password }) => mutation.mutate({ email, password }))} noValidate className="mt-[18px]">
          <div>
            <label className="l" htmlFor="email">
              Email
            </label>
            <input id="email" className="f" type="email" autoComplete="email" placeholder="name@example.com" {...form.register('email')} />
            {form.formState.errors.email && <p className="shake mt-1 text-xs text-destructive">{form.formState.errors.email.message}</p>}
          </div>
          <div className="mt-[18px]">
            <label className="l" htmlFor="password">{translate("Пароль")}</label>
            <input id="password" className="f" type="password" autoComplete="current-password" placeholder={translate("Ваш пароль")} {...form.register('password', { deps: 'passwordRepeat' })} />
            {form.formState.errors.password && <p className="shake mt-1 text-xs text-destructive">{form.formState.errors.password.message}</p>}
          </div>
          <PasswordRepeatField
            id="password-repeat"
            autoComplete="current-password"
            registration={form.register('passwordRepeat')}
            error={form.formState.errors.passwordRepeat?.message}
            className="mt-[18px]"
          />
          {mutation.isError && (
            <div className="mt-4">
              <Alert variant="destructive">{errorText(mutation.error)}</Alert>
            </div>
          )}
          <button type="submit" className="btn btn-bg mt-6 w-full !min-h-[50px]" disabled={mutation.isPending}>
            {mutation.isPending && <Spinner />}{translate("Войти")}</button>
        </form>
        <p className="mut mt-5 text-center text-[14px]">{translate("Нет аккаунта?")}{' '}
          <Link to="/register" search={{ redirect: search.redirect }} className="lnk">{translate("Создать")}</Link>
        </p>
      </div>
    </AuthSidePanel>
  )
}

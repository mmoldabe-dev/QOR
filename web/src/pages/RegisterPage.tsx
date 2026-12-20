import { translate } from '../i18n/translate'
import { useMutation } from '@tanstack/react-query'
import { Link, useNavigate, useSearch } from '@tanstack/react-router'
import { useForm } from 'react-hook-form'
import { zodResolver } from '@hookform/resolvers/zod'
import { Alert, Spinner } from '../components/ui/feedback'
import { PasswordRepeatField } from '../components/ui/PasswordRepeatField'
import { register } from '../api/mutations'
import { ApiError, errorText } from '../api/errors'
import { confirmSession } from '../app/confirm-session'
import { safeRedirect } from '../lib/safe-redirect'
import { registerFormSchema, type RegisterFormValues } from '../lib/form-schemas'
import { AuthSidePanel } from '../components/layout/AuthLayout'

function isEmailTaken(error: unknown): error is ApiError {
  return error instanceof ApiError && (error.code === 'email_taken' || error.code === 'email_in_use')
}

/** Экран «Регистрация» — разметка по макету: градиентная панель слева, форма в карточке справа. */
export function RegisterPage() {
  const navigate = useNavigate()
  const search = useSearch({ from: '/register' })
  // Ссылка-приглашение ведёт через регистрацию: возвращаемся на неё
  const redirect = safeRedirect(search.redirect)
  const form = useForm<RegisterFormValues>({
    resolver: zodResolver(registerFormSchema),
    defaultValues: { name: '', email: '', password: '', passwordRepeat: '' },
  })
  const mutation = useMutation({
    mutationFn: async (credentials: Parameters<typeof register>[0]) => confirmSession(await register(credentials)),
    onSuccess: () => navigate({ to: redirect, replace: true }),
    onError: (error) => {
      if (isEmailTaken(error)) {
        form.setError('email', { type: 'server', message: errorText(error) }, { shouldFocus: true })
      }
    },
  })
  const emailError = form.formState.errors.email

  return (
    <AuthSidePanel
      heading={translate("Создайте аккаунт")}
      text={translate("Пароли хранятся только в виде хеша argon2id. Ключи подписи остаются в вашем браузере.")}
    >
      <div className="card w-full max-w-[420px] !p-8">
        <h1 className="text-[28px] font-extrabold tracking-[-0.02em]">{translate("Регистрация")}</h1>
        <p className="mut mt-1.5 text-[15px]">{translate("Это займёт минуту")}</p>
        <form onSubmit={form.handleSubmit(({ name, email, password }) => mutation.mutate({ name, email, password }))} noValidate className="mt-[18px]">
          <div>
            <label className="l" htmlFor="name">{translate("Имя")}</label>
            <input id="name" className="f" autoComplete="name" placeholder={translate("Как вас называть")} {...form.register('name')} />
            {form.formState.errors.name && <p className="shake mt-1 text-xs text-destructive">{form.formState.errors.name.message}</p>}
          </div>
          <div className="mt-[18px]">
            <label className="l" htmlFor="email">
              Email
            </label>
            <input
              id="email"
              className="f"
              type="email"
              autoComplete="email"
              placeholder="name@example.com"
              aria-invalid={Boolean(emailError)}
              aria-describedby={emailError ? 'register-email-error' : undefined}
              {...form.register('email')}
            />
            {emailError && <p id="register-email-error" role="alert" className="shake mt-1 text-xs text-destructive">{emailError.message}</p>}
          </div>
          <div className="mt-[18px]">
            <label className="l" htmlFor="password">{translate("Пароль")}</label>
            <input id="password" className="f" type="password" autoComplete="new-password" placeholder={translate("Минимум 12 символов")} {...form.register('password', { deps: 'passwordRepeat' })} />
            <p className="mut mt-1.5 text-[13px]">{translate("От 12 до 128 символов")}</p>
            {form.formState.errors.password && <p className="shake mt-1 text-xs text-destructive">{form.formState.errors.password.message}</p>}
          </div>
          <PasswordRepeatField
            id="password-repeat"
            autoComplete="new-password"
            registration={form.register('passwordRepeat')}
            error={form.formState.errors.passwordRepeat?.message}
            className="mt-[18px]"
          />
          {mutation.isError && !isEmailTaken(mutation.error) && (
            <div className="mt-4">
              <Alert variant="destructive">{errorText(mutation.error)}</Alert>
            </div>
          )}
          <button type="submit" className="btn btn-bg mt-6 w-full !min-h-[50px]" disabled={mutation.isPending}>
            {mutation.isPending && <Spinner />}{translate("Создать аккаунт")}</button>
        </form>
        <p className="mut mt-5 text-center text-[14px]">{translate("Уже есть аккаунт?")}{' '}
          <Link to="/login" search={{ redirect: search.redirect }} className="lnk">{translate("Войти")}</Link>
        </p>
      </div>
    </AuthSidePanel>
  )
}

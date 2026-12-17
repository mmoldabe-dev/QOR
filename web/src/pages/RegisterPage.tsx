import { useMutation } from '@tanstack/react-query'
import { Link, useNavigate, useSearch } from '@tanstack/react-router'
import { useForm } from 'react-hook-form'
import { zodResolver } from '@hookform/resolvers/zod'
import { Alert, Spinner } from '../components/ui/feedback'
import { register } from '../api/mutations'
import { errorText } from '../api/errors'
import { queryClient } from '../app/query-client'
import { safeRedirect } from '../lib/safe-redirect'
import { registerFormSchema, type RegisterFormValues } from '../lib/form-schemas'
import { AuthSidePanel } from '../components/layout/AuthLayout'

/** Экран «Регистрация» — разметка по макету: градиентная панель слева, форма в карточке справа. */
export function RegisterPage() {
  const navigate = useNavigate()
  const search = useSearch({ from: '/register' })
  // Ссылка-приглашение ведёт через регистрацию: возвращаемся на неё
  const redirect = safeRedirect(search.redirect)
  const form = useForm<RegisterFormValues>({
    resolver: zodResolver(registerFormSchema),
    defaultValues: { name: '', email: '', password: '' },
  })
  const mutation = useMutation({
    mutationFn: (values: RegisterFormValues) => register(values),
    onSuccess: async () => {
      await queryClient.invalidateQueries({ queryKey: ['me'] })
      void navigate({ to: redirect, replace: true })
    },
  })

  return (
    <AuthSidePanel
      heading="Создайте аккаунт"
      text="Пароли хранятся только в виде хеша argon2id. Ключи подписи остаются в вашем браузере."
    >
      <div className="card w-full max-w-[420px] !p-8">
        <h1 className="text-[28px] font-extrabold tracking-[-0.02em]">Регистрация</h1>
        <p className="mut mt-1.5 text-[15px]">Это займёт минуту</p>
        <form onSubmit={form.handleSubmit((values) => mutation.mutate(values))} noValidate className="mt-[18px]">
          <div>
            <label className="l" htmlFor="name">
              Имя
            </label>
            <input id="name" className="f" autoComplete="name" placeholder="Как вас называть" {...form.register('name')} />
            {form.formState.errors.name && <p className="shake mt-1 text-xs text-destructive">{form.formState.errors.name.message}</p>}
          </div>
          <div className="mt-[18px]">
            <label className="l" htmlFor="email">
              Email
            </label>
            <input id="email" className="f" type="email" autoComplete="email" placeholder="name@example.com" {...form.register('email')} />
            {form.formState.errors.email && <p className="shake mt-1 text-xs text-destructive">{form.formState.errors.email.message}</p>}
          </div>
          <div className="mt-[18px]">
            <label className="l" htmlFor="password">
              Пароль
            </label>
            <input id="password" className="f" type="password" autoComplete="new-password" placeholder="Минимум 12 символов" {...form.register('password')} />
            <p className="mut mt-1.5 text-[13px]">От 12 до 128 символов</p>
            {form.formState.errors.password && <p className="shake mt-1 text-xs text-destructive">{form.formState.errors.password.message}</p>}
          </div>
          {mutation.isError && (
            <div className="mt-4">
              <Alert variant="destructive">{errorText(mutation.error)}</Alert>
            </div>
          )}
          <button type="submit" className="btn btn-bg mt-6 w-full !min-h-[50px]" disabled={mutation.isPending}>
            {mutation.isPending && <Spinner />}
            Создать аккаунт
          </button>
        </form>
        <p className="mut mt-5 text-center text-[14px]">
          Уже есть аккаунт?{' '}
          <Link to="/login" search={{ redirect: search.redirect }} className="lnk">
            Войти
          </Link>
        </p>
      </div>
    </AuthSidePanel>
  )
}

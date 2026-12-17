import { useMutation } from '@tanstack/react-query'
import { useLocation, useNavigate } from '@tanstack/react-router'
import { useForm } from 'react-hook-form'
import { zodResolver } from '@hookform/resolvers/zod'
import { AuthShell } from '../components/layout/shells'
import { Alert, Spinner } from '../components/ui/feedback'
import { Button } from '../components/ui/button'
import { Input, Label } from '../components/ui/input'
import { login } from '../api/mutations'
import { errorText } from '../api/errors'
import { queryClient } from '../app/query-client'
import { loginFormSchema, type LoginFormValues } from '../lib/form-schemas'
import { Link } from '@tanstack/react-router'

export function LoginPage() {
  const navigate = useNavigate()
  const location = useLocation()
  const rawRedirect = (location.search as Record<string, unknown>)['redirect']
  const redirect = typeof rawRedirect === 'string' && rawRedirect.startsWith('/') ? rawRedirect : '/funds'

  const form = useForm<LoginFormValues>({
    resolver: zodResolver(loginFormSchema),
    defaultValues: { email: '', password: '' },
  })
  const mutation = useMutation({
    mutationFn: (values: LoginFormValues) => login(values),
    onSuccess: async () => {
      await queryClient.invalidateQueries({ queryKey: ['me'] })
      void navigate({ to: redirect, replace: true })
    },
  })

  return (
    <AuthShell title="Вход" subtitle="Общий кошелёк группы на Zcash testnet">
      <form onSubmit={form.handleSubmit((values) => mutation.mutate(values))} className="space-y-3">
        <div className="space-y-1.5">
          <Label htmlFor="email">Email</Label>
          <Input id="email" type="email" autoComplete="email" {...form.register('email')} />
          {form.formState.errors.email && <p className="text-xs text-destructive">{form.formState.errors.email.message}</p>}
        </div>
        <div className="space-y-1.5">
          <Label htmlFor="password">Пароль</Label>
          <Input id="password" type="password" autoComplete="current-password" {...form.register('password')} />
          {form.formState.errors.password && <p className="text-xs text-destructive">{form.formState.errors.password.message}</p>}
        </div>
        {mutation.isError && <Alert variant="destructive">{errorText(mutation.error)}</Alert>}
        <Button type="submit" className="w-full" disabled={mutation.isPending}>
          {mutation.isPending && <Spinner />}
          Войти
        </Button>
        <p className="text-center text-sm text-muted-foreground">
          Нет аккаунта?{' '}
          <Link to="/register" className="text-accent underline-offset-4 hover:underline">
            Зарегистрироваться
          </Link>
        </p>
      </form>
    </AuthShell>
  )
}

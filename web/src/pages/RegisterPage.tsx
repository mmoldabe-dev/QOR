import { useMutation } from '@tanstack/react-query'
import { Link, useNavigate } from '@tanstack/react-router'
import { useForm } from 'react-hook-form'
import { zodResolver } from '@hookform/resolvers/zod'
import { AuthShell } from '../components/layout/shells'
import { Alert, Spinner } from '../components/ui/feedback'
import { Button } from '../components/ui/button'
import { Input, Label } from '../components/ui/input'
import { register } from '../api/mutations'
import { errorText } from '../api/errors'
import { queryClient } from '../app/query-client'
import { registerFormSchema, type RegisterFormValues } from '../lib/form-schemas'

export function RegisterPage() {
  const navigate = useNavigate()
  const form = useForm<RegisterFormValues>({
    resolver: zodResolver(registerFormSchema),
    defaultValues: { name: '', email: '', password: '' },
  })
  const mutation = useMutation({
    mutationFn: (values: RegisterFormValues) => register(values),
    onSuccess: async () => {
      await queryClient.invalidateQueries({ queryKey: ['me'] })
      void navigate({ to: '/funds', replace: true })
    },
  })

  return (
    <AuthShell title="Регистрация" subtitle="Пароли хранятся только в виде argon2id-хеша">
      <form onSubmit={form.handleSubmit((values) => mutation.mutate(values))} className="space-y-3">
        <div className="space-y-1.5">
          <Label htmlFor="name">Имя</Label>
          <Input id="name" autoComplete="name" {...form.register('name')} />
          {form.formState.errors.name && <p className="text-xs text-destructive">{form.formState.errors.name.message}</p>}
        </div>
        <div className="space-y-1.5">
          <Label htmlFor="email">Email</Label>
          <Input id="email" type="email" autoComplete="email" {...form.register('email')} />
          {form.formState.errors.email && <p className="text-xs text-destructive">{form.formState.errors.email.message}</p>}
        </div>
        <div className="space-y-1.5">
          <Label htmlFor="password">Пароль</Label>
          <Input id="password" type="password" autoComplete="new-password" {...form.register('password')} />
          {form.formState.errors.password && <p className="text-xs text-destructive">{form.formState.errors.password.message}</p>}
        </div>
        {mutation.isError && <Alert variant="destructive">{errorText(mutation.error)}</Alert>}
        <Button type="submit" className="w-full" disabled={mutation.isPending}>
          {mutation.isPending && <Spinner />}
          Создать аккаунт
        </Button>
        <p className="text-center text-sm text-muted-foreground">
          Уже есть аккаунт?{' '}
          <Link to="/login" className="text-accent underline-offset-4 hover:underline">
            Войти
          </Link>
        </p>
      </form>
    </AuthShell>
  )
}

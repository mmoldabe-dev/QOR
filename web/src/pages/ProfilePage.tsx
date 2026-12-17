import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { LogOut } from 'lucide-react'
import { meOptions } from '../api/queries'
import { Avatar } from '../lib/avatars'
import { Button } from '../components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '../components/ui/card'
import { useLogout } from '../components/layout/shells'

/** Профиль: данные сессии, выход. Для гостя — приглашение войти. */
export function ProfilePage() {
  const meQuery = useQuery(meOptions)
  const logout = useLogout()

  if (meQuery.isError || !meQuery.data) {
    return (
      <div className="mx-auto max-w-md space-y-4">
        <h1 className="text-xl font-bold">Профиль</h1>
        <Card>
          <CardContent className="flex flex-col items-center gap-3 p-8 text-center">
            <p className="text-sm text-muted-foreground">Вы смотрите демо без аккаунта. Войдите, чтобы управлять своими фондами.</p>
            <div className="flex gap-2">
              <Link to="/login" search={{ redirect: '/profile' }}>
                <Button size="sm">Войти</Button>
              </Link>
              <Link to="/register">
                <Button size="sm" variant="outline">
                  Регистрация
                </Button>
              </Link>
            </div>
          </CardContent>
        </Card>
      </div>
    )
  }

  const me = meQuery.data
  return (
    <div className="mx-auto max-w-md space-y-4">
      <h1 className="text-xl font-bold">Профиль</h1>
      <Card>
        <CardContent className="flex items-center gap-3 p-5">
          <Avatar name={me.name} size="lg" />
          <div className="min-w-0">
            <p className="font-semibold">{me.name}</p>
            <p className="truncate text-sm text-muted-foreground">{me.email}</p>
          </div>
        </CardContent>
      </Card>
      <Card>
        <CardHeader>
          <CardTitle className="text-base">Безопасность</CardTitle>
        </CardHeader>
        <CardContent className="space-y-3 pt-0 text-sm text-muted-foreground">
          <p>Сессия в httpOnly-cookie, пароли хранятся в виде argon2id-хеша.</p>
          <p>Доли ключей фонда живут только в браузерах участников и на сервер не попадают.</p>
          <Button variant="outline" onClick={logout} className="w-full">
            <LogOut />
            Выйти
          </Button>
        </CardContent>
      </Card>
    </div>
  )
}

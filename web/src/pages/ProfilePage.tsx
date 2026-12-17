import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { Check, Clock3 } from 'lucide-react'
import { fundsOptions, meOptions } from '../api/queries'
import { keyShareStatus, refreshKeyShareStatus, type KeyShareStatus } from '../lib/keys/vault'
import { Avatar } from '../lib/avatars'
import { useLogout } from '../components/layout/shells'
import { useEffect } from 'react'

/** Экран «Профиль» — аккаунт, ключи подписи по фондам, сессия. Разметка по макету. */
export function ProfilePage() {
  const meQuery = useQuery(meOptions)
  const logout = useLogout()
  const fundsQuery = useQuery(fundsOptions)

  useEffect(() => {
    for (const fund of fundsQuery.data?.items ?? []) {
      void refreshKeyShareStatus(fund.id)
    }
  }, [fundsQuery.data])

  if (meQuery.isPending || fundsQuery.isPending) {
    return (
      <div>
        <h1 className="text-[30px] font-extrabold tracking-[-0.02em]">Профиль</h1>
        <div className="card mt-6 h-24 animate-pulse bg-[#EEF2EF]" />
      </div>
    )
  }

  if (meQuery.isError || !meQuery.data) {
    return (
      <div className="max-w-[760px]">
        <h1 className="text-[30px] font-extrabold tracking-[-0.02em]">Профиль</h1>
        <div className="card mt-6 p-8 text-center">
          <p className="text-sm text-muted-foreground">
            Вы смотрите демо без аккаунта. Войдите, чтобы управлять своими фондами.
          </p>
          <div className="mt-4 flex justify-center gap-3">
            <Link to="/login" className="btn btn-bg">
              Войти
            </Link>
            <Link to="/register" className="btn btn-bo">
              Регистрация
            </Link>
          </div>
        </div>
      </div>
    )
  }

  const me = meQuery.data

  return (
    <div>
      <div className="mb-6">
        <h1 className="text-[30px] font-extrabold tracking-[-0.02em]">Профиль</h1>
        <p className="mut mt-1.5 text-[15px]">Ваш аккаунт и ключи</p>
      </div>

      <div className="flex max-w-[760px] flex-col gap-5">
        <section className="card row flex-wrap !p-7 !gap-5">
          <Avatar name={me.name} size="lg" className="!size-[72px] !text-2xl" />
          <div className="min-w-0 flex-[1_1_200px]">
            <h2 className="text-2xl font-extrabold">{me.name}</h2>
            <p className="mut mt-1 text-[15px]">{me.email}</p>
          </div>
        </section>

        <section className="card !p-[26px_28px]">
          <h2 className="text-[19px] font-extrabold">Данные</h2>
          <div className="mt-4">
            <label className="l" htmlFor="nm">
              Имя
            </label>
            <input id="nm" className="f" value={me.name} disabled />
          </div>
          <div className="mt-4">
            <label className="l" htmlFor="em">
              Email
            </label>
            <input id="em" className="f opacity-70" disabled value={me.email} />
          </div>
          <p className="mut mt-2 text-[13px]">Изменение профиля появится вместе с соответствующим эндпоинтом контракта.</p>
        </section>

        <section className="card !p-[26px_28px]">
          <h2 className="text-[19px] font-extrabold">Ключи подписи</h2>
          <p className="mut mt-2 text-[14px] leading-[1.55]">
            Секретная доля ключа хранится только в этом браузере. Если очистить данные сайта,
            подписывать с этого устройства будет нельзя — поможет бэкап-файл.
          </p>
          <div className="mt-2">
            {(fundsQuery.data?.items ?? []).map((fund) => (
              <KeyFundRow key={fund.id} fundId={fund.id} name={fund.name} status={keyShareStatus(fund.id)} />
            ))}
            {(fundsQuery.data?.items.length ?? 0) === 0 && <p className="py-3 text-sm text-muted-foreground">Фондов пока нет.</p>}
          </div>
        </section>

        <section className="card !p-[26px_28px]">
          <h2 className="text-[19px] font-extrabold">Сессия</h2>
          <div className="row mt-[14px] flex-wrap justify-between gap-[14px]">
            <div>
              <b className="text-base">Это устройство</b>
              <p className="mut mt-[3px] text-[14px]">Вход действует до выхода из аккаунта</p>
            </div>
            <button type="button" onClick={logout} className="btn btn-bo !min-h-[46px]">
              <svg width="20" height="20" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round" aria-hidden>
                <path d="M9 4H5v16h4M16 8l4 4-4 4M20 12H9" />
              </svg>
              Выйти
            </button>
          </div>
        </section>
      </div>
    </div>
  )
}

function KeyFundRow({ fundId, name, status }: { fundId: string; name: string; status: KeyShareStatus }) {
  void fundId
  if (status === 'none') {
    return (
      <div className="row sep flex-wrap justify-between py-[14px]">
        <b className="text-base">{name}</b>
        <span className="pill" style={{ background: '#FDEBD0', color: '#8A4B05' }}>
          <Clock3 className="size-[14px]" strokeWidth={2.2} />
          Ключа нет, нужна церемония
        </span>
      </div>
    )
  }
  return (
    <div className="row sep flex-wrap justify-between py-[14px]">
      <b className="text-base">{name}</b>
      <span className="pill">
        <Check className="size-[14px]" strokeWidth={2.6} />
        {status === 'unlocked' ? 'Ключ разблокирован' : 'Ключ на этом устройстве'}
      </span>
    </div>
  )
}

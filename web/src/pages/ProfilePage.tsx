import { translate } from '../i18n/translate'
import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { Check, Clock3 } from 'lucide-react'
import { fundsOptions, meOptions } from '../api/queries'
import { KeyShareWarning } from '../components/keys/KeyShareWarning'
import { KeyShareActions, useFreshKeyShareStatus } from '../components/keys/KeyShare'
import { RecoveryKeyShareActions } from '../components/keys/RecoveryKeyShareActions'
import { Avatar } from '../lib/avatars'
import { useLogout } from '../components/layout/shells'
import { Skeleton } from '../components/ui/feedback'
import { Swap } from '../components/ui/motion'

/** Экран «Профиль» — аккаунт, ключи подписи по фондам, сессия. Разметка по макету. */
export function ProfilePage() {
  const meQuery = useQuery(meOptions)
  const logout = useLogout()
  const fundsQuery = useQuery(fundsOptions)

  if (meQuery.isPending || fundsQuery.isPending) {
    return (
      <div>
        <h1 className="text-[30px] font-extrabold tracking-[-0.02em]">{translate("Профиль")}</h1>
        <Skeleton className="mt-6 h-24 rounded-[20px]" />
      </div>
    )
  }

  if (meQuery.isError || !meQuery.data) {
    return (
      <div className="max-w-[760px]">
        <h1 className="text-[30px] font-extrabold tracking-[-0.02em]">{translate("Профиль")}</h1>
        <div className="card mt-6 p-8 text-center">
          <p className="text-sm text-muted-foreground">{translate("Вы смотрите демо без аккаунта. Войдите, чтобы управлять своими фондами.")}</p>
          <div className="mt-4 flex justify-center gap-3">
            <Link to="/login" className="btn btn-bg">{translate("Войти")}</Link>
            <Link to="/register" className="btn btn-bo">{translate("Регистрация")}</Link>
          </div>
        </div>
      </div>
    )
  }

  const me = meQuery.data
  const closingFunds = fundsQuery.data?.items.filter((fund) => fund.status === 'closing' || fund.status === 'closed') ?? []

  return (
    <div className="stagger">
      <div className="mb-6">
        <h1 className="text-[30px] font-extrabold tracking-[-0.02em]">{translate("Профиль")}</h1>
        <p className="mut mt-1.5 text-[15px]">{translate("Ваш аккаунт и ключи")}</p>
      </div>

      <div className="stagger no-enter flex max-w-[760px] flex-col gap-5">
        <section className="card row flex-wrap !p-7 !gap-5">
          <Avatar name={me.name} size="lg" className="!size-[72px] !text-2xl" />
          <div className="min-w-0 flex-[1_1_200px]">
            <h2 className="text-2xl font-extrabold">{me.name}</h2>
            <p className="mut mt-1 text-[15px] [overflow-wrap:anywhere]">{me.email}</p>
          </div>
        </section>

        <section className="card !p-[26px_28px]">
          <h2 className="text-[19px] font-extrabold">{translate("Данные")}</h2>
          <div className="mt-4">
            <label className="l" htmlFor="nm">{translate("Имя")}</label>
            <input id="nm" className="f" value={me.name} disabled />
          </div>
          <div className="mt-4">
            <label className="l" htmlFor="em">
              Email
            </label>
            <input id="em" className="f opacity-70" disabled value={me.email} />
          </div>
          <p className="mut mt-2 text-[13px]">{translate("Имя и email пока изменить нельзя.")}</p>
        </section>

        <section className="card !p-[26px_28px]">
          <h2 className="text-[19px] font-extrabold">{translate("Ключи подписи")}</h2>
          <p className="mut mt-2 text-[14px] leading-[1.55]">{translate("Секретная доля ключа хранится только в этом браузере. Если очистить данные сайта, подписывать с этого устройства будет нельзя — поможет бэкап-файл.")}</p>
          <KeyShareWarning className="mt-3" />
          <div className="mt-2">
            {(fundsQuery.data?.items ?? []).map((fund) => (
              <KeyFundRow key={fund.id} fundId={fund.id} userId={me.id} name={fund.name} />
            ))}
            {(fundsQuery.data?.items.length ?? 0) === 0 && <p className="py-3 text-sm text-muted-foreground">{translate("Фондов пока нет.")}</p>}
          </div>
        </section>

        {closingFunds.length > 0 && (
          <section className="card !p-[26px_28px]">
            <h2 className="text-[19px] font-extrabold">{translate("Выплаты при закрытии")}</h2>
            <ul className="mt-2 divide-y divide-[#E3EAE4]">
              {closingFunds.map((fund) => (
                <li key={fund.id}>
                  <Link to="/funds/$fundId/closing" params={{ fundId: fund.id }} className="flex min-h-11 flex-wrap items-center justify-between gap-x-3 gap-y-1 py-2">
                    <span className="lnk min-w-0 break-words">{fund.name}</span>
                    <span className="mut text-sm">{fund.status === 'closing' ? translate("Идёт закрытие") : translate("Фонд закрыт")}</span>
                  </Link>
                </li>
              ))}
            </ul>
          </section>
        )}

        <section className="card !p-[26px_28px]">
          <h2 className="text-[19px] font-extrabold">{translate("Сессия")}</h2>
          <div className="row mt-[14px] flex-wrap justify-between gap-[14px]">
            <div>
              <b className="text-base">{translate("Это устройство")}</b>
              <p className="mut mt-[3px] text-[14px]">{translate("Вход действует до выхода из аккаунта")}</p>
            </div>
            <button type="button" onClick={logout} className="btn btn-bo !min-h-[46px]">
              <svg width="20" height="20" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round" aria-hidden>
                <path d="M9 4H5v16h4M16 8l4 4-4 4M20 12H9" />
              </svg>{translate("Выйти")}</button>
          </div>
        </section>
      </div>
    </div>
  )
}

function KeyFundRow({ fundId, userId, name }: { fundId: string; userId: string; name: string }) {
  const status = useFreshKeyShareStatus(fundId)
  return (
    <div className="row sep flex-wrap justify-between py-[14px]">
      <b className="text-base">{name}</b>
      {status === 'none' ? (
        <Swap value={status} className="pill" style={{ background: '#FDEBD0', color: '#8A4B05' }}>
          <Clock3 className="size-[14px]" strokeWidth={2.2} />{translate("Ключа нет в этом браузере")}</Swap>
      ) : (
        <Swap value={status} className="pill">
          <Check className="size-[14px]" strokeWidth={2.6} />
          {status === 'unlocked' ? translate("Ключ разблокирован") : translate("Ключ на этом устройстве")}
        </Swap>
      )}
      <KeyShareActions fundId={fundId} />
      <RecoveryKeyShareActions fundId={fundId} userId={userId} unlocked={status === 'unlocked'} />
    </div>
  )
}

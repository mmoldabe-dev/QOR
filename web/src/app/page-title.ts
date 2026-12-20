import { translate } from '../i18n/translate'
import { useQuery } from '@tanstack/react-query'
import { useRouterState } from '@tanstack/react-router'
import { useEffect } from 'react'
import { fundOptions, meOptions } from '../api/queries'

const BRAND = 'QOR'

/** Название экрана по пути; порядок важен: более конкретные пути выше. */
const PAGE_TITLES: [RegExp, string][] = [
  [/^\/demo\/?$/, translate("Демо-фонд")],
  [/^\/login\/?$/, translate("Вход")],
  [/^\/register\/?$/, translate("Регистрация")],
  [/^\/invites\/accept\/?$/, translate("Приглашение в фонд")],
  [/^\/notifications\/?$/, translate("Уведомления")],
  [/^\/profile\/?$/, translate("Профиль")],
  [/^\/history\/?$/, translate("История")],
  [/^\/funds\/?$/, translate("Фонды")],
  [/^\/funds\/new\/?$/, translate("Новый фонд")],
  [/^\/funds\/[^/]+\/?$/, translate("Обзор")],
  [/^\/funds\/[^/]+\/members\/?$/, translate("Участники")],
  [/^\/funds\/[^/]+\/deposit\/?$/, translate("Пополнить фонд")],
  [/^\/funds\/[^/]+\/keygen\/?$/, translate("Создание ключа")],
  [/^\/funds\/[^/]+\/history\/?$/, translate("История")],
  [/^\/funds\/[^/]+\/proposals\/?$/, translate("Заявки")],
  [/^\/funds\/[^/]+\/proposals\/new\/?$/, translate("Новая заявка")],
  [/^\/funds\/[^/]+\/proposals\/[^/]+\/?$/, translate("Заявка")],
  [/^\/funds\/[^/]+\/pots\/?$/, translate("Копилки")],
  [/^\/funds\/[^/]+\/pots\/[^/]+\/?$/, translate("Копилка")],
  [/^\/funds\/[^/]+\/loans\/?$/, translate("Займы")],
  [/^\/funds\/[^/]+\/loans\/[^/]+\/?$/, translate("Заём")],
  [/^\/funds\/[^/]+\/contributions\/?$/, translate("Вклады")],
  [/^\/funds\/[^/]+\/closing\/?$/, translate("Закрытие фонда")],
  [/^\/funds\/[^/]+\/splits\/?$/, translate("Расходы и долги")],
  [/^\/funds\/[^/]+\/calendar\/?$/, translate("Календарь")],
  [/^\/chat\/?$/, translate("Чат")],
  [/^\/funds\/[^/]+\/analytics\/?$/, translate("Аналитика")],
]

const FUND_PATH = /^\/funds\/([^/]+)\/.+/

/** Заголовок вкладки: «Копилки · Поездка в горы — QOR». Корень: лендинг для гостя, «Главная» для вошедшего. */
export function pageTitle(pathname: string, signedIn: boolean, fundName?: string): string {
  if (pathname === '/') return signedIn ? translate("Главная — {0}", BRAND) : translate("{0}: общие деньги, которые никто не потратит в одиночку", BRAND)
  const page = PAGE_TITLES.find(([pattern]) => pattern.test(pathname))?.[1]
  if (!page) return BRAND
  return fundName ? `${page} · ${fundName} — ${BRAND}` : `${page} — ${BRAND}`
}

/** Обновляет document.title при каждой смене маршрута. */
export function usePageTitle(): void {
  const pathname = useRouterState({ select: (s) => s.location.pathname })
  const me = useQuery(meOptions)
  const fundId = FUND_PATH.exec(pathname)?.[1]
  const enabled = fundId !== undefined && fundId !== 'new'
  const fund = useQuery({ ...fundOptions(fundId ?? ''), enabled })
  const title = pageTitle(pathname, me.data !== undefined, enabled ? fund.data?.name : undefined)
  useEffect(() => {
    document.title = title
  }, [title])
}

import { useQuery } from '@tanstack/react-query'
import { useRouterState } from '@tanstack/react-router'
import { useEffect } from 'react'
import { fundOptions, meOptions } from '../api/queries'

const BRAND = 'Zcash Fund'

/** Название экрана по пути; порядок важен: более конкретные пути выше. */
const PAGE_TITLES: [RegExp, string][] = [
  [/^\/demo\/?$/, 'Демо-фонд'],
  [/^\/login\/?$/, 'Вход'],
  [/^\/register\/?$/, 'Регистрация'],
  [/^\/invites\/accept\/?$/, 'Приглашение в фонд'],
  [/^\/notifications\/?$/, 'Уведомления'],
  [/^\/profile\/?$/, 'Профиль'],
  [/^\/history\/?$/, 'История'],
  [/^\/funds\/?$/, 'Фонды'],
  [/^\/funds\/new\/?$/, 'Новый фонд'],
  [/^\/funds\/[^/]+\/?$/, 'Обзор'],
  [/^\/funds\/[^/]+\/members\/?$/, 'Участники'],
  [/^\/funds\/[^/]+\/deposit\/?$/, 'Пополнить фонд'],
  [/^\/funds\/[^/]+\/keygen\/?$/, 'Создание ключа'],
  [/^\/funds\/[^/]+\/history\/?$/, 'История'],
  [/^\/funds\/[^/]+\/proposals\/?$/, 'Заявки'],
  [/^\/funds\/[^/]+\/proposals\/new\/?$/, 'Новая заявка'],
  [/^\/funds\/[^/]+\/proposals\/[^/]+\/?$/, 'Заявка'],
  [/^\/funds\/[^/]+\/pots\/?$/, 'Копилки'],
  [/^\/funds\/[^/]+\/pots\/[^/]+\/?$/, 'Копилка'],
  [/^\/funds\/[^/]+\/loans\/?$/, 'Займы'],
  [/^\/funds\/[^/]+\/loans\/[^/]+\/?$/, 'Заём'],
  [/^\/funds\/[^/]+\/contributions\/?$/, 'Вклады'],
  [/^\/funds\/[^/]+\/closing\/?$/, 'Закрытие фонда'],
  [/^\/funds\/[^/]+\/splits\/?$/, 'Расходы и долги'],
  [/^\/funds\/[^/]+\/calendar\/?$/, 'Календарь'],
  [/^\/funds\/[^/]+\/chat\/?$/, 'Чат'],
  [/^\/funds\/[^/]+\/analytics\/?$/, 'Аналитика'],
]

const FUND_PATH = /^\/funds\/([^/]+)\/.+/

/** Заголовок вкладки: «Копилки · Поездка в горы — Zcash Fund». Корень: лендинг для гостя, «Главная» для вошедшего. */
export function pageTitle(pathname: string, signedIn: boolean, fundName?: string): string {
  if (pathname === '/') return signedIn ? `Главная — ${BRAND}` : `${BRAND}: общие деньги, которые никто не потратит в одиночку`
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

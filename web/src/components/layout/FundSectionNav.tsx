import { useQuery } from '@tanstack/react-query'
import { Link, useRouterState } from '@tanstack/react-router'
import { useEffect, useLayoutEffect, useRef, useState } from 'react'
import { visibleFundSections, type FundSection } from '../../app/fund-sections'
import { fundOptions } from '../../api/queries'
import { cn } from '../../lib/utils'
import { useChatUnread } from '../../lib/chat-unread'
import { FundHeader } from '../fund/FundHeader'
import { Pulse } from '../ui/motion'
import { prefersReducedMotion } from '../../lib/motion/hooks'

const FUND_PATH = /^\/funds\/([^/]+)(?:\/|$)/

function isActive(section: FundSection, fundId: string, pathname: string): boolean {
  const base = `/funds/${fundId}`
  const target = section.to.replace('$fundId', fundId)
  return target === base ? pathname === base : pathname === target || pathname.startsWith(`${target}/`)
}

type PillRect = { x: number; y: number; w: number; h: number }

/**
 * Шапка фонда и навигация по его разделам: на каждом экране /funds/<id>/…; на узких экранах вкладки прокручиваются.
 * Оболочка живёт между экранами, поэтому шапка не пересоздаётся, а плашка активной вкладки скользит к новой.
 */
export function FundSectionNav() {
  const pathname = useRouterState({ select: (s) => s.location.pathname })
  const fundId = FUND_PATH.exec(pathname)?.[1]
  const enabled = fundId !== undefined && fundId !== 'new'
  const fundQuery = useQuery({ ...fundOptions(fundId ?? ''), enabled })
  const unreadChat = useChatUnread(fundId ?? '')
  const listRef = useRef<HTMLUListElement>(null)
  const [pill, setPill] = useState<PillRect | null>(null)
  const [armed, setArmed] = useState(false)
  const fund = fundQuery.data
  const sections = fund ? visibleFundSections({ fund, role: fund.my_role, isTemporary: fund.type === 'temporary' }) : []
  const activeKey = enabled ? sections.find((section) => isActive(section, fundId, pathname))?.key : undefined

  // Положение плашки: из геометрии активной ссылки; пересчитывается при смене вкладки и размера
  useLayoutEffect(() => {
    const list = listRef.current
    if (!list) return
    const measure = () => {
      const el = list.querySelector<HTMLElement>('[aria-current="page"]')
      setPill(el ? { x: el.offsetLeft, y: el.offsetTop, w: el.offsetWidth, h: el.offsetHeight } : null)
    }
    measure()
    const observer = new ResizeObserver(measure)
    observer.observe(list)
    return () => observer.disconnect()
  }, [activeKey, fund?.id])

  // Анимация плашки включается после первой расстановки, чтобы она не «приезжала» с нуля
  useEffect(() => {
    const frame = requestAnimationFrame(() => setArmed(true))
    return () => cancelAnimationFrame(frame)
  }, [])

  // На узких экранах активная вкладка выводится в видимую часть полосы
  useEffect(() => {
    const el = listRef.current?.querySelector<HTMLElement>('[aria-current="page"]')
    el?.scrollIntoView({ inline: 'center', block: 'nearest', behavior: armed && !prefersReducedMotion() ? 'smooth' : 'auto' })
    // armed нужен только для выбора поведения, не для перезапуска
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [activeKey])

  if (!enabled || !fund) return null

  return (
    <>
      <FundHeader fundId={fund.id} />
      <nav aria-label="Разделы фонда" className="-mx-4 mb-6 overflow-x-auto px-4 pb-1 md:mx-0 md:px-0">
        <ul ref={listRef} className="relative flex w-max min-w-full list-none gap-1.5 md:w-full md:flex-wrap">
          {pill && (
            <span
              aria-hidden
              data-armed={armed}
              className="tab-pill"
              style={{ width: pill.w, height: pill.h, transform: `translate(${pill.x}px, ${pill.y}px)` }}
            />
          )}
          {sections.map((section) => {
            const Icon = section.icon
            const active = isActive(section, fundId, pathname)
            const className = cn(
              'relative z-[1] flex h-10 items-center gap-1.5 whitespace-nowrap rounded-full border px-3 text-sm font-bold outline-offset-2 transition-colors duration-200 focus-visible:outline-2 focus-visible:outline-ring',
              active ? 'border-[#14231C] text-white' : 'border-[#CFD9D2] text-[#14231C] hover:bg-[#F1F5F2]',
            )
            return (
              <li key={section.key} className="rounded-full bg-white">
                <Link to={section.to} params={{ fundId }} activeOptions={{ exact: section.to === '/funds/$fundId' }} className={className} aria-current={active ? 'page' : undefined}>
                  <Icon className="size-4" strokeWidth={1.8} aria-hidden />
                  {section.label}
                  {section.key === 'chat' && unreadChat > 0 && (
                    <Pulse value={unreadChat} className="rounded-full bg-[#FFE1DC] px-[7px] py-[2px] text-[11px] font-bold leading-none text-[#A5200F]">
                      <span aria-label={`Непрочитанных сообщений: ${unreadChat}`}>{Math.min(unreadChat, 99)}</span>
                    </Pulse>
                  )}
                </Link>
              </li>
            )
          })}
        </ul>
      </nav>
    </>
  )
}

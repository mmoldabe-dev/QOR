import { translate } from '../../i18n/translate'
import { ChevronLeft } from 'lucide-react'
import type { ReactNode } from 'react'

/** Содержимое ссылки «Назад»: оборачивается в <Link className="lnk"> на месте. */
export function BackLabel({ children = translate("Назад") }: { children?: ReactNode }) {
  return (
    <>
      <ChevronLeft className="size-[18px]" strokeWidth={1.8} />
      {children}
    </>
  )
}

/** Шапка экрана: назад, заголовок, подзаголовок, действия справа. */
export function PageHeader({ back, title, subtitle, badges, actions }: { back?: ReactNode; title: ReactNode; subtitle?: ReactNode; badges?: ReactNode; actions?: ReactNode }) {
  return (
    <div className="mb-6">
      {back && <div className="mb-[14px]">{back}</div>}
      <div className="flex flex-wrap items-start justify-between gap-3">
        <div className="min-w-0">
          <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
            <h1 className="text-[28px] font-extrabold leading-tight tracking-[-0.02em] md:text-[30px]">{title}</h1>
            {badges}
          </div>
          {subtitle && <p className="mut mt-1.5 text-[15px]">{subtitle}</p>}
        </div>
        {actions && <div className="flex flex-wrap items-center gap-2.5">{actions}</div>}
      </div>
    </div>
  )
}

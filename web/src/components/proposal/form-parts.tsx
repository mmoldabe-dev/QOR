import { translate } from '../../i18n/translate'
import { useQuery } from '@tanstack/react-query'
import { Users } from 'lucide-react'
import type { ReactNode } from 'react'
import { ApiError, errorText } from '../../api/errors'
import { fundOptions, membersOptions } from '../../api/queries'
import { VOTING_DURATIONS } from '../../lib/money-forms'
import { Alert, Spinner } from '../ui/feedback'
import { SuccessCheck } from '../ui/motion'

export function Field({ id, label, error, hint, action, children }: { id: string; label: string; error?: string; hint?: ReactNode; action?: ReactNode; children: ReactNode }) {
  return (
    <div className="mt-5">
      <div className="row justify-between">
        <label className="l !mb-0" htmlFor={id}>
          {label}
        </label>
        {action}
      </div>
      <div className="mt-1.5">{children}</div>
      {error ? (
        <p role="alert" className="shake mt-1 text-xs text-destructive">
          {error}
        </p>
      ) : (
        hint && <p className="mut mt-1.5 text-[13px] leading-snug">{hint}</p>
      )}
    </div>
  )
}

export function DurationSelect({ id = 'hours', registration }: { id?: string; registration: object }) {
  return (
    <Field id={id} label={translate("Голосование открыто")}>
      <select id={id} className="f appearance-none" {...registration}>
        {VOTING_DURATIONS.map((d) => (
          <option key={d.hours} value={String(d.hours)}>
            {d.label}
          </option>
        ))}
      </select>
    </Field>
  )
}

/** Ошибка сервера под формой; коды из fieldCodes показываются у поля, а не здесь. */
export function ServerError({ error, fieldCodes = [] }: { error: unknown; fieldCodes?: string[] }) {
  if (!error || (error instanceof ApiError && fieldCodes.includes(error.code))) return null
  return (
    <div className="mt-4">
      <Alert variant="destructive">{errorText(error)}</Alert>
    </div>
  )
}

export function SubmitButton({ pending, success = false, children, disabled }: { pending: boolean; success?: boolean; children: ReactNode; disabled?: boolean }) {
  return (
    <button type="submit" className="btn btn-bg mt-7 w-full !min-h-[52px] !text-base" disabled={pending || disabled}>
      {success ? <SuccessCheck label={translate("Заявка создана")} className="!bg-white !text-[#13804A]" /> : pending && <Spinner className="text-white" />}
      {children}
    </button>
  )
}

/** Рамка формы заявки: карточка слева, пояснения справа. */
export function FormFrame({ title, intro, onSubmit, children, aside }: { title: string; intro?: ReactNode; onSubmit: () => void; children: ReactNode; aside: ReactNode }) {
  return (
    <div className="stagger no-enter flex flex-wrap items-start gap-6">
      <form
        onSubmit={(e) => {
          e.preventDefault()
          onSubmit()
        }}
        noValidate
        className="card min-w-0 flex-[1_1_440px] !p-[22px] md:!p-[30px]"
      >
        <h2 className="text-xl font-extrabold">{title}</h2>
        {intro && <p className="mut mt-1.5 text-[14px] leading-[1.55]">{intro}</p>}
        {children}
      </form>
      <aside className="flex w-full min-w-[280px] flex-col gap-[18px] lg:w-[360px] lg:flex-none">{aside}</aside>
    </div>
  )
}

export function SummaryRow({ label, children, strong }: { label: string; children: ReactNode; strong?: boolean }) {
  return (
    <div className={strong ? 'row justify-between pt-[14px] text-[18px] font-extrabold' : 'row sep justify-between py-3 text-[15px]'}>
      <span className={strong ? undefined : 'mut'}>{label}</span>
      <b className="text-right">{children}</b>
    </div>
  )
}

/** Карточка «нужно m из n подписей» с пояснением по виду заявки. */
export function ThresholdCard({ fundId, children }: { fundId: string; children: ReactNode }) {
  const fund = useQuery(fundOptions(fundId))
  const members = useQuery(membersOptions(fundId))
  const voters = (members.data?.items ?? []).filter((m) => m.role !== 'restricted').length
  return (
    <div className="card" style={{ background: '#F0F9F3', borderColor: '#CDE6D5' }}>
      <div className="row gap-2.5 text-[16px] font-extrabold text-[#0F5C3A]">
        <Users className="size-[22px]" strokeWidth={1.8} />
        {fund.data ? translate("Нужно {0} из {1} голосов", fund.data.threshold, voters) : translate("Голосование участников")}
      </div>
      <p className="mt-2 text-[14px] leading-[1.55] text-[#35463C]">{children}</p>
    </div>
  )
}

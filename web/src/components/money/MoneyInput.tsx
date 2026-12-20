import { translate } from '../../i18n/translate'
import { useId, useState, type ComponentProps } from 'react'
import { useController, type Control, type FieldPathByValue, type FieldValues } from 'react-hook-form'
import { formatKztInput, parseKztToZat, type KztRate } from '../../lib/fiat'
import { zatToZecInput } from '../../lib/money-forms'
import { formatZatAmount, parseZecToZat } from '../../lib/money'
import { useKztQuote } from '../../lib/use-kzt-rate'
import { cn } from '../../lib/utils'

type MoneyInputProps = Omit<ComponentProps<'input'>, 'value' | 'onChange' | 'type' | 'inputMode'> & {
  /** Формы по-прежнему хранят точное значение в ZEC. */
  value: string
  onChange?: (zec: string) => void
  showConversion?: boolean
}

const INVALID_AMOUNT = 'invalid'

function toZecInput(text: string, rate?: KztRate): string {
  if (!rate || text.trim() === '') return text
  const zat = parseKztToZat(text, rate)
  return zat === null ? INVALID_AMOUNT : zatToZecInput(zat)
}

export function MoneyInput({ id, value, onChange, showConversion = true, className, ...input }: MoneyInputProps) {
  const { rate: liveRate, isPending } = useKztQuote()
  const [focused, setFocused] = useState<{ rate: KztRate | undefined } | null>(null)
  const [draft, setDraft] = useState<{ text: string; zec: string; rate: KztRate | undefined }>()
  const descriptionId = useId()
  const rate = focused ? focused.rate : liveRate
  const zat = parseZecToZat(value)
  const formatted = rate && zat !== null ? formatKztInput(zat, rate) : value
  const text = draft?.zec === value && (draft.rate === rate || value === INVALID_AMOUNT)
    ? draft.text
    : value === INVALID_AMOUNT ? '' : formatted
  const hasConversion = Boolean(rate) && showConversion && zat !== null
  const unitDescription = isPending ? translate("Курс тенге загружается.") : rate ? translate("Сумма в тенге.") : translate("Сумма в ZEC. Курс тенге пока недоступен.")

  return (
    <>
      <div className="relative">
        <input
          {...input}
          id={id}
          className={cn('f tabular !pr-12', className)}
          inputMode="decimal"
          value={isPending ? '' : text}
          disabled={isPending || input.disabled}
          aria-invalid={input['aria-invalid'] || value === INVALID_AMOUNT}
          aria-describedby={cn(descriptionId, input['aria-describedby'])}
          onFocus={(event) => {
            setFocused({ rate: liveRate })
            input.onFocus?.(event)
          }}
          onBlur={(event) => {
            setFocused(null)
            input.onBlur?.(event)
          }}
          onChange={(event) => {
            const text = event.target.value
            const zec = toZecInput(text, rate)
            setDraft({ text, zec, rate })
            onChange?.(zec)
          }}
        />
        <span aria-hidden="true" className="mut pointer-events-none absolute inset-y-0 right-3 grid place-items-center text-[13px] font-semibold">
          {isPending ? '…' : rate ? '₸' : 'ZEC'}
        </span>
      </div>
      <span id={descriptionId} className={hasConversion ? 'mut mt-1 block text-[13px]' : 'sr-only'}>
        <span className="sr-only">{unitDescription} </span>
        {hasConversion && zat !== null && <span data-testid="zec-conversion">{formatZatAmount(zat, { trimTrailingZeros: true })}</span>}
      </span>
    </>
  )
}

export function FormMoneyInput<T extends FieldValues>({ control, name, ...input }: Omit<MoneyInputProps, 'value' | 'onChange' | 'name'> & {
  control: Control<T>
  name: FieldPathByValue<T, string>
}) {
  const { field, fieldState } = useController({ control, name })
  return <MoneyInput {...input} {...field} aria-invalid={fieldState.invalid} />
}

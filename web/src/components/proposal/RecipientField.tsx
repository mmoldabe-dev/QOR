import { translate } from '../../i18n/translate'
import { useInfiniteQuery, useQuery } from '@tanstack/react-query'
import { ClipboardPaste, Info } from 'lucide-react'
import { useMemo, useState } from 'react'
import type { UseFormRegisterReturn } from 'react-hook-form'
import { flattenPages, payoutAddressOptions, proposalsInfiniteOptions } from '../../api/queries'
import { ADDRESS_EXAMPLE, addressHint, shortAddress } from '../../lib/zcash-address'
import { cn } from '../../lib/utils'
import { Field } from './form-parts'

const MAX_RECENT = 6
const MANUAL = ''

/**
 * Поле «Адрес получателя»: куда уйдут деньги, это адрес кошелька Zcash (utest1… в тестовой сети), не номер счёта в банке.
 * Выбор из своего адреса выплаты и недавних получателей фонда, ручной ввод, вставка из буфера и подсказка по формату.
 * Адреса других участников контракт не отдаёт (только свой адрес выплаты), поэтому такого пункта нет.
 */
export function RecipientField({
  fundId,
  label = translate("Адрес получателя"),
  value,
  registration,
  onPick,
  error,
}: {
  fundId: string
  label?: string
  value: string
  registration: UseFormRegisterReturn
  onPick: (address: string) => void
  error?: string
}) {
  const own = useQuery(payoutAddressOptions(fundId)).data?.address
  const proposals = useInfiniteQuery(proposalsInfiniteOptions(fundId))
  const recent = useMemo(() => {
    const seen = new Set<string>(own ? [own] : [])
    const out: { address: string; purpose: string }[] = []
    for (const p of flattenPages(proposals.data)) {
      if (!p.recipient || seen.has(p.recipient)) continue
      seen.add(p.recipient)
      out.push({ address: p.recipient, purpose: p.purpose })
      if (out.length === MAX_RECENT) break
    }
    return out
  }, [proposals.data, own])

  const [pasteNote, setPasteNote] = useState<string | null>(null)
  const hint = addressHint(value)
  const trimmed = value.trim()
  const selected = trimmed === own || recent.some((r) => r.address === trimmed) ? trimmed : MANUAL

  const paste = async () => {
    try {
      const text = (await navigator.clipboard.readText()).trim()
      if (text === '') setPasteNote(translate("Буфер обмена пуст."))
      else {
        onPick(text)
        setPasteNote(null)
      }
    } catch {
      setPasteNote(translate("Браузер не дал прочитать буфер: вставьте адрес в поле вручную (Ctrl+V)."))
    }
  }

  return (
    <Field id="recipient" label={label} error={error}>
      {(own || recent.length > 0) && (
        <select aria-label={translate("Выбрать адрес из списка")} className="f mb-2 appearance-none" value={selected} onChange={(e) => onPick(e.target.value)}>
          <option value={MANUAL}>{translate("Ввести вручную")}</option>
          {own && (
            <optgroup label={translate("Мой адрес выплаты")}>
              <option value={own}>{translate("Мой адрес · ")}{shortAddress(own)}</option>
            </optgroup>
          )}
          {recent.length > 0 && (
            <optgroup label={translate("Недавние получатели фонда")}>
              {recent.map((r) => (
                <option key={r.address} value={r.address}>
                  {shortAddress(r.address)} · {r.purpose.length > 28 ? `${r.purpose.slice(0, 28)}…` : r.purpose}
                </option>
              ))}
            </optgroup>
          )}
        </select>
      )}
      <div className="flex gap-2">
        <input id="recipient" className="f mono min-w-0 flex-1 !text-[13px]" placeholder={`${ADDRESS_EXAMPLE}`} autoComplete="off" spellCheck={false} {...registration} />
        <button type="button" onClick={() => void paste()} className="btn btn-bo !min-h-12 gap-1.5 !px-3.5 !text-[14px]">
          <ClipboardPaste className="size-4" strokeWidth={1.8} aria-hidden />{translate("Вставить")}</button>
      </div>
      {!error && hint && (
        <p className={cn('mt-1.5 text-[13px] leading-snug', hint.tone === 'ok' ? 'text-[#13804A]' : 'text-[#B54708]')} data-testid="recipient-hint">
          {hint.text}
        </p>
      )}
      {!error && !hint && <p className="mut mt-1.5 text-[13px] leading-snug">{translate("Адрес кошелька Zcash в тестовой сети, например ")}{ADDRESS_EXAMPLE}.</p>}
      {pasteNote && <p className="mt-1 text-[13px] text-[#B54708]">{pasteNote}</p>}
      <details className="mt-2 rounded-[14px] bg-[#F4F7F4] px-3.5 py-2.5 text-[13px] leading-[1.5] text-[#35463C]">
        <summary className="flex cursor-pointer items-center gap-1.5 font-bold text-[#14231C]">
          <Info className="size-4" strokeWidth={1.8} aria-hidden />{translate("Что это за адрес и зачем он нужен")}</summary>
        <p className="mt-2">{translate("Это адрес кошелька в сети Zcash, не номер банковского счёта. Получатель создаёт его в своём кошельке Zcash и присылает вам; в тестовой сети он начинается с ")}<b>utest1…</b>
        </p>
        <p className="mt-1.5">{translate("Адрес входит в то, что подписывают участники: коллективная подпись покрывает и сумму, и получателя. Поэтому после голосования ни сумму, ни получателя подменить нельзя.")}</p>
      </details>
    </Field>
  )
}

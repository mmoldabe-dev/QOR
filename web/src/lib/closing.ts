import { translate } from '../i18n/translate'
import { z } from 'zod'
import type { components } from '../api/types.gen'
import { addressField, votingDeadline, zecFeeField } from './money-forms'
import { parseZecToZat } from './money'

type FundClosing = components['schemas']['FundClosing']
export type ClosingBlocker = FundClosing['blockers'][number]

/** Куда вести человека, чтобы снять препятствие. */
export type BlockerTarget = 'loans' | 'pots' | 'proposals' | 'contributions' | 'payout' | null

export const BLOCKER_META: Record<ClosingBlocker, { title: string; text: string; target: BlockerTarget; linkLabel?: string }> = {
  loans_outstanding: {
    title: translate("Есть невозвращённые займы"),
    text: translate("Пока участники не вернули деньги или долг не списан голосованием, фонд закрыть нельзя."),
    target: 'loans',
    linkLabel: translate("К займам"),
  },
  pots_not_empty: {
    title: translate("В копилках остались деньги"),
    text: translate("Переведите остатки обратно в фонд и закройте копилки."),
    target: 'pots',
    linkLabel: translate("К копилкам"),
  },
  guarantees_active: {
    title: translate("Есть действующие гарантии"),
    text: translate("Гарантии снимаются, когда заём возвращён или долг списан."),
    target: 'loans',
    linkLabel: translate("К займам"),
  },
  proposals_in_flight: {
    title: translate("Есть заявки в работе"),
    text: translate("Дождитесь, пока открытые заявки будут подтверждены, отклонены или отменены."),
    target: 'proposals',
    linkLabel: translate("К заявкам"),
  },
  payout_recipients_missing: {
    title: translate("У участников нет положительных чистых вкладов"),
    text: translate("По учтённым вкладам невозможно определить получателей остатка. Проверьте подтверждённые пополнения и расчёт вкладов."),
    target: 'contributions',
    linkLabel: translate("Проверить вклады"),
  },
  payout_address_missing: {
    title: translate("Не у всех указан адрес выплаты"),
    text: translate("Каждый участник с положительной долей задаёт адрес, на который придёт его выплата."),
    target: 'payout',
    linkLabel: translate("Указать свой адрес"),
  },
  payout_in_progress: {
    title: translate("Выплата уже создана"),
    text: translate("Заявка на выплату проходит голосование и подпись. Новую создать нельзя."),
    target: 'proposals',
    linkLabel: translate("К заявкам"),
  },
}

/** Сколько участников получит выплату и сумма выплат. */
export function payoutTotals(payouts: FundClosing['payouts']): { recipients: number; total: bigint } {
  let total = 0n
  let recipients = 0
  for (const p of payouts) {
    const value = BigInt(p.payout_zat)
    if (value > 0n) {
      recipients++
      total += value
    }
  }
  return { recipients, total }
}

export const payoutAddressFormSchema = z.object({ address: addressField })

export const closingPayoutFormSchema = z.object({
  maxFee: zecFeeField,
  hours: z.string().regex(/^\d+$/, translate("Выберите срок голосования")),
})
export type ClosingPayoutFormValues = z.infer<typeof closingPayoutFormSchema>

export function buildClosingPayoutBody(v: ClosingPayoutFormValues, now?: number): { max_fee_zat: string; expires_at: string } {
  const fee = parseZecToZat(v.maxFee)
  if (fee === null) throw new Error(translate("Некорректная комиссия: {0}", v.maxFee))
  return { max_fee_zat: fee.toString(), expires_at: votingDeadline(Number(v.hours), now) }
}

/** Этапы закрытия фонда для индикатора на экране закрытия; -1 для фонда без ключа. */
export function closingStage(status: components['schemas']['FundStatus']): number {
  return status === 'active' ? 0 : status === 'closing' ? 1 : status === 'closed' ? 2 : -1
}

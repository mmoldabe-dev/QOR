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
    title: 'Есть невозвращённые займы',
    text: 'Пока участники не вернули деньги или долг не списан голосованием, фонд закрыть нельзя.',
    target: 'loans',
    linkLabel: 'К займам',
  },
  pots_not_empty: {
    title: 'В копилках остались деньги',
    text: 'Переведите остатки обратно в фонд и закройте копилки.',
    target: 'pots',
    linkLabel: 'К копилкам',
  },
  guarantees_active: {
    title: 'Есть действующие гарантии',
    text: 'Гарантии снимаются, когда заём возвращён или долг списан.',
    target: 'loans',
    linkLabel: 'К займам',
  },
  proposals_in_flight: {
    title: 'Есть заявки в работе',
    text: 'Дождитесь, пока открытые заявки будут подтверждены, отклонены или отменены.',
    target: 'proposals',
    linkLabel: 'К заявкам',
  },
  payout_recipients_missing: {
    title: 'У участников нет положительных чистых вкладов',
    text: 'По учтённым вкладам невозможно определить получателей остатка. Проверьте подтверждённые пополнения и расчёт вкладов.',
    target: 'contributions',
    linkLabel: 'Проверить вклады',
  },
  payout_address_missing: {
    title: 'Не у всех указан адрес выплаты',
    text: 'Каждый участник с положительной долей задаёт адрес, на который придёт его выплата.',
    target: 'payout',
    linkLabel: 'Указать свой адрес',
  },
  payout_in_progress: {
    title: 'Выплата уже создана',
    text: 'Заявка на выплату проходит голосование и подпись. Новую создать нельзя.',
    target: 'proposals',
    linkLabel: 'К заявкам',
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
  hours: z.string().regex(/^\d+$/, 'Выберите срок голосования'),
})
export type ClosingPayoutFormValues = z.infer<typeof closingPayoutFormSchema>

export function buildClosingPayoutBody(v: ClosingPayoutFormValues, now?: number): { max_fee_zat: string; expires_at: string } {
  const fee = parseZecToZat(v.maxFee)
  if (fee === null) throw new Error(`Некорректная комиссия: ${v.maxFee}`)
  return { max_fee_zat: fee.toString(), expires_at: votingDeadline(Number(v.hours), now) }
}

/** Этапы закрытия фонда для индикатора на экране закрытия; -1 для фонда без ключа. */
export function closingStage(status: components['schemas']['FundStatus']): number {
  return status === 'active' ? 0 : status === 'closing' ? 1 : status === 'closed' ? 2 : -1
}

import { translate } from '../i18n/translate'
import { z } from 'zod'
import type { components } from '../api/types.gen'
import { positiveZecField } from './money-forms'
import { parseZecToZat } from './money'

type Loan = components['schemas']['Loan']
type ChainTransaction = components['schemas']['ChainTransaction']
type LoanRepayment = components['schemas']['LoanRepayment']

export type AttributableDeposit = {
  txid: string
  detectedAt: string
  /** Часть транзакции на адрес участника. */
  depositZat: bigint
  /** Уже засчитано в возвраты этого займа. */
  usedZat: bigint
  remainingZat: bigint
}

/**
 * Подтверждённые входящие пополнения участника, из которых можно засчитать возврат.
 * Сервер знает про зачёт по всем займам; здесь вычитаются только возвраты этого займа,
 * поэтому остаток подсказка, а не гарантия (deposit_already_attributed придёт с сервера).
 */
export function attributableDeposits(
  transactions: readonly ChainTransaction[],
  repayments: readonly LoanRepayment[],
): AttributableDeposit[] {
  const used = new Map<string, bigint>()
  for (const r of repayments) used.set(r.txid, (used.get(r.txid) ?? 0n) + BigInt(r.amount_zat))
  const result: AttributableDeposit[] = []
  for (const tx of transactions) {
    if (tx.direction !== 'incoming' || tx.status !== 'confirmed' || tx.my_deposit_zat === undefined) continue
    const depositZat = BigInt(tx.my_deposit_zat)
    if (depositZat <= 0n) continue
    const usedZat = used.get(tx.txid) ?? 0n
    const remainingZat = depositZat > usedZat ? depositZat - usedZat : 0n
    result.push({ txid: tx.txid, detectedAt: tx.detected_at, depositZat, usedZat, remainingZat })
  }
  return result
}

/** Срок возврата прошёл, а долг остался. */
export function isOverdue(loan: Pick<Loan, 'status' | 'due_at'>, now: number = Date.now()): boolean {
  return loan.status === 'active' && loan.due_at !== undefined && new Date(loan.due_at).getTime() < now
}

/** Меньшее из двух zatoshi. */
export function minZat(a: bigint, b: bigint): bigint {
  return a < b ? a : b
}


export const repaymentFormSchema = z.object({
  txid: z.string().trim().toLowerCase().regex(/^[0-9a-f]{64}$/, translate("Txid: 64 символа 0-9 и a-f")),
  outputIndex: z.string().regex(/^\d{1,9}$/, translate("Номер выхода: целое число от 0")),
  amount: positiveZecField,
})
export type RepaymentFormValues = z.infer<typeof repaymentFormSchema>

export function buildRepaymentBody(v: RepaymentFormValues): { txid: string; output_index: number; amount_zat: string } {
  const amount = parseZecToZat(v.amount)
  if (amount === null) throw new Error(translate("Некорректная сумма: {0}", v.amount))
  return { txid: v.txid.trim().toLowerCase(), output_index: Number(v.outputIndex), amount_zat: amount.toString() }
}

export const guaranteeFormSchema = z.object({ amount: positiveZecField })
export type GuaranteeFormValues = z.infer<typeof guaranteeFormSchema>

/** Сколько ещё можно заложить гарантиями: остаток долга минус действующие гарантии. */
export function guaranteeRoom(outstandingZat: string, guarantees: readonly Pick<components['schemas']['LoanGuarantee'], 'amount_zat' | 'status'>[]): bigint {
  const locked = guarantees.filter((g) => g.status === 'active').reduce((sum, g) => sum + BigInt(g.amount_zat), 0n)
  const room = BigInt(outstandingZat) - locked
  return room > 0n ? room : 0n
}

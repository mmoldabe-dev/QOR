import { translate } from '../i18n/translate'
import { z } from 'zod'
import type { LoanProposalInput, LoanWriteoffProposalInput, PotTransferProposalInput, ReimbursementProposalInput, SpendProposalInput } from '../api/mutations'
import type { PotDirection } from './statuses'
import { addressField, positiveZecField, votingDeadline, zecFeeField } from './money-forms'
import { parseZecToZat } from './money'

/**
 * Схемы и сборка тел заявок денежных видов. Поля формы строки как в полях ввода;
 * в API они превращаются в zatoshi только здесь, через bigint.
 */

const hoursField = z.string().regex(/^\d+$/, translate("Выберите срок голосования"))
const purposeField = (hint: string) => z.string().trim().min(1, hint).max(500, translate("Не больше 500 символов"))

export const spendFormSchema = z.object({
  recipient: addressField,
  amount: positiveZecField,
  maxFee: zecFeeField,
  sourcePotId: z.string(),
  purpose: purposeField(translate("Укажите цель расхода")),
  hours: hoursField,
})
export type SpendFormValues = z.infer<typeof spendFormSchema>

export const potTransferFormSchema = z.object({
  potId: z.string().min(1, translate("Выберите копилку")),
  direction: z.enum(['to_pot', 'from_pot']),
  amount: positiveZecField,
  purpose: purposeField(translate("Коротко опишите, зачем перенос")),
  hours: hoursField,
})
export type PotTransferFormValues = z.infer<typeof potTransferFormSchema>

/** Срок займа: дата в будущем или пусто. */
const dueDateField = z.string().refine((v) => v === '' || dueDateToIso(v) !== undefined, translate("Срок возврата должен быть в будущем"))

export const loanFormSchema = z.object({
  borrowerMemberId: z.string().min(1, translate("Выберите заёмщика")),
  recipient: addressField,
  amount: positiveZecField,
  maxFee: zecFeeField,
  dueDate: dueDateField,
  purpose: purposeField(translate("Укажите цель займа")),
  hours: hoursField,
})
export type LoanFormValues = z.infer<typeof loanFormSchema>

export const reimbursementFormSchema = z.object({
  recipient: addressField,
  amount: positiveZecField,
  maxFee: zecFeeField,
  purpose: purposeField(translate("Укажите, что вы оплатили")),
  hours: hoursField,
})
export type ReimbursementFormValues = z.infer<typeof reimbursementFormSchema>

export const writeoffFormSchema = z.object({
  loanId: z.string().min(1, translate("Выберите заём")),
  purpose: purposeField(translate("Укажите причину списания")),
  hours: hoursField,
})
export type WriteoffFormValues = z.infer<typeof writeoffFormSchema>

/** Дата «ГГГГ-ММ-ДД» из <input type=date> → конец этого дня по местному времени; не в будущем → undefined. */
export function dueDateToIso(value: string, now: number = Date.now()): string | undefined {
  if (!/^\d{4}-\d{2}-\d{2}$/.test(value)) return undefined
  const date = new Date(`${value}T23:59:59`)
  if (Number.isNaN(date.getTime()) || date.getTime() <= now) return undefined
  return date.toISOString()
}

function zat(value: string): string {
  const parsed = parseZecToZat(value)
  if (parsed === null) throw new Error(translate("Некорректная сумма: {0}", value))
  return parsed.toString()
}

export function buildSpendInput(v: SpendFormValues, now?: number): SpendProposalInput {
  return {
    amount_zat: zat(v.amount),
    max_fee_zat: zat(v.maxFee),
    recipient: v.recipient.trim(),
    purpose: v.purpose.trim(),
    expires_at: votingDeadline(Number(v.hours), now),
    ...(v.sourcePotId ? { source_pot_id: v.sourcePotId } : {}),
  }
}

export function buildPotTransferInput(v: PotTransferFormValues, now?: number): PotTransferProposalInput {
  return {
    amount_zat: zat(v.amount),
    pot_id: v.potId,
    direction: v.direction satisfies PotDirection,
    purpose: v.purpose.trim(),
    expires_at: votingDeadline(Number(v.hours), now),
  }
}

export function buildLoanInput(v: LoanFormValues, now?: number): LoanProposalInput {
  const dueAt = v.dueDate === '' ? undefined : dueDateToIso(v.dueDate, now)
  return {
    amount_zat: zat(v.amount),
    max_fee_zat: zat(v.maxFee),
    recipient: v.recipient.trim(),
    borrower_member_id: v.borrowerMemberId,
    purpose: v.purpose.trim(),
    expires_at: votingDeadline(Number(v.hours), now),
    ...(dueAt ? { due_at: dueAt } : {}),
  }
}

export function buildReimbursementInput(v: ReimbursementFormValues, now?: number): ReimbursementProposalInput {
  return {
    amount_zat: zat(v.amount),
    max_fee_zat: zat(v.maxFee),
    recipient: v.recipient.trim(),
    purpose: v.purpose.trim(),
    expires_at: votingDeadline(Number(v.hours), now),
  }
}

/** Сумма списания всегда равна остатку долга: её задаёт заём, а не пользователь. */
export function buildWriteoffInput(v: WriteoffFormValues, outstandingZat: string, now?: number): LoanWriteoffProposalInput {
  return {
    amount_zat: outstandingZat,
    loan_id: v.loanId,
    purpose: v.purpose.trim(),
    expires_at: votingDeadline(Number(v.hours), now),
  }
}

/** Виды заявок, создаваемые на экране «Новая заявка». Выплату при закрытии создаёт экран закрытия. */
export const NEW_PROPOSAL_KINDS = ['spend', 'pot_transfer', 'loan', 'reimbursement', 'loan_writeoff'] as const
export type NewProposalKind = (typeof NEW_PROPOSAL_KINDS)[number]

export const NEW_PROPOSAL_KIND_LABEL: Record<NewProposalKind, string> = {
  spend: translate("Расход"),
  pot_transfer: translate("Копилка"),
  loan: translate("Заём"),
  reimbursement: translate("Возмещение"),
  loan_writeoff: translate("Списание долга"),
}

export function isNewProposalKind(value: unknown): value is NewProposalKind {
  return typeof value === 'string' && (NEW_PROPOSAL_KINDS as readonly string[]).includes(value)
}

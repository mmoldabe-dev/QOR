import { z } from 'zod'
import { parseZecToZat } from './money'

export const loginFormSchema = z.object({
  email: z.email('Некорректный email'),
  password: z.string().min(1, 'Введите пароль'),
})
export type LoginFormValues = z.infer<typeof loginFormSchema>

export const registerFormSchema = z.object({
  name: z.string().min(1, 'Введите имя').max(100),
  email: z.email('Некорректный email'),
  password: z.string().min(12, 'Минимум 12 символов').max(128),
})
export type RegisterFormValues = z.infer<typeof registerFormSchema>

export const createFundFormSchema = z.object({
  name: z.string().min(1, 'Название обязательно').max(100),
  type: z.enum(['permanent', 'temporary', 'family']),
  threshold: z.coerce.number().int('Целое число').min(2, 'Порог не меньше 2'),
  endsAt: z.string().optional(),
})
export type CreateFundFormValues = z.infer<typeof createFundFormSchema>

/** datetime-local → RFC 3339 для контракта. */
export function localToIso(value: string): string | undefined {
  if (!value) return undefined
  const date = new Date(value)
  return Number.isNaN(date.getTime()) ? undefined : date.toISOString()
}

export const proposalFormSchema = z.object({
  amount: z
    .string()
    .refine((v) => parseZecToZat(v) !== null, 'Сумма в ZEC, до 8 знаков после запятой')
    .refine((v) => (parseZecToZat(v) ?? 0n) > 0n, 'Сумма должна быть больше нуля'),
  maxFee: z.string().refine((v) => parseZecToZat(v) !== null, 'Комиссия в ZEC, до 8 знаков'),
  recipient: z.string().min(8, 'Адрес Zcash testnet').max(512, 'Слишком длинный адрес'),
  purpose: z.string().min(1, 'Укажите цель расхода').max(500, 'Не больше 500 символов'),
  expiresAt: z.string().min(1, 'Укажите срок голосования'),
})
export type ProposalFormValues = z.infer<typeof proposalFormSchema>

import { z } from 'zod'
import { parseZecToZat } from './money'

const passwordConfirmationFields = {
  password: z.string().min(1, 'Введите пароль'),
  passwordRepeat: z.string().min(1, 'Повторите пароль'),
}

function passwordsMatch({ password, passwordRepeat }: { password: string; passwordRepeat: string }): boolean {
  return passwordRepeat === '' || password === passwordRepeat
}

const passwordMismatch = { path: ['passwordRepeat'], message: 'Пароли не совпадают' }
const normalizedEmail = z.string().trim().toLowerCase().pipe(z.email('Некорректный email'))

export const unlockPasswordFormSchema = z.object(passwordConfirmationFields).refine(passwordsMatch, passwordMismatch)
export type UnlockPasswordFormValues = z.infer<typeof unlockPasswordFormSchema>

const newPassword = z.string().min(12, 'Минимум 12 символов').max(128, 'Не больше 128 символов')

export const recoveryPasswordFormSchema = z.object({
  ...passwordConfirmationFields,
  password: newPassword,
  code: z.string().trim().regex(/^[A-Za-z0-9_-]{32}$/, 'Введите полный код восстановления'),
}).refine(passwordsMatch, passwordMismatch)
export type RecoveryPasswordFormValues = z.infer<typeof recoveryPasswordFormSchema>

export const loginFormSchema = z.object({
  email: normalizedEmail,
  ...passwordConfirmationFields,
}).refine(passwordsMatch, passwordMismatch)
export type LoginFormValues = z.infer<typeof loginFormSchema>

export const registerFormSchema = z.object({
  name: z.string().min(1, 'Введите имя').max(100, 'Не больше 100 символов'),
  email: normalizedEmail,
  ...passwordConfirmationFields,
  password: newPassword,
}).refine(passwordsMatch, passwordMismatch)
export type RegisterFormValues = z.infer<typeof registerFormSchema>

export const createFundFormSchema = z
  .object({
    name: z.string().min(1, 'Название обязательно').max(100, 'Не больше 100 символов'),
    type: z.enum(['permanent', 'temporary', 'family']),
    threshold: z.coerce.number().int('Целое число').min(2, 'Порог не меньше 2'),
    endsAt: z.string().optional(),
  })
  .superRefine((values, ctx) => {
    if (values.type !== 'temporary') return
    const endsAt = localToIso(values.endsAt ?? '')
    if (endsAt === undefined) ctx.addIssue({ code: 'custom', path: ['endsAt'], message: 'Укажите дату окончания временного фонда' })
    else if (new Date(endsAt).getTime() <= Date.now()) ctx.addIssue({ code: 'custom', path: ['endsAt'], message: 'Дата окончания должна быть в будущем' })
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
    .refine((v) => parseZecToZat(v) !== null, 'Введите корректную сумму')
    .refine((v) => (parseZecToZat(v) ?? 0n) > 0n, 'Сумма должна быть больше нуля'),
  maxFee: z.string().refine((v) => parseZecToZat(v) !== null, 'Введите корректный лимит комиссии'),
  recipient: z.string().min(8, 'Адрес Zcash testnet').max(512, 'Слишком длинный адрес'),
  purpose: z.string().min(1, 'Укажите цель расхода').max(500, 'Не больше 500 символов'),
})
export type ProposalFormValues = z.infer<typeof proposalFormSchema>

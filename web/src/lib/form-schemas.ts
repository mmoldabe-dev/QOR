import { translate } from '../i18n/translate'
import { z } from 'zod'
import { parseZecToZat } from './money'

const passwordConfirmationFields = {
  password: z.string().min(1, translate("Введите пароль")),
  passwordRepeat: z.string().min(1, translate("Повторите пароль")),
}

function passwordsMatch({ password, passwordRepeat }: { password: string; passwordRepeat: string }): boolean {
  return passwordRepeat === '' || password === passwordRepeat
}

const passwordMismatch = { path: ['passwordRepeat'], message: translate("Пароли не совпадают") }
const normalizedEmail = z.string().trim().toLowerCase().pipe(z.email(translate("Некорректный email")))

export const unlockPasswordFormSchema = z.object(passwordConfirmationFields).refine(passwordsMatch, passwordMismatch)
export type UnlockPasswordFormValues = z.infer<typeof unlockPasswordFormSchema>

const newPassword = z.string().min(12, translate("Минимум 12 символов")).max(128, translate("Не больше 128 символов"))

export const recoveryPasswordFormSchema = z.object({
  ...passwordConfirmationFields,
  password: newPassword,
  code: z.string().trim().regex(/^[A-Za-z0-9_-]{32}$/, translate("Введите полный код восстановления")),
}).refine(passwordsMatch, passwordMismatch)
export type RecoveryPasswordFormValues = z.infer<typeof recoveryPasswordFormSchema>

export const loginFormSchema = z.object({
  email: normalizedEmail,
  ...passwordConfirmationFields,
}).refine(passwordsMatch, passwordMismatch)
export type LoginFormValues = z.infer<typeof loginFormSchema>

export const registerFormSchema = z.object({
  name: z.string().min(1, translate("Введите имя")).max(100, translate("Не больше 100 символов")),
  email: normalizedEmail,
  ...passwordConfirmationFields,
  password: newPassword,
}).refine(passwordsMatch, passwordMismatch)
export type RegisterFormValues = z.infer<typeof registerFormSchema>

export const createFundFormSchema = z
  .object({
    name: z.string().min(1, translate("Название обязательно")).max(100, translate("Не больше 100 символов")),
    type: z.enum(['permanent', 'temporary', 'family']),
    threshold: z.coerce.number().int(translate("Целое число")).min(2, translate("Порог не меньше 2")),
    endsAt: z.string().optional(),
  })
  .superRefine((values, ctx) => {
    if (values.type !== 'temporary') return
    const endsAt = localToIso(values.endsAt ?? '')
    if (endsAt === undefined) ctx.addIssue({ code: 'custom', path: ['endsAt'], message: translate("Укажите дату окончания временного фонда") })
    else if (new Date(endsAt).getTime() <= Date.now()) ctx.addIssue({ code: 'custom', path: ['endsAt'], message: translate("Дата окончания должна быть в будущем") })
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
    .refine((v) => parseZecToZat(v) !== null, translate("Введите корректную сумму"))
    .refine((v) => (parseZecToZat(v) ?? 0n) > 0n, translate("Сумма должна быть больше нуля")),
  maxFee: z.string().refine((v) => parseZecToZat(v) !== null, translate("Введите корректный лимит комиссии")),
  recipient: z.string().min(8, translate("Адрес Zcash testnet")).max(512, translate("Слишком длинный адрес")),
  purpose: z.string().min(1, translate("Укажите цель расхода")).max(500, translate("Не больше 500 символов")),
})
export type ProposalFormValues = z.infer<typeof proposalFormSchema>

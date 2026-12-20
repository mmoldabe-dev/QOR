import { translate } from '../i18n/translate'
import { z } from 'zod'
import { optionalPositiveZecField } from './money-forms'
import { parseZecToZat } from './money'
import type { components } from '../api/types.gen'

type Pot = components['schemas']['Pot']
type Proposal = components['schemas']['Proposal']

/** Заявка ещё может двигать деньги: голосование, подпись, отправка, ожидание средств. */
const OPEN_STATUSES: ReadonlySet<Proposal['status']> = new Set(['voting', 'approved', 'insufficient_funds', 'signing', 'broadcast'])

export function isOpenProposal(proposal: Pick<Proposal, 'status'>): boolean {
  return OPEN_STATUSES.has(proposal.status)
}

/** Заявки, затрагивающие копилку: перенос в неё/из неё и расход из её резерва. */
export function proposalsTouchingPot(proposals: readonly Proposal[], potId: string): Proposal[] {
  return proposals.filter((p) => p.pot_id === potId || p.source_pot_id === potId)
}

/** Почему копилку нельзя закрыть сейчас; null, если можно. Сервер проверяет то же самое. */
export function potCloseBlocker(pot: Pick<Pot, 'status' | 'balance_zat'>, touching: readonly Proposal[]): string | null {
  if (pot.status === 'closed') return translate("Копилка уже закрыта.")
  if (BigInt(pot.balance_zat) > 0n) return translate("В копилке остались деньги: сначала переведите их обратно в фонд.")
  if (touching.some(isOpenProposal)) return translate("Есть открытые заявки по копилке: дождитесь их завершения или отмены.")
  return null
}

export const potFormSchema = z.object({
  name: z.string().trim().min(1, translate("Введите название")).max(100, translate("Не больше 100 символов")),
  goal: optionalPositiveZecField,
})
export type PotFormValues = z.infer<typeof potFormSchema>

/** Тело создания/изменения копилки: пустая цель не отправляется. */
export function buildPotBody(values: PotFormValues): { name: string; target_zat?: string } {
  const target = values.goal.trim() === '' ? null : parseZecToZat(values.goal)
  return { name: values.name.trim(), ...(target === null ? {} : { target_zat: target.toString() }) }
}

/** Русское склонение по числу: one — 1, few — 2–4, many — 5–20 и т. п. */
export function pluralRu(count: number, one: string, few: string, many: string): string {
  const mod10 = count % 10
  const mod100 = count % 100
  if (mod10 === 1 && mod100 !== 11) return one
  if (mod10 >= 2 && mod10 <= 4 && (mod100 < 12 || mod100 > 14)) return few
  return many
}

export const pluralMembers = (count: number): string => pluralRu(count, 'участник', 'участника', 'участников')

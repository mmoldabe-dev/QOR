const KEY = 'qor:last-fund'

/** Последний открытый фонд: чат по умолчанию открывается в нём. Хранилище может быть недоступно. */
export function readLastFundId(): string | null {
  try {
    return localStorage.getItem(KEY)
  } catch {
    return null
  }
}

export function rememberFundId(fundId: string): void {
  try {
    localStorage.setItem(KEY, fundId)
  } catch {
    // приватный режим: просто не запоминаем
  }
}

/** Фонд для чата: явно выбранный, иначе последний открытый, иначе основной; только из доступных. */
export function pickChatFundId(available: readonly { id: string }[], requested: string | undefined, last: string | null, primaryId: string | undefined): string | undefined {
  const ids = new Set(available.map((f) => f.id))
  return [requested, last, primaryId].find((id): id is string => id !== undefined && id !== null && ids.has(id))
}

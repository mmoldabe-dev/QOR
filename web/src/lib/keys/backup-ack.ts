const key = (fundId: string) => `qor:key-backup-ack:${fundId}`

/** Участник подтвердил, что скачал и сохранил бэкап доли; хранилище может быть недоступно. */
export function isBackupAcknowledged(fundId: string): boolean {
  try {
    return localStorage.getItem(key(fundId)) === '1'
  } catch {
    return false
  }
}

export function acknowledgeBackup(fundId: string): void {
  try {
    localStorage.setItem(key(fundId), '1')
  } catch {
    // без хранилища подтверждение просто спросят снова
  }
}

export function clearBackupAcknowledgement(fundId: string): void {
  try {
    localStorage.removeItem(key(fundId))
  } catch {
    // Без хранилища подтверждение живёт до закрытия формы.
  }
}

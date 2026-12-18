import { useSyncExternalStore } from 'react'

export type Toast = {
  id: number
  title: string
  body?: string
  /** Ссылка на раздел, куда ведёт уведомление. */
  link?: { to: '/funds/$fundId/calendar'; params: { fundId: string }; label: string }
}

const LIFETIME_MS = 12_000
const MAX_TOASTS = 4

/** Короткие всплывающие уведомления в памяти: напоминания календаря и подобное. Это UI-кэш. */
class ToastStore {
  private toasts: Toast[] = []
  private nextId = 1
  private listeners = new Set<() => void>()

  push(toast: Omit<Toast, 'id'>): void {
    const id = this.nextId++
    this.toasts = [...this.toasts, { ...toast, id }].slice(-MAX_TOASTS)
    this.emit()
    setTimeout(() => this.dismiss(id), LIFETIME_MS)
  }

  dismiss(id: number): void {
    this.toasts = this.toasts.filter((t) => t.id !== id)
    this.emit()
  }

  clear(): void {
    this.toasts = []
    this.emit()
  }

  subscribe = (listener: () => void): (() => void) => {
    this.listeners.add(listener)
    return () => this.listeners.delete(listener)
  }

  getSnapshot = (): Toast[] => this.toasts

  private emit(): void {
    for (const listener of this.listeners) listener()
  }
}

export const toastStore = new ToastStore()

export function useToasts(): Toast[] {
  return useSyncExternalStore(toastStore.subscribe, toastStore.getSnapshot, toastStore.getSnapshot)
}

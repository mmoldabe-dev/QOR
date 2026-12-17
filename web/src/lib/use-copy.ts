import { useState } from 'react'

/** Копирование с подтверждением на 2 секунды. */
export function useCopyFeedback(timeoutMs = 2000): { copied: boolean; copy: (text: string) => Promise<void> } {
  const [copied, setCopied] = useState(false)
  const copy = async (text: string): Promise<void> => {
    await navigator.clipboard.writeText(text)
    setCopied(true)
    setTimeout(() => setCopied(false), timeoutMs)
  }
  return { copied, copy }
}

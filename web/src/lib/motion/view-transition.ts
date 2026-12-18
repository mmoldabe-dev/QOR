/**
 * Быстрая смена страниц пропускает предыдущий переход: браузер отклоняет его `ready` с AbortError,
 * а роутер этот промис не ждёт. Отказ безвреден, поэтому не даём ему попасть в консоль как необработанный.
 */
export function ignoreSkippedViewTransitions(): void {
  window.addEventListener('unhandledrejection', (event) => {
    const reason: unknown = event.reason
    if (reason instanceof DOMException && reason.name === 'AbortError' && reason.message.startsWith('Transition was')) event.preventDefault()
  })
}

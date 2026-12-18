/** Возврат после входа только на путь внутри приложения: «//host» и «/\host» браузер понимает как чужой адрес. */
export function safeRedirect(value: string | undefined): string {
  return value !== undefined && /^\/(?![/\\])/.test(value) ? value : '/'
}

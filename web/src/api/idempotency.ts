/** Заголовок для POST, двигающих деньги или голоса. */
export function freshIdempotencyKey(): string {
  return crypto.randomUUID()
}

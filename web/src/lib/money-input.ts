import { formatZec } from './money'

/** zatoshi → текст для поля ввода: «1,5» без групп разрядов, разбирается parseZecToZat. */
export function zatToInputValue(zat: bigint | string): string {
  return formatZec(zat, { trimTrailingZeros: true }).replaceAll('\u202F', '')
}

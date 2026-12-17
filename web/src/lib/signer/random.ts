/** Случайные opaque-байты в base64 (формат OpaqueBytes из контракта). */
export function randomOpaque(len = 48): string {
  const bytes = new Uint8Array(len)
  crypto.getRandomValues(bytes)
  let binary = ''
  for (const byte of bytes) binary += String.fromCharCode(byte)
  return btoa(binary)
}

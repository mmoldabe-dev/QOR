import { translate } from '../../i18n/translate'
import { openDB, type IDBPDatabase } from 'idb'
import { useSyncExternalStore } from 'react'

/**
 * Хранилище доли ключа фонда (этап 2, правила из signer.d.ts):
 *  - в IndexedDB доля лежит только зашифрованной паролем (PBKDF2-SHA256 → AES-GCM-256);
 *  - шифротекст привязан AAD к fundId — конверт нельзя подставить в другой фонд;
 *  - разблокированная доля живёт в памяти до конца сессии, при локе fill(0);
 *  - nonces шифруются сессионным ключом, выведенным из разблокированной доли (HKDF):
 *    заблокировали долю — сессия подписи для этих nonces потеряна, как и описано
 *    в signer.d.ts;
 *  - nonces извлекаются атомарно (чтение+удаление в одной транзакции) перед sign();
 *  - бэкап — тот же зашифрованный конверт в JSON-файле, nonces в бэкап не входят.
 */

const DB_NAME = 'qor-keys'
const DB_VERSION = 1
const SHARES = 'shares'
const NONCES = 'nonces'

const PBKDF2_ITERATIONS = 310_000
const SHARE_AAD_PREFIX = 'qor-key-share:v1:'
const NONCE_AAD_PREFIX = 'qor-nonces:v1:'

export interface ShareRecord {
  fundId: string
  /** JSON-конверт { v, fundId, salt, iv, ciphertext }. */
  envelope: string
  createdAt: string
}

export interface KeyShareBackup {
  kind: 'qor-key-share-backup'
  v: 1
  fundId: string
  fundName?: string
  createdAt: string
  envelope: string
}

export interface Envelope {
  v: 1
  fundId: string
  salt: string
  iv: string
  ciphertext: string
}

export type KeyShareStatus = 'none' | 'locked' | 'unlocked'

export class VaultError extends Error {
  constructor(message: string) {
    super(message)
    this.name = 'VaultError'
  }
}

// ——— сессия в памяти ———

const unlocked = new Map<string, Uint8Array>()
const statusCache = new Map<string, KeyShareStatus>()
const listeners = new Set<() => void>()

function notify(): void {
  for (const listener of listeners) listener()
}

function subscribe(listener: () => void): () => void {
  listeners.add(listener)
  return () => listeners.delete(listener)
}

function setStatus(fundId: string, status: KeyShareStatus): void {
  statusCache.set(fundId, status)
  notify()
}

function vaultSnapshot(fundId: string): KeyShareStatus {
  return statusCache.get(fundId) ?? 'none'
}

/** Статус доли фонда: отсутствует / сохранена зашифрованной / разблокирована на сессию. */
export function useKeyShareStatus(fundId: string): KeyShareStatus {
  return useSyncExternalStore(
    subscribe,
    () => vaultSnapshot(fundId),
    () => vaultSnapshot(fundId),
  )
}

/** Статус вне React. */
export function keyShareStatus(fundId: string): KeyShareStatus {
  return vaultSnapshot(fundId)
}

// ——— crypto ———

function subtle(): SubtleCrypto {
  const c = globalThis.crypto?.subtle
  if (!c) throw new VaultError(translate("WebCrypto недоступен: нужен защищённый контекст (https или localhost)"))
  return c
}

function toBase64(bytes: Uint8Array): string {
  let binary = ''
  for (const byte of bytes) binary += String.fromCharCode(byte)
  return btoa(binary)
}

function fromBase64(text: string): Uint8Array {
  const binary = atob(text)
  const bytes = new Uint8Array(binary.length)
  for (let i = 0; i < binary.length; i++) bytes[i] = binary.charCodeAt(i)
  return bytes
}

async function derivePasswordKey(password: string, salt: Uint8Array): Promise<CryptoKey> {
  const base = await subtle().importKey('raw', new TextEncoder().encode(password) as BufferSource, 'PBKDF2', false, [
    'deriveKey',
  ])
  return subtle().deriveKey(
    { name: 'PBKDF2', salt: salt as BufferSource, iterations: PBKDF2_ITERATIONS, hash: 'SHA-256' },
    base,
    { name: 'AES-GCM', length: 256 },
    false,
    ['encrypt', 'decrypt'],
  )
}

/** Сессионный ключ для nonces: выводится из разблокированной доли (HKDF). */
async function deriveSessionKey(fundId: string, share: Uint8Array): Promise<CryptoKey> {
  const base = await subtle().importKey('raw', share as BufferSource, 'HKDF', false, ['deriveKey'])
  return subtle().deriveKey(
    { name: 'HKDF', hash: 'SHA-256', salt: new TextEncoder().encode(fundId) as BufferSource, info: new TextEncoder().encode('qor-nonces:v1') as BufferSource },
    base,
    { name: 'AES-GCM', length: 256 },
    false,
    ['encrypt', 'decrypt'],
  )
}

async function encryptToEnvelope(fundId: string, password: string, plain: Uint8Array): Promise<string> {
  const salt = new Uint8Array(16)
  crypto.getRandomValues(salt)
  const iv = new Uint8Array(12)
  crypto.getRandomValues(iv)
  const key = await derivePasswordKey(password, salt)
  const ciphertext = await subtle().encrypt(
    { name: 'AES-GCM', iv: iv as BufferSource, additionalData: new TextEncoder().encode(SHARE_AAD_PREFIX + fundId) as BufferSource },
    key,
    plain as BufferSource,
  )
  const envelope: Envelope = {
    v: 1,
    fundId,
    salt: toBase64(salt),
    iv: toBase64(iv),
    ciphertext: toBase64(new Uint8Array(ciphertext)),
  }
  return JSON.stringify(envelope)
}

/** Расшифровка конверта (экспортирована для проверки AAD в тестах). */
export async function decryptEnvelope(fundId: string, password: string, envelopeJson: string): Promise<Uint8Array> {
  const envelope = JSON.parse(envelopeJson) as Envelope
  if (envelope.v !== 1 || envelope.fundId !== fundId) {
    throw new VaultError(translate("Конверт ключа не совпадает с фондом"))
  }
  const key = await derivePasswordKey(password, fromBase64(envelope.salt))
  try {
    const plain = await subtle().decrypt(
      { name: 'AES-GCM', iv: fromBase64(envelope.iv) as BufferSource, additionalData: new TextEncoder().encode(SHARE_AAD_PREFIX + fundId) as BufferSource },
      key,
      fromBase64(envelope.ciphertext) as BufferSource,
    )
    return new Uint8Array(plain)
  } catch {
    throw new VaultError(translate("Не удалось расшифровать долю ключа: неверный пароль"))
  }
}

// ——— IndexedDB ———

async function db(): Promise<IDBPDatabase> {
  return openDB(DB_NAME, DB_VERSION, {
    upgrade(database) {
      if (!database.objectStoreNames.contains(SHARES)) {
        database.createObjectStore(SHARES, { keyPath: 'fundId' })
      }
      if (!database.objectStoreNames.contains(NONCES)) {
        database.createObjectStore(NONCES, { keyPath: 'scope' })
      }
    },
  })
}

// ——— публичный API: доля ключа ———

/** Сохранить долю зашифрованной паролем. Разблокированную копию в памяти не трогает. */
export async function saveKeyShare(fundId: string, share: Uint8Array, password: string): Promise<void> {
  if (share.length === 0) throw new VaultError(translate("Пустая доля ключа"))
  const envelope = await encryptToEnvelope(fundId, password, share)
  const database = await db()
  const record: ShareRecord = { fundId, envelope, createdAt: new Date().toISOString() }
  await database.put(SHARES, record)
  setStatus(fundId, unlocked.has(fundId) ? 'unlocked' : 'locked')
}

/** Разблокировать долю на сессию: расшифровать в память. */
export async function unlockKeyShare(fundId: string, password: string): Promise<void> {
  const database = await db()
  const record = (await database.get(SHARES, fundId)) as ShareRecord | undefined
  if (!record) throw new VaultError(translate("Доля ключа ещё не сохранена в этом браузере"))
  const share = await decryptEnvelope(fundId, password, record.envelope)
  unlocked.get(fundId)?.fill(0)
  unlocked.set(fundId, share)
  setStatus(fundId, 'unlocked')
}

/** Заблокировать: обнулить долю в памяти (fill(0)) и убрать из сессии. */
export function lockKeyShare(fundId: string): void {
  const share = unlocked.get(fundId)
  if (share) share.fill(0)
  unlocked.delete(fundId)
  setStatus(fundId, statusCache.get(fundId) === 'none' ? 'none' : 'locked')
}

/** Разблокированная доля из памяти или null. */
export function getUnlockedShare(fundId: string): Uint8Array | null {
  return unlocked.get(fundId) ?? null
}

/**
 * Доля для криптографии. Если доля сохранена, но заблокирована — ошибка (нужно разлокить).
 * В режиме демо при отсутствии доли возвращается эфемерная заглушка.
 */
export async function getKeyShareOrDemo(fundId: string, allowDemo: boolean): Promise<Uint8Array> {
  const share = unlocked.get(fundId)
  if (share) return share
  const stored = (await (await db()).get(SHARES, fundId)) as ShareRecord | undefined
  if (stored) {
    throw new VaultError(translate("Доля ключа сохранена, но заблокирована. Разблокируйте её на экране фонда."))
  }
  if (!allowDemo) {
    throw new VaultError(translate("На этом устройстве нет доли ключа. Импортируйте резервную копию в профиле."))
  }
  const demo = new Uint8Array(32)
  crypto.getRandomValues(demo)
  return demo
}

/** Перечитать статус из БД (после импорта или при загрузке страницы). */
export async function refreshKeyShareStatus(fundId: string): Promise<KeyShareStatus> {
  const exists = (await (await db()).getKey(SHARES, fundId)) !== undefined
  const status: KeyShareStatus = exists ? (unlocked.has(fundId) ? 'unlocked' : 'locked') : 'none'
  setStatus(fundId, status)
  return status
}

/** Зашифрованный бэкап-файл (JSON) — nonces в него не входят. */
export async function exportBackup(fundId: string, fundName?: string): Promise<string> {
  const database = await db()
  const record = (await database.get(SHARES, fundId)) as ShareRecord | undefined
  if (!record) throw new VaultError(translate("Доля ключа ещё не сохранена"))
  const backup: KeyShareBackup = {
    kind: 'qor-key-share-backup',
    v: 1,
    fundId,
    fundName,
    createdAt: record.createdAt,
    envelope: record.envelope,
  }
  return JSON.stringify(backup, null, 2)
}

/** Скачивание бэкапа файлом. */
export async function downloadBackup(fundId: string, fundName?: string): Promise<void> {
  const json = await exportBackup(fundId, fundName)
  downloadJson(json, `qor-key-backup-${fundId}.json`)
}

function downloadJson(json: string, filename: string): void {
  const blob = new Blob([json], { type: 'application/json' })
  const url = URL.createObjectURL(blob)
  const anchor = document.createElement('a')
  anchor.href = url
  anchor.download = filename
  anchor.click()
  URL.revokeObjectURL(url)
}

const recoveryScope = (fundId: string, userId: string) => `recovery:${fundId}:${userId}`
const RECOVERY_KIND = 'qor-key-share-recovery-v1'
export const MAX_RECOVERY_BYTES = 64 * 1024

/** Создаёт отдельную копию для офлайн-кода. Пароль основной копии не нужен. */
export async function createRecoveryBackup(fundId: string, userId: string): Promise<{ code: string; json: string }> {
  const share = getUnlockedShare(fundId)?.slice()
  if (!share) throw new VaultError(translate("Сначала разблокируйте долю ключа"))
  try {
    const code = toBase64(crypto.getRandomValues(new Uint8Array(24))).replaceAll('+', '-').replaceAll('/', '_')
    const envelope = await encryptToEnvelope(recoveryScope(fundId, userId), code, share)
    return { code, json: JSON.stringify({ kind: RECOVERY_KIND, fundId, userId, envelope }) }
  } finally {
    share.fill(0)
  }
}

export async function downloadRecoveryBackup(fundId: string, userId: string): Promise<string> {
  const { code, json } = await createRecoveryBackup(fundId, userId)
  downloadJson(json, `qor-key-recovery-${fundId}.json`)
  return code
}

/** Сначала проверяет комплект, затем заменяет локальную копию и закрывает старую сессию. */
export async function restoreRecoveryBackup(fundId: string, userId: string, json: string, code: string, password: string): Promise<void> {
  if (json.length > MAX_RECOVERY_BYTES) throw new VaultError(translate("Файл восстановления слишком большой"))
  let backup: { kind?: unknown; fundId?: unknown; userId?: unknown; envelope?: unknown } | null
  try {
    backup = JSON.parse(json) as typeof backup
  } catch {
    throw new VaultError(translate("Файл восстановления не читается"))
  }
  if (!backup || backup.kind !== RECOVERY_KIND || typeof backup.envelope !== 'string') {
    throw new VaultError(translate("Это не файл восстановления QOR"))
  }
  if (backup.fundId !== fundId || backup.userId !== userId) {
    throw new VaultError(translate("Комплект создан для другого фонда или аккаунта"))
  }
  let share: Uint8Array
  try {
    share = await decryptEnvelope(recoveryScope(fundId, userId), code, backup.envelope)
  } catch {
    throw new VaultError(translate("Проверьте код и файл восстановления"))
  }
  try {
    await saveKeyShare(fundId, share, password)
    lockKeyShare(fundId)
  } finally {
    share.fill(0)
  }
}

/** Импорт бэкапа: конверт кладётся в хранилище как есть (пароль тот же, что при экспорте). */
export async function importBackup(fundId: string, backupJson: string): Promise<void> {
  let backup: KeyShareBackup
  try {
    backup = JSON.parse(backupJson) as KeyShareBackup
  } catch {
    throw new VaultError(translate("Файл бэкапа не читается"))
  }
  if (backup.kind !== 'qor-key-share-backup' || backup.v !== 1) {
    throw new VaultError(translate("Это не бэкап доли ключа QOR"))
  }
  if (backup.fundId !== fundId) {
    throw new VaultError(translate("Бэкап принадлежит другому фонду"))
  }
  const envelope = JSON.parse(backup.envelope) as Envelope
  if (envelope.fundId !== fundId) {
    throw new VaultError(translate("Конверт внутри бэкапа не совпадает с фондом"))
  }
  const database = await db()
  await database.put(SHARES, { fundId, envelope: backup.envelope, createdAt: backup.createdAt } satisfies ShareRecord)
  setStatus(fundId, unlocked.has(fundId) ? 'unlocked' : 'locked')
}

// ——— nonces: сессионное шифрование и атомарное извлечение ———

function nonceScope(fundId: string, proposalId: string, version: number): string {
  return `${fundId}:${proposalId}:${version}`
}

// Демо-режим (доли ещё нет): nonces живут только в памяти вкладки
const memoryNonces = new Map<string, Uint8Array>()

export function clearUnlockedKeys(): void {
  for (const fundId of unlocked.keys()) lockKeyShare(fundId)
  for (const nonces of memoryNonces.values()) nonces.fill(0)
  memoryNonces.clear()
}

/** Сохранить nonces от createCommitment. С разблокированной долей — зашифрованными в IndexedDB. */
export async function putNonces(fundId: string, proposalId: string, version: number, nonces: Uint8Array): Promise<void> {
  const scope = nonceScope(fundId, proposalId, version)
  const share = unlocked.get(fundId)
  if (!share) {
    memoryNonces.get(scope)?.fill(0)
    memoryNonces.set(scope, nonces.slice())
    return
  }
  const key = await deriveSessionKey(fundId, share)
  const iv = new Uint8Array(12)
  crypto.getRandomValues(iv)
  const ciphertext = await subtle().encrypt(
    {
      name: 'AES-GCM',
      iv: iv as BufferSource,
      additionalData: new TextEncoder().encode(NONCE_AAD_PREFIX + scope) as BufferSource,
    },
    key,
    nonces as BufferSource,
  )
  const database = await db()
  const encrypted = new Uint8Array(iv.length + ciphertext.byteLength)
  encrypted.set(iv)
  encrypted.set(new Uint8Array(ciphertext), iv.length)
  await database.put(NONCES, { scope: nonceScope(fundId, proposalId, version), encrypted: toBase64(encrypted) })
}

/**
 * Прочитать и удалить nonces в одной транзакции IndexedDB — требование signer.d.ts
 * перед sign(). Возвращает null, если nonces уже извлечены или потеряны.
 */
export async function takeNonces(fundId: string, proposalId: string, version: number): Promise<Uint8Array | null> {
  const scope = nonceScope(fundId, proposalId, version)
  const share = unlocked.get(fundId)
  if (!share) {
    const demo = memoryNonces.get(scope) ?? null
    memoryNonces.delete(scope)
    return demo
  }
  const database = await db()
  const tx = database.transaction(NONCES, 'readwrite')
  const record = (await tx.store.get(scope)) as { scope: string; encrypted: string } | undefined
  if (!record) {
    await tx.done
    return null
  }
  await tx.store.delete(scope)
  await tx.done
  const raw = fromBase64(record.encrypted)
  const iv = raw.slice(0, 12)
  const ciphertext = raw.slice(12)
  const key = await deriveSessionKey(fundId, share)
  try {
    const plain = await subtle().decrypt(
      { name: 'AES-GCM', iv: iv as BufferSource, additionalData: new TextEncoder().encode(NONCE_AAD_PREFIX + scope) as BufferSource },
      key,
      ciphertext,
    )
    return new Uint8Array(plain)
  } catch {
    throw new VaultError(translate("Nonces не расшифровываются: доля ключа менялась — сессия подписи потеряна"))  }
}

/** Очистка хранилища и сессии (используется в тестах). */
export async function clearAllForTests(): Promise<void> {
  const database = await db()
  await database.clear(SHARES)
  await database.clear(NONCES)
  clearUnlockedKeys()
  statusCache.clear()
  notify()
}

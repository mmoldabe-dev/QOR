import 'fake-indexeddb/auto'
import { beforeEach, describe, expect, it } from 'vitest'
import { saveKeyShare, unlockKeyShare, lockKeyShare, getUnlockedShare, getKeyShareOrDemo, exportBackup, importBackup, createRecoveryBackup, restoreRecoveryBackup, putNonces, takeNonces, keyShareStatus, clearAllForTests, downloadBackup, type Envelope } from './vault'

// jsdom не имеет IndexedDB — включаем fake-indexeddb до импортов vault
beforeEach(async () => {
  await clearAllForTests()
})

describe('хранилище доли ключа', () => {
  it('save → unlock возвращает те же байты', async () => {
    const share = new Uint8Array([1, 2, 3, 4, 250])
    await saveKeyShare('fund-1', share, 'пароль-минимум-12')
    expect(keyShareStatus('fund-1')).toBe('locked')

    await unlockKeyShare('fund-1', 'пароль-минимум-12')
    expect(keyShareStatus('fund-1')).toBe('unlocked')
    const unlocked = getUnlockedShare('fund-1')
    expect(Array.from(unlocked ?? [])).toEqual([1, 2, 3, 4, 250])
  })

  it('неверный пароль не расшифровывает', async () => {
    await saveKeyShare('fund-1', new Uint8Array(32), 'пароль-минимум-12')
    await expect(unlockKeyShare('fund-1', 'другой-пароль-123')).rejects.toThrow('неверный пароль')
    expect(keyShareStatus('fund-1')).toBe('locked')
    expect(getUnlockedShare('fund-1')).toBeNull()
  })

  it('конверт привязан к фонду: чужой fundId не расшифровывается', async () => {
    await saveKeyShare('fund-1', new Uint8Array(32), 'пароль-минимум-12')
    const { exportBackup, importBackup } = await import('./vault')
    // Попытка выдать бэкап fund-1 за бэкап fund-2
    const json = await exportBackup('fund-1')
    await expect(importBackup('fund-2', json)).rejects.toThrow('другому фонду')
  })

  it('decryptEnvelope проверяет fundId конверта (AAD)', async () => {
    // Подмена fundId внутри конверта не даёт расшифровать
    await saveKeyShare('fund-1', new Uint8Array(8), 'пароль-минимум-12')
    const json = await exportBackup('fund-1')
    const backup = JSON.parse(json) as { envelope: string }
    const envelope = JSON.parse(backup.envelope) as Envelope
    envelope.fundId = 'fund-2'
    const { decryptEnvelope } = await import('./vault')
    await expect(decryptEnvelope('fund-2', 'пароль-минимум-12', JSON.stringify(envelope))).rejects.toThrow()
  })

  it('lock обнуляет долю в памяти', async () => {
    await saveKeyShare('fund-1', new Uint8Array(32), 'пароль-минимум-12')
    await unlockKeyShare('fund-1', 'пароль-минимум-12')
    const share = getUnlockedShare('fund-1')
    expect(share).not.toBeNull()
    lockKeyShare('fund-1')
    expect(share?.every((b) => b === 0)).toBe(true)
    expect(getUnlockedShare('fund-1')).toBeNull()
    expect(keyShareStatus('fund-1')).toBe('locked')
  })

  it('getKeyShareOrDemo: нет доли — эфемерная демо-доля; есть и заблокирована — ошибка', async () => {
    const demo = await getKeyShareOrDemo('fund-1', true)
    expect(demo.length).toBe(32)

    await saveKeyShare('fund-1', new Uint8Array(32), 'пароль-минимум-12')
    await expect(getKeyShareOrDemo('fund-1', true)).rejects.toThrow('заблокирована')

    await unlockKeyShare('fund-1', 'пароль-минимум-12')
    const share = await getKeyShareOrDemo('fund-1', true)
    expect(share.length).toBe(32)
  })

  it('экспорт → импорт в другой фонд отклоняется, в тот же работает', async () => {
    await saveKeyShare('fund-1', new Uint8Array(16), 'пароль-минимум-12')
    const json = await exportBackup('fund-1', 'Поездка в Бурабай')
    expect(json).toContain('qor-key-share-backup')

    await importBackup('fund-1', json)
    await unlockKeyShare('fund-1', 'пароль-минимум-12')
    expect(keyShareStatus('fund-1')).toBe('unlocked')

    await expect(importBackup('fund-other', json)).rejects.toThrow('другому фонду')
    void downloadBackup
  })

  it('nonces: put → take возвращает и удаляет атомарно', async () => {
    await saveKeyShare('fund-1', new Uint8Array(32), 'пароль-минимум-12')
    await unlockKeyShare('fund-1', 'пароль-минимум-12')

    const nonces = new Uint8Array([9, 8, 7, 6, 5])
    await putNonces('fund-1', 'proposal-1', 1, nonces)

    const taken = await takeNonces('fund-1', 'proposal-1', 1)
    expect(Array.from(taken ?? [])).toEqual([9, 8, 7, 6, 5])

    // Повторное извлечение — null (нельзя подписать дважды одними nonces)
    expect(await takeNonces('fund-1', 'proposal-1', 1)).toBeNull()
  })

  it('комплект восстановления переносит долю на новое устройство с новым паролем', async () => {
    const oldPassword = 'старый-пароль-123'
    const newPassword = 'новый-пароль-456'
    const share = new Uint8Array([21, 37, 81])
    await saveKeyShare('fund-1', share, oldPassword)
    await unlockKeyShare('fund-1', oldPassword)
    const { code, json } = await createRecoveryBackup('fund-1', 'user-1')
    expect(code).toMatch(/^[A-Za-z0-9_-]{32}$/)
    expect(json).not.toContain(code)

    await expect(restoreRecoveryBackup('fund-1', 'user-2', json, code, newPassword))
      .rejects.toThrow('другого фонда или аккаунта')
    await expect(restoreRecoveryBackup('fund-1', 'user-1', json, 'неверный-код', newPassword))
      .rejects.toThrow('Проверьте код и файл')
    expect(getUnlockedShare('fund-1')).toEqual(share)

    await clearAllForTests()
    await restoreRecoveryBackup('fund-1', 'user-1', json, code, newPassword)
    expect(keyShareStatus('fund-1')).toBe('locked')
    await expect(unlockKeyShare('fund-1', oldPassword)).rejects.toThrow('неверный пароль')
    await unlockKeyShare('fund-1', newPassword)
    expect(getUnlockedShare('fund-1')).toEqual(share)
  })

  it('nonces в демо-режиме живут в памяти вкладки', async () => {
    // Доля не разблокирована: put → take работает из памяти демо
    await putNonces('fund-1', 'proposal-1', 1, new Uint8Array([5]))
    const taken = await takeNonces('fund-1', 'proposal-1', 1)
    expect(taken?.[0]).toBe(5)
    expect(await takeNonces('fund-1', 'proposal-1', 1)).toBeNull()
  })

  it('nonces с долей недоступны после лока (сессионный ключ потерян)', async () => {
    await saveKeyShare('fund-1', new Uint8Array(32), 'пароль-минимум-12')
    await unlockKeyShare('fund-1', 'пароль-минимум-12')
    await putNonces('fund-1', 'proposal-2', 1, new Uint8Array([8]))
    lockKeyShare('fund-1')
    // Заблокировали долю — сессия подписи потеряна (как в signer.d.ts)
    expect(await takeNonces('fund-1', 'proposal-2', 1)).toBeNull()
  })

  it('nonces привязаны к версии заявки', async () => {
    await saveKeyShare('fund-1', new Uint8Array(32), 'пароль-минимум-12')
    await unlockKeyShare('fund-1', 'пароль-минимум-12')
    await putNonces('fund-1', 'proposal-1', 1, new Uint8Array([1]))
    await putNonces('fund-1', 'proposal-1', 2, new Uint8Array([2]))
    const v1 = await takeNonces('fund-1', 'proposal-1', 1)
    const v2 = await takeNonces('fund-1', 'proposal-1', 2)
    expect(v1?.[0]).toBe(1)
    expect(v2?.[0]).toBe(2)
  })

  it('пустая доля не сохраняется', async () => {
    await expect(saveKeyShare('fund-1', new Uint8Array(0), 'пароль-минимум-12')).rejects.toThrow('Пустая доля')
  })
})

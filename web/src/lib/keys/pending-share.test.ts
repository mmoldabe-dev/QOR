import { describe, expect, it } from 'vitest'
import { ApiError } from '../../api/errors'
import { getPendingShare, setPendingShare, settlePendingShare } from './pending-share'

describe('pending-share', () => {
  it('сетевой сбой оставляет подпись для повторной отправки с тем же ключом', () => {
    setPendingShare('s1', 'c2hhcmU=', 'key-1')
    settlePendingShare('s1', new TypeError('Failed to fetch'))
    expect(getPendingShare('s1')).toEqual({ signatureShare: 'c2hhcmU=', idempotencyKey: 'key-1' })
  })

  it('ответ сервера (успех или отказ) снимает подпись', () => {
    setPendingShare('s2', 'c2hhcmU=', 'key-2')
    settlePendingShare('s2')
    expect(getPendingShare('s2')).toBeUndefined()

    setPendingShare('s3', 'c2hhcmU=', 'key-3')
    settlePendingShare('s3', new ApiError({ type: 'x', title: 'Conflict', status: 409, code: 'signing_session_closed' }, 409))
    expect(getPendingShare('s3')).toBeUndefined()
  })
})

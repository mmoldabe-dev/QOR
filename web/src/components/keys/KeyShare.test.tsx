import 'fake-indexeddb/auto'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { expect, it } from 'vitest'
import { keyShareStatus, saveKeyShare } from '../../lib/keys/vault'
import { UnlockKeyShare } from './KeyShare'

it('разблокирует долю только после совпадения пароля и подтверждения', async () => {
  const fundId = 'unlock-confirmation'
  const password = 'пароль-минимум-12'
  await saveKeyShare(fundId, new Uint8Array([1, 2, 3]), password)
  render(<UnlockKeyShare fundId={fundId} warning={false} />)

  const main = screen.getByLabelText('Пароль доли ключа')
  const repeat = screen.getByLabelText('Повторите пароль')
  const submit = screen.getByRole('button', { name: 'Разблокировать долю' })
  fireEvent.change(main, { target: { value: password } })
  fireEvent.change(repeat, { target: { value: 'пароль-с-опечаткой' } })
  fireEvent.click(submit)
  expect(await screen.findByRole('alert')).toHaveTextContent('Пароли не совпадают')
  expect(keyShareStatus(fundId)).toBe('locked')

  fireEvent.change(repeat, { target: { value: password } })
  fireEvent.click(submit)
  await waitFor(() => {
    expect(keyShareStatus(fundId)).toBe('unlocked')
    expect(main).toHaveValue('')
    expect(repeat).toHaveValue('')
  })
})

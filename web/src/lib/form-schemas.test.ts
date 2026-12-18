import { describe, expect, it } from 'vitest'
import { createFundFormSchema, loginFormSchema, registerFormSchema, unlockPasswordFormSchema } from './form-schemas'

describe.each([loginFormSchema, registerFormSchema, unlockPasswordFormSchema])('подтверждение пароля', (schema) => {
  const fields = { name: 'Алия', email: 'aliya@example.test', password: 'example-password' }

  it('отклоняет пустое поле или несовпадение', () => {
    for (const passwordRepeat of ['', 'EXAMPLE-PASSWORD']) {
      const result = schema.safeParse({ ...fields, passwordRepeat })
      expect(result.success).toBe(false)
      if (!result.success) expect(result.error.issues[0]?.path).toEqual(['passwordRepeat'])
    }
  })

  it('принимает точное совпадение', () => {
    expect(schema.safeParse({ ...fields, passwordRepeat: fields.password }).success).toBe(true)
  })
})

const base = { name: 'Поездка', type: 'temporary' as const, threshold: 2 }
const messages = (values: Record<string, unknown>): string[] => {
  const result = createFundFormSchema.safeParse(values)
  return result.success ? [] : result.error.issues.map((issue) => issue.message)
}

describe('createFundFormSchema', () => {
  it('временному фонду нужна дата окончания в будущем', () => {
    expect(messages({ ...base, endsAt: '' })).toEqual(['Укажите дату окончания временного фонда'])
    expect(messages({ ...base, endsAt: '2020-01-01T10:00' })).toEqual(['Дата окончания должна быть в будущем'])
    expect(messages({ ...base, endsAt: '2999-01-01T10:00' })).toEqual([])
  })

  it('постоянному фонду дата не нужна', () => {
    expect(messages({ ...base, type: 'permanent', endsAt: '' })).toEqual([])
  })

  it('длинное название отклоняется русским сообщением', () => {
    expect(messages({ ...base, type: 'permanent', name: 'я'.repeat(101) })).toEqual(['Не больше 100 символов'])
  })
})

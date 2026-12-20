import { expect, test } from '@playwright/test'

/**
 * Smoke на моках MSW: playwright.config поднимает dev-сервер с VITE_ENABLE_MSW=1.
 * Сценарий на настоящем бэкенде — backend.spec.ts (E2E_BACKEND=1).
 */

const realBackend = process.env['E2E_BACKEND'] === '1'

test('первая страница — лендинг проекта по макету, без регистрации', async ({ page }) => {
  await page.goto('/')
  await expect(page.getByText('никто не потратит в одиночку', { exact: false })).toBeVisible()
  await expect(page.getByRole('heading', { name: 'Что умеет QOR' })).toBeVisible()
  await expect(page.getByRole('heading', { name: 'Как это работает' })).toBeVisible()
  // Живое демо открывается с лендинга
  await page.getByRole('link', { name: 'Посмотреть демо-фонд' }).click()
  await expect(page).toHaveURL(/\/demo/)
  await expect(page.getByText('Общий баланс фонда')).toBeVisible()
  await expect(page.getByText('Поездка в Бурабай', { exact: false }).first()).toBeVisible()
})

test('регистрация требует два одинаковых пароля', async ({ page }) => {
  test.skip(realBackend, 'проверка регистрации на моках')
  await page.goto('/register')
  await page.locator('#name').fill('Алия')
  await page.locator('#email').fill('confirm-password@example.test')
  await page.locator('#password').fill('example-password')
  const repeat = page.getByLabel('Повторите пароль', { exact: true })
  const submit = page.getByRole('button', { name: 'Создать аккаунт' })
  const requests: string[] = []
  page.on('request', (request) => {
    if (request.method() === 'POST' && request.url().endsWith('/auth/register')) requests.push(request.url())
  })

  await submit.click()
  await expect(page.getByRole('alert')).toHaveText('Повторите пароль')
  await repeat.fill('example-password-typo')
  await submit.click()
  await expect(page.getByRole('alert')).toHaveText('Пароли не совпадают')
  expect(requests).toHaveLength(0)

  await repeat.fill('example-password')
  const posted = page.waitForRequest((request) => request.method() === 'POST' && request.url().endsWith('/auth/register'))
  await submit.click()
  expect((await posted).postDataJSON()).toEqual({ name: 'Алия', email: 'confirm-password@example.test', password: 'example-password' })
  await expect(page).toHaveURL(/\/$/)
})

test('вход ведёт на дашборд, «Пополнить» открывает адрес с QR', async ({ page }) => {
  test.skip(realBackend, 'вход под тестовым аккаунтом MSW')
  await page.goto('/login')
  await page.fill('#email', 'madiyar@example.test')
  await page.fill('#password', 'example-password')
  await page.fill('#password-repeat', 'example-password-typo')
  await page.click('button[type=submit]')
  await expect(page.getByRole('alert')).toHaveText('Пароли не совпадают')
  await page.fill('#password', 'incorrect-password')
  await page.fill('#password-repeat', 'incorrect-password')
  await page.click('button[type=submit]')
  await expect(page.getByRole('alert')).toHaveText('Неверный email или пароль')
  await page.fill('#password', 'example-password')
  await page.fill('#password-repeat', 'example-password')
  await page.click('button[type=submit]')
  await expect(page).toHaveURL(/\/$/)
  await expect(page.getByText('Общий баланс фонда')).toBeVisible()

  await page.getByRole('link', { name: 'Пополнить' }).click()
  await expect(page).toHaveURL(/\/deposit/)
  await expect(page.getByText('Адрес фонда (тестовая сеть)')).toBeVisible()
  await expect(page.getByRole('button', { name: 'Скопировать адрес' })).toBeVisible()
})

test('занятый email остаётся уникальным после регистрации другого аккаунта', async ({ page }) => {
  test.skip(realBackend, 'проверка нескольких тестовых аккаунтов MSW')
  await page.goto('/register')
  await expect(page.getByRole('heading', { name: 'Регистрация' })).toBeVisible()
  const result = await page.evaluate(async () => {
    const readUser = async (response: Response) => (await response.json()) as { id: string }
    const post = (url: string, body: Record<string, string>) => fetch('/api/v1/auth/' + url, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', 'X-CSRF-Protection': '1' },
      body: JSON.stringify(body),
    })
    const first = { name: 'Алия', email: 'first@example.test', password: 'first-password' }
    const original = await post('register', first)
    const originalUser = await readUser(original)
    const second = await post('register', { name: 'Бек', email: 'second@example.test', password: 'second-password' })
    const duplicate = await post('register', { ...first, email: '  FIRST@example.test  ', password: 'other-password' })
    const login = await post('login', { email: 'FIRST@example.test', password: first.password })
    const loggedInUser = await readUser(login)
    const activeUser = await fetch('/api/v1/me').then(readUser)
    return {
      originalStatus: original.status,
      secondStatus: second.status,
      duplicateStatus: duplicate.status,
      loginStatus: login.status,
      sameAccount: originalUser.id === loggedInUser.id && loggedInUser.id === activeUser.id,
    }
  })
  expect(result).toEqual({ originalStatus: 201, secondStatus: 201, duplicateStatus: 409, loginStatus: 200, sameAccount: true })
})

test('гостю действие требует входа', async ({ page }) => {
  await page.goto('/demo')
  await page.getByRole('button', { name: 'Одобрить', exact: true }).first().click()
  await expect(page).toHaveURL(/\/login/)
})

test('голос «за» доводит заявку до подписи и отправки', async ({ page }) => {
  test.skip(realBackend, 'мок-сценарий с готовой заявкой; на бэкенде его заменяет backend.spec.ts')
  test.setTimeout(60_000)
  await page.goto('/login')
  await page.fill('#email', 'madiyar@example.test')
  await page.fill('#password', 'example-password')
  await page.fill('#password-repeat', 'example-password')
  await page.click('button[type=submit]')
  await expect(page).toHaveURL(/\/$/)

  // Открыть голосующую заявку «Аренда квартиры» с дашборда
  await page.getByText('Аренда квартиры').click()
  await expect(page.getByRole('button', { name: 'Одобрить' })).toBeVisible()

  // Одобрить: порог 2 из 3, у демо-заявки уже 1 голос «за» → порог набран
  await page.getByRole('button', { name: 'Одобрить' }).click()
  await expect(page.getByText('Порог набран')).toBeVisible({ timeout: 10_000 })

  // Второй шаг «разрешить»: commitment, затем пакет и подпись
  await page.getByRole('button', { name: 'Отправить commitment' }).click()
  await page.getByRole('button', { name: 'Подписать на устройстве' }).click({ timeout: 10_000 })
  await expect(page.getByText('Транзакция отправлена', { exact: false })).toBeVisible({ timeout: 10_000 })
  await expect(page.getByText('Расход подтверждён', { exact: false })).toBeVisible({ timeout: 20_000 })
})

test('расход вводится в тенге, в заявке сохраняются точные zatoshi', async ({ page }) => {
  test.skip(realBackend, 'сценарий использует фиксированный курс MSW')
  await page.goto('/login')
  await page.locator('#email').fill('madiyar@example.test')
  await page.locator('#password').fill('example-password')
  await page.locator('#password-repeat').fill('example-password')
  await page.locator('button[type=submit]').click()
  await expect(page).toHaveURL(/\/$/)
  await page.getByRole('link', { name: 'Фонды', exact: true }).click()

  const card = page.locator('main a.card').first()
  await expect(card.getByTestId('fiat')).toBeVisible()
  await card.click()
  await expect(page.getByRole('heading', { name: 'Баланс' })).toBeVisible()
  await page.getByRole('link', { name: 'Главная', exact: true }).click()
  await page.getByRole('link', { name: 'Отправить', exact: true }).click()
  await page.setViewportSize({ width: 390, height: 844 })
  const amount = page.locator('#amount')
  await amount.fill('30 000,50')
  await expect(page.getByTestId('zec-conversion').filter({ hasText: '1,500025 ZEC' })).toBeVisible()
  await expect(page.getByText(/≈ 30\s000,50\s₸/)).toBeVisible()
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(390)

  await page.locator('#recipient').fill(`utest1${'q'.repeat(90)}`)
  await page.locator('#purpose').fill('Билеты')
  const request = page.waitForRequest((req) => req.method() === 'POST' && req.url().endsWith('/proposals'))
  await page.getByRole('button', { name: 'Создать заявку', exact: true }).click()
  expect((await request).postDataJSON()).toMatchObject({ amount_zat: '150002500', max_fee_zat: '10000' })
  await expect(page).toHaveURL(/\/proposals\/[0-9a-f-]{36}$/)
})

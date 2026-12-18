import { expect, test, type Browser, type BrowserContext, type Page } from '@playwright/test'

/**
 * Демо-сценарий «2 из 3» на настоящем бэкенде (E2E_BACKEND=1): три браузерных контекста,
 * регистрация, фонд, приглашения, DKG, пополнение, заявка, голоса, подпись, подтверждение.
 * Нужен локальный стенд (APP_ENV=local, FakePaymentProvider): E2E_BACKEND_URL указывает на него,
 * dev-сервер подставляет разрешённый Origin сам (vite.config.ts).
 */

test.skip(process.env['E2E_BACKEND'] !== '1', 'запускается только с E2E_BACKEND=1 против бэкенда')

const BACKEND = process.env['E2E_BACKEND_URL'] ?? 'http://127.0.0.1:8080'
const APP_ORIGIN = process.env['VITE_APP_ORIGIN'] ?? 'http://localhost:5173'
const PASSWORD = 'correct-horse-battery'
const KEY_PASSWORD = 'share-password-123'
const RECIPIENT = 'utest1qorwalkrecipientaddress0123456789abcdefghijklmnopqrstuvwxyz'

interface Person {
  name: string
  context: BrowserContext
  page: Page
}

async function register(browser: Browser, name: string, email: string): Promise<Person> {
  const context = await browser.newContext()
  await context.route('**/api/v1/rates/zec-kzt', (route) => route.fulfill({ json: { rate: '20000', source: 'fallback', updated_at: '2026-12-01T00:00:00Z' } }))
  const page = await context.newPage()
  await page.goto('/register')
  await page.locator('#name').fill(name)
  await page.locator('#email').fill(email)
  await page.locator('#password').fill(PASSWORD)
  await page.locator('#password-repeat').fill(PASSWORD)
  await page.locator('button[type=submit]').click()
  await expect(page).toHaveURL(/\/$/)
  return { name, context, page }
}

/** Локальный эндпоинт стенда: ответ бэкенда без участия UI. */
async function dev(path: string, body: Record<string, unknown> = {}): Promise<void> {
  const response = await fetch(`${BACKEND}${path}`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json', Origin: APP_ORIGIN },
    body: JSON.stringify(body),
  })
  expect(response.status, path).toBe(200)
}

/** После перезагрузки доля заблокирована: перед голосом вводим пароль. */
async function unlockShare(page: Page): Promise<void> {
  const field = page.locator('input[id^=unlock-]')
  await field.fill(KEY_PASSWORD)
  await page.getByLabel('Повторите пароль', { exact: true }).fill(KEY_PASSWORD)
  await page.getByRole('button', { name: 'Разблокировать долю' }).click()
  await expect(field).toBeHidden()
}

test('фонд «2 из 3» от регистрации до подтверждённого расхода', async ({ browser }) => {
  test.setTimeout(300_000)
  const stamp = Date.now()
  const owner = await register(browser, 'Алия', `owner${stamp}@example.test`)
  const bek = await register(browser, 'Бек', `bek${stamp}@example.test`)
  const vera = await register(browser, 'Вера', `vera${stamp}@example.test`)
  const guests = [bek, vera]
  const everyone = [owner, ...guests]

  // Фонд и приглашения по ссылке
  await owner.page.goto('/funds/new')
  await owner.page.locator('#name').fill('Тестовый фонд')
  await owner.page.locator('button[type=submit]').click()
  await expect(owner.page).toHaveURL(/\/funds\/[0-9a-f-]{36}$/)
  const fundId = owner.page.url().split('/funds/')[1] as string

  for (const guest of guests) {
    await owner.page.goto(`/funds/${fundId}/members`)
    await owner.page.getByRole('button', { name: 'Создать ссылку' }).click()
    const link = (await owner.page.locator('.f.mut').first().textContent())?.trim() ?? ''
    expect(link).toContain('/invites/accept?token=')
    await guest.page.goto(link)
    await guest.page.getByRole('button', { name: 'Принять' }).click()
    await expect(guest.page).toHaveURL(new RegExp(`/funds/${fundId}$`))
  }

  // Церемония DKG: каждый в своей вкладке, доля шифруется паролем и остаётся в браузере
  await owner.page.goto(`/funds/${fundId}`)
  await owner.page.getByRole('button', { name: 'Запустить церемонию' }).click()
  for (const person of everyone) {
    await person.page.goto(`/funds/${fundId}/keygen`)
    await expect(person.page.getByText('Создание ключа:')).toBeVisible()
  }
  for (const person of everyone) {
    await person.page.getByRole('button', { name: 'Отправить пакет раунда 1' }).click()
  }
  for (const person of everyone) {
    await person.page.getByRole('button', { name: 'Отправить пакеты раунда 2' }).click({ timeout: 30_000 })
  }
  for (const person of everyone) {
    await person.page.locator('#share-password').fill(KEY_PASSWORD)
    await person.page.locator('#share-password-repeat').fill(KEY_PASSWORD)
    await person.page.locator('#share-understood').check()
    await person.page.getByRole('button', { name: 'Завершить церемонию' }).click({ timeout: 30_000 })
  }
  await expect(owner.page.getByText('Ключ создан, фонд активен')).toBeVisible({ timeout: 60_000 })

  // Пополнение приходит по WebSocket без перезагрузки
  await owner.page.goto(`/funds/${fundId}`)
  await expect(owner.page.getByText('Мой адрес пополнения')).toBeVisible()
  await dev(`/dev/funds/${fundId}/deposit`, { amount_zat: 500_000_000 })
  await expect(owner.page.getByText(/Пополнение ≈ 100\s000\s₸ зачислено/)).toBeVisible({ timeout: 20_000 })

  // Заявка на расход
  await owner.page.goto(`/funds/${fundId}/proposals/new`)
  await owner.page.locator('#recipient').fill(RECIPIENT)
  await owner.page.locator('#amount').fill('30 000')
  await owner.page.locator('#purpose').fill('Аренда домика')
  await owner.page.getByRole('button', { name: 'Создать заявку' }).click()
  await expect(owner.page).toHaveURL(/\/proposals\/[0-9a-f-]{36}$/)
  const proposalUrl = owner.page.url()

  // Два голоса «Разрешить»: у каждого свой commitment (сервер отвергает повтор)
  for (const guest of guests) {
    await guest.page.goto(proposalUrl)
    await unlockShare(guest.page)
    await guest.page.getByRole('button', { name: 'Одобрить' }).click()
    await expect(guest.page.getByRole('button', { name: 'Одобрить' })).toBeHidden({ timeout: 15_000 })
  }
  await expect(bek.page.getByText('Порог набран')).toBeVisible({ timeout: 20_000 })

  // Вторая фаза подписи после signing.package_ready
  for (const guest of guests) {
    await guest.page.getByRole('button', { name: 'Подписать на устройстве' }).click({ timeout: 30_000 })
  }
  await expect(owner.page.getByText('Отправлена').first()).toBeVisible({ timeout: 30_000 })

  // Исход транзакции: стенд подтверждает вызовом из консоли разработчика
  const txid = await owner.page.locator('a[href*="/tx/"]').first().textContent({ timeout: 30_000 })
  expect(txid).toMatch(/^[0-9a-f]{64}$/)
  await dev(`/dev/tx/${txid}/confirm`)
  await expect(owner.page.getByText('Расход подтверждён')).toBeVisible({ timeout: 30_000 })

  // История, уведомления, выход и повторный вход
  await owner.page.goto('/history')
  await expect(owner.page.getByText('Аренда домика')).toBeVisible()
  await owner.page.goto('/profile')
  await owner.page.getByRole('button', { name: 'Выйти' }).click()
  await expect(owner.page).toHaveURL(/\/login/)
  await owner.page.locator('#email').fill(`owner${stamp}@example.test`)
  await owner.page.locator('#password').fill(PASSWORD)
  await owner.page.locator('#password-repeat').fill(PASSWORD)
  await owner.page.locator('button[type=submit]').click()
  await expect(owner.page.getByText('Общий баланс фонда')).toBeVisible()

  for (const person of everyone) await person.context.close()
})

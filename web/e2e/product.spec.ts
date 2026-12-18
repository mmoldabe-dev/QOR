import { expect, test, type Browser, type BrowserContext, type Page } from '@playwright/test'

/**
 * Решения владельца после проверки: безопасность доли ключа при создании, чат в основном меню,
 * выбор адреса получателя, подписи в тенге. Настоящий бэкенд (E2E_BACKEND=1), скриншоты — E2E_SHOTS.
 */

test.skip(process.env['E2E_BACKEND'] !== '1', 'запускается только с E2E_BACKEND=1 против бэкенда')

const BACKEND = process.env['E2E_BACKEND_URL'] ?? 'http://127.0.0.1:8080'
const APP_ORIGIN = process.env['VITE_APP_ORIGIN'] ?? 'http://localhost:5173'
const PASSWORD = 'correct-horse-battery'
const KEY_PASSWORD = 'share-password-123'
const RECIPIENT = `utest1${'q'.repeat(90)}`
const SHOTS = process.env['E2E_SHOTS']

interface Person {
  name: string
  context: BrowserContext
  page: Page
}

async function register(browser: Browser, name: string, email: string): Promise<Person> {
  const context = await browser.newContext()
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

async function shot(page: Page, name: string): Promise<void> {
  if (SHOTS) await page.screenshot({ path: `${SHOTS}/${name}.png`, fullPage: true })
}

async function createFund(owner: Person, name: string, guests: Person[]): Promise<string> {
  await owner.page.goto('/funds/new')
  await owner.page.locator('#name').fill(name)
  await owner.page.locator('button[type=submit]').click()
  await expect(owner.page).toHaveURL(/\/funds\/[0-9a-f-]{36}$/)
  const fundId = owner.page.url().split('/funds/')[1] as string
  for (const guest of guests) {
    await owner.page.goto(`/funds/${fundId}/members`)
    await owner.page.getByRole('button', { name: 'Создать ссылку' }).click()
    const link = (await owner.page.locator('.f.mut').first().textContent())?.trim() ?? ''
    await guest.page.goto(link)
    await guest.page.getByRole('button', { name: 'Принять' }).click()
    await expect(guest.page).toHaveURL(new RegExp(`/funds/${fundId}$`))
  }
  return fundId
}

test('создание ключа: пароль дважды, памятка, бэкап обязателен; чат в меню; адрес получателя; тенге', async ({ browser }) => {
  test.setTimeout(300_000)
  const stamp = Date.now()
  const owner = await register(browser, 'Алия', `po${stamp}@example.test`)
  const bek = await register(browser, 'Бек', `pb${stamp}@example.test`)
  const vera = await register(browser, 'Вера', `pv${stamp}@example.test`)
  const everyone = [owner, bek, vera]
  const fundId = await createFund(owner, 'Фонд продукта', [bek, vera])

  // Курс подменяем только для проверки тенге
  await owner.page.route('**/api/v1/rates/zec-kzt', (route) => route.fulfill({ json: { rate: '20000', source: 'fallback', updated_at: '2026-12-01T00:00:00Z' } }))

  await owner.page.goto(`/funds/${fundId}`)
  await owner.page.getByRole('button', { name: 'Запустить церемонию' }).click()
  for (const person of everyone) {
    await person.page.goto(`/funds/${fundId}/keygen`)
    await expect(person.page.getByText('Создание ключа:')).toBeVisible()
  }
  for (const person of everyone) await person.page.getByRole('button', { name: 'Отправить пакет раунда 1' }).click()
  for (const person of everyone) await person.page.getByRole('button', { name: 'Отправить пакеты раунда 2' }).click({ timeout: 30_000 })

  // Безопасность доли: памятка, подтверждение пароля и галочка нужны для кнопки
  const page = owner.page
  const finish = page.getByRole('button', { name: 'Завершить церемонию' })
  await expect(page.getByTestId('key-share-warning')).toContainText('Доля — это только часть ключа')
  await expect(page.getByTestId('key-share-warning')).toContainText('заблокированы навсегда')
  await shot(page, 'keygen-finalize')
  await page.locator('#share-password').fill(KEY_PASSWORD)
  await expect(finish).toBeDisabled()
  await page.locator('#share-password-repeat').fill(`${KEY_PASSWORD}x`)
  await expect(page.getByText('Пароли не совпадают')).toBeVisible()
  await page.locator('#share-understood').check()
  await expect(finish).toBeDisabled()
  await page.locator('#share-password-repeat').fill(KEY_PASSWORD)
  await expect(finish).toBeEnabled()

  for (const person of [bek, vera]) {
    await person.page.locator('#share-password').fill(KEY_PASSWORD)
    await person.page.locator('#share-password-repeat').fill(KEY_PASSWORD)
    await person.page.locator('#share-understood').check()
    await person.page.getByRole('button', { name: 'Завершить церемонию' }).click({ timeout: 30_000 })
  }
  await finish.click({ timeout: 30_000 })
  await expect(page.getByText('Ключ создан, фонд активен')).toBeVisible({ timeout: 60_000 })

  // Пока бэкап не скачан и не подтверждён, «Открыть фонд» недоступно
  const open = page.getByRole('button', { name: 'Открыть фонд' })
  const saved = page.locator('#backup-saved')
  await expect(open).toBeDisabled()
  await expect(saved).toBeDisabled()
  await shot(page, 'keygen-backup')
  const download = page.waitForEvent('download')
  await page.getByRole('button', { name: 'Скачать бэкап доли' }).click()
  expect((await download).suggestedFilename()).toContain('qor-key-backup')
  await expect(saved).toBeEnabled()
  await saved.check()
  await expect(page.getByRole('link', { name: 'Открыть фонд' })).toBeVisible()

  // Короткая памятка у разблокировки доли и в профиле
  await page.reload()
  await page.goto('/profile')
  await expect(page.getByTestId('key-share-warning')).toContainText('Пароль доли восстановить нельзя')
  await shot(page, 'profile')

  // Тенге рядом с ZEC: пополнение 5 ZEC при курсе 20 000 даёт «≈ 100 000 ₸»
  const response = await fetch(`${BACKEND}/dev/funds/${fundId}/deposit`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json', Origin: APP_ORIGIN },
    body: JSON.stringify({ amount_zat: 500_000_000 }),
  })
  expect(response.status).toBe(200)
  await page.goto(`/funds/${fundId}`)
  await expect(page.getByText(/≈\s100\s000\s₸/).first()).toBeVisible({ timeout: 20_000 })
  await shot(page, 'fund')

  // Заявка на расход: пояснение про адрес, мягкая проверка формата, вставка и выбор недавнего получателя
  await page.goto(`/funds/${fundId}/proposals/new`)
  await page.locator('#recipient').fill('u1abc')
  await expect(page.getByTestId('recipient-hint')).toContainText('основной сети')
  await page.locator('#recipient').fill(RECIPIENT)
  await expect(page.getByTestId('recipient-hint')).toContainText('Формат похож')
  await page.getByText('Что это за адрес и зачем он нужен').click()
  await expect(page.getByText('коллективная подпись покрывает и сумму, и получателя')).toBeVisible()
  await page.locator('#amount').fill('30 000')
  await expect(page.getByTestId('zec-conversion').filter({ hasText: '1,50 ZEC' })).toBeVisible()
  await expect(page.getByText(/≈\s30\s000\s₸/).first()).toBeVisible()
  await page.locator('#purpose').fill('Аренда домика')
  await shot(page, 'spend-form')
  const posted = page.waitForRequest((request) => request.method() === 'POST' && request.url().includes('/proposals'))
  await page.getByRole('button', { name: 'Создать заявку' }).click()
  expect((await posted).postDataJSON()).toMatchObject({ amount_zat: '150000000' })
  await expect(page).toHaveURL(/\/proposals\/[0-9a-f-]{36}$/)
  await page.goto(`/funds/${fundId}/proposals/new`)
  const picker = page.getByLabel('Выбрать адрес из списка')
  await picker.selectOption({ index: 1 })
  await expect(page.locator('#recipient')).toHaveValue(RECIPIENT)

  // Чат в основном меню: бейдж, выбор по умолчанию на последнем фонде, панель на экране фонда, старый адрес
  const menu = page.getByRole('navigation', { name: 'Основное меню' })
  await expect(menu.getByRole('link', { name: /Чат/ })).toBeVisible()
  await bek.page.goto(`/funds/${fundId}`)
  await bek.page.getByRole('button', { name: /Чат фонда/ }).click()
  await bek.page.locator('#chat-draft').fill('Привет из панели')
  await bek.page.locator('#chat-draft').press('Enter')
  await expect(bek.page.getByTestId('chat-message').filter({ hasText: 'Привет из панели' })).toBeVisible()
  await shot(bek.page, 'chat-drawer')
  await page.goto(`/funds/${fundId}/proposals`)
  await expect(menu.getByLabel('Непрочитанных: 1')).toBeVisible({ timeout: 10_000 })
  await menu.getByRole('link', { name: /Чат/ }).click()
  await expect(page).toHaveURL(new RegExp(`/chat\\?fund=${fundId}|/chat$`))
  await expect(page.getByText('Привет из панели')).toBeVisible()
  await expect(menu.getByLabel(/Непрочитанных/)).toHaveCount(0)
  await page.goto(`/funds/${fundId}/chat`)
  await expect(page).toHaveURL(new RegExp(`/chat\\?fund=${fundId}`))
  await expect(page.locator('#chat-draft')).toBeVisible()
  await shot(page, 'chat-page')
})

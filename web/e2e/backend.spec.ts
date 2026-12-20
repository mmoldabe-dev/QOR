import { expect, test, type Browser, type BrowserContext, type Page } from '@playwright/test'

/**
 * Демо-сценарий «2 из 3» на настоящем бэкенде (E2E_BACKEND=1): три браузерных контекста,
 * регистрация, фонд, приглашения, DKG, пополнение, расход и выплата при закрытии.
 * E2E_BACKEND_URL указывает на локальный API с fake-провайдером. E2E_SIGNER_WASM=1
 * проверяет браузерный DKG и регистрацию кошелька через настоящий zcash-svc.
 */

test.skip(process.env['E2E_BACKEND'] !== '1', 'запускается только с E2E_BACKEND=1 против бэкенда')
test.use({ actionTimeout: 25_000 })

const BACKEND = process.env['E2E_BACKEND_URL'] ?? 'http://127.0.0.1:8080'
const APP_ORIGIN = process.env['VITE_APP_ORIGIN'] ?? process.env['E2E_BASE_URL'] ?? 'http://localhost:5173'
const PASSWORD = 'correct-horse-battery'
const KEY_PASSWORD = 'share-password-123'
const RECIPIENT = 'utest1qorwalkrecipientaddress0123456789abcdefghijklmnopqrstuvwxyz'
const realSigner = process.env['E2E_SIGNER_WASM'] === '1'

interface Person {
  name: string
  context: BrowserContext
  page: Page
}

async function register(browser: Browser, name: string, email: string): Promise<Person> {
  const context = await browser.newContext()
  await context.route('**/api/v1/rates/zec-kzt', (route) => route.fulfill({ json: { rate: '20000', source: 'fallback', updated_at: '2026-12-01T00:00:00Z' } }))
  const page = await context.newPage()
  await page.goto('/register?lang=ru')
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
async function unlockShare(page: Page, password = KEY_PASSWORD): Promise<void> {
  const field = page.locator('input[id^=unlock-]')
  await field.fill(password)
  await page.locator('input[id^=repeat-unlock-]').fill(password)
  await page.getByRole('button', { name: 'Разблокировать долю' }).click()
  await expect(field).toBeHidden()
}

async function login(page: Page, email: string): Promise<void> {
  await page.goto('/login')
  await page.locator('#email').fill(email)
  await page.locator('#password').fill(PASSWORD)
  await page.locator('#password-repeat').fill(PASSWORD)
  await page.locator('button[type=submit]').click()
  await expect(page).toHaveURL(/\/$/)
}

async function recoverOnNewDevice(browser: Browser, original: Page, email: string): Promise<void> {
  await original.goto('/profile')
  await unlockShare(original)
  await original.getByRole('button', { name: 'Создать комплект восстановления' }).click()
  const download = original.waitForEvent('download')
  await original.getByRole('button', { name: 'Скачать файл и показать код' }).click()
  const file = await (await download).path()
  const code = original.getByRole('dialog').locator('code')
  await expect(code).toHaveText(/^[A-Za-z0-9_-]{32}$/)

  const context = await browser.newContext()
  try {
    const page = await context.newPage()
    await login(page, email)
    await page.goto('/profile')
    await expect(page.getByText('Ключа нет в этом браузере')).toBeVisible()
    await page.getByRole('button', { name: 'Восстановить долю', exact: true }).click()
    const dialog = page.getByRole('dialog')
    const newPassword = 'new-share-password-456'
    await dialog.getByLabel('Файл восстановления').setInputFiles(file)
    await dialog.getByLabel('Код восстановления').fill(await code.innerText())
    await dialog.getByLabel('Новый пароль доли').fill(newPassword)
    await dialog.getByLabel('Повторите пароль').fill(newPassword)
    await dialog.getByRole('button', { name: 'Восстановить долю', exact: true }).click()
    await expect(page.getByText('Доля восстановлена.', { exact: false })).toBeVisible()
    await expect(dialog).toBeHidden()
    await unlockShare(page, newPassword)
    await expect(page.getByText('Ключ разблокирован')).toBeVisible()
  } finally {
    await context.close()
  }
}

async function approveAndSign(proposalUrl: string, signers: Person[]): Promise<void> {
  for (const { page } of signers) {
    await page.goto(proposalUrl)
    await unlockShare(page)
    await page.getByRole('button', { name: 'Одобрить' }).click()
    await expect(page.getByRole('button', { name: 'Одобрить' })).toBeHidden({ timeout: 15_000 })
  }
  for (const { page } of signers) {
    await page.getByRole('button', { name: 'Подписать на устройстве' }).click({ timeout: 30_000 })
  }
}

async function confirmTransaction(page: Page): Promise<void> {
  await expect(page.getByText('Отправлена').first()).toBeVisible({ timeout: 30_000 })
  const txid = await page.locator('a[href*="/tx/"]').first().textContent({ timeout: 30_000 })
  expect(txid).toMatch(/^[0-9a-f]{64}$/)
  await dev(`/dev/tx/${txid}/confirm`)
}

test(realSigner ? 'WASM DKG «2 из 3»: резервные копии и кошелёк testnet' : 'фонд «2 из 3»: расход и выплата остатка при закрытии', async ({ browser }) => {
  test.setTimeout(300_000)
  const stamp = Date.now()
  const ownerEmail = `owner${stamp}@example.test`
  const owner = await register(browser, 'Алия', ownerEmail)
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
    const invite = new URL(link)
    await guest.page.goto(invite.pathname + invite.search)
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
  if (realSigner) {
    const codes = await Promise.all(everyone.map(async ({ page }) => {
      const code = page.getByTestId('fund-safety-code')
      await expect(code).toHaveText(/^(?:\d{5} ){4}\d{5}$/)
      return code.textContent()
    }))
    expect(new Set(codes).size).toBe(1)
  }
  for (const person of everyone) {
    if (realSigner) await person.page.getByLabel('У всех подписантов совпал код').check()
    await person.page.locator('#share-password').fill(KEY_PASSWORD)
    await person.page.locator('#share-password-repeat').fill(KEY_PASSWORD)
    await person.page.locator('#share-understood').check()
    if (realSigner) {
      await person.page.getByRole('button', { name: 'Сохранить долю ключа', exact: true }).click()
      const submit = person.page.getByRole('button', { name: 'Завершить церемонию', exact: true })
      await expect(submit).toBeDisabled()
      const download = person.page.waitForEvent('download')
      await person.page.getByRole('button', { name: 'Скачать бэкап доли' }).click()
      expect((await download).suggestedFilename()).toMatch(/^qor-key-backup-.*\.json$/)
      await person.page.locator('#backup-saved').click()
      await expect(submit).toBeEnabled()
      await submit.click()
    } else {
      await person.page.getByRole('button', { name: 'Завершить церемонию' }).click({ timeout: 30_000 })
    }
  }
  await expect(owner.page.getByText('Ключ создан, фонд активен')).toBeVisible({ timeout: 60_000 })

  // Пополнение приходит по WebSocket без перезагрузки
  await owner.page.goto(`/funds/${fundId}`)
  await expect(owner.page.getByText('Мой адрес пополнения')).toBeVisible()
  if (realSigner) {
    await expect(owner.page.getByText(/^utest1[0-9a-z]+$/)).toBeVisible({ timeout: 60_000 })
    await recoverOnNewDevice(browser, owner.page, ownerEmail)
    return
  }
  const members = await owner.page.request.get(`/api/v1/funds/${fundId}/members`)
  expect(members.ok()).toBe(true)
  const { items } = (await members.json()) as { items: { id: string; role: string }[] }
  const ownerMember = items.find((member) => member.role === 'owner')
  if (!ownerMember) throw new Error('В списке участников фонда нет владельца')
  await dev(`/dev/funds/${fundId}/deposit`, { member_id: ownerMember.id, amount_zat: 500_000_000 })
  await expect(owner.page.getByText(/Пополнение ≈ 100\s000\s₸ зачислено/)).toBeVisible({ timeout: 20_000 })

  // Заявка на расход
  await owner.page.goto(`/funds/${fundId}/proposals/new`)
  await owner.page.locator('#recipient').fill(RECIPIENT)
  await owner.page.locator('#amount').fill('30 000')
  await owner.page.locator('#purpose').fill('Аренда домика')
  await owner.page.getByRole('button', { name: 'Создать заявку' }).click()
  await expect(owner.page).toHaveURL(/\/proposals\/[0-9a-f-]{36}$/)
  await approveAndSign(owner.page.url(), guests)
  await confirmTransaction(owner.page)
  await expect(owner.page.getByText('Расход подтверждён')).toBeVisible({ timeout: 30_000 })

  // История, уведомления, выход и повторный вход
  await owner.page.goto('/history')
  await expect(owner.page.getByText('Аренда домика')).toBeVisible()
  await owner.page.goto('/profile')
  await owner.page.getByRole('button', { name: 'Выйти' }).click()
  await expect(owner.page).toHaveURL(/\/login/)
  await login(owner.page, ownerEmail)
  await expect(owner.page.getByText('Общий баланс фонда')).toBeVisible()

  // Единственный вкладчик указывает адрес и получает остаток после новой подписи «2 из 3».
  const closingPath = `/funds/${fundId}/closing`
  await owner.page.goto(closingPath)
  await owner.page.locator('#payout-input').fill(RECIPIENT)
  await owner.page.getByRole('button', { name: 'Сохранить', exact: true }).click()
  await expect(owner.page.getByTestId('payout-address')).toHaveText(RECIPIENT)
  const startClosing = owner.page.getByRole('button', { name: 'Начать закрытие', exact: true })
  await expect(startClosing).toBeEnabled({ timeout: 20_000 })
  await startClosing.click()
  await owner.page.getByRole('dialog').getByRole('button', { name: 'Начать закрытие', exact: true }).click()
  await owner.page.getByRole('button', { name: 'Создать заявку на выплату' }).click()
  await owner.page.getByRole('link', { name: 'Открыть заявку' }).click()
  await approveAndSign(owner.page.url(), guests)
  await confirmTransaction(owner.page)
  await owner.page.goto('/profile')
  await owner.page.getByRole('link', { name: /Тестовый фонд.*Фонд закрыт/ }).click({ timeout: 30_000 })
  await expect(owner.page.getByText('Последняя выплата подтверждена')).toBeVisible()
  await expect(owner.page.getByText('Вам отправлено', { exact: false })).toBeVisible()

  for (const person of everyone) await person.context.close()
})

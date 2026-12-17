import { expect, test } from '@playwright/test'

/**
 * Сквозной smoke по демо-сценарию на моках MSW (VITE_ENABLE_MSW=1 в dev).
 * Полный сценарий «три контекста = три участника» — этап 3 ТЗ.
 */

test('регистрация ведёт к списку фондов', async ({ page }) => {
  await page.goto('/register')
  await page.fill('#name', 'Демо')
  await page.fill('#email', 'demo@example.test')
  await page.fill('#password', 'demo-password-123')
  await page.click('button[type=submit]')
  await expect(page).toHaveURL(/\/funds$/)
  await expect(page.getByRole('heading', { name: 'Поездка в Бурабай' })).toBeVisible()
})

test('вход открывает экран фонда с балансом и адресом', async ({ page }) => {
  await page.goto('/login')
  await page.fill('#email', 'madiyar@example.test')
  await page.fill('#password', 'example-password')
  await page.click('button[type=submit]')
  await expect(page).toHaveURL(/\/funds$/)
  await page.getByRole('heading', { name: 'Поездка в Бурабай' }).click()
  await expect(page.getByRole('heading', { name: 'Баланс' })).toBeVisible()
  await expect(page.getByRole('heading', { name: 'Мой адрес пополнения' })).toBeVisible()
  await expect(page.getByText('Транзакции')).toBeVisible()
})

test('голос «за» доводит заявку до подписи и отправки', async ({ page }) => {
  test.setTimeout(60_000)
  await page.goto('/login')
  await page.fill('#email', 'madiyar@example.test')
  await page.fill('#password', 'example-password')
  await page.click('button[type=submit]')
  await expect(page).toHaveURL(/\/funds$/)
  await page.getByRole('heading', { name: 'Поездка в Бурабай' }).click()

  // Открыть голосующую заявку «Аренда квартиры»
  await page.getByText('Аренда квартиры').click()
  await expect(page.getByRole('button', { name: 'Разрешить' })).toBeVisible()

  // Разрешить: порог 2 из 3, у демо-заявки уже 1 голос «за» → одобрена
  await page.getByRole('button', { name: 'Разрешить' }).click()
  await expect(page.getByText('Одобрена')).toBeVisible({ timeout: 10_000 })

  // Второй шаг «разрешить»: commitment, затем пакет и подпись
  await page.getByRole('button', { name: 'Отправить commitment' }).click()
  await page.getByRole('button', { name: 'Подписать на устройстве' }).click({ timeout: 10_000 })
  await expect(page.getByText('Транзакция отправлена в сеть', { exact: false })).toBeVisible({ timeout: 10_000 })
  await expect(page.getByText('Расход подтверждён сетью', { exact: false })).toBeVisible({ timeout: 15_000 })
})

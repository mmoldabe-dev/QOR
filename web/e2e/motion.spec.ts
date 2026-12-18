import { expect, test, type Browser, type BrowserContext, type Page } from '@playwright/test'

/**
 * Слой движения на настоящем бэкенде (E2E_BACKEND=1) БЕЗ «уменьшить движение» (проект `motion`):
 * анимации заканчиваются нужными состояниями (всё видно, суммы точные, окна закрываются),
 * «уменьшить движение» действительно убирает перемещения, новые сообщения чата анимируются, а история нет,
 * на ключевых экранах нет долгих задач. Остальные сценарии идут с reducedMotion, см. playwright.config.ts.
 */

test.skip(process.env['E2E_BACKEND'] !== '1', 'запускается только с E2E_BACKEND=1 против бэкенда')

const BACKEND = process.env['E2E_BACKEND_URL'] ?? 'http://127.0.0.1:8080'
const APP_ORIGIN = process.env['VITE_APP_ORIGIN'] ?? 'http://localhost:5173'
const PASSWORD = 'correct-horse-battery'
const KEY_PASSWORD = 'share-password-123'

interface Person {
  name: string
  context: BrowserContext
  page: Page
}

async function register(browser: Browser, name: string, email: string): Promise<Person> {
  const context = await browser.newContext()
  const page = await context.newPage()
  await page.addInitScript(() => {
    // Долгие задачи и кадры копятся с самого начала; тесты читают их после прогрева
    const w = window as unknown as { __long: { task: number[]; frame: number[] } }
    w.__long = { task: [], frame: [] }
    try {
      new PerformanceObserver((list) => list.getEntries().forEach((e) => w.__long.task.push(e.duration))).observe({ type: 'longtask', buffered: true })
    } catch {
      // longtask не поддерживается: проверка просто не наберёт данных
    }
    try {
      new PerformanceObserver((list) => list.getEntries().forEach((e) => w.__long.frame.push(e.duration))).observe({ type: 'long-animation-frame', buffered: true })
    } catch {
      // long-animation-frame есть не везде
    }
  })
  await page.goto('/register')
  await page.locator('#name').fill(name)
  await page.locator('#email').fill(email)
  await page.locator('#password').fill(PASSWORD)
  await page.locator('#password-repeat').fill(PASSWORD)
  await page.locator('button[type=submit]').click()
  await expect(page).toHaveURL(/\/$/)
  return { name, context, page }
}

async function dev(path: string, body: Record<string, unknown> = {}): Promise<void> {
  const response = await fetch(`${BACKEND}${path}`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json', Origin: APP_ORIGIN },
    body: JSON.stringify(body),
  })
  expect(response.status, path).toBe(200)
}

/** Запрос к API от имени вошедшего: куки контекста, CSRF и ключ идемпотентности. */
async function api<T = unknown>(page: Page, method: 'GET' | 'POST', path: string, body?: unknown): Promise<T> {
  const response = await page.context().request.fetch(`/api/v1${path}`, {
    method,
    headers: { 'Content-Type': 'application/json', 'X-CSRF-Protection': '1', 'Idempotency-Key': crypto.randomUUID() },
    data: body === undefined ? undefined : JSON.stringify(body),
  })
  const text = await response.text()
  expect(response.status(), `${method} ${path}`).toBeLessThan(300)
  return (text ? JSON.parse(text) : null) as T
}

/** Идущие сейчас CSS-анимации и переходы внутри страницы, без бесконечных (спиннеры, блики скелетонов). */
const runningFinite = (page: Page) =>
  page.evaluate(() =>
    document
      .getAnimations()
      .filter((a) => a.playState === 'running' && Number.isFinite(a.effect?.getComputedTiming().endTime))
      .map((a) => (a as CSSAnimation).animationName ?? (a as CSSTransition).transitionProperty ?? 'unknown'),
  )

/** Ждёт конца всех конечных анимаций; бесконечные (скелетон, спиннер) не учитываются. */
async function settle(page: Page): Promise<void> {
  await expect.poll(async () => (await runningFinite(page)).length, { timeout: 5_000 }).toBe(0)
}

/** Элементы появления, оставшиеся невидимыми или смещёнными после анимации: их быть не должно. */
const stuck = (page: Page) =>
  page.evaluate(() =>
    [...document.querySelectorAll<HTMLElement>('.enter, .enter-fade, .stagger > *, .stagger-fade > *, .reveal-in, .pop-in')]
      .filter((el) => {
        const style = getComputedStyle(el)
        return style.display !== 'none' && (Number(style.opacity) < 1 || (style.transform !== 'none' && style.animationName === 'none' && el.getAnimations().length === 0 && !el.matches('.lift, .btn')))
      })
      .map((el) => `${el.tagName}.${el.className.toString().slice(0, 60)}`),
  )

let owner: Person
let bek: Person
let fundId = ''
let ownerMemberId = ''

test.describe.configure({ mode: 'serial' })

test.beforeAll(async ({ browser }) => {
  test.setTimeout(180_000)
  const stamp = Date.now()
  owner = await register(browser, 'Алия', `motion-owner${stamp}@example.test`)
  bek = await register(browser, 'Бек', `motion-bek${stamp}@example.test`)

  await owner.page.goto('/funds/new')
  await owner.page.locator('#name').fill('Поездка в Бурабай')
  await owner.page.locator('button[type=submit]').click()
  await expect(owner.page).toHaveURL(/\/funds\/[0-9a-f-]{36}$/)
  fundId = owner.page.url().split('/funds/')[1] as string

  await owner.page.goto(`/funds/${fundId}/members`)
  await owner.page.getByRole('button', { name: 'Создать ссылку' }).click()
  const link = (await owner.page.locator('.f.mut').first().textContent())?.trim() ?? ''
  await bek.page.goto(link)
  await bek.page.getByRole('button', { name: 'Принять' }).click()
  await expect(bek.page).toHaveURL(new RegExp(`/funds/${fundId}$`))

  await owner.page.goto(`/funds/${fundId}`)
  await owner.page.getByRole('button', { name: 'Запустить церемонию' }).click()
  const signers = [owner, bek]
  for (const p of signers) {
    await p.page.goto(`/funds/${fundId}/keygen`)
    await expect(p.page.getByText('Создание ключа:')).toBeVisible()
  }
  for (const p of signers) await p.page.getByRole('button', { name: 'Отправить пакет раунда 1' }).click()
  for (const p of signers) await p.page.getByRole('button', { name: 'Отправить пакеты раунда 2' }).click({ timeout: 30_000 })
  for (const p of signers) {
    await p.page.locator('#share-password').fill(KEY_PASSWORD)
    await p.page.locator('#share-password-repeat').fill(KEY_PASSWORD)
    await p.page.locator('#share-understood').check()
    await p.page.getByRole('button', { name: 'Завершить церемонию' }).click({ timeout: 30_000 })
  }
  await expect(owner.page.getByText('Ключ создан, фонд активен')).toBeVisible({ timeout: 60_000 })

  const members = await api<{ items: Array<{ id: string; name: string }> }>(owner.page, 'GET', `/funds/${fundId}/members`)
  ownerMemberId = members.items.find((m) => m.name === 'Алия')!.id
})

test.afterAll(async () => {
  for (const p of [owner, bek]) await p?.context.close()
})

test('смена страниц: оболочка и шапка фонда не пересоздаются, вкладка-плашка скользит, ничего не остаётся невидимым', async () => {
  const page = owner.page
  await page.goto(`/funds/${fundId}`)
  await expect(page.getByRole('navigation', { name: 'Разделы фонда' })).toBeVisible()
  await settle(page)

  // Метка на узле шапки: если оболочка пересоздастся при переходе, метка пропадёт
  await page.evaluate(() => {
    document.querySelector('header h2, header h1')?.setAttribute('data-probe', 'kept')
    document.querySelector('aside')?.setAttribute('data-probe', 'kept')
  })
  const pill = page.locator('.tab-pill')
  const before = await pill.evaluate((el) => el.getBoundingClientRect().x)

  await page.getByRole('link', { name: 'Копилки' }).click()
  await expect(page).toHaveURL(/\/pots$/)
  await expect(page.getByRole('heading', { name: 'Копилки' })).toBeVisible()
  await settle(page)
  const after = await pill.evaluate((el) => el.getBoundingClientRect().x)
  expect(after).not.toBe(before)

  await expect(page.locator('header [data-probe=kept], header h1[data-probe], header h2[data-probe]').first()).toBeAttached()
  await expect(page.locator('aside[data-probe=kept]')).toBeAttached()
  // Плашка стоит ровно под активной вкладкой
  const active = await page.locator('nav[aria-label="Разделы фонда"] a[aria-current=page]').evaluate((el) => el.getBoundingClientRect().x)
  expect(Math.abs(after - active)).toBeLessThan(2)

  for (const section of ['Участники', 'Календарь', 'Аналитика', 'Чат']) {
    await page.getByRole('link', { name: section, exact: false }).first().click()
    await settle(page)
    expect(await stuck(page), `после перехода в «${section}»`).toEqual([])
  }
})

test('баланс докручивается по WebSocket и садится ровно на точную сумму', async () => {
  const page = owner.page
  await page.goto('/')
  const balance = page.locator('div', { hasText: /^0,00 ZEC$/ }).first()
  await expect(balance).toBeVisible()
  await settle(page)

  // Сумма не круглая: 1,23456789 ZEC — любая потеря точности в докрутке видна сразу
  await dev(`/dev/funds/${fundId}/deposit`, { amount_zat: 123_456_789, member_id: ownerMemberId })
  const seen = new Set<string>()
  await expect
    .poll(async () => {
      const text = (await page.locator('text=/^[0-9\\u00a0 ]+,[0-9]+ ZEC$/').first().textContent()) ?? ''
      seen.add(text.trim())
      return text.trim()
    }, { timeout: 15_000 })
    .toBe('1,23456789 ZEC')
  await settle(page)
  expect(await page.getByText('1,23456789 ZEC').first().textContent()).toBe('1,23456789 ZEC')
})

test('окно: открывается, закрывается по Esc, по крестику и по подложке, фокус возвращается', async () => {
  const page = owner.page
  await page.goto(`/funds/${fundId}/calendar`)
  const open = page.getByRole('button', { name: 'Добавить событие' })
  await expect(open).toBeEnabled()
  const dialog = page.getByRole('dialog', { name: 'Новое событие' })

  for (const how of ['escape', 'close', 'backdrop'] as const) {
    await open.click()
    await expect(dialog).toBeVisible()
    await expect(dialog.getByRole('heading', { name: 'Новое событие' })).toBeVisible()
    if (how === 'escape') await page.keyboard.press('Escape')
    else if (how === 'close') await dialog.getByRole('button', { name: 'Закрыть' }).click()
    else await page.mouse.click(5, 5)
    await expect(dialog).toBeHidden()
    await expect(open).toBeFocused()
  }

  // Создание: событие появляется строкой, удаление сворачивает её и убирает из DOM
  await open.click()
  await dialog.getByLabel('Название').fill('Выезд на природу')
  await dialog.getByRole('button', { name: 'Добавить' }).click()
  await expect(dialog).toBeHidden()
  const entry = page.getByTestId('agenda-entry').filter({ hasText: 'Выезд на природу' })
  await expect(entry).toBeVisible()
  await page.getByRole('button', { name: /Удалить событие/ }).click()
  await page.getByRole('dialog', { name: 'Удалить событие?' }).getByRole('button', { name: 'Удалить' }).click()
  await expect(entry).toHaveCount(0)
  await settle(page)
})

test('чат: анимируется только новое сообщение, история при открытии стоит спокойно', async () => {
  const page = owner.page
  for (const body of ['Первое', 'Второе', 'Третье']) await api(page, 'POST', `/funds/${fundId}/chat/messages`, { body })

  await page.goto(`/funds/${fundId}/chat`)
  await expect(page.getByTestId('chat-message')).toHaveCount(3)
  await settle(page)
  expect(await page.getByTestId('chat-message').evaluateAll((els) => els.filter((e) => e.classList.contains('enter')).length)).toBe(0)

  await page.evaluate(() => {
    const w = window as unknown as { __started: string[] }
    w.__started = []
    document.addEventListener('animationstart', (e) => {
      if ((e.target as HTMLElement).dataset['testid'] === 'chat-message') w.__started.push((e.target as HTMLElement).textContent ?? '')
    })
  })
  await page.locator('#chat-draft').fill('Привет, как дела?')
  await page.locator('#chat-draft').press('Enter')
  await expect(page.getByTestId('chat-message').filter({ hasText: 'Привет, как дела?' })).toHaveCount(1)
  await expect(page.getByTestId('chat-message').filter({ hasText: 'Отправляется' })).toHaveCount(0, { timeout: 10_000 })
  await settle(page)

  const started = await page.evaluate(() => (window as unknown as { __started: string[] }).__started)
  // Пузырь анимировался один раз, при появлении; подтверждение сервером его не пересоздало
  expect(started).toHaveLength(1)
  expect(started[0]).toContain('Привет, как дела?')
  expect(await page.getByTestId('chat-message').count()).toBe(4)
})

test('«уменьшить движение»: появления без перемещений, плашка вкладок и скелетоны без анимации', async ({ browser }) => {
  const transformKeyframes = (page: Page) =>
    page.evaluate(() =>
      document
        .getAnimations()
        .filter((a) => Number.isFinite(a.effect?.getComputedTiming().endTime))
        .filter((a) => (a.effect as KeyframeEffect).getKeyframes().some((k) => 'transform' in k && k['transform'] !== 'none'))
        .map((a) => (a as CSSAnimation).animationName),
    )

  // Контроль: без ограничения на открытии дашборда идут анимации с transform (проверка не вхолостую)
  const normal = owner.page
  await normal.goto('/')
  await expect(normal.getByText('Общий баланс фонда')).toBeVisible()
  const withMotion = await normal.evaluate(() => {
    const el = document.querySelector('.stagger > *')
    return el ? getComputedStyle(el).animationName : 'none'
  })
  expect(withMotion).toBe('enter')

  const context = await browser.newContext({ reducedMotion: 'reduce', storageState: await owner.context.storageState() })
  const page = await context.newPage()
  await page.goto('/')
  await expect(page.getByText('Общий баланс фонда')).toBeVisible()
  expect(await transformKeyframes(page)).toEqual([])
  expect(
    await page.evaluate(() => {
      const el = document.querySelector('.stagger > *')
      return el ? getComputedStyle(el).animationName : 'none'
    }),
  ).toBe('fade-in')

  await page.goto(`/funds/${fundId}/calendar`)
  await page.getByRole('button', { name: 'Добавить событие' }).click()
  await expect(page.locator('dialog[open]')).toBeVisible()
  expect(await transformKeyframes(page)).toEqual([])
  await page.keyboard.press('Escape')
  await expect(page.locator('dialog[open]')).toHaveCount(0)
  // Блик скелетона и подсказки нажатия отключены
  const shimmer = (target: Page) =>
    target.evaluate(() => {
      const probe = document.createElement('div')
      probe.className = 'skeleton'
      document.body.append(probe)
      const name = getComputedStyle(probe, '::after').animationName
      probe.remove()
      return name
    })
  expect(await shimmer(page)).toBe('none')
  expect(await shimmer(normal)).toBe('shimmer')
  expect(await stuck(page)).toEqual([])
  await context.close()
})

test('нет долгих задач на дашборде и в чате после прогрева', async () => {
  const page = owner.page
  type Long = { task: number[]; frame: number[] }
  const read = () => page.evaluate(() => (window as unknown as { __long: Long }).__long)
  for (const body of ['Раз', 'Два']) await api(page, 'POST', `/funds/${fundId}/chat/messages`, { body })

  await page.goto('/')
  await expect(page.getByText('Общий баланс фонда')).toBeVisible()
  await settle(page)
  // Прогрев (первая отрисовка и подгрузка чанков в dev-режиме) не считаем; дальше смотрим переходы и докрутку
  await page.evaluate(() => {
    const w = window as unknown as { __long: Long }
    w.__long.task.length = 0
    w.__long.frame.length = 0
  })

  const total = page.locator('text=/^[0-9\\u00a0 ]+,[0-9]+ ZEC$/').first()
  const before = await total.textContent()
  await dev(`/dev/funds/${fundId}/deposit`, { amount_zat: 250_000_000, member_id: ownerMemberId })
  await expect.poll(async () => await total.textContent(), { timeout: 15_000 }).not.toBe(before)
  await page.getByRole('link', { name: /^Ещё/ }).click()
  await page.getByRole('navigation', { name: 'Основное меню' }).getByRole('link', { name: 'Чат' }).click()
  await expect(page.getByTestId('chat-message').first()).toBeVisible()
  await settle(page)
  await page.getByRole('link', { name: 'Главная' }).first().click()
  await expect(page.getByText('Общий баланс фонда')).toBeVisible()
  await settle(page)

  const long = await read()
  const worstTask = Math.max(0, ...long.task)
  const worstFrame = Math.max(0, ...long.frame)
  console.warn(`Долгие задачи: ${long.task.length} (макс. ${Math.round(worstTask)} мс), долгие кадры: ${long.frame.length} (макс. ${Math.round(worstFrame)} мс)`)
  // Dev-сборка и холодный кэш допускают единичные задачи; порог ловит именно зависание анимации
  expect(worstTask).toBeLessThan(200)
  expect(worstFrame).toBeLessThan(250)
})

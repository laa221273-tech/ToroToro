import { devices, expect, test as base, type Page } from '@playwright/test'
import type { Schedule } from '../admin/src/api'

const dish = 'Ролл для проверки заказа'
const tomskCalendar = new Intl.DateTimeFormat('sv-SE', {
  timeZone: 'Asia/Tomsk',
  year: 'numeric',
  month: '2-digit',
  day: '2-digit',
})

function requiredEnv(name: string) {
  const value = process.env[name]
  if (!value) throw new Error(`Missing ${name} for the isolated guest order test`)
  return value
}

const test = base.extend<{ openSchedule: void }>({
  openSchedule: [async ({ request }, use) => {
    const origin = requiredEnv('TOROTORO_E2E_URL')
    const session = await request.post(new URL('/api/v1/admin/session', origin).href, { data: {
      login: requiredEnv('TOROTORO_E2E_ADMIN_USER'), password: requiredEnv('TOROTORO_E2E_ADMIN_PASSWORD'),
    } })
    expect(session.status()).toBe(200)
    const { csrfToken } = await session.json()
    const headers = { 'X-CSRF-Token': csrfToken }
    const url = new URL('/api/v1/admin/operations/schedule', origin).href
    const response = await request.get(url)
    expect(response.ok()).toBeTruthy()
    const previous: Schedule = await response.json()
    const weekly = Object.fromEntries([...Array(7)].map((_, day) => [day + 1, { open: '00:00', close: '24:00' }]))
    try {
      const saved = await request.put(url, { headers, data: { ...previous, weekly, exceptions: {}, paused: false,
        preordersEnabled: true, preordersWhenClosed: true, prepMinutes: 0, intervalMinutes: 30 } })
      expect(saved.ok()).toBeTruthy()
      await use()
    } finally { expect((await request.put(url, { headers, data: previous })).ok()).toBeTruthy() }
  }, { auto: true }],
})

async function openOrderQueue(admin: Page, origin: string) {
  await admin.goto(new URL('/admin/sign-in', origin).href)
  await admin.getByLabel('Логин').fill(requiredEnv('TOROTORO_E2E_ADMIN_USER'))
  await admin.getByLabel('Пароль').fill(requiredEnv('TOROTORO_E2E_ADMIN_PASSWORD'))
  await admin.getByRole('button', { name: 'Войти', exact: true }).click()
  await admin.getByRole('button', { name: /^Заказы/ }).click()
  const queue = admin.getByRole('region', { name: 'Активные заказы' })
  await expect(queue).toBeVisible()
  return queue
}

async function openCheckout(guest: Page, origin: string) {
  await guest.goto(new URL('/', origin).href)
  await guest.getByRole('button', { name: `Добавить ${dish} в корзину` }).click()
  await guest.getByRole('button', { name: 'Оформить заказ' }).click()
  await guest.getByLabel('Имя', { exact: true }).fill('Гость на проверке')
  await guest.getByLabel('Телефон').fill('+7 900 000-00-00')
  await guest.getByRole('checkbox', { name: /Соглашаюсь на обработку контактных данных/ }).check()
}

test('a guest order survives a lost response and reaches the paid archive', async ({ browser }) => {
  test.setTimeout(60_000)
  const origin = requiredEnv('TOROTORO_E2E_URL')
  const desktop = await browser.newContext()
  const mobile = await browser.newContext(devices['Pixel 7'])

  try {
    const admin = await desktop.newPage()
    const queue = await openOrderQueue(admin, origin)
    await expect(queue.getByText('Активных заказов нет.')).toBeVisible()

    const guest = await mobile.newPage()
    await openCheckout(guest, origin)
    await guest.getByLabel('Получение').selectOption('delivery')
    await guest.getByLabel('Место доставки').fill('Тестовая улица, 1')
    await guest.getByLabel('Оплата при получении').selectOption('cash')
    await expect(guest.getByRole('region', { name: 'Расчёт заказа' })).toContainText(/275(?:[,.]00)?\s*₽/)

    const createUrl = new URL('/api/v1/orders', origin).href
    let firstResponseStatus: number | undefined
    let firstOrderNumber: number | undefined
    await guest.route(createUrl, async (route) => {
      if (route.request().method() !== 'POST') {
        await route.continue()
        return
      }
      const upstream = await route.fetch()
      firstResponseStatus = upstream.status()
      if (upstream.ok()) {
        const order: { number: number } = await upstream.json()
        firstOrderNumber = order.number
      }
      await route.abort()
    })

    await guest.getByRole('button', { name: 'Подтвердить заказ' }).click()
    const retry = guest.getByRole('button', { name: 'Повторить отправку' })
    await expect(retry).toBeVisible()
    expect(firstResponseStatus).toBe(201)
    expect(firstOrderNumber).toBeGreaterThan(0)
    await guest.unroute(createUrl)
    await guest.reload()
    await expect(retry).toBeVisible()

    const replayPromise = guest.waitForResponse(response =>
      response.url() === createUrl && response.request().method() === 'POST',
    )
    await retry.click()
    const replay = await replayPromise
    expect(replay.status()).toBe(200)
    expect(await replay.json()).toMatchObject({ number: firstOrderNumber, status: 'new' })
    const title = `Заказ №${firstOrderNumber}`
    await expect(guest.getByRole('heading', { name: title })).toBeVisible()
    await expect(guest.getByText('Ждём подтверждения ресторана')).toBeVisible()

    const queuedOrder = queue.getByRole('article', { name: title })
    await expect(queuedOrder).toBeVisible({ timeout: 12_000 })
    await expect(queue.getByRole('article')).toHaveCount(1)
    await queuedOrder.getByRole('button', { name: 'Подтвердить', exact: true }).click()
    await expect(queuedOrder.getByText('Ожидает оплаты')).toBeVisible()
    await expect(guest.getByText('Заказ принят')).toBeVisible({ timeout: 12_000 })

    const paymentPromise = admin.waitForResponse(response =>
      response.url().endsWith(`/api/v1/admin/orders/${firstOrderNumber}/payment`) && response.request().method() === 'POST',
    )
    await queuedOrder.getByRole('button', { name: 'Отметить оплату' }).click()
    const payment = await paymentPromise
    expect(payment.ok()).toBeTruthy()
    const paid: { paidAt: string; totalKopecks: number } = await payment.json()
    expect(paid.totalKopecks).toBe(27500)
    await expect(queuedOrder).toHaveCount(0)
    await expect(guest.getByText('Заказ оплачен')).toBeVisible({ timeout: 12_000 })

    await admin.getByRole('button', { name: 'Архив', exact: true }).click()
    await admin.getByLabel('Дата оплаты по Томску').fill(tomskCalendar.format(new Date(paid.paidAt)))
    const archive = admin.getByRole('region', { name: 'Суточный архив' })
    const archivedOrder = archive.getByRole('article', { name: title })
    await expect(archivedOrder.getByText('Оплачен', { exact: true })).toBeVisible()
    await expect(archivedOrder).toContainText(dish)
    await expect(archive.getByRole('article')).toHaveCount(1)
    await expect(archive.getByText('Выручка', { exact: true }).locator('..')).toContainText(/275(?:[,.]00)?\s*₽/)
    await expect(archive.getByText('Платные доставки', { exact: true }).locator('..').locator('dd')).toHaveText('1')
  } finally {
    await Promise.all([desktop.close(), mobile.close()])
  }
})

test('a guest sees why the restaurant declined a pickup order', async ({ browser }) => {
  test.setTimeout(60_000)
  const origin = requiredEnv('TOROTORO_E2E_URL')
  const desktop = await browser.newContext()
  const mobile = await browser.newContext(devices['Pixel 7'])

  try {
    const admin = await desktop.newPage()
    const queue = await openOrderQueue(admin, origin)
    const guest = await mobile.newPage()
    await openCheckout(guest, origin)
    await guest.getByLabel('Получение').selectOption('pickup')
    await expect(guest.getByLabel('Место доставки')).toHaveCount(0)
    await guest.getByLabel('Оплата при получении').selectOption('card')
    const quote = guest.getByRole('region', { name: 'Расчёт заказа' })
    await expect(quote.getByText('Самовывоз', { exact: true }).locator('..').locator('dd')).toHaveText(/^0(?:[,.]00)?\s*₽$/)
    await expect(quote.getByText('Итого', { exact: true }).locator('..').locator('dd')).toHaveText(/^125(?:[,.]00)?\s*₽$/)
    await guest.getByRole('button', { name: 'Подтвердить заказ' }).click()

    const heading = guest.getByRole('heading', { name: /^Заказ №[0-9]+$/ })
    await expect(heading).toBeVisible()
    const title = await heading.innerText()
    const queuedOrder = queue.getByRole('article', { name: title })
    await expect(queuedOrder).toBeVisible({ timeout: 12_000 })
    await expect(queuedOrder).toContainText('Самовывоз')
    await queuedOrder.getByRole('button', { name: 'Отказать', exact: true }).click()
    const reason = 'Тестовое блюдо закончилось.'
    await queuedOrder.getByLabel('Причина отказа').fill(reason)
    await queuedOrder.getByRole('button', { name: 'Отклонить заказ' }).click()
    await expect(queuedOrder).toHaveCount(0)
    await expect(guest.getByText('Заказ отклонён')).toBeVisible({ timeout: 12_000 })
    await expect(guest.getByText(reason, { exact: true })).toBeVisible()

    await admin.getByRole('button', { name: 'Архив', exact: true }).click()
    const archive = admin.getByRole('region', { name: 'Суточный архив' })
    await expect(archive.getByText('Выручка', { exact: true })).toBeVisible()
    await expect(archive.getByRole('article', { name: title })).toHaveCount(0)
  } finally {
    await Promise.all([desktop.close(), mobile.close()])
  }
})

test('the cart recalculates a checkpoint fee and keeps its selection at checkout', async ({ page }) => {
  const origin = requiredEnv('TOROTORO_E2E_URL')
  await page.goto(new URL('/', origin).href)
  await page.getByRole('button', { name: `Добавить ${dish} в корзину` }).click()
  const cart = page.getByRole('complementary')
  await cart.getByRole('combobox', { name: 'Получение', exact: true }).selectOption('delivery')
  await cart.getByLabel('Место доставки').fill('Северск, улица Ленина, 10')
  const total = cart.getByText('Итого', { exact: true }).locator('..').locator('dd')
  await expect(total).toHaveText(/^275(?:[,.]00)?\s*₽$/)
  await cart.getByLabel('Место доставки').fill('Сосновский КПП')
  await expect(total).toHaveText(/^325(?:[,.]00)?\s*₽$/)
  const addOne = cart.getByRole('button', { name: 'Увеличить количество · ' + dish })
  for (let count = 1; count < 8; count++) await addOne.click()
  await expect(total).toHaveText(/^1\s?000(?:[,.]00)?\s*₽$/)
  await cart.getByLabel('Когда получить').selectOption('later')
  const tomorrow = tomskCalendar.format(new Date(Date.now() + 86_400_000))
  await cart.getByLabel('Дата получения').fill(tomorrow)
  const timeChoice = cart.getByLabel('Время по Томску')
  await expect(timeChoice.locator('option').nth(1)).toHaveAttribute('value', new RegExp('^' + tomorrow))
  await timeChoice.selectOption({ index: 1 })
  await cart.getByRole('button', { name: 'Оформить заказ' }).click()
  await expect(page.getByLabel('Место доставки')).toHaveValue('Сосновский КПП')
  await expect(page.getByLabel('Дата получения')).toHaveValue(tomorrow)
  await expect(page.getByRole('region', { name: 'Расчёт заказа' })).toContainText(/1\s?000(?:[,.]00)?\s*₽/)
})

test('the shift can agree a checkpoint fee, waive it and inspect the report and audit', async ({ page: admin, browser }) => {
  test.setTimeout(60_000)
  const origin = requiredEnv('TOROTORO_E2E_URL')
  const queue = await openOrderQueue(admin, origin)
  const guest = await browser.newPage()
  try {
    await openCheckout(guest, origin)
    await guest.getByLabel('Получение').selectOption('delivery')
    await guest.getByLabel('Место доставки').fill('КПП №3')
    const receipt = guest.getByRole('region', { name: 'Расчёт заказа' })
    await expect(receipt.getByText('Итого').locator('..')).toContainText(/325\s*₽/)
    await guest.getByRole('button', { name: 'Подтвердить заказ' }).click()
    const heading = guest.getByRole('heading', { name: /^Заказ №\d+$/ })
    await expect(heading).toBeVisible()
    const name = await heading.innerText()
    const card = queue.getByRole('article', { name })
    await card.getByText('Изменить доставку').click()
    await card.getByLabel('Согласованный тариф на КПП, ₽').fill('180')
    await card.getByLabel('Причина изменения').fill('Согласовано при звонке')
    await card.getByLabel('Гость согласился с новой стоимостью').check()
    await card.getByRole('button', { name: 'Сохранить стоимость' }).click()
    await expect(card).toContainText(/Итого 305\s*₽/)
    await card.getByRole('button', { name: 'Сделать доставку бесплатной' }).click()
    await expect(guest.getByText('Доставка для Вас будет бесплатная')).toBeVisible({ timeout: 12_000 })
    await expect(guest.getByText(/Итого: 125\s*₽/)).toBeVisible()
    await card.getByRole('button', { name: 'Подтвердить', exact: true }).click()
    await expect(card.getByText('Изменить доставку')).toHaveCount(0)
    await admin.getByRole('button', { name: 'Отчёт', exact: true }).click()
    const report = admin.getByRole('region', { name: 'Отчёт смены' })
    await report.getByLabel('Номер заказа или телефон').fill(name.replace('Заказ ', ''))
    await expect(report.getByRole('row')).toHaveCount(2)
    await expect(report.getByRole('link', { name: 'Скачать CSV' })).toHaveAttribute('href', /report\.csv\?/)
    await admin.getByRole('button', { name: 'Журнал', exact: true }).click()
    await expect(admin.getByRole('region', { name: 'Журнал изменений' })).toContainText('Согласовано при звонке')
  } finally { await guest.close() }
})

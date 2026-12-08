import { devices, expect, test, type Page } from '@playwright/test'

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
    await guest.getByLabel('Адрес доставки').fill('Тестовая улица, 1')
    await guest.getByLabel('Оплата при получении').selectOption('cash')
    await guest.getByRole('button', { name: 'Рассчитать стоимость' }).click()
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
    await expect(guest.getByLabel('Адрес доставки')).toHaveCount(0)
    await guest.getByLabel('Оплата при получении').selectOption('card')
    await guest.getByRole('button', { name: 'Рассчитать стоимость' }).click()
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

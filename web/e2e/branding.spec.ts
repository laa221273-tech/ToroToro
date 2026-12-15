import { expect, test, type Locator, type Page } from '@playwright/test'

function env(name: string) {
  const value = process.env[name]
  if (!value) throw new Error('Missing ' + name + ' for the isolated branding test')
  return value
}

async function checkImage(image: Locator) {
  await expect(image).toBeVisible()
  await expect.poll(() => image.evaluate(node => (node as HTMLImageElement).naturalWidth)).toBeGreaterThan(0)
}

async function checkWidth(page: Page) {
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(page.viewportSize()!.width)
}

for (const width of [1280, 360]) {
  test('storefront documents, pickup map and basket at ' + width + 'px', async ({ page }) => {
    const origin = env('TOROTORO_E2E_URL')
    await page.setViewportSize({ width, height: 800 })
    await page.route('https://yandex.ru/map-widget/**', route => route.abort())
    await page.goto(origin)
    await expect(page.locator('a[href^="/admin"]')).toHaveCount(0)
    await checkImage(page.locator('img[src="/torotoro-menu.jpeg"]'))
    const basket = page.getByRole('link', { name: /^Корзина/ })
    await expect(basket.locator('svg')).toBeVisible()
    await expect(page.getByRole('heading', { name: 'Корзина' }).locator('svg')).toBeVisible()
    await basket.click()
    await expect(page).toHaveURL(/#cart$/)
    await checkWidth(page)

    await page.goto(origin + '/terms')
    await checkImage(page.locator('article img[src="/torotoro-logo.png"]'))
    await page.goto(origin + '/privacy')
    await expect(page.locator('article')).toContainText('152-ФЗ')
    await checkWidth(page)

    await page.goto(origin + '/delivery')
    const map = page.getByRole('region', { name: 'Самовывоз' })
    await expect(map).toContainText('Северск, Коммунистический проспект, 49Б')
    await expect(map.locator('iframe')).toHaveAttribute('src', /pt=84\.875155,56\.60316/)
    await expect(map.getByRole('link')).toHaveAttribute('href', /^https:\/\/yandex\.ru\/maps\//)
    const heading = (await page.getByRole('heading', { name: 'Доставка' }).boundingBox())!
    const point = (await map.boundingBox())!
    if (width > 800) expect(point.x).toBeGreaterThanOrEqual(heading.x + heading.width)
    else expect(point.y).toBeGreaterThan(heading.y + heading.height)
    await checkWidth(page)
  })
}

test('admin can cancel, resolve a category conflict and delete a dish and category', async ({ page }) => {
  const origin = env('TOROTORO_E2E_URL')
  const category = 'Категория для удаления ' + Date.now()
  const dish = 'Блюдо для удаления ' + Date.now()
  await page.goto(origin + '/admin/sign-in')
  await page.getByLabel('Логин').fill(env('TOROTORO_E2E_ADMIN_USER'))
  await page.getByLabel('Пароль').fill(env('TOROTORO_E2E_ADMIN_PASSWORD'))
  await page.getByRole('button', { name: 'Войти', exact: true }).click()
  const button = (name: string) => page.getByRole('button', { name, exact: true })
  for (const width of [360, 1280]) {
    await page.setViewportSize({ width, height: 850 })
    await checkImage(page.locator('img[src="/torotoro-logo.png"]'))
    const image = page.locator('img[src="/torotoro-menu.jpeg"]')
    await checkImage(image)
    const second = (await image.boundingBox())!
    const seller = (await button('Реквизиты').boundingBox())!
    const dishes = (await button('Блюда').boundingBox())!
    expect(second.y).toBeGreaterThanOrEqual(seller.y + seller.height)
    expect(second.y + second.height <= dishes.y || second.x + second.width <= dishes.x).toBeTruthy()
    await checkWidth(page)
  }
  await button('Категории').click()
  await page.getByLabel('Название категории').fill(category)
  await button('Сохранить категорию').click()
  await expect(page.getByText('Категория сохранена.', { exact: true })).toBeVisible()
  await button('Блюда').click()
  await page.getByLabel('Название блюда').fill(dish)
  await page.getByLabel('Категория', { exact: true }).selectOption({ label: category })
  await page.getByLabel('Цена, ₽', { exact: true }).fill('170')
  await button('Сохранить блюдо').click()
  await expect(page.getByText('Блюдо сохранено.', { exact: true })).toBeVisible()

  async function remove(action: string, name: string, accept: boolean) {
    const dialogPromise = page.waitForEvent('dialog')
    const click = button(action).click()
    const dialog = await dialogPromise
    const message = dialog.message()
    if (accept) await dialog.accept()
    else await dialog.dismiss()
    await click
    expect(message).toContain(name)
  }
  await button('Категории').click()
  const categoryButton = page.getByRole('button').filter({ hasText: category })
  await categoryButton.click()
  await remove('Удалить категорию', category, true)
  await expect(page.getByRole('alert')).toContainText(/блюд/)
  await expect(categoryButton).toBeVisible()

  await button('Блюда').click()
  const dishButton = page.getByRole('button').filter({ hasText: dish })
  await dishButton.click()
  await page.getByRole('checkbox', { name: 'Выбрать блюдо «' + dish + '»' }).check()
  await remove('Удалить блюдо', dish, false)
  await expect(dishButton).toBeVisible()
  await remove('Удалить блюдо', dish, true)
  await expect(dishButton).toHaveCount(0)
  await expect(page.getByText('Выбрано 0', { exact: true })).toBeVisible()
  await button('Категории').click()
  await categoryButton.click()
  await remove('Удалить категорию', category, true)
  await expect(categoryButton).toHaveCount(0)
  await page.reload()
  await expect(button('Категории')).toBeVisible()
  await expect(dishButton).toHaveCount(0)
  await button('Категории').click()
  await expect(categoryButton).toHaveCount(0)
})

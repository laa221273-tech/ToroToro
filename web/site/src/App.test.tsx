import { renderToStaticMarkup } from 'react-dom/server'
import { describe, expect, it } from 'vitest'
import { App } from './App'
import { Cart } from './Cart'
import { DishCard } from './DishCard'
import { StorefrontNotice, StorefrontPage } from './StorefrontContent'
import { pickupAddress, viewForPath, type StorefrontContent } from './storefront'
import { type Dish, type Menu, formatPrice, readCart, reconcileCart, selectDishes, setCartQuantity, writeCart } from './catalog'

const categories: Menu['categories'] = [
  { id: 'maki', name: 'Маки', sortOrder: 1, published: true },
  { id: 'rolls', name: 'Роллы', sortOrder: 0, published: true },
]

function dish(id: string, name: string, priceKopecks: number, overrides: Partial<Dish> = {}): Dish {
  return {
    id,
    categoryId: 'rolls',
    name,
    composition: 'Рис, нори, лосось',
    weightGrams: 250,
    quantity: 8,
    calories: null,
    proteinGrams: null,
    fatGrams: null,
    carbohydrateGrams: null,
    allergens: [],
    tags: [],
    priceKopecks,
    sortOrder: 0,
    published: true,
    available: true,
    photos: [],
    ...overrides,
  }
}

const menu: Menu = {
  categories,
  dishes: [
    dish('avocado', 'Авокадо ролл', 27900),
    dish('cream', 'Сливочный ролл', 16000, { categoryId: 'maki' }),
    dish('philadelphia', 'Филадельфия ролл', 44900),
    dish('california', 'Калифорния ролл', 34900, { available: false }),
    dish('draft', 'Черновик ролл', 100, { published: false }),
    dish('soup', 'Мисо-суп', 13900),
  ],
}

describe('App', () => {
  it('shows the menu artwork and public controls without exposing the team entry link', () => {
    const html = renderToStaticMarkup(<App />)
    expect(html).toMatch(/Меню ТороТоро<\/h1>.*<img[^>]+src="\/torotoro-menu.jpeg"/)
    expect(html).toContain('Поиск по меню')
    expect(html).toContain('Сортировка')
    expect(html).toMatch(/class="cart-link" href="#cart"><svg[^>]*aria-hidden="true"/)
    expect(html).toContain('<span class="visually-hidden">Корзина</span>')
    expect(html).toContain('<h2 id="cart-title">Корзина <svg class="basket-icon"')
    expect(html).toMatch(/data-cart-count="true">0</)
    expect(html).toMatch(/data-cart-total="true">0\s₽</)
    expect(html).toContain('href="#cart"')
    expect(html).toContain('href="/delivery"')
    expect(html).not.toContain('href="/contacts"')
    expect(html).toContain('href="/privacy"')
    expect(html).toContain('href="/terms"')
    expect(html).not.toContain('href="/consent"')
    expect(html).not.toContain('/admin/')
    expect(html).not.toContain('Вход для команды')
    expect(html).not.toContain('<iframe')
  })

  it('uses the supplied logo without an announcement and treats restaurant text as plain text', () => {
    expect(renderToStaticMarkup(<StorefrontNotice />)).toContain('/torotoro-logo.png')
    const announcement = renderToStaticMarkup(<StorefrontNotice message={'Сегодня закрываемся раньше.\n<em>До встречи!</em>'} />)
    expect(announcement).toContain('Сегодня закрываемся раньше.\n&lt;em&gt;До встречи!&lt;/em&gt;')
    expect(announcement).not.toContain('/torotoro-logo.png')
    expect(viewForPath('/contacts/')).toBe('terms')
  })

  it('renders the photo, composition, weight and localized price on a dish card', () => {
    const withPhoto = dish('fish', 'Ролл с лососем', 34950, {
      photos: [{ id: 'photo', url: '/media/fish.jpg', thumbnailUrl: '/media/fish-thumb.jpg', sortOrder: 0 }],
    })
    const html = renderToStaticMarkup(
      <DishCard dish={withPhoto} category="Роллы" quantity={0} onAdd={() => {}} />,
    )
    expect(html).toContain('Ролл с лососем')
    expect(html).toContain('/media/fish-thumb.jpg')
    expect(html).toContain('Рис, нори, лосось')
    expect(html).toContain('250 г')
    expect(html).toMatch(/349,50\s₽/)
    expect(html).not.toContain('<del')
  })

  it('shows the crossed previous action beside the effective-price action', () => {
    const discounted = dish('fish', 'Ролл с лососем', 29950, { originalPriceKopecks: 34950 })
    const html = renderToStaticMarkup(<DishCard dish={discounted} category="Роллы" quantity={2} onAdd={() => {}} />)
    expect(html).toMatch(/<button[^>]*disabled[^>]*><del[^>]*><strong>349,50\s₽<\/strong><span>В корзину<\/span><\/del>/)
    expect(html).toMatch(/<button[^>]*add-button-discount[^>]*>[^<]*<span[^>]*><strong>299,50\s₽<\/strong><span>Добавить · 2/)
  })
})

describe('Storefront documents and delivery', () => {
  const content: StorefrontContent = {
    message: '', delivery: '', privacy: '', terms: '', banners: [],
    sellerProfile: {
      legalName: 'ИП Тестовый', ogrnip: '123456789012345', registeredAddress: 'Северск',
      registeringAuthority: 'ИФНС', appealEmail: 'contact@example.org',
    },
  }

  it.each(['', '  \n '])('only uses defaults for empty documents (%j)', (blank) => {
    const empty = { ...content, terms: blank, privacy: blank }
    const privacy = renderToStaticMarkup(<StorefrontPage page="privacy" content={empty} />)
    expect(privacy).toContain('Оператор персональных данных')
    expect(privacy).toContain('mailto:contact@example.org')
    for (const fragment of ['Номер телефона', 'адрес', '152-ФЗ', 'Кто имеет доступ', '30 дней',
      'Что хранится в браузере', 'Яндекс Карты', 'Ваши права и обращения', 'Роскомнадзор']) {
      expect(privacy).toContain(fragment)
    }
    const terms = renderToStaticMarkup(<StorefrontPage page="terms" content={empty} />)
    expect(terms).toContain('Реквизиты продавца')
    expect(terms).toContain('ИП Тестовый')
    expect(terms).toContain('<img class="terms-logo" src="/torotoro-logo.png"')
    expect(terms).not.toContain('privacy-policy')
  })

  it.each(['terms', 'privacy'] as const)('prioritizes published %s and keeps errors distinct from empty documents', (page) => {
    const custom = { ...content, [page]: 'Наш текст <b>документа</b>' }
    const published = renderToStaticMarkup(<StorefrontPage page={page} content={custom} />)
    expect(published).toContain('Наш текст &lt;b&gt;документа&lt;/b&gt;')
    expect(published).toContain('ИП Тестовый')
    const error = renderToStaticMarkup(<StorefrontPage page={page} content={null} />)
    const loading = renderToStaticMarkup(<StorefrontPage page={page} />)
    expect(error).toContain('Сведения временно недоступны.')
    expect(loading).toContain('Загружаем сведения…')
    for (const html of [published, error, loading]) {
      expect(html).not.toContain('privacy-policy')
      expect(html).not.toContain('torotoro-logo.png')
      expect(html).not.toContain('<iframe')
    }
  })

  it('keeps the pickup address and an independent map link even without delivery information', () => {
    for (const data of [{ ...content, delivery: 'Сегодня доставляем до 20 часов.' }, content, null]) {
      const html = renderToStaticMarkup(<StorefrontPage page="delivery" content={data} />)
      if (data?.delivery) expect(html).toContain(data.delivery)
      expect(html).toContain(`<address>${pickupAddress}</address>`)
      const query = 'll=84.875155,56.60316&amp;z=17&amp;pt=84.875155,56.60316,pm2rdm'
      expect(html).toContain(`src="https://yandex.ru/map-widget/v1/?${query}"`)
      expect(html).toMatch(/<iframe[^>]+title="Самовывоз[^>]+referrerPolicy="no-referrer"/i)
      expect(html).toContain(`</iframe><a href="https://yandex.ru/maps/?${query}" target="_blank" rel="noopener noreferrer"`)
      expect(html).not.toContain('ИП Тестовый')
    }
  })
})

describe('Menu selection', () => {
  it.each([
    ['priceAscending', ['cream', 'avocado', 'philadelphia']],
    ['priceDescending', ['philadelphia', 'avocado', 'cream']],
    ['nameAscending', ['avocado', 'cream', 'philadelphia']],
    ['nameDescending', ['philadelphia', 'cream', 'avocado']],
  ] as const)('finds published available names by part of a word in %s order', (sort, expected) => {
    expect(selectDishes(menu, '  ОЛЛ ', '', sort).map(({ id }) => id)).toEqual(expected)
  })

  it('filters by category and sorts by its placement on the menu by default', () => {
    expect(selectDishes(menu, '', 'maki', 'menu').map(({ id }) => id)).toEqual(['cream'])
    expect(selectDishes(menu, '', '', 'menu').map(({ id }) => id).at(-1)).toBe('cream')
  })
})

describe('Local cart', () => {
  it('reads the same quantities on reload and removes zero-quantity positions', () => {
    const data = new Map<string, string>()
    const storage = {
      getItem: (key: string) => data.get(key) ?? null,
      setItem: (key: string, value: string) => { data.set(key, value) },
    }

    const initialCart = setCartQuantity(readCart(storage), 'avocado', 3)
    writeCart(storage, initialCart)
    const restoredCart = readCart(storage)
    expect(restoredCart).toEqual([{ dishId: 'avocado', quantity: 3 }])
    expect(setCartQuantity(restoredCart, 'avocado', 0)).toEqual([])
  })

  it('ignores malformed storage while retaining valid quantities', () => {
    expect(readCart({ getItem: () => '{' })).toEqual([])
    expect(readCart({ getItem: () => '[null,{"dishId":"avocado","quantity":2},{"dishId":"soup","quantity":0}]' }))
      .toEqual([{ dishId: 'avocado', quantity: 2 }])
  })

  it('marks unavailable and unpublished dishes and applies the latest price without losing quantities', () => {
    const cart = [
      { dishId: 'avocado', quantity: 3 },
      { dishId: 'california', quantity: 2 },
      { dishId: 'draft', quantity: 1 },
    ]
    const menuWithNewPrice = {
      ...menu,
      dishes: menu.dishes.map((item) => item.id === 'avocado' ? { ...item, priceKopecks: 29950 } : item),
    }

    expect(reconcileCart(cart, null).map(({ available }) => available)).toEqual([null, null, null])
    expect(reconcileCart(cart, menuWithNewPrice)).toMatchObject([
      { dishId: 'avocado', quantity: 3, available: true, amount: 89850n },
      { dishId: 'california', quantity: 2, available: false, amount: 0n },
      { dishId: 'draft', quantity: 1, available: false, amount: 0n },
    ])

    const html = renderToStaticMarkup(
      <Cart menu={menuWithNewPrice} cart={cart} onQuantityChange={() => {}} onRemove={() => {}} />,
    )
    expect(html).toContain('Некоторые блюда недоступны')
    expect(html).toContain('Блюдо снято с продажи')
    expect(html).toMatch(/disabled="" aria-label="Увеличить количество · Калифорния ролл"/)
    expect(html).toMatch(/898,50\s₽/)
  })

  it('keeps exact kopecks when a permitted unit price creates a total above the safe number limit', () => {
    const expensive = dish('large', 'Большой заказ', Number.MAX_SAFE_INTEGER)
    const [item] = reconcileCart(
      [{ dishId: 'large', quantity: 3 }],
      { categories, dishes: [expensive] },
    )
    expect(formatPrice(expensive.priceKopecks).replace(/\s/g, '')).toBe('90071992547409,91₽')
    expect(formatPrice(item.amount).replace(/\s/g, '')).toBe('270215977642229,73₽')
  })
})

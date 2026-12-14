import { renderToStaticMarkup } from 'react-dom/server'
import { describe, expect, it } from 'vitest'
import { App } from './App'
import { Cart } from './Cart'
import { DishCard } from './DishCard'
import { StorefrontNotice, StorefrontPage } from './StorefrontContent'
import { viewForPath } from './storefront'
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
  it('renders accessible storefront controls and preserves the admin entry link', () => {
    const html = renderToStaticMarkup(<App />)
    expect(html).toContain('Меню ТороТоро')
    expect(html).toContain('Поиск по меню')
    expect(html).toContain('Сортировка')
    expect(html).toMatch(/data-cart-count="true">0</)
    expect(html).toMatch(/data-cart-total="true">0\s₽</)
    expect(html).toContain('href="#cart"')
    expect(html).toContain('href="/delivery"')
    expect(html).not.toContain('href="/contacts"')
    expect(html).toContain('href="/privacy"')
    expect(html).toContain('href="/terms"')
    expect(html).not.toContain('href="/consent"')
    expect(html).toContain('/admin/')
  })

  it('uses the supplied logo without an announcement and treats restaurant text as plain text', () => {
    expect(renderToStaticMarkup(<StorefrontNotice />)).toContain('/torotoro-logo.png')
    const announcement = renderToStaticMarkup(<StorefrontNotice message={'Сегодня закрываемся раньше.\n<em>До встречи!</em>'} />)
    expect(announcement).toContain('Сегодня закрываемся раньше.\n&lt;em&gt;До встречи!&lt;/em&gt;')
    expect(announcement).not.toContain('/torotoro-logo.png')
    expect(renderToStaticMarkup(<StorefrontPage page="privacy" content={{
      message: '', delivery: '', privacy: '', terms: '', banners: [],
    }} />)).toContain('Документ пока не опубликован.')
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

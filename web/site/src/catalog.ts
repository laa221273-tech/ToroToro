export type Category = {
  id: string
  name: string
  sortOrder: number
  published: boolean
}

export type DishPhoto = {
  id: string
  url: string
  thumbnailUrl: string
  sortOrder: number
}

export type Dish = {
  id: string
  categoryId: string
  name: string
  composition: string
  weightGrams: number | null
  quantity: number | null
  calories: number | null
  proteinGrams: number | null
  fatGrams: number | null
  carbohydrateGrams: number | null
  allergens: string[]
  tags: string[]
  priceKopecks: number
  originalPriceKopecks?: number
  sortOrder: number
  published: boolean
  available: boolean
  photos: DishPhoto[]
}

export type Menu = { categories: Category[]; dishes: Dish[] }

export const menuSorts = {
  menu: 'По меню',
  priceAscending: 'Сначала дешевле',
  priceDescending: 'Сначала дороже',
  nameAscending: 'По названию от А до Я',
  nameDescending: 'По названию от Я до А',
}

export type MenuSort = keyof typeof menuSorts

export type CartItem = { dishId: string; quantity: number }

const nameOrder = new Intl.Collator('ru-RU', { sensitivity: 'base', numeric: true })
const wholeRubles = new Intl.NumberFormat('ru-RU', {
  style: 'currency',
  currency: 'RUB',
  minimumFractionDigits: 0,
})
const rublesWithKopecks = new Intl.NumberFormat('ru-RU', {
  style: 'currency',
  currency: 'RUB',
  minimumFractionDigits: 2,
})
const cartStorageKey = 'torotoro.cart.v1'

export function formatPrice(kopecks: number | bigint) {
  const price = BigInt(kopecks)
  const rubles = price / 100n
  const fraction = price % 100n
  if (fraction === 0n) return wholeRubles.format(rubles)

  return rublesWithKopecks.formatToParts(rubles)
    .map((part) => part.type === 'fraction' ? String(fraction).padStart(2, '0') : part.value)
    .join('')
}

export function publishedCategories(menu: Menu) {
  return menu.categories
    .filter((category) => category.published)
    .sort((a, b) => a.sortOrder - b.sortOrder || nameOrder.compare(a.name, b.name))
}

export function selectDishes(menu: Menu, search: string, categoryId: string, sort: MenuSort) {
  const categories = new Map(publishedCategories(menu).map((category, index) => [category.id, index]))
  const query = search.trim().normalize().toLocaleLowerCase('ru-RU')
  const dishes = menu.dishes.filter(
    (dish) => dish.published && dish.available && categories.has(dish.categoryId) &&
      (categoryId === '' || dish.categoryId === categoryId) &&
      dish.name.normalize().toLocaleLowerCase('ru-RU').includes(query),
  )

  const byName = (a: Dish, b: Dish) => nameOrder.compare(a.name, b.name) || a.id.localeCompare(b.id)

  switch (sort) {
    case 'priceAscending':
      return dishes.sort((a, b) => a.priceKopecks - b.priceKopecks || byName(a, b))
    case 'priceDescending':
      return dishes.sort((a, b) => b.priceKopecks - a.priceKopecks || byName(a, b))
    case 'nameAscending':
      return dishes.sort(byName)
    case 'nameDescending':
      return dishes.sort((a, b) => byName(b, a))
    default:
      return dishes.sort((a, b) =>
        (categories.get(a.categoryId) ?? 0) - (categories.get(b.categoryId) ?? 0) ||
        a.sortOrder - b.sortOrder || byName(a, b),
      )
  }
}

export function readCart(storage: Pick<Storage, 'getItem'> | undefined) {
  try {
    const stored: unknown = JSON.parse(storage?.getItem(cartStorageKey) ?? '[]')
    if (!Array.isArray(stored)) return []

    const quantities = new Map<string, number>()
    for (const entry of stored) {
      if (typeof entry?.dishId === 'string' && entry.dishId !== '' &&
          Number.isSafeInteger(entry.quantity) && entry.quantity > 0) {
        quantities.set(entry.dishId, entry.quantity)
      }
    }
    return Array.from(quantities, ([dishId, quantity]) => ({ dishId, quantity }))
  } catch {
    return []
  }
}

export function writeCart(storage: Pick<Storage, 'setItem'> | undefined, cart: CartItem[]) {
  try {
    storage?.setItem(cartStorageKey, JSON.stringify(cart))
  } catch {
    // Keep the cart usable in this tab when browser storage is unavailable.
  }
}

export function setCartQuantity(cart: CartItem[], dishId: string, quantity: number) {
  const index = cart.findIndex((item) => item.dishId === dishId)
  if (quantity <= 0) return cart.filter((item) => item.dishId !== dishId)
  if (!Number.isSafeInteger(quantity)) return cart
  if (index === -1) return [...cart, { dishId, quantity }]
  return cart.map((item, current) => current === index ? { dishId, quantity } : item)
}

export function reconcileCart(cart: CartItem[], menu: Menu | null) {
  const categories = new Set(menu ? publishedCategories(menu).map((category) => category.id) : [])
  const currentDishes = new Map(menu?.dishes
    .filter((dish) => dish.published && categories.has(dish.categoryId))
    .map((dish) => [dish.id, dish]))

  return cart.map((item) => {
    const dish = currentDishes.get(item.dishId)
    return {
      ...item,
      dish,
      available: menu === null ? null : dish?.available === true,
      amount: dish?.available ? BigInt(dish.priceKopecks) * BigInt(item.quantity) : 0n,
    }
  })
}

import { useEffect, useState } from 'react'
import { Cart } from './Cart'
import { Checkout } from './Checkout'
import { DishCard } from './DishCard'
import { OrderStatusView } from './OrderStatus'
import {
  type CartItem,
  type MenuSort,
  menuSorts,
  publishedCategories,
  readCart,
  selectDishes,
  setCartQuantity,
  writeCart,
} from './catalog'
import { type SavedOrder, readOrderAttempt, readSavedOrder } from './orders'
import { useMenu } from './useMenu'
import { useOrderPlanning } from './useOrderPlanning'

function localStorageForCart() {
  try {
    return typeof window === 'undefined' ? undefined : window.localStorage
  } catch {
    return undefined
  }
}

export function App() {
  const { menu, state, refreshMenu } = useMenu()
  const [search, setSearch] = useState('')
  const [category, selectCategory] = useState('')
  const [sort, setSort] = useState<MenuSort>('menu')
  const [cart, setCart] = useState(() => readCart(localStorageForCart()))
  const [view, setView] = useState<'menu' | 'checkout' | 'order'>(() => readOrderAttempt() ? 'checkout' : 'menu')
  const [savedOrder, setSavedOrder] = useState(readSavedOrder)
  const plan = useOrderPlanning(cart, menu, view !== 'order')

  useEffect(() => {
    writeCart(localStorageForCart(), cart)
  }, [cart])

  function changeQuantity(dishId: string, delta: number) {
    setCart((items) => {
      const current = items.find((item) => item.dishId === dishId)?.quantity ?? 0
      return setCartQuantity(items, dishId, current + delta)
    })
  }

  function removeDish(dishId: string) {
    setCart((items) => setCartQuantity(items, dishId, 0))
  }

  function returnToCart() {
    setView('menu')
    void refreshMenu()
    requestAnimationFrame(() => document.getElementById('cart')?.focus())
  }

  function showOrder(saved: SavedOrder, boughtItems: CartItem[]) {
    const purchased = new Map(boughtItems.map(({ dishId, quantity }) => [dishId, quantity]))
    setCart((items) => items.map((item) => ({
      ...item,
      quantity: item.quantity - (purchased.get(item.dishId) ?? 0),
    })).filter(({ quantity }) => quantity > 0))
    setSavedOrder(saved)
    setView('order')
  }

  const cartCount = cart.reduce((total, item) => total + BigInt(item.quantity), 0n)
  const categories = menu ? publishedCategories(menu) : []
  const activeCategory = categories.some((item) => item.id === category) ? category : ''
  const dishes = menu ? selectDishes(menu, search, activeCategory, sort) : []
  const categoryNames = new Map(categories.map(({ id, name }) => [id, name]))
  const cartQuantities = new Map(cart.map(({ dishId, quantity }) => [dishId, quantity]))

  return (
    <div className="page-shell">
      <header className="topbar">
        <div className="topbar-content">
          <a className="brand" href="/" aria-label="ТороТоро — главная">
            Торо<span>Торо</span>
          </a>
          {view === 'menu' && (
            <div className="storefront-actions">
              {savedOrder && (
                <button className="secondary-button" type="button" onClick={() => setView('order')}>
                  Заказ №{savedOrder.order.number}
                </button>
              )}
              <a className="cart-link" href="#cart" onClick={refreshMenu}>
                Корзина <span aria-live="polite">{cartCount.toString()}</span>
              </a>
            </div>
          )}
        </div>
      </header>

      <main className="page-content">
        {view === 'checkout' && (
          <Checkout plan={plan} menu={menu} onBack={returnToCart} onCompleted={showOrder} />
        )}
        {view === 'order' && savedOrder && (
          <OrderStatusView saved={savedOrder} onBack={() => setView('menu')} />
        )}
        {view === 'menu' && <>
        <section className="page-heading" aria-labelledby="page-title">
          <h1 id="page-title">Меню ТороТоро</h1>
          <p>Северск · Коммунистический проспект, 49Б</p>
        </section>

        <div className="storefront">
          <section aria-label="Каталог блюд" className="catalog">
            <div className="catalog-controls">
              <div className="catalog-field">
                <label htmlFor="menu-search">Поиск по меню</label>
                <input
                  id="menu-search"
                  type="search"
                  placeholder="Название блюда"
                  value={search}
                  onChange={(event) => setSearch(event.currentTarget.value)}
                />
              </div>
              <div className="catalog-field">
                <label htmlFor="menu-sort">Сортировка</label>
                <select
                  id="menu-sort"
                  value={sort}
                  onChange={(event) => setSort(event.currentTarget.value as MenuSort)}
                >
                  {Object.entries(menuSorts).map(([value, name]) => (
                    <option key={value} value={value}>{name}</option>
                  ))}
                </select>
              </div>
            </div>

            {categories.length > 0 && (
              <nav className="categories" aria-label="Категории меню">
                <button type="button" aria-pressed={activeCategory === ''} onClick={() => selectCategory('')}>
                  Все блюда
                </button>
                {categories.map((item) => (
                  <button
                    type="button"
                    key={item.id}
                    aria-pressed={activeCategory === item.id}
                    onClick={() => selectCategory(item.id)}
                  >
                    {item.name}
                  </button>
                ))}
              </nav>
            )}

            {state === 'loading' && menu === null && <p role="status">Загружаем меню…</p>}
            {state === 'error' && (
              <div className="menu-feedback">
                <p role="status">
                  {menu ? 'Не удалось обновить цены и наличие.' : 'Не удалось загрузить меню.'}
                </p>
                <button type="button" className="secondary-button" onClick={refreshMenu}>Повторить</button>
              </div>
            )}
            {menu !== null && dishes.length === 0 && (
              <p className="menu-feedback" role="status">
                {search.trim() || activeCategory ? 'По этому запросу нет доступных блюд.' : 'Сейчас нет доступных блюд.'}
              </p>
            )}

            <div className="dish-grid">
              {dishes.map((dish) => (
                <DishCard
                  key={dish.id}
                  dish={dish}
                  category={categoryNames.get(dish.categoryId) ?? ''}
                  quantity={cartQuantities.get(dish.id) ?? 0}
                  onAdd={() => changeQuantity(dish.id, 1)}
                />
              ))}
            </div>
          </section>

          <Cart
            plan={plan}
            menu={menu}
            cart={cart}
            onQuantityChange={changeQuantity}
            onRemove={removeDish}
            onCheckout={() => setView('checkout')}
          />
        </div>
        </>}
      </main>

      <footer>
        <span>© ТороТоро</span>
        <a href="/admin/">Вход для команды</a>
      </footer>
    </div>
  )
}

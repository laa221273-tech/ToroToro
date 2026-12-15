import { useEffect, useState } from 'react'
import { BasketIcon, Cart } from './Cart'
import { Checkout } from './Checkout'
import { DishCard } from './DishCard'
import { OrderStatusView } from './OrderStatus'
import { StorefrontBanners, StorefrontNotice, StorefrontPage } from './StorefrontContent'
import { pages, pathForView, pickupAddress, useStorefrontContent, viewForPath, type View } from './storefront'
import {
  type CartItem,
  type MenuSort,
  formatPrice,
  menuSorts,
  publishedCategories,
  readCart,
  reconcileCart,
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

function initialView(): View {
  if (typeof window === 'undefined') return 'menu'
  const view = viewForPath(window.location.pathname)
  return view === 'menu' && readOrderAttempt() ? 'checkout' : view
}

export function App() {
  const [view, setView] = useState(initialView)
  const isShopping = view === 'menu' || view === 'checkout'
  const isPublic = view !== 'checkout' && view !== 'order'
  const [cart, setCart] = useState(() => readCart(localStorageForCart()))
  const { menu, state, refreshMenu } = useMenu(isShopping || (isPublic && cart.length > 0))
  const content = useStorefrontContent(isPublic)
  const [search, setSearch] = useState('')
  const [category, selectCategory] = useState('')
  const [sort, setSort] = useState<MenuSort>('menu')
  const [savedOrder, setSavedOrder] = useState(readSavedOrder)
  const plan = useOrderPlanning(cart, menu, isShopping)

  useEffect(() => {
    writeCart(localStorageForCart(), cart)
  }, [cart])

  useEffect(() => {
    if (viewForPath(window.location.pathname) === 'menu' && readOrderAttempt()) {
      window.history.replaceState(null, '', '/checkout')
    }
    const showHistoryPage = () => setView(viewForPath(window.location.pathname))
    window.addEventListener('popstate', showHistoryPage)
    return () => window.removeEventListener('popstate', showHistoryPage)
  }, [])

  useEffect(() => {
    const title = view === 'checkout' ? 'Оформление заказа' : view === 'order' ? 'Ваш заказ' : pages[view].title
    document.title = `ТороТоро — ${title}`
  }, [view])

  function navigate(next: View, replace = false) {
    const path = pathForView(next)
    if (window.location.pathname !== path) {
      if (replace) window.history.replaceState(null, '', path)
      else window.history.pushState(null, '', path)
    }
    setView(next)
    window.scrollTo(0, 0)
  }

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
    navigate('menu')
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
    navigate('order', true)
  }

  const cartCount = cart.reduce((total, item) => total + BigInt(item.quantity), 0n)
  const cartSubtotal = menu || cart.length === 0
    ? reconcileCart(cart, menu).reduce((total, item) => total + item.amount, 0n) : null
  const categories = menu ? publishedCategories(menu) : []
  const activeCategory = categories.some((item) => item.id === category) ? category : ''
  const dishes = menu ? selectDishes(menu, search, activeCategory, sort) : []
  const categoryNames = new Map(categories.map(({ id, name }) => [id, name]))
  const cartQuantities = new Map(cart.map(({ dishId, quantity }) => [dishId, quantity]))

  return (
    <div className="page-shell">
      <a className="skip-link" href="#main-content">Перейти к содержанию</a>
      <header className="topbar">
        <div className="topbar-content">
          <a className="brand" href="/" aria-label="ТороТоро — главная">
            Торо<span>Торо</span>
          </a>
          <nav className="public-nav" aria-label="Разделы сайта">
            {(['menu', 'delivery'] as const).map((page) => (
              <a href={pages[page].path} key={page} aria-current={view === page ? 'page' : undefined}>{pages[page].title}</a>
            ))}
          </nav>
          {isPublic && (
            <div className="storefront-actions">
              {savedOrder && view === 'menu' && (
                <button className="secondary-button saved-order-link" type="button" onClick={() => navigate('order')}>
                  Заказ №{savedOrder.order.number}
                </button>
              )}
              <a className="cart-link" href={view === 'menu' ? '#cart' : '/#cart'}
                onClick={view === 'menu' ? refreshMenu : undefined}>
                <BasketIcon />
                <span className="visually-hidden">Корзина</span>
                <span className="cart-link-summary" aria-live="polite">
                  <span className="cart-link-count" data-cart-count>{cartCount.toString()}</span>{' '}
                  <span className="cart-link-total" data-cart-total>{cartSubtotal === null ? '—' : formatPrice(cartSubtotal)}</span>
                </span>
              </a>
            </div>
          )}
        </div>
      </header>

      <main className="page-content" id="main-content" tabIndex={-1}>
        {view === 'checkout' && (
          <Checkout plan={plan} menu={menu} onBack={returnToCart} onCompleted={showOrder} />
        )}
        {view === 'order' && (
          savedOrder ? <OrderStatusView saved={savedOrder} onBack={() => navigate('menu')} /> :
            <section className="order-panel"><h1>Ваш заказ</h1><p>На этом устройстве нет сохранённого заказа.</p>
              <a href="/">Вернуться в меню</a></section>
        )}
        {isPublic && view !== 'menu' && <StorefrontPage page={view} content={content} />}
        {view === 'menu' && <>
        <section className="page-heading" aria-labelledby="page-title">
          <div>
            <h1 id="page-title">Меню ТороТоро</h1>
            <p>{pickupAddress}</p>
          </div>
          <img className="menu-logo" src="/torotoro-menu.jpeg" alt="" width="864" height="1152" />
        </section>

        <StorefrontNotice message={content?.message} />
        <StorefrontBanners partners={content?.banners} />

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
            onCheckout={() => navigate('checkout')}
          />
        </div>
        </>}
      </main>

      <footer>
        <span>© ТороТоро</span>
        <nav className="legal-nav" aria-label="Правовые документы">
          {(['privacy', 'terms'] as const).map((page) => (
            <a href={pages[page].path} key={page} aria-current={view === page ? 'page' : undefined}>{pages[page].title}</a>
          ))}
        </nav>
      </footer>
    </div>
  )
}

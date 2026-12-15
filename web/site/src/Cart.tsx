import { type CartItem, type Menu, formatPrice, reconcileCart } from './catalog'
import { FulfillmentFields, OrderTotals } from './FulfillmentFields'
import type { OrderPlanning } from './useOrderPlanning'

export function BasketIcon() {
  return <svg className="basket-icon" width="26" height="26" viewBox="0 0 24 24" fill="none"
    stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
    <path d="m6 10 4-7m8 7-4-7M2 10h20l-2.6 9.5A2 2 0 0 1 17.5 21h-11a2 2 0 0 1-1.9-1.5L2 10Z" />
    <path d="m8 14 .5 3.5M12 14v3.5m4-3.5-.5 3.5" />
  </svg>
}

export function Cart({ menu, cart, plan, onQuantityChange, onRemove, onCheckout }: {
  plan?: OrderPlanning
  menu: Menu | null
  cart: CartItem[]
  onQuantityChange: (dishId: string, delta: number) => void
  onRemove: (dishId: string) => void
  onCheckout?: () => void
}) {
  const items = reconcileCart(cart, menu)
  const hasUnavailable = items.some((item) => item.available === false)
  const subtotal = items.reduce((total, line) => total + line.amount, 0n)
  const acceptingOrders = !plan || plan.schedule?.acceptingNow || plan.schedule?.preordersEnabled

  return (
    <aside className="cart" id="cart" aria-labelledby="cart-title" tabIndex={-1}>
      <h2 id="cart-title">Корзина <BasketIcon /></h2>
      {items.length === 0 && <p className="cart-note">Пока пусто.</p>}
      {hasUnavailable && (
        <p className="cart-warning" role="status">Некоторые блюда недоступны. Удалите их из корзины.</p>
      )}
      {items.length > 0 && (
        <ul className="cart-items">
          {items.map((item) => {
            const name = item.dish?.name ?? (item.available === null ? 'Сохранённое блюдо' : 'Блюдо снято с продажи')
            return (
              <li className="cart-item" key={item.dishId}>
                <div className="cart-item-heading">
                  <strong>{name}</strong>
                  {item.available && <span>{formatPrice(item.amount)}</span>}
                </div>
                {item.available === null && <p className="cart-note">Наличие пока неизвестно</p>}
                {item.available === false && item.dish && <p className="cart-note">Снято с продажи</p>}
                <div className="cart-item-actions">
                  <div className="quantity" role="group" aria-label={`Количество · ${name}`}>
                    <button
                      type="button"
                      onClick={() => onQuantityChange(item.dishId, -1)}
                      aria-label={`Уменьшить количество · ${name}`}
                    >−</button>
                    <span>{item.quantity}</span>
                    <button
                      type="button"
                      onClick={() => onQuantityChange(item.dishId, 1)}
                      disabled={item.available !== true}
                      aria-label={`Увеличить количество · ${name}`}
                    >+</button>
                  </div>
                  <button type="button" className="remove-button" onClick={() => onRemove(item.dishId)} aria-label={`Удалить · ${name}`}>
                    Удалить
                  </button>
                </div>
              </li>
            )
          })}
        </ul>
      )}
      {items.length > 0 && menu !== null && (hasUnavailable || !plan) && (
        <div className="cart-total">
          <span>{hasUnavailable ? 'Доступные позиции' : 'Итого'}</span>
          <strong>{formatPrice(subtotal)}</strong>
        </div>
      )}
      {items.length > 0 && plan && !hasUnavailable && <div className="order-form">
        <FulfillmentFields plan={plan} />
        {plan.quote && <OrderTotals quote={plan.quote} />}
      </div>}
      {onCheckout && items.length > 0 && (
        <button type="button" className="order-submit" onClick={onCheckout}
          disabled={menu === null || hasUnavailable || !acceptingOrders}>
          Оформить заказ
        </button>
      )}
    </aside>
  )
}

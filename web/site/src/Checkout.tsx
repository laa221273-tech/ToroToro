import { type FormEvent, useEffect, useRef, useState } from 'react'
import { type CartItem, type Menu, formatPrice } from './catalog'
import {
  type OrderAttempt,
  type PaymentMethod,
  type SavedOrder,
  OrderRequestError,
  makeOrderAttempt,
  readOrderAttempt,
  submitOrder,
  writeOrderAttempt,
  writeSavedOrder,
} from './orders'
import { FulfillmentFields, OrderTotals } from './FulfillmentFields'
import type { OrderPlanning } from './useOrderPlanning'
import { pages } from './storefront'

type Props = {
  plan: OrderPlanning
  menu: Menu | null
  onBack: () => void
  onCompleted: (saved: SavedOrder, boughtItems: CartItem[]) => void
}

export function Checkout({ plan, menu, onBack, onCompleted }: Props) {
  const [attempt, setAttempt] = useState(readOrderAttempt)
  const [paymentMethod, setPaymentMethod] = useState<PaymentMethod>(attempt?.input.paymentMethod ?? 'card')
  const [phone, setPhone] = useState(attempt?.input.phone ?? '')
  const { quote } = plan
  const [busy, setBusy] = useState(false)
  const [problem, setProblem] = useState<{ message: string; field?: string } | null>(null)
  const active = useRef<AbortController | null>(null)
  const heading = useRef<HTMLHeadingElement>(null)

  useEffect(() => {
    heading.current?.focus()
    return () => active.current?.abort()
  }, [])

  async function sendAttempt(current: OrderAttempt) {
    if (active.current) return
    const controller = new AbortController()
    active.current = controller
    setBusy(true)
    setProblem(null)
    writeOrderAttempt(current)
    setAttempt(current)

    try {
      const order = await submitOrder(current, controller.signal)
      if (controller.signal.aborted) return
      const saved = { token: current.token, order }
      writeSavedOrder(saved)
      writeOrderAttempt(null)
      onCompleted(saved, current.input.items)
    } catch (error) {
      if (controller.signal.aborted) return
      if (error instanceof OrderRequestError && [400, 409, 413, 415, 422].includes(error.status)) {
        writeOrderAttempt(null)
        setAttempt(null)
        setProblem(error)
        if (error.status === 409 || ['address', 'scheduledFor'].includes(error.field ?? '')) plan.refresh()
      } else {
        const message = error instanceof OrderRequestError
          ? error.message
          : 'Связь прервалась при отправке заказа.'
        setProblem({ message: `${message} Повторите отправку, чтобы получить результат этой попытки.` })
      }
    } finally {
      active.current = null
      if (!controller.signal.aborted) setBusy(false)
    }
  }

  function confirm(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (active.current || !quote || quote.unavailableDishIds.length > 0) return
    const input = {
      ...plan.selection,
      quoteVersion: quote.version,
      paymentMethod,
      phone: phone.trim(),
    }
    void sendAttempt(makeOrderAttempt(input))
  }

  if (attempt) {
    return (
      <section className="order-panel" aria-labelledby="checkout-title">
        <h1 id="checkout-title" ref={heading} tabIndex={-1}>Отправка заказа</h1>
        {busy
          ? <p role="status">Отправляем заказ…</p>
          : <p>Проверим, получил ли ресторан заказ, и покажем его номер.</p>}
        {problem && <p className="cart-warning" role="alert">{problem.message}</p>}
        {!busy && (
          <button className="order-submit" type="button" onClick={() => void sendAttempt(attempt)}>
            Повторить отправку
          </button>
        )}
      </section>
    )
  }

  const unavailable = quote?.unavailableDishIds ?? []
  const phoneError = problem?.field === 'phone' ? problem.message : undefined

  return (
    <section className="order-panel" aria-labelledby="checkout-title">
      <button className="secondary-button" type="button" onClick={onBack} disabled={busy}>Вернуться в корзину</button>
      <h1 id="checkout-title" ref={heading} tabIndex={-1}>Оформление заказа</h1>
      <form className="order-form" onSubmit={confirm}>
        <fieldset disabled={busy}>
          <FulfillmentFields plan={plan} />
          <div className="catalog-field">
            <label htmlFor="order-phone">Телефон</label>
            <input id="order-phone" type="tel" autoComplete="tel" placeholder="+7 900 000-00-00"
              value={phone} required aria-invalid={phoneError ? true : undefined}
              aria-describedby={phoneError ? 'order-phone-error' : undefined}
              onInvalid={() => setProblem({ field: 'phone', message: 'Укажите номер телефона.' })}
              onChange={(event) => {
                setPhone(event.currentTarget.value)
                if (phoneError) setProblem(null)
              }} />
            {phoneError && <p className="field-problem" id="order-phone-error" role="alert">{phoneError}</p>}
          </div>
          <div className="catalog-field">
            <label htmlFor="order-payment">Оплата при получении</label>
            <select id="order-payment" value={paymentMethod}
              onChange={(event) => setPaymentMethod(event.currentTarget.value as PaymentMethod)}>
              <option value="card">Картой</option>
              <option value="cash">Наличными</option>
            </select>
          </div>
          <nav className="legal-nav" aria-label="Документы заказа">
            <a href={pages.privacy.path} target="_blank" rel="noopener">Политика конфиденциальности</a>
            <a href={pages.terms.path} target="_blank" rel="noopener">Условия заказа</a>
          </nav>
        </fieldset>

        {problem && !phoneError && <p className="cart-warning" role="alert">{problem.message}</p>}
        {quote && (
          <section aria-label="Расчёт заказа" className="order-quote">
            <h2>Проверьте заказ</h2>
            <ul className="order-lines">
              {quote.items.map((item) => (
                <li key={item.dishId}>
                  <span>{item.name} × {item.quantity}</span>
                  <span>{formatPrice(item.lineTotalKopecks)}</span>
                </li>
              ))}
            </ul>
            {unavailable.length > 0 && (
              <div className="cart-warning" role="status">
                <p>Удалите недоступные блюда из корзины и рассчитайте заказ снова.</p>
                <ul>
                  {unavailable.map((id) => (
                    <li key={id}>{menu?.dishes.find((dish) => dish.id === id)?.name ?? 'Блюдо снято с продажи'}</li>
                  ))}
                </ul>
              </div>
            )}
            <OrderTotals quote={quote} />
            <button type="submit" className="order-submit" disabled={busy || unavailable.length > 0}>
              Подтвердить заказ
            </button>
          </section>
        )}
      </form>
    </section>
  )
}

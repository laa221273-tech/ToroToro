import { type FormEvent, useEffect, useRef, useState } from 'react'
import { type CartItem, type Menu, formatPrice } from './catalog'
import {
  type Fulfillment,
  type OrderAttempt,
  type OrderQuote,
  type PaymentMethod,
  type SavedOrder,
  OrderRequestError,
  makeOrderAttempt,
  readOrderAttempt,
  requestQuote,
  submitOrder,
  writeOrderAttempt,
  writeSavedOrder,
} from './orders'

type Props = {
  cart: CartItem[]
  menu: Menu | null
  onBack: () => void
  onCompleted: (saved: SavedOrder, boughtItems: CartItem[]) => void
}

export function Checkout({ cart, menu, onBack, onCompleted }: Props) {
  const [attempt, setAttempt] = useState(readOrderAttempt)
  const [fulfillment, setFulfillment] = useState<Fulfillment>(attempt?.input.fulfillment ?? 'pickup')
  const [paymentMethod, setPaymentMethod] = useState<PaymentMethod>(attempt?.input.paymentMethod ?? 'card')
  const [name, setName] = useState(attempt?.input.name ?? '')
  const [phone, setPhone] = useState(attempt?.input.phone ?? '')
  const [address, setAddress] = useState(attempt?.input.address ?? '')
  const [consent, setConsent] = useState(attempt?.input.consent ?? false)
  const [quote, setQuote] = useState<OrderQuote | null>(null)
  const [busy, setBusy] = useState(false)
  const [problem, setProblem] = useState<{ message: string; field?: string } | null>(null)
  const active = useRef<AbortController | null>(null)
  const heading = useRef<HTMLHeadingElement>(null)

  useEffect(() => {
    heading.current?.focus()
    return () => active.current?.abort()
  }, [])

  async function getQuote() {
    if (active.current || cart.length === 0) return
    const controller = new AbortController()
    active.current = controller
    setBusy(true)
    setProblem(null)

    try {
      const currentQuote = await requestQuote({ fulfillment, items: cart }, controller.signal)
      if (!controller.signal.aborted) setQuote(currentQuote)
    } catch (error) {
      if (!controller.signal.aborted) {
        setProblem(error instanceof OrderRequestError ? error : { message: 'Не удалось рассчитать стоимость. Проверьте подключение.' })
      }
    } finally {
      active.current = null
      if (!controller.signal.aborted) setBusy(false)
    }
  }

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
        if (error.status === 409) setQuote(error.quote ?? null)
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
      fulfillment,
      items: cart,
      quoteVersion: quote.version,
      paymentMethod,
      name: name.trim(),
      phone: phone.trim(),
      consent,
      ...(fulfillment === 'delivery' ? { address: address.trim() } : {}),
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

  return (
    <section className="order-panel" aria-labelledby="checkout-title">
      <button className="secondary-button" type="button" onClick={onBack} disabled={busy}>Вернуться в корзину</button>
      <h1 id="checkout-title" ref={heading} tabIndex={-1}>Оформление заказа</h1>
      <form className="order-form" onSubmit={confirm}>
        <fieldset disabled={busy}>
          <div className="catalog-field">
            <label htmlFor="order-fulfillment">Получение</label>
            <select id="order-fulfillment" value={fulfillment} onChange={(event) => {
              setFulfillment(event.currentTarget.value as Fulfillment)
              setQuote(null)
              setProblem(null)
            }}>
              <option value="pickup">Самовывоз</option>
              <option value="delivery">Доставка</option>
            </select>
          </div>
          {fulfillment === 'pickup'
            ? <p className="order-location">Северск, Коммунистический проспект, 49Б</p>
            : <div className="catalog-field">
                <label htmlFor="order-address">Адрес доставки</label>
                <input id="order-address" autoComplete="street-address" value={address} maxLength={400} required
                  aria-invalid={problem?.field === 'address' || undefined}
                  onChange={(event) => setAddress(event.currentTarget.value)} />
              </div>}
          <div className="order-contacts">
            <div className="catalog-field">
              <label htmlFor="order-name">Имя</label>
              <input id="order-name" autoComplete="name" value={name} maxLength={100} required
                aria-invalid={problem?.field === 'name' || undefined}
                onChange={(event) => setName(event.currentTarget.value)} />
            </div>
            <div className="catalog-field">
              <label htmlFor="order-phone">Телефон</label>
              <input id="order-phone" type="tel" autoComplete="tel" placeholder="+7 900 000-00-00"
                value={phone} required aria-invalid={problem?.field === 'phone' || undefined}
                onChange={(event) => setPhone(event.currentTarget.value)} />
            </div>
          </div>
          <div className="catalog-field">
            <label htmlFor="order-payment">Оплата при получении</label>
            <select id="order-payment" value={paymentMethod}
              onChange={(event) => setPaymentMethod(event.currentTarget.value as PaymentMethod)}>
              <option value="card">Картой</option>
              <option value="cash">Наличными</option>
            </select>
          </div>
          <label className="order-consent">
            <input type="checkbox" checked={consent} required
              onChange={(event) => setConsent(event.currentTarget.checked)} />
            <span>Соглашаюсь на обработку контактных данных для выполнения заказа</span>
          </label>
        </fieldset>

        {problem && <p className="cart-warning" role="alert">{problem.message}</p>}
        {quote ? (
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
            <dl className="order-totals">
              <div><dt>Блюда</dt><dd>{formatPrice(quote.subtotalKopecks)}</dd></div>
              <div><dt>{fulfillment === 'pickup' ? 'Самовывоз' : 'Доставка'}</dt><dd>{formatPrice(quote.deliveryKopecks)}</dd></div>
              <div><dt>Итого</dt><dd>{formatPrice(quote.totalKopecks)}</dd></div>
            </dl>
            <button type="submit" className="order-submit" disabled={busy || unavailable.length > 0}>
              Подтвердить заказ
            </button>
          </section>
        ) : (
          <button type="button" className="order-submit" disabled={busy || cart.length === 0}
            onClick={() => void getQuote()}>
            {busy ? 'Рассчитываем…' : 'Рассчитать стоимость'}
          </button>
        )}
      </form>
    </section>
  )
}

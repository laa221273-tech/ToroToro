import { formatPrice } from './catalog'
import type { OrderQuote } from './orders'
import { pickupAddress } from './storefront'
import type { OrderPlanning } from './useOrderPlanning'

const clock = new Intl.DateTimeFormat('ru-RU', { timeZone: 'Asia/Tomsk', hour: '2-digit', minute: '2-digit' })

export function FulfillmentFields({ plan }: { plan: OrderPlanning }) {
  const { schedule } = plan
  return <>
    <label className="catalog-field">Получение
      <select value={plan.fulfillment} onChange={(e) => plan.setFulfillment(e.target.value === 'delivery' ? 'delivery' : 'pickup')}>
        <option value="pickup">Самовывоз</option><option value="delivery">Доставка</option>
      </select>
    </label>
    {plan.fulfillment === 'pickup'
      ? <p className="order-location">{pickupAddress}</p>
      : <label className="catalog-field">Место доставки
          <input autoComplete="street-address" placeholder="Улица и дом или название КПП" value={plan.address}
            maxLength={400} required aria-invalid={plan.quoteError?.field === 'address' || undefined}
            onChange={(e) => plan.setAddress(e.target.value)} />
        </label>}
    {schedule ? <>
      {schedule.message && <p className="cart-note" role="status">{schedule.message}</p>}
      {!schedule.acceptingNow && schedule.schedule && <p className="cart-note">{schedule.schedule}</p>}
      {schedule.preordersEnabled && schedule.acceptingNow && <label className="catalog-field">Когда получить
        <select value={plan.scheduled ? 'later' : 'now'} onChange={(e) => plan.setLater(e.target.value === 'later')}>
          <option value="now">Как можно скорее</option><option value="later">Выбрать время</option>
        </select>
      </label>}
      {plan.scheduled && <div className="order-contacts">
        <label className="catalog-field">Дата получения
          <input type="date" min={schedule.today} value={plan.date} onChange={(e) => {
            plan.setSlot('')
            plan.setDate(e.currentTarget.value)
            plan.setLater(true)
          }} />
        </label>
        <label className="catalog-field">Время по Томску
          <select required disabled={schedule.slots.length === 0} value={plan.scheduledFor ?? ''} onChange={(e) => {
            plan.setSlot(e.currentTarget.value)
            if (e.currentTarget.value) plan.setLater(true)
          }}>
            <option value="">{schedule.slots.length ? 'Выберите время' : 'Нет свободного времени'}</option>
            {schedule.slots.map((slot) => <option key={slot} value={slot}>{clock.format(new Date(slot))}</option>)}
          </select>
        </label>
      </div>}
    </> : !plan.availabilityError && <p role="status">Загружаем время получения…</p>}
    {(plan.availabilityError || plan.quoteError) && <div className="cart-warning" role="alert">
      <p>{plan.availabilityError || plan.quoteError?.message}</p>
      {plan.availabilityError && plan.date && <label className="catalog-field">Дата получения
        <input type="date" value={plan.date} onChange={(e) => { plan.setSlot(''); plan.setDate(e.target.value) }} />
      </label>}
      {plan.quoteError?.field === 'address' && schedule?.contactPhone && <p>
        Уточните место доставки в ресторане: <a href={'tel:' + schedule.contactPhone.replace(/[^\d+]/g, '')}>{schedule.contactPhone}</a>
      </p>}
      <button type="button" className="secondary-button" onClick={plan.refresh}>Обновить расчёт</button>
    </div>}
    {plan.calculating && <p role="status">Рассчитываем стоимость…</p>}
  </>
}

export function OrderTotals({ quote }: { quote: OrderQuote }) {
  return <dl className="order-totals" aria-live="polite">
    <div><dt>Блюда</dt><dd>{formatPrice(quote.subtotalKopecks)}</dd></div>
    <div><dt>{quote.fulfillment === 'pickup' ? 'Самовывоз' : 'Доставка'}</dt><dd>{formatPrice(quote.deliveryKopecks)}</dd></div>
    <div><dt>Итого</dt><dd>{formatPrice(quote.totalKopecks)}</dd></div>
  </dl>
}

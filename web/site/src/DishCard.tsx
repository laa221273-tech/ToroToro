import { type Dish, type DishPhoto, formatPrice } from './catalog'

const numberFormat = new Intl.NumberFormat('ru-RU')

export function DishCard({ dish, category, quantity, onAdd }: {
  dish: Dish
  category: string
  quantity: number
  onAdd: () => void
}) {
  const photo = dish.photos.reduce<DishPhoto | undefined>(
    (first, current) => !first || current.sortOrder < first.sortOrder ? current : first,
    undefined,
  )
  const photoUrl = photo?.thumbnailUrl || photo?.url
  const portions = [
    dish.weightGrams !== null && `${numberFormat.format(dish.weightGrams)} г`,
    dish.quantity !== null && `${numberFormat.format(dish.quantity)} шт.`,
  ].filter(Boolean).join(' · ')
  const nutrition = [
    ['Калорийность', dish.calories, 'ккал'],
    ['Белки', dish.proteinGrams, 'г'],
    ['Жиры', dish.fatGrams, 'г'],
    ['Углеводы', dish.carbohydrateGrams, 'г'],
  ] as const
  const hasDetails = dish.allergens.length > 0 || nutrition.some(([, value]) => value !== null)
  const price = formatPrice(dish.priceKopecks)
  const previousPrice = dish.originalPriceKopecks !== undefined && dish.originalPriceKopecks > dish.priceKopecks
    ? formatPrice(dish.originalPriceKopecks) : undefined

  return (
    <article className="dish-card">
      {photoUrl ? (
        <img className="dish-photo" src={photoUrl} alt="" loading="lazy" />
      ) : (
        <div className="dish-photo dish-photo-empty" aria-hidden="true" />
      )}
      <div className="dish-content">
        <p className="dish-category">{category}</p>
        <h2>{dish.name}</h2>
        {portions && <p className="dish-portions">{portions}</p>}
        {dish.composition && <p className="dish-composition">{dish.composition}</p>}
        {dish.tags.length > 0 && <p className="dish-tags">{dish.tags.join(' · ')}</p>}
        {hasDetails && (
          <details className="dish-details">
            <summary>Сведения о блюде</summary>
            <dl>
              {dish.allergens.length > 0 && (
                <div><dt>Аллергены</dt><dd>{dish.allergens.join(', ')}</dd></div>
              )}
              {nutrition.map(([label, value, unit]) => value !== null && (
                <div key={label}><dt>{label}</dt><dd>{numberFormat.format(value)} {unit}</dd></div>
              ))}
            </dl>
          </details>
        )}
        <div className={previousPrice ? 'dish-actions dish-actions-promotion' : 'dish-actions'}>
          {previousPrice && <button type="button" className="add-button" disabled aria-label={`Обычная цена ${previousPrice}`}>
            <del className="dish-button-content"><strong>{previousPrice}</strong><span>В корзину</span></del>
          </button>}
          <button type="button" className={previousPrice ? 'add-button add-button-discount' : 'add-button'} onClick={onAdd}
            aria-label={`Добавить ${dish.name} в корзину`} aria-description={(previousPrice ? 'Акционная цена ' : 'Цена ') + price}>
            <span className="dish-button-content">
              <strong>{price}</strong><span>{quantity > 0 ? `Добавить · ${quantity}` : 'В корзину'}</span>
            </span>
          </button>
        </div>
      </div>
    </article>
  )
}

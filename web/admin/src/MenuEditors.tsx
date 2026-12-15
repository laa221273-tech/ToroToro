import { useEffect, useState, type FormEvent } from 'react'
import { adminApi, AdminApiError, errorMessage, type Category, type Dish } from './api'
import type { RunMenuAction } from './MenuWorkspace'

const rubles = new Intl.NumberFormat('ru-RU', { maximumFractionDigits: 0 })

export function formatPrice(kopecks: number): string {
  const [whole, cents] = decimalPrice(kopecks).split(',')
  return `${rubles.format(Number(whole))}${cents === undefined ? '' : `,${cents}`} ₽`
}

export function decimalPrice(kopecks: number): string {
  const asDigits = String(kopecks).padStart(3, '0')
  const cents = asDigits.slice(-2).replace(/0+$/, '')
  return cents ? `${asDigits.slice(0, -2)},${cents}` : asDigits.slice(0, -2)
}

export function priceInKopecks(input: string): number | undefined {
  const match = input.trim().match(/^(-?)(\d+)(?:[.,](\d{1,2}))?$/)
  if (!match) return
  const [, sign, whole, cents = ''] = match
  const kopecks = Number(`${sign}${whole}${cents.padEnd(2, '0')}`)
  if (Number.isSafeInteger(kopecks)) return kopecks
}

function text(fields: FormData, key: string): string {
  return String(fields.get(key) ?? '').trim()
}

function optionalNumber(fields: FormData, key: string): number | null {
  const value = text(fields, key)
  return value === '' ? null : Number(value)
}

function textList(fields: FormData, key: string): string[] {
  return text(fields, key).split(/[\n,]+/).map((part) => part.trim()).filter(Boolean)
}

type Problem = { message: string; field?: string }

function problemFrom(error: unknown): Problem {
  return { message: errorMessage(error), field: error instanceof AdminApiError ? error.field : undefined }
}

function errorProps(problem: Problem | undefined, field: string, alertId: string) {
  if (problem?.field === field) return { 'aria-invalid': true, 'aria-describedby': alertId }
}

type SharedEditorProps = {
  csrfToken: string
  busy: boolean
  runAction: RunMenuAction
  onRemoved: (id: string) => void
}

export function CategoryEditor({
  category, csrfToken, busy, runAction, onSaved, onRemoved,
}: SharedEditorProps & { category?: Category; onSaved: (category: Category) => void }) {
  const [problem, setProblem] = useState<Problem>()

  function remove() {
    if (!category || !window.confirm(`Удалить категорию «${category.name}»? Это действие нельзя отменить.`)) return
    setProblem(undefined)
    runAction(async () => {
      await adminApi.removeCategory(category.id, csrfToken)
      onRemoved(category.id)
    }, (error) => setProblem(problemFrom(error)), 'Категория удалена.')
  }

  function save(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    const form = new FormData(event.currentTarget)
    setProblem(undefined)
    runAction(async () => {
      onSaved(await adminApi.saveCategory(category?.id, {
        name: text(form, 'name'),
        sortOrder: Number(form.get('sortOrder')),
        published: form.has('published'),
      }, csrfToken))
    }, (error) => setProblem(problemFrom(error)), 'Категория сохранена.')
  }

  return (
    <section className="surface" aria-label="Редактор категории">
      <h2>{category ? 'Редактировать категорию' : 'Новая категория'}</h2>
      <form className="editor-form" onSubmit={save}>
        <label className="field">
          <span>Название категории</span>
          <input name="name" defaultValue={category?.name} required {...errorProps(problem, 'name', 'category-error')} />
        </label>
        <label className="field">
          <span>Порядок показа</span>
          <input name="sortOrder" type="number" step={1} defaultValue={category?.sortOrder ?? 0} required {...errorProps(problem, 'sortOrder', 'category-error')} />
        </label>
        <label className="check-field"><input name="published" type="checkbox" defaultChecked={category?.published} /> Опубликовать категорию</label>
        {problem && <p id="category-error" className="notice" role="alert">{problem.message}</p>}
        <div className="editor-actions">
          <button type="submit" className="primary-action" disabled={busy}>Сохранить категорию</button>
          {category && <button type="button" className="secondary-action delete-action" disabled={busy} onClick={remove}>
            Удалить категорию
          </button>}
        </div>
      </form>
    </section>
  )
}

export function DishEditor({
  dish, categories, csrfToken, busy, runAction, onSaved, onRemoved,
}: SharedEditorProps & { dish?: Dish; categories: Category[]; onSaved: (dish: Dish) => void }) {
  const [problem, setProblem] = useState<Problem>()
  const [photoProblem, setPhotoProblem] = useState<Problem>()
  const [imageFile, setImageFile] = useState<File>()
  const [imagePreview, setImagePreview] = useState<string>()
  const [name, setName] = useState(dish?.name ?? '')
  const [composition, setComposition] = useState(dish?.composition ?? '')
  const [price, setPrice] = useState(dish ? decimalPrice(dish.priceKopecks) : '')
  const [discount, setDiscount] = useState(dish?.discountPriceKopecks == null ? '' : decimalPrice(dish.discountPriceKopecks))
  const [weight, setWeight] = useState(String(dish?.weightGrams ?? ''))
  const [available, setAvailable] = useState(dish?.available ?? true)
  const [published, setPublished] = useState(dish?.published ?? false)
  const [categoryId, setCategoryId] = useState(dish?.categoryId ?? categories[0].id)

  useEffect(() => {
    setAvailable(dish?.available ?? true)
  }, [dish?.available])

  useEffect(() => {
    if (!imageFile) {
      setImagePreview(undefined)
      return
    }
    const imageURL = URL.createObjectURL(imageFile)
    setImagePreview(imageURL)
    return () => URL.revokeObjectURL(imageURL)
  }, [imageFile])

  function save(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    const fields = new FormData(event.currentTarget)
    const priceKopecks = priceInKopecks(text(fields, 'priceKopecks'))
    if (priceKopecks === undefined) {
      setProblem({ field: 'priceKopecks', message: 'Укажите цену в рублях, например 350,50.' })
      return
    }
    const discountPriceKopecks = discount.trim() ? priceInKopecks(discount) : null
    if (discountPriceKopecks === undefined || (discountPriceKopecks !== null && (discountPriceKopecks < 0 || discountPriceKopecks > priceKopecks))) {
      setProblem({ field: 'discountPriceKopecks', message: 'Укажите цену со скидкой в пределах обычной цены блюда.' })
      return
    }
    setProblem(undefined)
    runAction(async () => {
      onSaved(await adminApi.saveDish(dish?.id, {
        name: text(fields, 'name'),
        categoryId: text(fields, 'categoryId'),
        composition: text(fields, 'composition'),
        priceKopecks,
        discountPriceKopecks,
        weightGrams: optionalNumber(fields, 'weightGrams'),
        quantity: optionalNumber(fields, 'quantity'),
        calories: optionalNumber(fields, 'calories'),
        proteinGrams: optionalNumber(fields, 'proteinGrams'),
        fatGrams: optionalNumber(fields, 'fatGrams'),
        carbohydrateGrams: optionalNumber(fields, 'carbohydrateGrams'),
        allergens: textList(fields, 'allergens'),
        tags: textList(fields, 'tags'),
        sortOrder: Number(fields.get('sortOrder')),
        published: fields.has('published'),
        available: fields.has('available'),
      }, csrfToken))
    }, (error) => setProblem(problemFrom(error)), 'Блюдо сохранено.')
  }

  function remove() {
    if (!dish || !window.confirm(`Удалить блюдо «${dish.name}» и его фотографии? Это действие нельзя отменить.`)) return
    setProblem(undefined)
    runAction(async () => {
      await adminApi.removeDish(dish.id, csrfToken)
      onRemoved(dish.id)
    }, (error) => setProblem(problemFrom(error)), 'Блюдо удалено.')
  }

  function uploadPhoto(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (!dish || !imageFile) return
    const form = event.currentTarget
    setPhotoProblem(undefined)
    runAction(async () => {
      const photo = await adminApi.uploadPhoto(dish.id, imageFile, csrfToken)
      onSaved({ ...dish, photos: [...dish.photos, photo].sort((a, b) => a.sortOrder - b.sortOrder) })
      setImageFile(undefined)
      form.reset()
    }, (error) => setPhotoProblem(problemFrom(error)), 'Фотография загружена.')
  }

  function removePhoto(photoId: string) {
    if (!dish) return
    setPhotoProblem(undefined)
    runAction(async () => {
      await adminApi.removePhoto(dish.id, photoId, csrfToken)
      onSaved({ ...dish, photos: dish.photos.filter((photo) => photo.id !== photoId) })
    }, (error) => setPhotoProblem(problemFrom(error)), 'Фотография удалена.')
  }

  const previewPrice = priceInKopecks(discount.trim() || price)
  const previewPhoto = imagePreview ?? dish?.photos[0]?.thumbnailUrl
  const previewCategory = categories.find((category) => category.id === categoryId)

  return (
    <section className="surface" aria-label="Редактор блюда">
      <h2>{dish ? 'Редактировать блюдо' : 'Новое блюдо'}</h2>
      <form className="editor-form" onSubmit={save}>
        <label className="field">
          <span>Название блюда</span>
          <input name="name" value={name} onChange={(event) => setName(event.target.value)} required {...errorProps(problem, 'name', 'dish-error')} />
        </label>
        <div className="field-row">
          <div className="field">
            <label htmlFor="dish-category">Категория</label>
            <select id="dish-category" name="categoryId" value={categoryId} onChange={(event) => setCategoryId(event.target.value)} required {...errorProps(problem, 'categoryId', 'dish-error')}>
              {categories.map((category) => <option key={category.id} value={category.id}>{category.name}</option>)}
            </select>
          </div>
          <label className="field">
            <span>Цена, ₽</span>
            <input name="priceKopecks" inputMode="decimal" value={price} onChange={(event) => setPrice(event.target.value)} maxLength={18} required {...errorProps(problem, 'priceKopecks', 'dish-error')} />
          </label>
          <label className="field">
            <span>Цена со скидкой, ₽</span>
            <input name="discountPriceKopecks" inputMode="decimal" value={discount} onChange={(event) => setDiscount(event.target.value)} maxLength={18} {...errorProps(problem, 'discountPriceKopecks', 'dish-error')} />
          </label>
        </div>
        <label className="field">
          <span>Состав</span>
          <textarea name="composition" rows={3} value={composition} onChange={(event) => setComposition(event.target.value)} {...errorProps(problem, 'composition', 'dish-error')} />
        </label>
        <div className="field-row">
          <label className="field">
            <span>Вес, г</span>
            <input name="weightGrams" type="number" min={1} max={2147483647} step={1} value={weight} onChange={(event) => setWeight(event.target.value)} {...errorProps(problem, 'weightGrams', 'dish-error')} />
          </label>
          <NumberField name="quantity" label="Количество, шт." value={dish?.quantity} min={1} max={2147483647} step={1} problem={problem} />
          <label className="field">
            <span>Порядок показа</span>
            <input name="sortOrder" type="number" step={1} defaultValue={dish?.sortOrder ?? 0} required {...errorProps(problem, 'sortOrder', 'dish-error')} />
          </label>
        </div>
        <fieldset className="nutrition">
          <legend>Пищевая ценность</legend>
          <div className="field-row">
            <NumberField name="calories" label="Калории, ккал" value={dish?.calories} problem={problem} />
            <NumberField name="proteinGrams" label="Белки, г" value={dish?.proteinGrams} problem={problem} />
            <NumberField name="fatGrams" label="Жиры, г" value={dish?.fatGrams} problem={problem} />
            <NumberField name="carbohydrateGrams" label="Углеводы, г" value={dish?.carbohydrateGrams} problem={problem} />
          </div>
        </fieldset>
        <div className="field-row">
          <label className="field">
            <span>Аллергены через запятую</span>
            <input name="allergens" defaultValue={dish?.allergens.join(', ')} {...errorProps(problem, 'allergens', 'dish-error')} />
          </label>
          <label className="field">
            <span>Метки через запятую</span>
            <input name="tags" defaultValue={dish?.tags.join(', ')} {...errorProps(problem, 'tags', 'dish-error')} />
          </label>
        </div>
        <div className="field-row">
          <label className="check-field">
            <input name="published" type="checkbox" checked={published} onChange={(event) => setPublished(event.target.checked)} />
            Опубликовать блюдо
          </label>
          <label className="check-field">
            <input name="available" type="checkbox" checked={available} onChange={(event) => setAvailable(event.target.checked)} />
            В продаже
          </label>
        </div>
        {problem && <p id="dish-error" className="notice" role="alert">{problem.message}</p>}
        <div className="editor-actions">
          <button type="submit" className="primary-action" disabled={busy}>Сохранить блюдо</button>
          {dish && <button type="button" className="secondary-action delete-action" disabled={busy} onClick={remove}>
            Удалить блюдо
          </button>}
        </div>
      </form>

      <section className="editor-section" aria-label="Фотографии блюда">
        <h3>Фотографии</h3>
        {dish ? (
          <>
            {dish.photos.length > 0 && (
              <ul className="photo-list">
                {dish.photos.map((photo, index) => (
                  <li key={photo.id}>
                    <a href={photo.url} target="_blank" rel="noreferrer">
                      <img src={photo.thumbnailUrl} alt={`Фотография блюда ${index + 1}`} />
                    </a>
                    <button className="secondary-action" type="button" disabled={busy} onClick={() => removePhoto(photo.id)} aria-label={`Удалить фотографию ${index + 1}`}>
                      Удалить
                    </button>
                  </li>
                ))}
              </ul>
            )}
            <form className="editor-form" onSubmit={uploadPhoto}>
              <div className="field">
                <label htmlFor="dish-photo">Выбрать фотографию</label>
                <input id="dish-photo" name="photo" type="file" accept="image/jpeg,image/png" required disabled={busy}
                  aria-describedby={photoProblem?.field === 'photo' ? 'photo-format photo-error' : 'photo-format'}
                  aria-invalid={photoProblem?.field === 'photo' || undefined}
                  onChange={(event) => {
                    setImageFile(event.target.files?.[0])
                    setPhotoProblem(undefined)
                  }} />
                <small id="photo-format" className="muted">JPEG или PNG, до 10 МБ.</small>
              </div>
              {photoProblem && <p id="photo-error" className="notice" role="alert">{photoProblem.message}</p>}
              <button type="submit" className="secondary-action" disabled={busy || !imageFile}>Загрузить фотографию</button>
            </form>
          </>
        ) : <p className="muted">Сохраните блюдо, чтобы добавить фотографии.</p>}
      </section>

      <section className="editor-section" aria-label="Предпросмотр карточки">
        <h3>Предпросмотр карточки</h3>
        <div className="dish-preview">
          {previewPhoto && <img src={previewPhoto} alt={name.trim() || 'Фотография блюда'} />}
          <div>
            {previewCategory && <p className="muted">{previewCategory.name}</p>}
            <p className="preview-title">{name.trim() || 'Название блюда'}</p>
            {composition.trim() && <p>{composition.trim()}</p>}
            <p className="preview-summary">
              {previewPrice !== undefined && previewPrice >= 0 && <strong>{formatPrice(previewPrice)}</strong>}
              {weight && <span>{weight} г</span>}
              <span>{!published || !previewCategory?.published ? 'Скрыто с витрины' : available ? 'В продаже' : 'Недоступно'}</span>
            </p>
          </div>
        </div>
      </section>
    </section>
  )
}

function NumberField({
  name, label, value, min = 0, max = 99999999.99, step = 0.01, problem,
}: {
  name: string
  label: string
  value?: number | null
  min?: number
  max?: number
  step?: number
  problem?: Problem
}) {
  return (
    <label className="field">
      <span>{label}</span>
      <input name={name} type="number" min={min} max={max} step={step} defaultValue={value ?? ''} {...errorProps(problem, name, 'dish-error')} />
    </label>
  )
}

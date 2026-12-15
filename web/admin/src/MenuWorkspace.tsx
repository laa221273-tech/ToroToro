import { useEffect, useState } from 'react'
import { adminApi, AdminApiError, errorMessage, type Catalog, type Category, type Dish } from './api'
import { CategoryEditor, DishEditor, formatPrice } from './MenuEditors'

export type RunMenuAction = (
  action: () => Promise<void>,
  onError: (error: unknown) => void,
  success: string,
) => void

function replaceItem<T extends { id: string }>(items: T[], item: T): T[] {
  return items.some((entry) => entry.id === item.id)
    ? items.map((entry) => entry.id === item.id ? item : entry)
    : [...items, item]
}

function menuOrder(a: Category | Dish, b: Category | Dish) {
  return a.sortOrder - b.sortOrder || a.name.localeCompare(b.name, 'ru')
}

export function MenuWorkspace({
  csrfToken,
  onSessionExpired,
}: {
  csrfToken: string
  onSessionExpired: () => void
}) {
  const [catalog, setCatalog] = useState<Catalog | null>(null)
  const [section, setSection] = useState<'dishes' | 'categories'>('dishes')
  const [categoryId, setCategoryId] = useState<string>()
  const [dishId, setDishId] = useState<string>()
  const [selectedDishes, setSelectedDishes] = useState<Set<string>>(new Set())
  const [busy, setBusy] = useState(false)
  const [loadError, setLoadError] = useState<string>()
  const [bulkError, setBulkError] = useState<string>()
  const [message, setMessage] = useState('')
  const [retry, setRetry] = useState(0)

  useEffect(() => {
    const controller = new AbortController()
    adminApi.catalog(controller.signal)
      .then((data) => {
        if (!controller.signal.aborted) {
          setCatalog(data)
          if (data.categories.length === 0) setSection('categories')
        }
      })
      .catch((error: unknown) => {
        if (controller.signal.aborted) return
        if (error instanceof AdminApiError && error.status === 401) onSessionExpired()
        else setLoadError(errorMessage(error))
      })
    return () => controller.abort()
  }, [onSessionExpired, retry])

  const runAction: RunMenuAction = async (action, onError, success) => {
    setBusy(true)
    setMessage('')
    setBulkError(undefined)
    try {
      await action()
      setMessage(success)
    } catch (error) {
      if (error instanceof AdminApiError && error.status === 401) onSessionExpired()
      else onError(error)
    } finally {
      setBusy(false)
    }
  }

  function saveCategory(category: Category) {
    setCatalog((current) => current && {
      ...current,
      categories: replaceItem(current.categories, category),
    })
    setCategoryId(category.id)
  }

  function saveDish(dish: Dish) {
    setCatalog((current) => current && { ...current, dishes: replaceItem(current.dishes, dish) })
    setDishId(dish.id)
  }

  function removeCategory(id: string) {
    setCatalog((current) => current && {
      ...current, categories: current.categories.filter((category) => category.id !== id),
    })
    setCategoryId(undefined)
  }

  function removeDish(id: string) {
    setCatalog((current) => current && {
      ...current, dishes: current.dishes.filter((dish) => dish.id !== id),
    })
    setDishId(undefined)
    setSelectedDishes((current) => {
      const next = new Set(current)
      next.delete(id)
      return next
    })
  }

  function toggleDish(id: string) {
    setSelectedDishes((current) => {
      const next = new Set(current)
      if (next.has(id)) next.delete(id)
      else next.add(id)
      return next
    })
  }

  function setAvailability(available: boolean) {
    const ids = [...selectedDishes]
    runAction(async () => {
      await adminApi.setAvailability(ids, available, csrfToken)
      setCatalog((current) => current && {
        ...current,
        dishes: current.dishes.map((dish) => selectedDishes.has(dish.id) ? { ...dish, available } : dish),
      })
      setSelectedDishes(new Set())
    }, (error) => setBulkError(errorMessage(error)), 'Наличие выбранных блюд обновлено.')
  }

  if (!catalog) {
    return (
      <main className="panel">
        <h1>Меню ресторана</h1>
        {loadError ? (
          <>
            <p role="alert">{loadError}</p>
            <button type="button" className="primary-action" onClick={() => {
              setLoadError(undefined)
              setRetry((count) => count + 1)
            }}>Повторить</button>
          </>
        ) : <p role="status">Загружаем меню…</p>}
      </main>
    )
  }

  const categories = [...catalog.categories].sort(menuOrder)
  const dishes = [...catalog.dishes].sort(menuOrder)
  const categoryName = new Map(categories.map((category) => [category.id, category.name]))

  return (
    <main className="workspace">
      <div className="workspace-title menu-title">
        <div className="menu-heading">
          <img src="/torotoro-menu.jpeg" alt="" width="864" height="1152" />
          <h1>Меню ресторана</h1>
        </div>
        <nav className="section-switch" aria-label="Разделы меню">
          <button type="button" disabled={busy} aria-pressed={section === 'dishes'} onClick={() => setSection('dishes')}>
            Блюда
          </button>
          <button type="button" disabled={busy} aria-pressed={section === 'categories'} onClick={() => setSection('categories')}>
            Категории
          </button>
        </nav>
      </div>
      {message && <p className="workspace-notice success" role="status">{message}</p>}
      <div className="workspace-grid">
        {section === 'dishes' ? (
          <>
            <section className="surface" aria-label="Список блюд">
              <div className="surface-heading">
                <h2>Блюда</h2>
                <button type="button" className="secondary-action" disabled={busy || categories.length === 0} onClick={() => setDishId(undefined)}>
                  Новое блюдо
                </button>
              </div>
              {dishes.length === 0 ? <p className="muted">Блюд пока нет.</p> : (
                <>
                  <div className="bulk-actions">
                    <span>Выбрано {selectedDishes.size}</span>
                    <button type="button" className="secondary-action" disabled={busy || selectedDishes.size === 0} onClick={() => setAvailability(true)}>
                      Вернуть в продажу
                    </button>
                    <button type="button" className="secondary-action" disabled={busy || selectedDishes.size === 0} onClick={() => setAvailability(false)}>
                      Снять с продажи
                    </button>
                  </div>
                  {bulkError && <p className="notice" role="alert">{bulkError}</p>}
                  <ul className="item-list">
                    {dishes.map((dish) => (
                      <li key={dish.id} className="dish-row">
                        <input
                          type="checkbox"
                          aria-label={`Выбрать блюдо «${dish.name}»`}
                          checked={selectedDishes.has(dish.id)}
                          onChange={() => toggleDish(dish.id)}
                          disabled={busy}
                        />
                        <button type="button" className="item-button" aria-pressed={dishId === dish.id} disabled={busy} onClick={() => setDishId(dish.id)}>
                          <span><strong>{dish.name}</strong><small>{categoryName.get(dish.categoryId)}</small></span>
                          <span className="item-detail"><strong>{formatPrice(dish.priceKopecks)}</strong><small>
                            {!dish.published ? 'Черновик' : dish.available ? 'В продаже' : 'Недоступно'}
                          </small></span>
                        </button>
                      </li>
                    ))}
                  </ul>
                </>
              )}
            </section>
            {categories.length ? (
              <DishEditor
                key={dishId ?? 'new'}
                dish={dishes.find((dish) => dish.id === dishId)}
                categories={categories}
                csrfToken={csrfToken}
                busy={busy}
                runAction={runAction}
                onSaved={saveDish}
                onRemoved={removeDish}
              />
            ) : (
              <section className="surface">
                <h2>Чтобы добавить блюдо, создайте категорию</h2>
                <button type="button" className="secondary-action" onClick={() => setSection('categories')}>Открыть категории</button>
              </section>
            )}
          </>
        ) : (
          <>
            <section className="surface" aria-label="Список категорий">
              <div className="surface-heading">
                <h2>Категории</h2>
                <button type="button" className="secondary-action" disabled={busy} onClick={() => setCategoryId(undefined)}>Новая категория</button>
              </div>
              {categories.length === 0 ? <p className="muted">Категорий пока нет.</p> : (
                <ul className="item-list">
                  {categories.map((category) => (
                    <li key={category.id}>
                      <button type="button" className="item-button" aria-pressed={categoryId === category.id} disabled={busy} onClick={() => setCategoryId(category.id)}>
                        <strong>{category.name}</strong>
                        <small>{category.published ? 'Опубликована' : 'Черновик'}</small>
                      </button>
                    </li>
                  ))}
                </ul>
              )}
            </section>
            <CategoryEditor
              key={categoryId ?? 'new'}
              category={categories.find((category) => category.id === categoryId)}
              csrfToken={csrfToken}
              busy={busy}
              runAction={runAction}
              onSaved={saveCategory}
              onRemoved={removeCategory}
            />
          </>
        )}
      </div>
    </main>
  )
}

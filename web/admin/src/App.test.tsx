import { renderToStaticMarkup } from 'react-dom/server'
import { describe, expect, it } from 'vitest'
import { App } from './App'
import { CategoryEditor, DishEditor } from './MenuEditors'

describe('App', () => {
  it('checks the session before rendering the catalog', () => {
    const html = renderToStaticMarkup(<App path="/admin/" />)
    expect(html).toContain('Проверяем вход…')
    expect(html).toContain('src="/torotoro-logo.png"')
    expect(html).not.toContain('Сохранить блюдо')
  })

  it('renders a personal sign-in form', () => {
    const html = renderToStaticMarkup(<App path="/admin/sign-in" />)
    expect(html).toContain('Вход администратора')
    expect(html).toContain('autoComplete="username"')
    expect(html).toContain('autoComplete="current-password"')
    expect(html).not.toContain('name="pin"')
  })
})

describe('menu deletion controls', () => {
  const props = {
    csrfToken: 'token', busy: false, runAction: () => {}, onRemoved: () => {}, onSaved: () => {},
  }
  const category = { id: 'one', name: 'Супы', sortOrder: 1, published: true }
  const dish = {
    id: 'two', name: 'Мисо', categoryId: 'one', composition: '', priceKopecks: 25000,
    weightGrams: null, quantity: null, calories: null, proteinGrams: null, fatGrams: null,
    carbohydrateGrams: null, sortOrder: 1, allergens: [], tags: [], photos: [], available: true, published: true,
  }

  it('shows deletion only after an existing entry is selected', () => {
    expect(renderToStaticMarkup(<CategoryEditor {...props} />)).not.toContain('Удалить категорию')
    expect(renderToStaticMarkup(<CategoryEditor {...props} category={category} />)).toContain('Удалить категорию')
    expect(renderToStaticMarkup(<DishEditor {...props} categories={[category]} />)).not.toContain('Удалить блюдо')
    expect(renderToStaticMarkup(<DishEditor {...props} categories={[category]} dish={dish} />)).toContain('Удалить блюдо')
  })
})

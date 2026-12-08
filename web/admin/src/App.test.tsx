import { renderToStaticMarkup } from 'react-dom/server'
import { describe, expect, it } from 'vitest'
import { App } from './App'

describe('App', () => {
  it('checks the session before rendering the catalog', () => {
    const html = renderToStaticMarkup(<App path="/admin/" />)
    expect(html).toContain('Проверяем вход…')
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

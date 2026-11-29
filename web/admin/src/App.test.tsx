import { renderToStaticMarkup } from 'react-dom/server'
import { describe, expect, it } from 'vitest'
import { App } from './App'

describe('App', () => {
  it('renders the admin foundation', () => {
    const html = renderToStaticMarkup(<App path="/admin/" />)
    expect(html).toContain('Панель ресторана')
    expect(html).toContain('/admin/sign-in')
  })

  it('renders a sign-in placeholder without fake credentials', () => {
    const html = renderToStaticMarkup(<App path="/admin/sign-in" />)
    expect(html).toContain('Вход администратора')
    expect(html).toContain('демонстрационные учётные данные не используются')
    expect(html).not.toContain('<form')
  })
})

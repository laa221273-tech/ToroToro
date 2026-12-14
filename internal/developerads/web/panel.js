const login = document.querySelector('#login')
const workspace = document.querySelector('#workspace')
const logout = document.querySelector('#logout')
const banner = document.querySelector('#banner')
const audit = document.querySelector('#audit')
const emptyAudit = document.querySelector('#empty-audit')
const status = document.querySelector('#status')
const dateFormat = new Intl.DateTimeFormat('ru-RU', { dateStyle: 'medium', timeStyle: 'short' })
const auditActions = { create: 'Создан', update: 'Изменён', disable: 'Снят с витрины' }
let csrfToken = ''

async function request(path, method = 'GET', body) {
  const headers = { Accept: 'application/json' }
  if (body !== undefined) headers['Content-Type'] = 'application/json'
  if (csrfToken && method !== 'GET') headers['X-CSRF-Token'] = csrfToken
  const response = await fetch('/api/v1/admin/' + path, { method, headers, body: JSON.stringify(body) })
  if (response.status === 401 && csrfToken) showLogin()
  if (response.status === 204) return
  const result = await response.json()
  if (!response.ok) throw new Error(result.message || 'Сервис временно недоступен.')
  return result
}

function showLogin() {
  csrfToken = ''
  workspace.hidden = true
  logout.hidden = true
  login.hidden = false
  login.elements.login.focus()
}

function showBanner(value) {
  banner.elements.title.value = value?.title ?? ''
  banner.elements.imageUrl.value = value?.imageUrl ?? ''
  banner.elements.linkUrl.value = value?.linkUrl ?? ''
  banner.elements.enabled.checked = value?.enabled ?? false
}

async function refreshAudit() {
  const { entries } = await request('audit')
  const rows = entries.map((entry) => {
    const row = document.createElement('li')
    const time = document.createElement('time')
    const label = auditActions[entry.action] ?? entry.action
    time.dateTime = entry.occurredAt
    time.textContent = dateFormat.format(new Date(entry.occurredAt))
    row.append(time, document.createTextNode(' · ' + entry.actor + ' · ' + label + ' · ' + entry.banner.title))
    return row
  })
  audit.replaceChildren(...rows)
  emptyAudit.hidden = rows.length > 0
}

async function showWorkspace(session) {
  csrfToken = session.csrfToken
  const current = await request('banner')
  showBanner(current.banner)
  await refreshAudit()
  login.hidden = true
  workspace.hidden = false
  logout.hidden = false
}

async function submit(form, update) {
  const button = form.querySelector('button[type="submit"]')
  button.disabled = true
  status.textContent = ''
  try {
    await update()
  } catch (error) {
    status.textContent = error.message || 'Сервис временно недоступен.'
  } finally {
    button.disabled = false
  }
}

login.addEventListener('submit', (event) => {
  event.preventDefault()
  submit(login, async () => {
    const session = await request('session', 'POST', {
      login: login.elements.login.value,
      password: login.elements.password.value,
    })
    login.reset()
    await showWorkspace(session)
    banner.elements.title.focus()
  })
})

banner.addEventListener('submit', (event) => {
  event.preventDefault()
  submit(banner, async () => {
    const { banner: saved } = await request('banner', 'PUT', {
      title: banner.elements.title.value.trim(),
      imageUrl: banner.elements.imageUrl.value.trim(),
      linkUrl: banner.elements.linkUrl.value.trim(),
      enabled: banner.elements.enabled.checked,
    })
    showBanner(saved)
    status.textContent = saved.enabled ? 'Баннер опубликован.' : 'Баннер сохранён без показа.'
    try {
      await refreshAudit()
    } catch (error) {
      status.textContent += ' Журнал пока недоступен.'
    }
  })
})

logout.addEventListener('click', async () => {
  logout.disabled = true
  try {
    await request('session', 'DELETE')
    banner.reset()
    audit.replaceChildren()
    showLogin()
    status.textContent = ''
  } catch (error) {
    status.textContent = error.message || 'Сервис временно недоступен.'
  } finally {
    logout.disabled = false
  }
})

request('session').then(showWorkspace).catch(showLogin)

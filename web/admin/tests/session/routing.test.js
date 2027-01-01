// @vitest-environment jsdom
import { afterEach, expect, it, vi } from 'vitest'
import { createApp, nextTick } from 'vue'
import { createMemoryHistory } from 'vue-router'
import { createPinia } from 'pinia'
import App from '@/App.vue'
import { createAdminRouter, destination } from '@/router'
import { browserSession } from '@/stores/browser'
import { defineAuthStore } from '@/stores/auth'
import { browser, deferred, invalid, ok, passwordFields, session } from './harness'

vi.mock('@/components/AppLayout.vue', () => ({ default: { render: () => 'Private data' } }))
vi.mock('@/views/LinksView.vue', () => ({ default: { render: () => 'Links' } }))
vi.mock('@/views/LinkDetailView.vue', () => ({ default: { render: () => 'Link' } }))
vi.mock('@/views/LoginView.vue', () => ({ default: { render: () => 'Login form' } }))

let app
afterEach(() => {
  app?.unmount()
  app = null
  document.body.replaceChildren()
  localStorage.clear()
  vi.unstubAllGlobals()
})

function mount(tab) {
  const router = createAdminRouter(tab.store, createMemoryHistory())
  const root = document.createElement('div')
  document.body.appendChild(root)
  app = createApp(App)
  app.component('ElButton', { render() { return this.$slots.default() } })
  app.use(tab.pinia)
  app.use(router)
  app.mount(root)
  return { router, root }
}

it('shows no login or protected view until restoration resolves', async () => {
  const group = browser()
  const response = deferred()
  group.respond = () => response.promise
  const tab = group.tab()
  const { router, root } = mount(tab)
  const navigation = router.push('/links/17?sort=recent')
  await nextTick()
  expect(root.textContent).toContain('Checking your session')
  expect(root.textContent).not.toMatch(/Private data|Login form/)
  response.resolve(session())
  await navigation
  await nextTick()
  expect(router.currentRoute.value.fullPath).toBe('/links/17?sort=recent')
  expect(root.textContent).toContain('Private data')
  const logout = deferred()
  group.respond = () => logout.promise
  const done = tab.store.logout()
  await nextTick()
  expect(root.textContent).not.toContain('Private data')
  expect(root.textContent).toContain('Confirming sign out')
  logout.resolve(ok())
  await done
  await vi.waitFor(() => expect(root.textContent).toContain('Login form'))
  tab.store.$dispose()
})

it('returns to the original internal route after signing in', async () => {
  const group = browser()
  group.respond = () => invalid()
  const tab = group.tab()
  const { router } = mount(tab)
  await router.push('/links/17?sort=recent')
  expect(router.currentRoute.value.name).toBe('login')
  expect(router.currentRoute.value.query.redirect).toBe('/links/17?sort=recent')
  group.respond = () => session()
  await tab.store.login('owner', 'fixture')
  await vi.waitFor(() => expect(router.currentRoute.value.fullPath).toBe('/links/17?sort=recent'))
  tab.store.$dispose()
})

it.each(['//example.org', '/login', 'https://example.org', ['/links/123']])(
  'rejects an unsafe redirect (%#)', (redirect) => {
    expect(destination({ query: { redirect } })).toBe('/links')
  },
)

it.each(['locks', 'channel'])('removes legacy values and blocks recovery without %s', async (missing) => {
  localStorage.setItem('zl_token', 'undefined')
  localStorage.setItem('zl_admin', '{broken')
  vi.stubGlobal('navigator', { locks: missing === 'locks' ? undefined : { request: vi.fn() } })
  vi.stubGlobal('BroadcastChannel', missing === 'channel' ? undefined : class {})
  const refresh = vi.fn()
  const pinia = createPinia()
  const store = defineAuthStore(browserSession, { refresh })(pinia)
  const { root } = mount({ pinia, store })
  await store.start()
  expect(localStorage.getItem('zl_admin')).toBeNull()
  expect(localStorage.getItem('zl_token')).toBeNull()
  expect(store.phase).toBe('unsupported')
  expect(root.textContent).toContain('Browser support required')
  expect(refresh).not.toHaveBeenCalled()
  store.$dispose()
})

function stubSessionPrimitives() {
  vi.stubGlobal('navigator', { locks: { request: (_, work) => Promise.resolve().then(work) } })
  vi.stubGlobal('BroadcastChannel', class { postMessage() {} close() {} })
}

it('sets and resets a non-secret flag around a password change', async () => {
  stubSessionPrimitives()
  const result = deferred()
  const store = defineAuthStore(browserSession, {
    refresh: async () => session().data,
    changePassword: () => result.promise,
  })(createPinia())
  await store.start()
  const changing = store.changePassword(passwordFields)
  await vi.waitFor(() => expect(localStorage.getItem('zl_pending_password') === '1').toBe(true))
  const exposed = Object.values(passwordFields()).some((value) => JSON.stringify(localStorage).includes(value))
  expect(exposed).toBe(false)
  result.resolve()
  await changing
  expect(localStorage.getItem('zl_pending_password')).toBe('0')
  expect(store.reason).toBe('PASSWORD_CHANGED')
  store.$dispose()
})

it('never stores grants or owner details in real web storage', async () => {
  stubSessionPrimitives()
  const store = defineAuthStore(browserSession, {
    refresh: async () => session().data,
    logout: async () => { throw new Error('offline') },
  })(createPinia())
  await store.start()
  expect(store.isLoggedIn).toBe(true)
  expect(/test-access|username|owner/.test(JSON.stringify(localStorage))).toBe(false)
  await store.logout()
  expect(localStorage.getItem('zl_pending_logout')).toBe('1')
  expect(/test-access|username|owner/.test(JSON.stringify(localStorage))).toBe(false)
  store.$dispose()
})

function exhaustStorage() {
  const set = Storage.prototype.setItem
  return vi.spyOn(Storage.prototype, 'setItem').mockImplementation(function (key, value) {
    const current = this.getItem(key)
    if (current === null || value.length > current.length) throw new DOMException('Full', 'QuotaExceededError')
    set.call(this, key, value)
  })
}

it('keeps logout pending across a reload when offline and out of storage space', async () => {
  stubSessionPrimitives()
  const refresh = vi.fn(async () => session().data)
  const logout = vi.fn().mockRejectedValueOnce(new Error('offline')).mockResolvedValue(undefined)
  const open = () => defineAuthStore(browserSession, { refresh, logout })(createPinia())
  const tab = open()
  await tab.start()
  const quota = exhaustStorage()
  try {
    await tab.logout()
    expect(tab.phase).toBe('pending-logout')
    expect(tab.admin).toBeNull()
    tab.$dispose()
    const reloaded = open()
    await reloaded.start()
    expect(reloaded.phase).toBe('signed-out')
    expect(logout).toHaveBeenCalledTimes(2)
    expect(refresh).toHaveBeenCalledTimes(1)
    reloaded.$dispose()
  } finally {
    quota.mockRestore()
  }
})

it.each(['SERVICE_UNAVAILABLE', 'OUTCOME_UNKNOWN', 'PASSWORD_CHANGED', 'PASSWORD_UNCERTAIN'])(
  'locks every tab when the session marker cannot grow after %s', async (reason) => {
    stubSessionPrimitives()
    const api = {
      refresh: async () => session().data,
      changePassword: async () => {
        if (reason === 'PASSWORD_UNCERTAIN') throw Object.assign(new Error(), { code: 'OUTCOME_UNKNOWN' })
      },
    }
    const open = () => defineAuthStore(browserSession, api)(createPinia())
    const tab = open()
    await tab.start()
    const quota = exhaustStorage()
    try {
      if (reason === 'PASSWORD_CHANGED') await tab.changePassword(passwordFields)
      else if (reason === 'PASSWORD_UNCERTAIN') {
        await expect(tab.changePassword(passwordFields)).rejects.toMatchObject({ code: 'OUTCOME_UNKNOWN' })
      } else tab.rejectRequest(tab.authorize(), { status: 503, code: reason })
      expect(tab.admin).toBeNull()
      expect(tab.reason).toBe(reason)
      expect(() => tab.authorize()).toThrow('SESSION_CHANGED')
      const peer = open()
      await peer.start()
      expect(peer.reason).toBe(reason)
      expect(peer.isLoggedIn).toBe(false)
      peer.$dispose()
    } finally {
      quota.mockRestore()
      tab.$dispose()
    }
  },
)

it('retains a concurrent logout when a password reply is lost at full quota', async () => {
  stubSessionPrimitives()
  let tail = Promise.resolve()
  navigator.locks.request = (_, work) => {
    const task = tail.then(work)
    tail = task.catch(() => {})
    return task
  }
  const started = deferred()
  const reply = deferred()
  const logout = vi.fn()
  const api = {
    refresh: async () => session().data,
    changePassword: async () => {
      started.resolve()
      await reply.promise
      throw Object.assign(new Error(), { code: 'OUTCOME_UNKNOWN' })
    },
    logout,
  }
  const tab = defineAuthStore(browserSession, api)(createPinia())
  await tab.start()
  const quota = exhaustStorage()
  try {
    const changing = tab.changePassword(passwordFields)
    await started.promise
    const signingOut = tab.logout()
    reply.resolve()
    await expect(changing).rejects.toMatchObject({ code: 'OUTCOME_UNKNOWN' })
    await signingOut
    expect(logout).toHaveBeenCalledTimes(1)
    expect(tab.phase).toBe('signed-out')
    expect(tab.reason).toBe('PASSWORD_UNCERTAIN')
    expect(localStorage.getItem('zl_pending_logout')).toBe('0')
  } finally {
    quota.mockRestore()
    tab.$dispose()
  }
})

it('keeps a visible sign-out retry after switching away and back', async () => {
  const group = browser()
  group.respond = () => session()
  const tab = group.tab()
  const { root, router } = mount(tab)
  await router.isReady()
  group.respond = () => null
  await tab.store.logout()
  tab.events.resume()
  await nextTick()
  expect(root.textContent).toContain('Retry sign out')
  tab.store.$dispose()
})

it('warns the owner to check the result of an uncertain write', async () => {
  const group = browser()
  group.respond = () => session()
  const tab = group.tab()
  const { root, router } = mount(tab)
  await router.isReady()
  group.respond = () => null
  await expect(tab.http.post('/admin/links')).rejects.toMatchObject({ code: 'OUTCOME_UNKNOWN' })
  await nextTick()
  expect(root.textContent).toContain('check before submitting again')
  expect(root.textContent).not.toContain('Private data')
  tab.store.$dispose()
})

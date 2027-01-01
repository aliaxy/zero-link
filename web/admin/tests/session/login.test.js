// @vitest-environment jsdom
import { expect, it, vi } from 'vitest'
import { createApp, nextTick } from 'vue'
import ElementPlus from 'element-plus'
import LoginView from '@/views/LoginView.vue'
import { browser, deferred, deny, session } from './harness'

it('submits the real form once, clears a rejected password and allows a corrected login', async () => {
  const group = browser()
  const tab = group.tab()
  await tab.store.start()
  const first = deferred()
  group.respond = () => first.promise
  const root = document.createElement('div')
  document.body.appendChild(root)
  const app = createApp(LoginView).use(tab.pinia).use(ElementPlus)
  app.mount(root)
  try {
    const [username, password] = root.querySelectorAll('input')
    const submit = root.querySelector('button[type="submit"]')
    function fill(input, value) {
      input.value = value
      input.dispatchEvent(new Event('input', { bubbles: true }))
    }
    fill(username, 'owner')
    fill(password, 'incorrect')
    await nextTick()
    submit.click()
    root.querySelector('form').requestSubmit()
    await vi.waitFor(() => expect(group.count('/admin/login')).toBe(1))
    first.resolve(deny(401, 'INVALID_CREDENTIALS'))
    await vi.waitFor(() => expect(root.textContent).toContain('Incorrect username or password'))
    expect(username.value).toBe('owner')
    expect(password.value).toBe('')
    expect(group.count('/admin/login')).toBe(1)
    group.respond = () => session()
    fill(password, 'corrected')
    await nextTick()
    submit.click()
    await vi.waitFor(() => expect(tab.store.isLoggedIn).toBe(true))
    expect(group.count('/admin/login')).toBe(2)
    expect(root.querySelector('[role="alert"]')).toBeNull()
  } finally {
    app.unmount()
    tab.store.$dispose()
    root.remove()
  }
})

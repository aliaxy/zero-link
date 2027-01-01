// @vitest-environment jsdom
import { afterEach, expect, it, vi } from 'vitest'
import { createApp, nextTick } from 'vue'
import { createMemoryHistory } from 'vue-router'
import ElementPlus from 'element-plus'
import { Link, SwitchButton } from '@element-plus/icons-vue'
import App from '@/App.vue'
import { createAdminRouter } from '@/router'
import { deferred, deny, ok, passwordFields, signedIn } from './harness'

vi.mock('@/views/LinksView.vue', () => ({ default: { render: () => 'Private links' } }))

let app, tab
afterEach(() => {
  app?.unmount()
  tab?.store.$dispose()
  document.body.replaceChildren()
})

async function openDialog() {
  document.querySelector('.password-btn').click()
  await vi.waitFor(() => expect(document.querySelectorAll('[role="dialog"] input')).toHaveLength(3))
}

async function mount() {
  const { group, tabs } = await signedIn()
  tab = tabs[0]
  const router = createAdminRouter(tab.store, createMemoryHistory())
  const root = document.createElement('div')
  document.body.appendChild(root)
  app = createApp(App).use(tab.pinia).use(router).use(ElementPlus)
  app.component('Link', Link).component('SwitchButton', SwitchButton)
  app.mount(root)
  await router.push('/links')
  await vi.waitFor(() => expect(document.body.textContent).toContain('Private links'))
  await openDialog()
  return { group, router }
}

const inputs = () => [...document.querySelectorAll('[role="dialog"] input')]
const button = () => document.querySelector('[role="dialog"] button[type="submit"]')
async function fill({ current, replacement }, confirm = replacement) {
  const values = [current, replacement, confirm]
  inputs().forEach((input, index) => {
    input.value = values[index]
    input.dispatchEvent(new Event('input', { bubbles: true }))
  })
  await nextTick()
}

it('rejects missing, mismatched and oversized values locally and clears on cancel', async () => {
  const { group } = await mount()
  button().click()
  await nextTick()
  expect(document.body.textContent).toContain('Fill in all three fields')
  await fill(passwordFields(), 'mismatch')
  button().click()
  await nextTick()
  expect(document.body.textContent).toContain('do not match')
  await fill({ ...passwordFields(), replacement: '界'.repeat(25) })
  button().click()
  await nextTick()
  expect(document.body.textContent).toContain('72 bytes')
  expect(group.calls).toHaveLength(0)
  document.querySelector('.actions button[type="button"]').click()
  await vi.waitFor(() => expect(inputs()).toHaveLength(0))
  await openDialog()
  expect(inputs().every((field) => field.value === '')).toBe(true)
  expect(document.body.textContent).not.toContain('72 bytes')
})

it('keeps the session on a wrong password and never includes credentials in feedback', async () => {
  const { group } = await mount()
  await fill(passwordFields())
  group.respond = () => deny(403, 'CURRENT_PASSWORD_INVALID')
  button().click()
  await vi.waitFor(() => expect(document.body.textContent).toContain('current password is incorrect'))
  expect(inputs()[0].value === '').toBe(true)
  expect(tab.store.isLoggedIn).toBe(true)
  expect(group.calls).toHaveLength(1)
  const surfaces = [group.marker, tab.pinia.state.value, tab.notifications, document.body.textContent]
  const exposed = Object.values(passwordFields()).some((value) => JSON.stringify(surfaces).includes(value))
  expect(exposed).toBe(false)
})

it.each([
  [ok(), 'Password changed. Sign in again'],
  [null, 'We couldn’t confirm the change'],
])('sends one change, removes private data and explains the result at login (%#)', async (response, text) => {
  const { group, router } = await mount()
  const pending = deferred()
  group.respond = () => pending.promise
  await fill(passwordFields())
  button().click()
  document.querySelector('[role="dialog"] form').requestSubmit()
  await vi.waitFor(() => expect(group.count('/admin/password')).toBe(1))
  pending.resolve(response)
  await vi.waitFor(() => expect(document.body.textContent).toContain(text))
  expect(router.currentRoute.value.name).toBe('login')
  expect(document.body.textContent).not.toContain('Private links')
  expect(inputs()).toHaveLength(0)
  expect(group.calls).toHaveLength(1)
})

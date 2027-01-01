import { afterEach, expect, it, vi } from 'vitest'
import contract from '../../../../tests/integration/testdata/session.json'
import { browser, expired, ok } from './harness'

afterEach(() => vi.useRealTimers())

it('uses the shared HTTP contract for login and rotation', async () => {
  vi.useFakeTimers()
  vi.setSystemTime(new Date('2030-01-01T00:00:00Z'))
  const group = browser()
  const tab = group.tab()
  await tab.store.start()
  group.calls = []
  const rotated = structuredClone(contract)
  rotated.data.access_token = 'rotated-fixture'
  const reply = (data) => ({ status: 200, headers: {}, data })
  group.respond = (call, bearer) => {
    if (call.url === '/admin/login') return reply(contract)
    if (call.url === '/admin/refresh') return reply(rotated)
    if (bearer === 'Bearer ' + contract.data.access_token) return expired()
    return ok({ authorized: bearer === 'Bearer ' + rotated.data.access_token })
  }
  await tab.store.login('owner', 'fixture')
  expect(tab.store.admin).toEqual({ id: 1, username: 'owner' })
  await expect(tab.http.get('/admin/profile')).resolves.toEqual({ authorized: true })
  expect(group.calls.map((call) => call.url)).toEqual([
    '/admin/login', '/admin/profile', '/admin/refresh', '/admin/profile',
  ])
  expect(group.calls[2]).toMatchObject({ csrf: '1', bearer: false, body: false })
  expect(JSON.stringify(contract).includes('refresh_token')).toBe(false)
  tab.store.$dispose()
})

import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { after, deferred, deny, expired, ok, passwordFields, session, signedIn } from './harness'

beforeEach(() => vi.useFakeTimers())
afterEach(() => vi.useRealTimers())

it('sends one foreground PATCH and ends the login in every tab and on reload', async () => {
  const { group, tabs } = await signedIn(2)
  let contractMatches = false
  group.respond = (_, bearer, data) => {
    const body = JSON.parse(data)
    const { current, replacement } = passwordFields()
    contractMatches = bearer === 'Bearer original' && body.old_password === current
      && body.new_password === replacement && Object.keys(body).length === 2
    return ok()
  }
  await tabs[0].store.changePassword(passwordFields)
  expect(contractMatches).toBe(true)
  expect(group.calls).toMatchObject([{ url: '/admin/password', method: 'patch', foreground: 'foreground' }])
  const reloaded = group.tab()
  await reloaded.store.start()
  for (const tab of [...tabs, reloaded]) {
    expect(tab.store.phase).toBe('signed-out')
    expect(tab.store.admin).toBeNull()
    expect(tab.store.reason).toBe('PASSWORD_CHANGED')
    expect(() => tab.store.authorize()).toThrow('SESSION_CHANGED')
  }
  expect(group.count('/admin/refresh')).toBe(0)
  expect(group.sent).toEqual(['sync'])
})

it('ignores delayed refresh broadcasts and activity after a password change', async () => {
  const { group, tabs: [a, b] } = await signedIn(2)
  group.hold = true
  group.respond = (call) => {
    if (call.url === '/admin/refresh') return session('rotated')
    if (call.url === '/admin/password') return ok()
    return call.replay ? ok({}, { 'x-zero-link-idle-expires-at': after(50000) }) : expired()
  }
  await a.http.get('/admin/profile')
  expect(group.sent).toContain('grant')
  await a.store.changePassword(passwordFields)
  expect(() => b.store.authorize()).toThrow('SESSION_CHANGED')
  group.flush()
  expect([a, b].every((tab) => !tab.store.isLoggedIn)).toBe(true)
  expect(group.count('/admin/refresh')).toBe(1)
})

async function pendingChange(otherResponse) {
  const { group, tabs: [a, b] } = await signedIn(2)
  const pending = deferred()
  const started = deferred()
  group.respond = (call) => {
    if (call.url !== '/admin/password') return otherResponse
    started.resolve()
    return pending.promise
  }
  const changing = a.store.changePassword(passwordFields)
  await started.promise
  return { group, a, b, pending, changing }
}

it('a refresh queued during the change cannot run after revocation', async () => {
  const { group, b, pending, changing } = await pendingChange(expired())
  const read = b.http.get('/admin/profile')
  const result = expect(read).rejects.toMatchObject({ code: 'SESSION_CHANGED' })
  await vi.advanceTimersByTimeAsync(1)
  pending.resolve(ok())
  await changing
  await result
  expect(group.count('/admin/refresh')).toBe(0)
  expect(b.store.phase).toBe('signed-out')
})

it('renews only after releasing the lock on access expiry and never repeats the PATCH', async () => {
  const { group, tabs: [a] } = await signedIn()
  group.respond = (call) => call.url === '/admin/refresh' ? session('rotated') : expired()
  await expect(a.store.changePassword(passwordFields)).rejects.toMatchObject({ code: 'RETRY_WRITE' })
  expect(group.calls.map((call) => call.url)).toEqual(['/admin/password', '/admin/refresh'])
  expect(a.store.isLoggedIn).toBe(true)
})

it.each([
  null, deny(503, 'OUTCOME_UNKNOWN'), deny(502, 'UNKNOWN'), { status: 200, data: {}, headers: {} },
  { status: 403, data: '<html>Gateway</html>', headers: {} }, deny(401, 'UNKNOWN'),
  deny(400, 'CURRENT_PASSWORD_INVALID'), deny(429, 'UNKNOWN'),
])(
  'an ambiguous change requires a credentials check even after reload (%#)', async (result) => {
    const { group, tabs: [a, b] } = await signedIn(2)
    group.respond = () => result
    await expect(a.store.changePassword(passwordFields)).rejects.toMatchObject({ code: 'OUTCOME_UNKNOWN' })
    const tab = group.tab()
    await tab.store.start()
    for (const { store } of [a, b, tab]) {
      expect(store.phase).toBe('signed-out')
      expect(store.reason).toBe('PASSWORD_UNCERTAIN')
    }
    expect(group.calls).toHaveLength(1)
    group.respond = () => session('verified')
    await tab.store.login('owner', passwordFields().replacement)
    expect(tab.store.isLoggedIn).toBe(true)
    expect(group.calls.map((call) => call.url)).toEqual(['/admin/password', '/admin/login'])
  },
)

it('an interrupted change blocks silent recovery even if a protected request paused the session', async () => {
  const { group, tabs: [a] } = await signedIn()
  // Simulate the issuing tab closing after dispatch, before a concurrent request fails.
  group.changing = true
  group.respond = () => deny(503, 'SERVICE_UNAVAILABLE')
  await expect(a.http.get('/admin/profile')).rejects.toMatchObject({ status: 503 })
  expect(group.marker.kind).toBe('paused')
  await a.store.retry()
  const reloaded = group.tab()
  await reloaded.store.start()
  expect(a.store.reason).toBe('PASSWORD_UNCERTAIN')
  expect(reloaded.store.reason).toBe('PASSWORD_UNCERTAIN')
  expect(group.count('/admin/refresh')).toBe(0)
})

it('a confirmed pre-commit outage allows explicit recovery without resubmitting', async () => {
  const { group, tabs: [a] } = await signedIn()
  group.respond = () => deny(503, 'SERVICE_UNAVAILABLE')
  await expect(a.store.changePassword(passwordFields)).rejects.toMatchObject({ status: 503 })
  expect(a.store.phase).toBe('temporary-failure')
  group.respond = () => session()
  await a.store.retry()
  expect(a.store.isLoggedIn).toBe(true)
  expect(group.count('/admin/password')).toBe(1)
})

it('logout intent takes precedence over a successful password response', async () => {
  const { group, a, b, pending, changing } = await pendingChange(ok())
  const logout = b.store.logout()
  expect(group.pending).toBe(true)
  pending.resolve(ok())
  await Promise.all([changing, logout])
  expect(group.pending).toBe(false)
  expect(group.count('/admin/logout')).toBe(1)
  expect([a, b].every((tab) => !tab.store.isLoggedIn)).toBe(true)
})

it('keeps the uncertainty warning when sign-out overlaps a lost password response', async () => {
  const { group, a, b, pending, changing } = await pendingChange(ok())
  const logout = b.store.logout()
  pending.resolve(null)
  await expect(changing).rejects.toMatchObject({ code: 'OUTCOME_UNKNOWN' })
  await logout
  const reloaded = group.tab()
  await reloaded.store.start()
  for (const tab of [a, b, reloaded]) {
    expect(tab.store.phase).toBe('signed-out')
    expect(tab.store.reason).toBe('PASSWORD_UNCERTAIN')
  }
  expect(group.pending || group.changing).toBe(false)
  expect(group.calls.map((call) => call.url)).toEqual(['/admin/password', '/admin/logout'])
})

import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { after, browser, deferred, deny, expired, invalid, ok, passwordFields, session, signedIn } from './harness'

beforeEach(() => {
  vi.useFakeTimers()
  vi.setSystemTime(new Date('2026-06-17T07:45:00Z'))
})
afterEach(() => vi.useRealTimers())

it('restores from a cookie without credentials in storage or a foreground signal', async () => {
  const group = browser()
  const a = group.tab()
  group.respond = () => session()
  await Promise.all([a.store.start(), a.store.start()])
  expect(a.store.admin?.username).toBe('owner')
  expect(group.calls).toEqual([{
    method: 'post', url: '/admin/refresh', csrf: '1', foreground: undefined,
    bearer: false, body: false, replay: false,
  }])
  expect(JSON.stringify([a.store.$state, group.marker])).not.toContain('test-access')
  expect(Object.keys(group.marker).sort()).toEqual(['epoch', 'kind', 'rev'])
  a.store.$dispose()
  const b = group.tab()
  const restoring = b.store.start()
  await vi.advanceTimersByTimeAsync(250)
  await restoring
  expect(b.store.isLoggedIn).toBe(true)
  expect(group.count('/admin/refresh')).toBe(2)
  expect(group.calls.every((call) => !call.foreground)).toBe(true)
})

it('performs one cold recovery across two tabs', async () => {
  const group = browser()
  const a = group.tab()
  const b = group.tab()
  group.respond = () => session()
  await Promise.all([a.store.start(), b.store.start()])
  expect(group.calls).toHaveLength(1)
  expect(a.store.epoch).toBe(b.store.epoch)
  expect(b.store.admin?.id).toBe(1)
})

it.each([
  { access_token: undefined, token: 'legacy' }, { access_token: 'undefined' },
  { access_token: '' }, { admin: null }, { admin: { id: 0, username: 'owner' } },
  { admin: { id: 1, username: '' } }, { access_token_expires_at: 'bad' },
  { absolute_expires_at: '2020-01-01T00:00:00Z' }, { refresh_token: 'legacy' },
])('rejects a malformed login result (%#)', async (bad) => {
  const group = browser()
  const { store } = group.tab()
  await store.start()
  group.respond = () => session('fixture', bad)
  await expect(store.login('owner', 'fixture')).rejects.toMatchObject({ code: 'INVALID_RESPONSE' })
  expect(store.admin).toBeNull()
  expect(store.isLoggedIn).toBe(false)
  expect(group.sent).not.toContain('grant')
})

it.each([[401, 'INVALID_CREDENTIALS'], [429, 'RATE_LIMITED'], [503, 'SERVICE_UNAVAILABLE']])(
  'never refreshes a login error %s %s', async (status, code) => {
    const group = browser()
    const { store } = group.tab()
    await store.start()
    group.calls = []
    group.respond = () => deny(status, code)
    await expect(store.login('owner', 'fixture')).rejects.toMatchObject({ code })
    expect(group.calls).toHaveLength(1)
    expect(group.calls[0]).toMatchObject({ url: '/admin/login', csrf: '1', bearer: false })
    expect(store.phase).toBe('signed-out')
  },
)

it.each([[403, 'CURRENT_PASSWORD_INVALID'], [401, 'INVALID_CREDENTIALS'], [429, 'RATE_LIMITED']])(
  'keeps the current login without recursive renewal for %s %s', async (status, code) => {
    const { group, tabs: [a] } = await signedIn()
    group.respond = () => deny(status, code)
    await expect(a.store.changePassword(passwordFields)).rejects.toMatchObject({ code })
    expect(group.count('/admin/refresh')).toBe(0)
    expect(a.store.isLoggedIn).toBe(true)
  },
)

it.each(['UNAUTHENTICATED', 'SESSION_INVALID'])('clears all tabs on %s', async (code) => {
  const { group, tabs } = await signedIn(2)
  group.respond = () => deny(401, code)
  await expect(tabs[0].http.get('/admin/profile')).rejects.toMatchObject({ code })
  expect(group.count('/admin/refresh')).toBe(0)
  for (const tab of tabs) {
    expect(tab.store.phase).toBe('signed-out')
    expect(tab.store.admin).toBeNull()
    await expect(tab.http.get('/admin/profile')).rejects.toMatchObject({ code: 'SESSION_CHANGED' })
  }
  expect(group.calls).toHaveLength(1)
})

it.each([null, deny(503, 'OUTCOME_UNKNOWN'), deny(502, 'BAD_GATEWAY'), ok({})])(
  'locks out ambiguous rotation even across reload (%#)', async (outcome) => {
    const { group, tabs: [a, b] } = await signedIn(2)
    group.respond = (call) => call.url === '/admin/refresh' ? outcome : expired()
    await expect(a.http.get('/admin/links')).rejects.toBeTruthy()
    const reloaded = group.tab()
    await reloaded.store.start()
    for (const tab of [a, b, reloaded]) {
      expect(tab.store.phase).toBe('signed-out')
      expect(tab.store.reason).toBe('OUTCOME_UNKNOWN')
    }
    expect(group.count('/admin/refresh')).toBe(1)
  },
)

it('treats an abandoned rotation as ambiguous on startup', async () => {
  const group = browser()
  group.marker = { kind: 'rotating', epoch: 'old', rev: 'lost' }
  const a = group.tab()
  await a.store.start()
  expect(a.store.phase).toBe('signed-out')
  expect(a.store.reason).toBe('OUTCOME_UNKNOWN')
  expect(group.calls).toHaveLength(0)
})

it.each([[429, 'RATE_LIMITED'], [503, 'SERVICE_UNAVAILABLE']])(
  'pauses all tabs on confirmed pre-consumption failure %s and permits explicit retry', async (status, code) => {
    const { group, tabs } = await signedIn(2)
    group.respond = (call) => call.url === '/admin/refresh' ? deny(status, code) : expired()
    await Promise.allSettled(tabs.map(({ http }) => http.get('/admin/profile')))
    const c = group.tab()
    await c.store.start()
    expect([...tabs, c].every((tab) => tab.store.phase === 'temporary-failure')).toBe(true)
    expect([...tabs, c].every((tab) => tab.store.reason === code)).toBe(true)
    expect(group.count('/admin/refresh')).toBe(1)
    group.respond = () => session('retry')
    await c.store.retry()
    expect([...tabs, c].every((tab) => tab.store.isLoggedIn)).toBe(true)
    expect(group.count('/admin/refresh')).toBe(2)
  },
)

it('protects paused pages on 503 and blocks credentialed cross-origin requests', async () => {
  const { group, tabs: [a] } = await signedIn()
  await expect(a.http.get('https://example.org/admin/links')).rejects.toMatchObject({ code: 'INVALID_TARGET' })
  group.respond = () => deny(503, 'SERVICE_UNAVAILABLE')
  await expect(a.http.get('/admin/links')).rejects.toMatchObject({ status: 503 })
  expect(a.store.phase).toBe('temporary-failure')
  await expect(a.http.post('/admin/links')).rejects.toMatchObject({ code: 'SESSION_CHANGED' })
  expect(group.calls).toHaveLength(1)
})

it('persists pending logout across reloads and resolves it before login or recovery', async () => {
  const { group, tabs: [a, b] } = await signedIn(2)
  group.respond = () => null
  await a.store.logout()
  expect(b.store.phase).toBe('pending-logout')
  expect(group.pending).toBe(true)
  a.store.$dispose()
  b.store.$dispose()
  const reloaded = group.tab()
  await reloaded.store.start()
  await expect(reloaded.store.login('owner', 'fixture')).rejects.toMatchObject({ code: 'SESSION_CHANGED' })
  expect(reloaded.store.phase).toBe('pending-logout')
  group.respond = () => ok()
  await reloaded.events.online()
  expect(group.pending).toBe(false)
  expect(reloaded.store.phase).toBe('signed-out')
  expect(group.calls.every((c) => c.url === '/admin/logout' && c.csrf === '1' && !c.bearer && !c.body)).toBe(true)
  const fresh = group.tab()
  await fresh.store.start()
  expect(fresh.store.phase).toBe('signed-out')
  expect(group.count('/admin/refresh')).toBe(0)
})

it('keeps logout pending until an explicit OK response', async () => {
  const { group, tabs: [a] } = await signedIn()
  group.respond = () => ({ status: 200, data: {} })
  await a.store.logout()
  expect(group.pending).toBe(true)
  expect(a.store.phase).toBe('pending-logout')
})

it('ignores delayed grants after a completed logout', async () => {
  const { group, tabs: [a, b] } = await signedIn(2)
  group.hold = true
  group.respond = (call) => call.url === '/admin/refresh' ? session('late')
    : call.url === '/admin/logout' ? ok() : call.replay ? ok('ok') : expired()
  await a.http.get('/admin/profile')
  await a.store.logout()
  group.flush()
  expect(b.store.admin).toBeNull()
  expect(b.store.phase).toBe('signed-out')
})

it('does not publish a pending login that finishes after sign-out', async () => {
  const group = browser()
  const a = group.tab()
  await a.store.start()
  const started = deferred()
  const login = deferred()
  group.respond = (call) => {
    if (call.url === '/admin/logout') return ok()
    started.resolve()
    return login.promise
  }
  const signingIn = a.store.login('owner', 'fixture')
  await started.promise
  const signingOut = a.store.logout()
  login.resolve(session())
  await expect(signingIn).rejects.toMatchObject({ code: 'SESSION_CHANGED' })
  await signingOut
  expect(group.sent).not.toContain('grant')
})

it('rechecks on return without extending idle and hides on the exact deadline', async () => {
  const { group, tabs: [a] } = await signedIn()
  group.respond = () => ok({ id: 1 })
  await vi.advanceTimersByTimeAsync(29000)
  await a.events.resume()
  expect(group.calls[0]).toMatchObject({ url: '/admin/profile', foreground: undefined })
  await vi.advanceTimersByTimeAsync(1000)
  expect(a.store.admin).toBeNull()
  expect(a.store.phase).toBe('signed-out')
})

it('shares server-confirmed activity but never extends the absolute deadline', async () => {
  const { group, tabs } = await signedIn(2)
  group.respond = () => ok({}, { 'x-zero-link-idle-expires-at': after(70000) })
  await tabs[0].http.get('/admin/links', { foreground: true })
  expect(group.calls[0].foreground).toBe('foreground')
  await vi.advanceTimersByTimeAsync(59999)
  expect(tabs.every((a) => a.store.isLoggedIn)).toBe(true)
  await vi.advanceTimersByTimeAsync(1)
  expect(tabs.every((a) => !a.store.isLoggedIn)).toBe(true)
})

it.each([
  null, deny(502, 'BAD_GATEWAY'), deny(503, 'OUTCOME_UNKNOWN'), deny(503, 'SERVICE_UNAVAILABLE'),
  { status: 200, headers: {}, data: '<html>Gateway</html>' },
  { status: 200, headers: {}, data: {} }, ok({}), ok({ id: 0 }),
])(
  'warns about uncertain writes without retrying (%#)', async (outcome) => {
    const { group, tabs: [a] } = await signedIn()
    group.respond = () => outcome
    await expect(a.http.post('/admin/links')).rejects.toMatchObject({ code: 'OUTCOME_UNKNOWN' })
    expect(a.store.reason).toBe('OUTCOME_UNKNOWN')
    expect(a.store.phase).toBe('temporary-failure')
    expect(group.calls).toHaveLength(1)
  },
)

it('a new tab cannot undo a protected 503 pause by requesting an old grant', async () => {
  const { group, tabs: [a, b] } = await signedIn(2)
  group.hold = true
  b.events.receive({ type: 'request' })
  group.respond = () => deny(503, 'SERVICE_UNAVAILABLE')
  await expect(a.http.get('/admin/profile')).rejects.toMatchObject({ status: 503 })
  const c = group.tab()
  await c.store.start()
  group.flush()
  expect([a, b, c].every((tab) => tab.store.phase === 'temporary-failure')).toBe(true)
  expect(group.count('/admin/refresh')).toBe(0)
})

it('applies authenticated activity even when a business write returns conflict', async () => {
  const { group, tabs } = await signedIn(2)
  group.respond = () => ({
    ...deny(409, 'CONFLICT'),
    headers: { 'x-zero-link-idle-expires-at': after(50000) },
  })
  await expect(tabs[0].http.post('/admin/links', {}, { foreground: true })).rejects.toMatchObject({ status: 409 })
  await vi.advanceTimersByTimeAsync(31000)
  expect(tabs.every((tab) => tab.store.isLoggedIn)).toBe(true)
  await vi.advanceTimersByTimeAsync(19000)
  expect(tabs.every((tab) => !tab.store.isLoggedIn)).toBe(true)
})

it.each([-300000, 960000])('uses the response Date despite device clock skew of %i ms', async (offset) => {
  const group = browser()
  const tabs = [group.tab(), group.tab()]
  await Promise.all(tabs.map((tab) => tab.store.start()))
  const result = session()
  result.headers.date = new Date().toUTCString()
  vi.setSystemTime(Date.now() + offset)
  group.respond = async () => {
    await vi.advanceTimersByTimeAsync(5000)
    return result
  }
  await tabs[0].store.login('owner', 'fixture')
  // Five seconds in transit and 999 ms of HTTP Date precision are already spent.
  await vi.advanceTimersByTimeAsync(24000)
  expect(tabs.every((tab) => tab.store.isLoggedIn)).toBe(true)
  await vi.advanceTimersByTimeAsync(1)
  expect(tabs.every((tab) => !tab.store.isLoggedIn)).toBe(true)
})

it('accepts the link, deletion and statistics success envelopes', async () => {
  const { group, tabs: [a] } = await signedIn()
  group.respond = () => ok({ id: 1 })
  await expect(a.http.post('/admin/links')).resolves.toEqual({ id: 1 })
  await expect(a.http.patch('/admin/links/1')).resolves.toEqual({ id: 1 })
  group.respond = () => ({ status: 200, headers: {}, data: { code: 'SUCCESS', data: { pv: 1 } } })
  await expect(a.http.get('/admin/links/1/stats')).resolves.toEqual({ pv: 1 })
  group.respond = () => ok({ id: 1, deleted: true })
  await expect(a.http.delete('/admin/links/1')).resolves.toMatchObject({ deleted: true })
  expect(a.notifications).toHaveLength(0)
})

import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { deferred, deny, expired, invalid, ok, session, signedIn } from './harness'

beforeEach(() => vi.useFakeTimers())
afterEach(() => vi.useRealTimers())

it('coordinates ten expired responses across two tabs and never replays a write', async ({ task }) => {
  const { group, tabs } = await signedIn(2)
  const barrier = deferred()
  let queued = 0
  group.respond = async (call, authorization) => {
    if (call.url === '/admin/refresh') return session('replacement')
    if (authorization === 'Bearer replacement') return ok({ accepted: true })
    if (++queued === 10) barrier.resolve()
    await barrier.promise
    return expired()
  }

  const batch = Array.from({ length: 10 }, (_, i) => {
    const http = tabs[i % 2].http
    return i < 8 ? http.get('/admin/links/' + i) : http.patch('/admin/links/' + i, { title: 'test' })
  })
  const results = await Promise.allSettled(batch)
  const replays = group.calls.filter((call) => call.replay)
  task.meta.concurrency = {
    expired: queued,
    refreshes: group.count('/admin/refresh'),
    query_replays: replays.filter((call) => call.method === 'get').length,
    write_replays: replays.filter((call) => call.method !== 'get').length,
  }
  expect(task.meta.concurrency).toEqual({ expired: 10, refreshes: 1, query_replays: 8, write_replays: 0 })
  expect(results.slice(0, 8).every((r) => r.value?.accepted)).toBe(true)
  expect(results.slice(8).map((r) => r.reason?.code)).toEqual(['RETRY_WRITE', 'RETRY_WRITE'])
  for (let i = 0; i < 10; i++) expect(group.count('/admin/links/' + i)).toBe(i < 8 ? 2 : 1)
  expect(tabs.every((tab) => tab.notifications[0]?.includes('submit again'))).toBe(true)
})

async function delayedRotation() {
  const { group, tabs: [a, b] } = await signedIn(2)
  group.hold = true
  group.respond = (call) => call.url === '/admin/refresh' ? session('rotated')
    : call.replay ? ok('done') : expired()
  return { group, b, requests: [a.http.get('/admin/profile'), b.http.get('/admin/profile')] }
}

it('waits for a delayed broadcast after acquiring the lock', async () => {
  const { group, requests } = await delayedRotation()
  const both = Promise.all(requests)
  await vi.advanceTimersByTimeAsync(10)
  expect(group.count('/admin/refresh')).toBe(1)
  group.flush()
  await expect(both).resolves.toEqual(['done', 'done'])
  expect(group.count('/admin/refresh')).toBe(1)
})

it('does not repeat a consumed rotation if the peer result never arrives', async () => {
  const { group, requests, b } = await delayedRotation()
  const both = Promise.allSettled(requests)
  await vi.advanceTimersByTimeAsync(250)
  expect((await both).filter((r) => r.status === 'fulfilled')).toHaveLength(1)
  expect(group.count('/admin/refresh')).toBe(1)
  expect(b.store.phase).toBe('temporary-failure')
})

it('uses the new generation on a late 401 and stops after one retry', async () => {
  const { group, tabs: [a] } = await signedIn()
  const late = deferred()
  group.respond = (call) => {
    if (call.url === '/admin/refresh') return session('replacement')
    if (call.url === '/admin/profile' && !call.replay) return late.promise
    return expired()
  }
  const query = a.http.get('/admin/profile')
  await expect(a.http.get('/admin/links')).rejects.toMatchObject({ code: 'ACCESS_EXPIRED' })
  late.resolve(expired())
  await expect(query).rejects.toMatchObject({ code: 'ACCESS_EXPIRED' })
  expect(group.count('/admin/refresh')).toBe(1)
  expect(group.count('/admin/profile')).toBe(2)
  expect(group.count('/admin/links')).toBe(2)
})

it('locks both tabs during refresh and never broadcasts its late credential after logout', async () => {
  const { group, tabs: [a, b] } = await signedIn(2)
  const rotation = deferred()
  const started = deferred()
  group.respond = (call) => {
    if (call.url === '/admin/logout') return ok()
    if (call.url === '/admin/refresh') { started.resolve(); return rotation.promise }
    return expired()
  }
  const request = a.http.get('/admin/profile')
  await started.promise
  const logout = b.store.logout()
  await Promise.resolve()
  expect(a.store.phase).toBe('pending-logout')
  expect(b.store.admin).toBeNull()
  expect(group.count('/admin/logout')).toBe(0)
  rotation.resolve(session('late'))
  await expect(request).rejects.toMatchObject({ code: 'SESSION_CHANGED' })
  await logout
  expect(group.sent).not.toContain('grant')
  expect(group.count('/admin/logout')).toBe(1)
  expect(a.store.phase).toBe('signed-out')
})

it.each([ok('stale'), expired(), invalid(), deny(503, 'SERVICE_UNAVAILABLE')])(
  'discards a delayed protected result after a new login (%#)', async (response) => {
    const { group, tabs: [a, b] } = await signedIn(2)
    group.hold = true
    const late = deferred()
    group.respond = (call) => {
      if (call.url === '/admin/logout') return ok()
      if (call.url === '/admin/login') return session('new', { admin: { id: 2, username: 'new' } })
      if (call.url === '/admin/refresh') return session('old-rotation')
      if (call.url === '/admin/links') return call.replay ? ok('done') : expired()
      return late.promise
    }
    const query = b.http.get('/admin/profile')
    await a.http.get('/admin/links')
    await a.store.logout()
    await a.store.login('new', 'fixture')
    late.resolve(response)
    await expect(query).rejects.toMatchObject({ code: 'SESSION_CHANGED' })
    group.flush()
    expect(b.store.admin?.username).toBe('new')
    expect(group.count('/admin/refresh')).toBe(1)
  },
)

it('an authoritative revocation defeats an already-committed rotation delivered late', async () => {
  const { group, tabs: [a, b] } = await signedIn(2)
  const deferredGrant = deferred()
  const started = deferred()
  group.respond = (call) => {
    if (call.url === '/admin/refresh') { started.resolve(); return deferredGrant.promise }
    return call.url === '/admin/profile' ? invalid() : expired()
  }
  const query = a.http.get('/admin/links')
  await started.promise
  await expect(b.http.get('/admin/profile')).rejects.toMatchObject({ code: 'SESSION_INVALID' })
  deferredGrant.resolve(session('too-late'))
  await expect(query).rejects.toMatchObject({ code: 'SESSION_CHANGED' })
  expect(group.sent).not.toContain('grant')
  expect([a, b].every((tab) => tab.store.phase === 'signed-out')).toBe(true)
})

it.each(['get', 'post'])('drops stale %s data and activity after a same-login rotation', async (method) => {
  const { group, tabs: [a, b] } = await signedIn(2)
  const delayed = deferred()
  group.respond = (call) => {
    if (call.url === '/admin/links') return delayed.promise
    if (call.url === '/admin/refresh') return session('new-generation')
    return call.replay ? ok([]) : expired()
  }
  const result = a.http[method]('/admin/links')
  await b.http.get('/admin/profile')
  delayed.resolve(ok({ id: 1 }, { 'x-zero-link-idle-expires-at': '2099-01-01T00:00:00Z' }))
  await expect(result).rejects.toMatchObject({ code: 'SESSION_CHANGED' })
  expect(group.sent).not.toContain('activity')
  if (method === 'post') expect(a.notifications[0]).toContain('Check the current state')
  else expect(a.notifications).toHaveLength(0)
})

async function pauseIfNeeded(group, tab, phase) {
  if (phase !== 'paused') return
  group.respond = () => deny(503, 'SERVICE_UNAVAILABLE')
  await expect(tab.http.get('/admin/profile')).rejects.toMatchObject({ status: 503 })
}

it.each(['active', 'paused'])('a stale tab cannot sign out a newer %s login', async (phase) => {
  const { group, tabs: [a, b] } = await signedIn(2)
  group.hold = true
  group.respond = (call) => call.url === '/admin/logout' ? ok() : session('second')
  await a.store.logout()
  await a.store.login('owner', 'fixture')
  await pauseIfNeeded(group, a, phase)
  await b.store.logout()
  expect(group.count('/admin/logout')).toBe(1)
  expect(group.pending).toBe(false)
  expect(group.marker.kind).toBe(phase)
})

it.each(['active', 'paused'])('a stale login form cannot overwrite another tab’s %s login', async (phase) => {
  const { group, tabs: [a, b] } = await signedIn(2)
  group.respond = () => ok()
  await a.store.logout()
  group.hold = true
  group.respond = () => session('second')
  await a.store.login('owner', 'fixture')
  await pauseIfNeeded(group, a, phase)
  group.respond = () => deny(401, 'INVALID_CREDENTIALS')
  await expect(b.store.login('owner', 'wrong')).rejects.toMatchObject({ code: 'SESSION_CHANGED' })
  expect(group.count('/admin/login')).toBe(1)
  expect(group.marker.kind).toBe(phase)
})

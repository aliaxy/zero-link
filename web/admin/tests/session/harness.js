import axios from 'axios'
import { createPinia } from 'pinia'
import { defineAuthStore } from '@/stores/auth'
import { createSessionApi } from '@/api/auth'
import { installSession } from '@/api/http'

export function deferred() {
  let resolve
  const promise = new Promise((done) => { resolve = done })
  return { promise, resolve }
}

export function ok(data, headers = {}) {
  return { status: 200, headers, data: { code: 'OK', data } }
}

export function deny(status, code) {
  return { status, headers: {}, data: { code } }
}

export const expired = () => deny(401, 'ACCESS_EXPIRED')
export const invalid = () => deny(401, 'SESSION_INVALID')
export const after = (ms) => new Date(Date.now() + ms).toISOString()

export function session(token = 'test-access', overrides = {}) {
  return ok({
    admin: { id: 1, username: 'owner' },
    access_token: token,
    access_token_expires_at: after(10000),
    idle_expires_at: after(30000),
    absolute_expires_at: after(60000),
    ...overrides,
  })
}

// Each tab has its own Pinia and two real Axios instances. Only transport,
// the clock and the browser primitives are simulated.
export function browser() {
  let sequence = 0
  let tail = Promise.resolve()
  const tabs = new Set()
  const delayed = []
  const shared = {
    pending: false,
    changing: false,
    marker: null,
    hold: false,
    calls: [],
    sent: [],
    respond: () => invalid(),
    count: (url) => shared.calls.filter((call) => call.url === url).length,
    flush: () => delayed.splice(0).forEach((deliver) => deliver()),
  }
  function tab() {
    const events = {}
    const env = {
      id: () => String(++sequence),
      now: () => Date.now(),
      lock(work) {
        const job = tail.then(work)
        tail = job.catch(() => {})
        return job
      },
      pending: () => shared.pending,
      changingPassword: () => shared.changing,
      markPasswordChange: (value) => { shared.changing = value },
      markPending: (value) => { shared.pending = value },
      read: () => shared.marker,
      write: (value) => { shared.marker = value },
      send(message) {
        shared.sent.push(message.type)
        for (const other of tabs) {
          if (other === events) continue
          const snapshot = structuredClone(message)
          const deliver = () => other.receive(snapshot)
          if (shared.hold) delayed.push(deliver)
          else queueMicrotask(deliver)
        }
      },
      listen(receive, sync, online, resume) {
        Object.assign(events, { receive, sync, online, resume })
        tabs.add(events)
        return () => tabs.delete(events)
      },
    }

    const adapter = async (config) => {
      const call = {
        method: config.method, url: config.url,
        foreground: config.headers.get('X-Zero-Link-Activity'),
        csrf: config.headers.get('X-Zero-Link-CSRF'),
        bearer: config.headers.has('Authorization'),
        body: config.data !== undefined,
        replay: !!config.replayed,
      }
      shared.calls.push(call)
      const result = await shared.respond(call, config.headers.get('Authorization'), config.data)
      if (!result) throw Object.assign(new Error('offline'), { config })
      if (result.status >= 400) throw { config, response: result }
      return { ...result, config }
    }
    const client = () => axios.create({ baseURL: '/api', adapter })
    const pinia = createPinia()
    const store = defineAuthStore(() => env, createSessionApi(client()))(pinia)
    const http = client()
    const notifications = []
    installSession(http, store, (text) => notifications.push(text))
    return { store, http, notifications, pinia, events }
  }
  return Object.assign(shared, { tab })
}

export function passwordFields() {
  return { current: 'fixture-before', replacement: 'fixture-after' }
}

export async function signedIn(count = 1) {
  const group = browser()
  const tabs = Array.from({ length: count }, group.tab)
  await Promise.all(tabs.map((tab) => tab.store.start()))
  group.respond = () => session('original')
  await tabs[0].store.login('owner', 'fixture')
  group.calls.length = 0
  group.sent.length = 0
  return { group, tabs }
}

const channelName = 'zero-link:admin:v1'
const markerKey = 'zl_session'
const pendingKey = 'zl_pending_logout'

// The durable marker contains a phase, random IDs and an optional public pause reason.
// Web Locks serialize cookie mutations. Pending logout can interrupt the lock holder.
export function browserSession() {
  try {
    const storage = window.localStorage
    for (const key of ['zl_token', 'zl_admin']) storage.removeItem(key)
    if (!navigator.locks?.request || !window.BroadcastChannel || !window.crypto?.randomUUID) {
      return null
    }
    storage.setItem('zl_storage_check', '1')
    storage.removeItem('zl_storage_check')
    const channel = new BroadcastChannel(channelName)
    return {
      now: Date.now,
      id: () => crypto.randomUUID(),
      lock: (work) => navigator.locks.request(channelName, work),
      read: () => {
        const raw = storage.getItem(markerKey)
        if (!raw) return null
        try {
          const marker = JSON.parse(raw)
          if (typeof marker?.epoch === 'string' && typeof marker.rev === 'string') return marker
        } catch { /* A damaged marker cannot authorize a rotation. */ }
        return { kind: 'blocked' }
      },
      write: (marker) => storage.setItem(markerKey, JSON.stringify(marker)),
      pending: () => storage.getItem(pendingKey) !== null,
      markPending: (pending) => {
        if (pending) storage.setItem(pendingKey, '1')
        else storage.removeItem(pendingKey)
      },
      send: (message) => channel.postMessage(message),
      listen: (receive, sync, online, resume) => {
        const controller = new AbortController()
        const options = { signal: controller.signal }
        channel.onmessage = ({ data }) => receive(data)
        window.addEventListener('storage', ({ key }) => {
          if (key === markerKey || key === pendingKey || key === null) sync()
        }, options)
        window.addEventListener('online', online, options)
        window.addEventListener('pageshow', (event) => {
          if (event.persisted) resume()
        }, options)
        document.addEventListener('visibilitychange', () => {
          if (document.visibilityState === 'visible') resume()
        }, options)
        return () => {
          controller.abort()
          channel.close()
        }
      },
    }
  } catch {
    return null
  }
}

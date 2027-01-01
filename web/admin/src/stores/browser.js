const channelName = 'zero-link:admin:v1'
const markerKey = 'zl_session'
const pendingKey = 'zl_pending_logout'
const passwordKey = 'zl_pending_password'
// Reserve room for two UUIDs, the phase and a public reason at login.
// JSON permits trailing spaces. Terminal states can replace the active
// marker even if other data has since consumed all available quota.
const markerSize = 160

// The durable marker contains a phase, random IDs and an optional public status code.
// Web Locks serialize cookie mutations. Pending logout can interrupt the lock holder.
export function browserSession() {
  try {
    const storage = window.localStorage
    for (const key of ['zl_token', 'zl_admin']) storage.removeItem(key)
    if (!navigator.locks?.request || !window.BroadcastChannel || !window.crypto?.randomUUID) {
      return null
    }
    // Allocate independent flags before granting access. Neither a full
    // origin nor a password outcome can erase a concurrent logout request.
    for (const key of [pendingKey, passwordKey]) {
      if (storage.getItem(key) === null) storage.setItem(key, '0')
    }
    const channel = new BroadcastChannel(channelName)
    function setFlag(key, enabled) {
      storage.setItem(key, enabled ? '1' : '0')
    }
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
      write: (marker) => storage.setItem(markerKey, JSON.stringify(marker).padEnd(markerSize)),
      pending: () => storage.getItem(pendingKey) === '1',
      markPending: (pending) => setFlag(pendingKey, pending),
      changingPassword: () => storage.getItem(passwordKey) === '1',
      markPasswordChange: (pending) => setFlag(passwordKey, pending),
      send: (message) => channel.postMessage(message),
      listen: (receive, sync, online, resume) => {
        const controller = new AbortController()
        const options = { signal: controller.signal }
        channel.onmessage = ({ data }) => receive(data)
        window.addEventListener('storage', ({ key }) => {
          if (key === markerKey || key === pendingKey || key === passwordKey || key === null) sync()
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

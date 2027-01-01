import { computed, onScopeDispose, ref } from 'vue'
import { defineStore } from 'pinia'
import { createSessionApi, parseGrant, SessionError } from '@/api/auth'
import { browserSession } from './browser'

const serverNow = (grant, localTime) => localTime + grant.clockOffset
const stale = () => new SessionError('SESSION_CHANGED')
const matches = (a, b) => a?.epoch === b?.epoch && a?.rev === b?.rev

export function defineAuthStore(platform = browserSession, api = createSessionApi()) {
  return defineStore('auth', () => {
    const env = platform()
    const phase = ref(env ? 'restoring' : 'unsupported')
    const reason = ref('')
    const admin = ref(null)
    const epoch = ref(null)
    const isLoggedIn = computed(() => phase.value === 'signed-in')
    // Keep credentials out of serializable Pinia state and persisted coordination IDs.
    let grant = null
    let timer, rotation, startup, logoutTask, peerReady
    let checkProfile
    let knownEpoch

    function hide(next, code = '') {
      clearTimeout(timer)
      grant = null
      admin.value = null
      epoch.value = null
      reason.value = code
      phase.value = next
      peerReady?.()
    }

    function mark(kind, session = env.id(), publicReason) {
      const marker = { kind, epoch: session, rev: env.id() }
      if (publicReason) marker.reason = publicReason
      env.write(marker)
      return marker
    }

    function scheduleExpiry() {
      clearTimeout(timer)
      const remaining = Math.min(grant.idle, grant.absolute) - serverNow(grant, env.now())
      if (remaining <= 0) {
        hide('signed-out', 'SESSION_INVALID')
        return
      }
      timer = setTimeout(scheduleExpiry, Math.min(remaining, 2147483647))
    }

    function accept(value) {
      if (!value || env.pending() || !matches(value, env.read())) return
      if (Math.min(value.idle, value.absolute) <= serverNow(value, env.now())) return
      knownEpoch = value.epoch
      grant = value
      epoch.value = value.epoch
      admin.value = value.admin
      phase.value = 'signed-in'
      reason.value = ''
      scheduleExpiry()
      peerReady?.()
    }

    function sync() {
      if (env.changingPassword()) void env.lock(checkInterruptedChange)
      if (env.pending()) return hide('pending-logout')
      const marker = env.read()
      if (!marker || marker.kind === 'out' || marker.kind === 'blocked') {
        const fallback = marker?.kind === 'blocked' ? 'OUTCOME_UNKNOWN' : ''
        return hide('signed-out', marker?.reason ?? fallback)
      }
      if (marker.kind === 'paused') {
        knownEpoch = marker.epoch
        return hide('temporary-failure', marker.reason)
      }
      if (grant && marker.epoch !== grant.epoch) hide('signed-out')
    }

    // The flag survives a closing tab, even if a concurrent request pauses
    // the session. Once the lock is free there is no PATCH left to await.
    function checkInterruptedChange() {
      if (env.changingPassword()) finishPasswordChange('PASSWORD_UNCERTAIN')
    }

    function withSessionLock(work) {
      return env.lock(() => {
        checkInterruptedChange()
        return work()
      })
    }

    function share() {
      if (grant && !env.pending() && matches(grant, env.read()) && grant.access > serverNow(grant, env.now())) {
        env.send({ type: 'grant', value: grant })
      }
    }

    function receive(message) {
      if (env.pending() || message?.type === 'sync') return sync()
      if (message?.type === 'request') return share()
      const value = message?.value
      if (message?.type === 'grant' && value && value.access > serverNow(value, env.now()) && env.read()?.kind === 'active') {
        if (!matches(value, grant)) accept(value)
      }
      if (message?.type === 'activity' && grant && matches(value, grant)) extend(value.idle)
    }

    function extend(idle) {
      if (Number.isFinite(idle) && idle > grant.idle) {
        grant.idle = idle
        scheduleExpiry()
      }
    }

    // A lock can become available before the previous holder's message arrives.
    // Request its in-memory result. A missed reply is never permission to replay a batch.
    function askPeer() {
      return new Promise((resolve) => {
        const timeout = setTimeout(() => peerReady?.(), 200)
        peerReady = () => {
          clearTimeout(timeout)
          peerReady = null
          resolve()
        }
        env.send({ type: 'request' })
      })
    }

    function isCurrent(request) {
      if (!grant || env.pending() || request.epoch !== grant.epoch) return false
      const marker = env.read()
      return marker?.epoch === grant.epoch && ['active', 'rotating'].includes(marker.kind)
    }

    function authorize() {
      if (grant) scheduleExpiry()
      if (!grant || !isCurrent(grant)) throw stale()
      const { epoch, rev, token } = grant
      return { epoch, rev, token }
    }

    function sameRevision(request) {
      return isCurrent(request) && matches(request, grant) && matches(request, env.read())
    }

    function recordActivity(request, header) {
      if (!sameRevision(request)) throw stale()
      const idle = Date.parse(header)
      if (idle > grant.idle) {
        extend(idle)
        env.send({ type: 'activity', value: { epoch: request.epoch, rev: grant.rev, idle } })
      }
    }

    function rejectRequest(request, error) {
      if (!isCurrent(request)) return
      // A confirmed revocation covers every generation of this login, even
      // when a simultaneous refresh has committed but its reply is in flight.
      if (error.status === 401 && error.code === 'SESSION_INVALID') {
        mark('out')
        hide('signed-out', error.code)
      } else if (!sameRevision(request)) {
        return
      } else if (error.status === 401 && error.code === 'UNAUTHENTICATED') {
        mark('out')
        hide('signed-out', error.code)
      } else if (error.status === 503 || error.code === 'NETWORK_ERROR' || error.code === 'OUTCOME_UNKNOWN') {
        const code = error.code === 'OUTCOME_UNKNOWN' ? 'OUTCOME_UNKNOWN' : 'SERVICE_UNAVAILABLE'
        hide('temporary-failure', code)
        mark('paused', request.epoch, code)
      } else {
        return
      }
      env.send({ type: 'sync' })
    }

    async function exchange(loginRequest, sessionEpoch) {
      // If the tab disappears between dispatch and commit, the next holder
      // cannot know whether the cookie has been consumed.
      const operation = mark('rotating', sessionEpoch)
      knownEpoch = operation.epoch
      try {
        const response = await (loginRequest ? loginRequest() : api.refresh())
        const value = parseGrant(response, env.now())
        if (env.pending() || !matches(operation, env.read())) throw stale()
        const marker = mark('active', operation.epoch)
        accept({ ...value, epoch: marker.epoch, rev: marker.rev })
        share()
      } catch (error) {
        if (env.pending() || !matches(operation, env.read())) {
          sync()
          throw stale()
        }
        const safe = (error.status === 503 && error.code === 'SERVICE_UNAVAILABLE')
          || (error.status === 429 && error.code === 'RATE_LIMITED')
        if (!loginRequest && safe) {
          hide('temporary-failure', error.code)
          mark('paused', operation.epoch, error.code)
        } else {
          const terminal = error.status === 401 || (loginRequest && [400, 403, 429].includes(error.status))
          mark(terminal || safe ? 'out' : 'blocked')
          hide('signed-out', terminal || safe ? error.code : 'OUTCOME_UNKNOWN')
        }
        env.send({ type: 'sync' })
        throw error
      }
    }

    // A tab that missed the latest login cannot replace or revoke its cookie.
    function changedLogin(marker) {
      if (!['active', 'rotating', 'paused'].includes(marker?.kind) || marker.epoch === knownEpoch) return false
      sync()
      env.send({ type: 'request' })
      return true
    }

    async function login(username, password) {
      if (!env || phase.value !== 'signed-out' || env.pending()) throw stale()
      const before = env.read()
      return withSessionLock(async () => {
        if (env.pending() || !matches(before, env.read()) || changedLogin(before)) throw stale()
        await exchange(() => api.login(username, password))
      })
    }

    function renew(request, explicit = false) {
      if (rotation && rotation.epoch === request?.epoch) return rotation.promise
      const before = request ?? env.read()
      const flight = { epoch: request?.epoch }
      flight.promise = withSessionLock(async () => {
        if (env.pending()) { sync(); throw stale() }
        const current = env.read()
        if (request && current?.epoch !== request.epoch) throw stale()
        if (current?.kind === 'rotating') mark('blocked')
        if (current && current.kind !== 'active' && !(explicit && current.kind === 'paused')) {
          sync()
          throw stale()
        }
        if (current?.kind === 'active' && (!request || !matches(request, current))) {
          if (!matches(grant, current)) await askPeer()
          if (env.pending() || !matches(current, env.read())) throw stale()
          if (matches(grant, current)) return
          if (!matches(before, current)) {
            hide('temporary-failure', 'SERVICE_UNAVAILABLE')
            throw stale()
          }
        }
        await exchange(null, current?.epoch)
      }).finally(() => {
        if (rotation === flight) rotation = null
      })
      rotation = flight
      return flight.promise
    }

    function finishPasswordChange(code) {
      hide('signed-out', code)
      mark(code === 'PASSWORD_CHANGED' ? 'out' : 'blocked', env.id(), code)
      env.markPasswordChange(false)
      sync()
      env.send({ type: 'sync' })
    }

    // A successful PATCH clears the same cookie used by login and rotation.
    // Read the form only after obtaining the lock. Pinia never receives password arguments.
    async function changePassword(readForm) {
      const original = authorize()
      let expired
      await withSessionLock(async () => {
        const request = authorize()
        if (request.epoch !== original.epoch || !sameRevision(request)) throw stale()
        const fields = readForm()
        env.markPasswordChange(true)
        try {
          await api.changePassword(request.token, fields)
        } catch (error) {
          if (error.code === 'OUTCOME_UNKNOWN') {
            finishPasswordChange('PASSWORD_UNCERTAIN')
            throw error
          }
          env.markPasswordChange(false)
          if (!sameRevision(request)) throw stale()
          recordActivity(request, error.idle)
          if (error.status === 401 && error.code === 'ACCESS_EXPIRED') {
            expired = request
            return
          }
          rejectRequest(request, error)
          throw error
        }
        finishPasswordChange('PASSWORD_CHANGED')
      })
      // Renewal also needs the lock. Only the owner can submit the form again.
      if (expired) {
        await renew(expired)
        throw new SessionError('RETRY_WRITE')
      }
    }

    function logout() {
      if (!env) return
      if (!env.pending() && changedLogin(env.read())) return
      hide('pending-logout')
      if (!env.pending()) env.markPending(true)
      env.send({ type: 'sync' })
      return finishLogout()
    }

    function finishLogout() {
      if (logoutTask) return logoutTask
      logoutTask = withSessionLock(async () => {
        if (!env.pending()) return sync()
        try {
          await api.logout()
          const warning = env.read()?.reason === 'PASSWORD_UNCERTAIN' ? 'PASSWORD_UNCERTAIN' : ''
          mark('out', env.id(), warning)
          env.markPending(false)
          hide('signed-out', warning)
          env.send({ type: 'sync' })
        } catch {
          hide('pending-logout', 'LOGOUT_UNCONFIRMED')
        }
      }).finally(() => { logoutTask = null })
      return logoutTask
    }

    async function recover(explicit = false) {
      if (!env) return
      if (env.pending()) {
        hide('pending-logout')
        return finishLogout()
      }
      phase.value = 'restoring'
      try {
        await renew(null, explicit)
      } catch {
        if (phase.value === 'restoring') hide('temporary-failure', 'SERVICE_UNAVAILABLE')
      }
    }

    function start() {
      return startup ??= recover()
    }

    function recheck() {
      sync()
      if (grant) scheduleExpiry()
      if (grant) return checkProfile?.().catch(() => {})
    }

    const stop = env?.listen(receive, sync, () => {
      if (env.pending()) return finishLogout()
    }, recheck)
    onScopeDispose(() => {
      stop?.()
      clearTimeout(timer)
      peerReady?.()
    })

    return {
      phase, reason, admin, epoch, isLoggedIn, start, login, logout, changePassword, retry: () => recover(true),
      authorize, isCurrent, sameRevision, renew, recordActivity, rejectRequest,
      setProfileCheck: (check) => { checkProfile = check },
    }
  })
}

export const useAuthStore = defineAuthStore()

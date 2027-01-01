import axios from 'axios'
import { failure, SessionError } from './auth'

const http = axios.create({ baseURL: '/api', timeout: 10000 })

const messages = {
  RETRY_WRITE: 'Session renewed. Review your changes and submit again.',
  ACCESS_EXPIRED: 'Access expired again. Please retry.',
  CURRENT_PASSWORD_INVALID: 'The current password is incorrect.',
  RATE_LIMITED: 'Too many requests. Try again later.',
  INVALID_ARGUMENT: 'Check the supplied values.',
  CONFLICT: 'This value is already in use.',
  NOT_FOUND: 'The requested item was not found.',
  OUTCOME_UNKNOWN: 'The result is unknown. Check the current state before trying again.',
}

function validSuccess({ config, status, data }) {
  if (status !== 200) return false
  const stats = config.method === 'get' && config.url.endsWith('/stats')
  if (data?.code !== (stats ? 'SUCCESS' : 'OK')) return false
  if (config.method === 'get') return data.data != null
  if (config.url === '/admin/password') return true
  return Number.isSafeInteger(data.data?.id) && data.data.id > 0
    && (config.method !== 'delete' || data.data.deleted === true)
}

export function installSession(client, auth, notify) {
  auth.setProfileCheck(() => client.get('/admin/profile'))
  client.interceptors.request.use((config) => {
    if (!config.url.startsWith('/admin/') || config.baseURL !== '/api') {
      throw new SessionError('INVALID_TARGET')
    }
    const { token, epoch, rev } = auth.authorize()
    if (config.replayed && config.session.epoch !== epoch) throw new SessionError('SESSION_CHANGED')
    config.session = { epoch, rev }
    config.headers.set('Authorization', 'Bearer ' + token)
    if (config.foreground === true) config.headers.set('X-Zero-Link-Activity', 'foreground')
    else config.headers.delete('X-Zero-Link-Activity')
    return config
  }, (error) => { throw error }, { synchronous: true })

  client.interceptors.response.use(
    (response) => {
      const { method, session } = response.config
      if (!auth.isCurrent(session)) throw new SessionError('SESSION_CHANGED')
      if (!auth.sameRevision(session)) {
        if (method !== 'get') notify(messages.OUTCOME_UNKNOWN)
        throw new SessionError('SESSION_CHANGED')
      }
      auth.recordActivity(session, response.headers['x-zero-link-idle-expires-at'])
      if (!validSuccess(response)) {
        const error = new SessionError(method === 'get' ? 'INVALID_RESPONSE' : 'OUTCOME_UNKNOWN')
        if (method === 'get') notify('Invalid response. Try again later.')
        else auth.rejectRequest(session, error)
        throw error
      }
      return response.data.data ?? response.data
    },
    async (cause) => {
      let error = failure(cause)
      const config = cause.config
      const request = config?.session
      if (!request || !auth.isCurrent(request)) throw new SessionError('SESSION_CHANGED')

      if (error.status === 401 && error.code === 'ACCESS_EXPIRED' && !config.replayed) {
        await auth.renew(request)
        if (!auth.isCurrent(request)) throw new SessionError('SESSION_CHANGED')
        if (config.method === 'get') return client.request({ ...config, replayed: true })
        notify(messages.RETRY_WRITE)
        throw new SessionError('RETRY_WRITE')
      }

      const knownAbort = error.status === 503 && error.code === 'SERVICE_UNAVAILABLE'
      if (config.method !== 'get' && !knownAbort && (!error.status || error.status >= 500)) {
        error = new SessionError('OUTCOME_UNKNOWN', error.status)
      }
      if (auth.sameRevision(request)) {
        // Authorization can advance idle even when the business operation fails.
        auth.recordActivity(request, cause.response?.headers?.['x-zero-link-idle-expires-at'])
      }
      auth.rejectRequest(request, error)
      if (auth.isLoggedIn && (auth.sameRevision(request) || error.code === 'OUTCOME_UNKNOWN')) {
        notify(messages[error.code] ?? 'Request failed. Please try again.')
      }
      throw error
    },
  )
}

export default http

import axios from 'axios'

// Do not propagate Axios errors. Their config can contain a password or a JWT.
export class SessionError extends Error {
  constructor(code, status = 0) {
    super(code)
    this.code = code
    this.status = status
  }
}

export function failure(error) {
  if (error instanceof SessionError) return error
  const response = error.response
  const code = response?.data?.code
  return new SessionError(typeof code === 'string' ? code : 'NETWORK_ERROR', response?.status)
}

// Only a recognized status and public code prove the server rejected the change.
const passwordRejections = {
  400: ['INVALID_ARGUMENT', 'BAD_REQUEST'],
  401: ['ACCESS_EXPIRED', 'SESSION_INVALID', 'UNAUTHENTICATED', 'INVALID_CREDENTIALS'],
  403: ['CURRENT_PASSWORD_INVALID'],
  429: ['RATE_LIMITED'],
  503: ['SERVICE_UNAVAILABLE'],
}

// Cookie mutations use a separate transport so a failed mutation cannot replay itself.
export function createSessionApi(client = axios.create({ baseURL: '/api', timeout: 10000 })) {
  async function post(path, body) {
    try {
      const requestedAt = Date.now()
      const response = await client.post(path, body, { headers: { 'X-Zero-Link-CSRF': '1' } })
      if (response.status !== 200 || response.data?.code !== 'OK') {
        throw new SessionError('INVALID_RESPONSE')
      }
      return { data: response.data.data, serverDate: response.headers.date, requestedAt }
    } catch (error) {
      throw failure(error)
    }
  }

  async function changePassword(token, { current, replacement }) {
    try {
      const response = await client.patch('/admin/password', {
        old_password: current, new_password: replacement,
      }, { headers: { Authorization: 'Bearer ' + token, 'X-Zero-Link-Activity': 'foreground' } })
      if (response.status !== 200 || response.data?.code !== 'OK') {
        throw new SessionError('OUTCOME_UNKNOWN')
      }
    } catch (cause) {
      const error = failure(cause)
      if (!passwordRejections[error.status]?.includes(error.code)) throw new SessionError('OUTCOME_UNKNOWN')
      error.idle = cause.response?.headers?.['x-zero-link-idle-expires-at']
      throw error
    }
  }

  return {
    changePassword,
    login: (username, password) => post('/admin/login', { username, password }),
    refresh: () => post('/admin/refresh'),
    logout: () => post('/admin/logout'),
  }
}

// Only these fields may enter the tab-to-tab channel.
export function parseGrant(response, now) {
  const data = response?.data
  const serverTime = Date.parse(response?.serverDate)
  // HTTP Date truncates milliseconds. Use the earliest possible local send
  // time so response latency cannot extend an idle or absolute deadline.
  const clockOffset = Number.isFinite(serverTime) ? serverTime + 999 - response.requestedAt : 0
  const token = data?.access_token
  const owner = data?.admin
  const timestamp = (value) =>
    typeof value === 'string' && value.endsWith('Z') ? Date.parse(value) : NaN
  const access = timestamp(data?.access_token_expires_at)
  const idle = timestamp(data?.idle_expires_at)
  const absolute = timestamp(data?.absolute_expires_at)
  if (typeof token !== 'string' || !token || /\s/.test(token) || ['undefined', 'null'].includes(token)
    || 'refresh_token' in data || !Number.isSafeInteger(owner?.id) || owner.id < 1
    || typeof owner.username !== 'string' || !owner.username.trim()
    || !((Number.isFinite(serverTime) ? serverTime : now) < access
      && now + clockOffset < Math.min(idle, absolute) && access <= idle && access <= absolute)) {
    throw new SessionError('INVALID_RESPONSE')
  }
  return { token, clockOffset, admin: { id: owner.id, username: owner.username }, access, idle, absolute }
}

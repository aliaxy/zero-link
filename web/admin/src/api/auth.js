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

// No Bearer interceptor on these routes. The browser supplies Origin and manages the cookie.
export function createSessionApi(client = axios.create({ baseURL: '/api', timeout: 10000 })) {
  async function post(path, body) {
    try {
      const response = await client.post(path, body, { headers: { 'X-Zero-Link-CSRF': '1' } })
      if (response.status !== 200 || response.data?.code !== 'OK') {
        throw new SessionError('INVALID_RESPONSE')
      }
      return { data: response.data.data, serverDate: response.headers.date }
    } catch (error) {
      throw failure(error)
    }
  }

  return {
    login: (username, password) => post('/admin/login', { username, password }),
    refresh: () => post('/admin/refresh'),
    logout: () => post('/admin/logout'),
  }
}

// Only these fields may enter the tab-to-tab channel.
export function parseGrant(response, now) {
  const data = response?.data
  const serverTime = Date.parse(response?.serverDate)
  const clockOffset = Number.isFinite(serverTime) ? serverTime - now : 0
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
    || !(now + clockOffset < access && access <= idle && access <= absolute)) {
    throw new SessionError('INVALID_RESPONSE')
  }
  return { token, clockOffset, admin: { id: owner.id, username: owner.username }, access, idle, absolute }
}

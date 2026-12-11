export const AUTH_TOKEN_STORAGE_KEY = 'token'
export const AUTH_TOKEN_EXP_STORAGE_KEY = 'token_exp'

function hasStorage() {
  return typeof window !== 'undefined' && Boolean(window.localStorage)
}

function decodeBase64Url(value) {
  const base64 = value.replace(/-/g, '+').replace(/_/g, '/')
  const padded = base64.padEnd(Math.ceil(base64.length / 4) * 4, '=')
  return window.atob(padded)
}

export function getTokenExpMs(token) {
  if (!token || typeof token !== 'string') return null

  try {
    const [, payload] = token.split('.')
    if (!payload) return null

    const claims = JSON.parse(decodeBase64Url(payload))
    const exp = Number(claims?.exp)
    return Number.isFinite(exp) && exp > 0 ? exp * 1000 : null
  } catch {
    return null
  }
}

function parseStoredExpMs(value) {
  const parsed = Number(value)
  if (!Number.isFinite(parsed) || parsed <= 0) return null

  // Stored value is the JWT exp claim in seconds. Accept ms too for resilience.
  return parsed > 1_000_000_000_000 ? parsed : parsed * 1000
}

export function clearAuthToken() {
  if (!hasStorage()) return

  window.localStorage.removeItem(AUTH_TOKEN_STORAGE_KEY)
  window.localStorage.removeItem(AUTH_TOKEN_EXP_STORAGE_KEY)
}

export function storeAuthToken(token) {
  if (!hasStorage() || !token) return null

  const expMs = getTokenExpMs(token)
  window.localStorage.setItem(AUTH_TOKEN_STORAGE_KEY, token)
  if (Number.isFinite(expMs)) {
    window.localStorage.setItem(AUTH_TOKEN_EXP_STORAGE_KEY, String(Math.floor(expMs / 1000)))
  } else {
    window.localStorage.removeItem(AUTH_TOKEN_EXP_STORAGE_KEY)
  }
  return { token, expMs }
}

export function readStoredAuthToken() {
  if (!hasStorage()) return null

  const token = window.localStorage.getItem(AUTH_TOKEN_STORAGE_KEY)
  if (!token) {
    window.localStorage.removeItem(AUTH_TOKEN_EXP_STORAGE_KEY)
    return null
  }

  let expMs = parseStoredExpMs(window.localStorage.getItem(AUTH_TOKEN_EXP_STORAGE_KEY))
  if (!Number.isFinite(expMs)) {
    expMs = getTokenExpMs(token)
    if (Number.isFinite(expMs)) {
      window.localStorage.setItem(AUTH_TOKEN_EXP_STORAGE_KEY, String(Math.floor(expMs / 1000)))
    }
  }

  if (!Number.isFinite(expMs)) {
    window.localStorage.removeItem(AUTH_TOKEN_EXP_STORAGE_KEY)
  }

  return { token, expMs }
}

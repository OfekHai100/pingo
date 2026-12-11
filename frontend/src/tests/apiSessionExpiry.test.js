/**
 * Regression test for the missing global 401 handler: previously the axios
 * response interceptor was a pure pass-through, so once the 24h JWT expired,
 * every subsequent request just failed on its own with no redirect to
 * /login — the user would sit on a broken page until they happened to
 * navigate somewhere and the router guard caught it.
 */
import { describe, it, expect, beforeEach, vi } from 'vitest'
import { handleResponseError } from '../services/api'

vi.mock('../utils/authToken', () => ({
  readStoredAuthToken: vi.fn(() => null),
  clearAuthToken: vi.fn(),
}))

import { clearAuthToken } from '../utils/authToken'

function setLocation(pathname) {
  delete window.location
  window.location = { pathname, href: '' }
}

describe('handleResponseError — global 401 session-expiry handling', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    setLocation('/dashboard')
  })

  it('clears the token and redirects to /login on a 401 from an authenticated endpoint', async () => {
    const error = {
      response: { status: 401 },
      config: { url: '/dashboards' },
    }

    await expect(handleResponseError(error)).rejects.toBe(error)

    expect(clearAuthToken).toHaveBeenCalled()
    expect(window.location.href).toBe('/login')
  })

  it('does not redirect for a 401 from the login endpoint itself (bad credentials)', async () => {
    const error = {
      response: { status: 401 },
      config: { url: '/auth/login' },
    }

    await expect(handleResponseError(error)).rejects.toBe(error)

    expect(clearAuthToken).not.toHaveBeenCalled()
    expect(window.location.href).toBe('')
  })

  it('does not redirect for non-401 errors', async () => {
    const error = {
      response: { status: 500 },
      config: { url: '/dashboards' },
    }

    await expect(handleResponseError(error)).rejects.toBe(error)

    expect(clearAuthToken).not.toHaveBeenCalled()
    expect(window.location.href).toBe('')
  })

  it('does not redirect again if already on /login', async () => {
    setLocation('/login')
    const error = {
      response: { status: 401 },
      config: { url: '/dashboards' },
    }

    await expect(handleResponseError(error)).rejects.toBe(error)

    expect(clearAuthToken).toHaveBeenCalled()
    expect(window.location.href).toBe('')
  })
})

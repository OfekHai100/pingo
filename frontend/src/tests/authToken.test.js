import { describe, it, expect, beforeEach, afterEach, vi } from 'vitest'
import {
  AUTH_TOKEN_EXP_STORAGE_KEY,
  AUTH_TOKEN_STORAGE_KEY,
  readStoredAuthToken,
  storeAuthToken,
} from '../utils/authToken'

function base64UrlJson(value) {
  return window.btoa(JSON.stringify(value))
    .replace(/\+/g, '-')
    .replace(/\//g, '_')
    .replace(/=+$/g, '')
}

function makeToken(payload) {
  return `${base64UrlJson({ alg: 'HS256', typ: 'JWT' })}.${base64UrlJson(payload)}.signature`
}

describe('authToken persistence', () => {
  beforeEach(() => {
    vi.useFakeTimers()
    vi.setSystemTime(new Date('2026-06-26T00:00:00Z'))
    localStorage.clear()
  })

  afterEach(() => {
    localStorage.clear()
    vi.useRealTimers()
  })

  it('keeps a stored token even when its exp claim is in the past', () => {
    const exp = Math.floor(new Date('2024-01-01T00:00:00Z').getTime() / 1000)
    const token = makeToken({ exp, user_id: 42 })

    localStorage.setItem(AUTH_TOKEN_STORAGE_KEY, token)
    localStorage.setItem(AUTH_TOKEN_EXP_STORAGE_KEY, String(exp))

    expect(readStoredAuthToken()).toEqual({ token, expMs: exp * 1000 })
    expect(localStorage.getItem(AUTH_TOKEN_STORAGE_KEY)).toBe(token)
  })

  it('stores and reads tokens without an exp claim', () => {
    const token = makeToken({ user_id: 42 })

    expect(storeAuthToken(token)).toEqual({ token, expMs: null })
    expect(localStorage.getItem(AUTH_TOKEN_EXP_STORAGE_KEY)).toBeNull()
    expect(readStoredAuthToken()).toEqual({ token, expMs: null })
  })
})

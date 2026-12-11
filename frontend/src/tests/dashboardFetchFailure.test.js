/**
 * Regression test for fetchDashboards silently zeroing out a dashboard's
 * device counts when its per-dashboard detail fetch fails (e.g. transient
 * network blip, or the backend struggling under the very N+1 GET /dashboards
 * + GET /dashboards/:id pattern this exercises). It should instead preserve
 * the last-known-good enriched data and mark loadFailed so the UI can
 * distinguish "genuinely empty" from "failed to refresh".
 */
import { describe, it, expect, beforeEach, vi } from 'vitest'
import { setActivePinia, createPinia } from 'pinia'
import { useDashboardStore } from '../store/dashboard'
import apiService from '../services/api'

vi.mock('../services/api', () => ({
  default: {
    getConfig: vi.fn(() => Promise.resolve({ data: {} })),
    getDashboards: vi.fn(() => Promise.resolve({
      data: [{ id: 1, name: 'D1' }],
    })),
    getDashboard: vi.fn(),
  },
}))

describe('fetchDashboards — per-dashboard fetch failure handling', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    vi.clearAllMocks()
    apiService.getConfig.mockResolvedValue({ data: {} })
    apiService.getDashboards.mockResolvedValue({ data: [{ id: 1, name: 'D1' }] })
  })

  it('preserves last-known-good counts and marks loadFailed instead of zeroing', async () => {
    const store = useDashboardStore()

    // First fetch: detail loads successfully with 2 devices (1 up, 1 down).
    apiService.getDashboard.mockResolvedValueOnce({
      data: {
        id: 1,
        name: 'D1',
        panels: [{
          id: 10,
          devices: [
            { id: 101, ip: '10.0.0.1', status: 'UP', quality: 'GOOD' },
            { id: 102, ip: '10.0.0.2', status: 'DOWN', quality: 'BAD' },
          ],
        }],
      },
    })

    await store.fetchDashboards()

    const first = store.getDashboardById(1)
    expect(first.totalDevices).toBe(2)
    expect(first.upDevices).toBe(1)
    expect(first.downDevices).toBe(1)
    expect(first.loadFailed).toBe(false)

    // Second fetch: the per-dashboard detail request fails (flaky network /
    // overloaded backend). Before the fix this zeroed every count; now it
    // must keep showing the last-known-good data with loadFailed=true.
    apiService.getDashboard.mockRejectedValueOnce(new Error('network error'))

    await store.fetchDashboards()

    const second = store.getDashboardById(1)
    expect(second.totalDevices).toBe(2)
    expect(second.upDevices).toBe(1)
    expect(second.downDevices).toBe(1)
    expect(second.loadFailed).toBe(true)
  })

  it('zeros only as a last resort, when there is no previous data to fall back to', async () => {
    const store = useDashboardStore()
    apiService.getDashboard.mockRejectedValueOnce(new Error('network error'))

    await store.fetchDashboards()

    const dashboard = store.getDashboardById(1)
    expect(dashboard.totalDevices).toBe(0)
    expect(dashboard.loadFailed).toBe(true)
  })
})

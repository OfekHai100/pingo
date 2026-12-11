/**
 * Verifies that the dashboard store's cap_quality_by_status policy is
 * correctly honoured on the WebSocket update path (updateDeviceStatus).
 *
 * The backend returns the effective policy via GET /api/config.  The frontend
 * must not hard-code "always cap"; when the backend is configured with
 * cap_quality_by_status: false the raw quality must be passed through.
 */
import { describe, it, expect, beforeEach } from 'vitest'
import { setActivePinia, createPinia } from 'pinia'
import { useDashboardStore } from '../store/dashboard'

describe('updateDeviceStatus — cap_quality_by_status policy', () => {
  let store

  beforeEach(() => {
    setActivePinia(createPinia())
    store = useDashboardStore()
  })

  it('caps DOWN device quality to BAD when policy is true', () => {
    store.capQualityByStatus = true
    store.updateDeviceStatus(1, 'DOWN', 'GOOD')
    expect(store.deviceQualityMap[1]).toBe('BAD')
  })

  it('caps FLICKERING device quality to DEGRADED when policy is true and raw quality is GOOD', () => {
    store.capQualityByStatus = true
    store.updateDeviceStatus(2, 'FLICKERING', 'GOOD')
    expect(store.deviceQualityMap[2]).toBe('DEGRADED')
  })

  it('preserves raw quality for DOWN device when policy is false', () => {
    store.capQualityByStatus = false
    store.updateDeviceStatus(3, 'DOWN', 'GOOD')
    // With policy disabled the store must not coerce GOOD → BAD
    expect(store.deviceQualityMap[3]).toBe('GOOD')
  })

  it('preserves raw GOOD quality for FLICKERING device when policy is false', () => {
    store.capQualityByStatus = false
    store.updateDeviceStatus(4, 'FLICKERING', 'GOOD')
    expect(store.deviceQualityMap[4]).toBe('GOOD')
  })

  it('preserves DEGRADED quality for FLICKERING device regardless of policy', () => {
    // DEGRADED is already the cap for FLICKERING; both policies should keep it
    store.capQualityByStatus = true
    store.updateDeviceStatus(5, 'FLICKERING', 'DEGRADED')
    expect(store.deviceQualityMap[5]).toBe('DEGRADED')

    store.capQualityByStatus = false
    store.updateDeviceStatus(5, 'FLICKERING', 'DEGRADED')
    expect(store.deviceQualityMap[5]).toBe('DEGRADED')
  })

  it('UP device quality is never modified by either policy', () => {
    store.capQualityByStatus = true
    store.updateDeviceStatus(6, 'UP', 'GOOD')
    expect(store.deviceQualityMap[6]).toBe('GOOD')

    store.capQualityByStatus = false
    store.updateDeviceStatus(6, 'UP', 'GOOD')
    expect(store.deviceQualityMap[6]).toBe('GOOD')
  })
})

/**
 * Verifies that applyIncrementalStatusChange (the O(1) per-device update used
 * by updateDeviceStatus on every WebSocket message) always agrees with
 * recomputeDashboardCounts (the O(devices) ground truth re-derived from the
 * full device list). If these two ever disagree, the incremental path has a
 * bug — this test exists to catch that class of regression, since the whole
 * point of the incremental path is to be a faster equivalent, never a
 * different answer.
 */
import { describe, it, expect, beforeEach } from 'vitest'
import { setActivePinia, createPinia } from 'pinia'
import { useDashboardStore, __testing } from '../store/dashboard'

const { recomputeDashboardCounts } = __testing

const COUNT_FIELDS = [
  'totalDevices', 'uniqueIPs',
  'upDevices', 'uniqueUpIPs',
  'downDevices', 'uniqueDownIPs',
  'flickeringDevices', 'uniqueFlickeringIPs',
  'unknownDevices', 'uniqueUnknownIPs',
  'criticalDevices', 'criticalUpDevices', 'criticalDownDevices',
  'criticalFlickeringDevices', 'criticalUnknownDevices',
  'upDegradedDevices', 'upBadDevices',
  'flickeringDegradedDevices', 'flickeringBadDevices',
  'unknownDegradedDevices', 'unknownBadDevices',
  'notificationsMuted',
]

function makeDevice(id, ip, status, quality, isCritical) {
  return { id, ip, status, quality, is_critical: isCritical, notifications_muted: false }
}

function buildFixtureDashboard() {
  // Deliberately includes: devices sharing an IP across different statuses,
  // a device with no IP, critical + non-critical devices, and every status.
  return {
    id: 1,
    name: 'Fixture',
    panels: [
      {
        id: 10,
        devices: [
          makeDevice(1, '10.0.0.1', 'UP', 'GOOD', true),
          makeDevice(2, '10.0.0.1', 'UP', 'GOOD', false), // shares IP with device 1
          makeDevice(3, '10.0.0.2', 'DOWN', 'BAD', true),
          makeDevice(4, '10.0.0.3', 'FLICKERING', 'DEGRADED', false),
          makeDevice(5, null, 'UNKNOWN', 'GOOD', false), // no IP
          makeDevice(6, '10.0.0.2', 'UP', 'BAD', false), // shares IP with device 3
        ],
      },
    ],
  }
}

// Asserts the dashboard's live (incrementally-updated) counts exactly match a
// fresh full recompute from its current device list.
function expectMatchesFullRecompute(dashboard) {
  const groundTruth = recomputeDashboardCounts(dashboard)
  for (const field of COUNT_FIELDS) {
    expect(dashboard[field], `field "${field}"`).toBe(groundTruth[field])
  }
}

describe('applyIncrementalStatusChange vs recomputeDashboardCounts', () => {
  let store

  beforeEach(() => {
    setActivePinia(createPinia())
    store = useDashboardStore()

    const fixture = buildFixtureDashboard()
    // Priming: recomputeDashboardCounts both computes the initial counts and
    // (as a side effect) builds the IP refcount cache the incremental path
    // relies on — mirroring what fetchDashboards does on a real load.
    const primed = recomputeDashboardCounts(fixture)
    store.dashboards = [primed]
    store.deviceDashboardMap = { 1: 1, 2: 1, 3: 1, 4: 1, 5: 1, 6: 1 }
  })

  it('matches ground truth after a device with a shared IP goes UP -> DOWN (IP still claimed by its sibling)', () => {
    store.updateDeviceStatus(2, 'DOWN', 'BAD')
    expectMatchesFullRecompute(store.dashboards[0])
  })

  it('matches ground truth after the last UP device sharing an IP also goes DOWN (uniqueUpIPs must drop)', () => {
    store.updateDeviceStatus(2, 'DOWN', 'BAD')
    store.updateDeviceStatus(1, 'DOWN', 'BAD')
    expectMatchesFullRecompute(store.dashboards[0])
  })

  it('matches ground truth when a critical DOWN device recovers to UP with an IP already claimed by another UP device', () => {
    store.updateDeviceStatus(3, 'UP', 'BAD')
    expectMatchesFullRecompute(store.dashboards[0])
  })

  it('matches ground truth for a quality-only change (status unchanged)', () => {
    store.updateDeviceStatus(4, 'FLICKERING', 'BAD')
    expectMatchesFullRecompute(store.dashboards[0])
  })

  it('matches ground truth for a device with no IP changing status', () => {
    store.updateDeviceStatus(5, 'UP', 'GOOD')
    expectMatchesFullRecompute(store.dashboards[0])
  })

  it('matches ground truth across a long mixed sequence of transitions', () => {
    store.updateDeviceStatus(1, 'FLICKERING', 'DEGRADED')
    expectMatchesFullRecompute(store.dashboards[0])
    store.updateDeviceStatus(2, 'DOWN', 'BAD')
    expectMatchesFullRecompute(store.dashboards[0])
    store.updateDeviceStatus(6, 'DOWN', 'BAD')
    expectMatchesFullRecompute(store.dashboards[0])
    store.updateDeviceStatus(3, 'UP', 'GOOD')
    expectMatchesFullRecompute(store.dashboards[0])
    store.updateDeviceStatus(4, 'UP', 'GOOD')
    expectMatchesFullRecompute(store.dashboards[0])
    store.updateDeviceStatus(5, 'DOWN', 'BAD')
    expectMatchesFullRecompute(store.dashboards[0])
    // Flip everything back
    store.updateDeviceStatus(1, 'UP', 'GOOD')
    store.updateDeviceStatus(2, 'UP', 'GOOD')
    store.updateDeviceStatus(3, 'DOWN', 'BAD')
    store.updateDeviceStatus(4, 'FLICKERING', 'DEGRADED')
    store.updateDeviceStatus(5, 'UNKNOWN', 'GOOD')
    store.updateDeviceStatus(6, 'UP', 'BAD')
    expectMatchesFullRecompute(store.dashboards[0])
  })

  it('falls back to a full recompute when the IP refcount cache was never primed for a dashboard', () => {
    // Simulate a dashboard that entered store.dashboards without ever going
    // through recomputeDashboardCounts/fetchDashboards — i.e. a cold cache.
    // Deliberately does NOT call recomputeDashboardCounts here, since that
    // would prime the very cache this test needs to be absent.
    const cold = buildFixtureDashboard()
    cold.id = 2
    cold.panels[0].devices[0].id = 7
    cold.panels[0].devices[1].id = 8
    cold.panels[0].devices[2].id = 9
    cold.panels[0].devices[3].id = 10
    cold.panels[0].devices[4].id = 11
    cold.panels[0].devices[5].id = 12
    store.dashboards = [cold]
    store.deviceDashboardMap = { 7: 2, 8: 2, 9: 2, 10: 2, 11: 2, 12: 2 }

    store.updateDeviceStatus(9, 'UP', 'GOOD')
    expectMatchesFullRecompute(store.dashboards[0])
  })
})

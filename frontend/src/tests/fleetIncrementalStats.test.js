/**
 * Verifies that applyFleetIncrementalChange (the O(1) fleet-wide stats update
 * used by updateDeviceStatus on every WebSocket message) always agrees with
 * computeFleetStats (the O(fleet) ground truth re-derived from every
 * dashboard/panel/device). This mirrors dashboardIncrementalCounts.test.js
 * but at fleet scope, which additionally has to get right: IPs shared across
 * *different* dashboards, and the critical-only counters/combos.
 */
import { describe, it, expect, beforeEach } from 'vitest'
import { setActivePinia, createPinia } from 'pinia'
import { useDashboardStore, __testing } from '../store/dashboard'

const { computeFleetStats } = __testing

const FLEET_FIELDS = [
  'dashboards', 'panels', 'total', 'up', 'flickering', 'down',
  'uniqueIPs', 'uniqueUpIPs', 'uniqueFlickeringIPs', 'uniqueDownIPs',
  'critical', 'criticalUp', 'criticalFlickering', 'criticalDown',
  'uniqueCriticalIPs', 'uniqueCriticalUpIPs', 'uniqueCriticalFlickeringIPs', 'uniqueCriticalDownIPs',
  'upDegraded', 'upBad', 'flickeringDegraded', 'flickeringBad',
  'criticalUpDegraded', 'criticalUpBad', 'criticalFlickeringDegraded', 'criticalFlickeringBad',
]

function makeDevice(id, ip, status, quality, isCritical) {
  return { id, ip, status, quality, is_critical: isCritical, notifications_muted: false }
}

function buildFixtureDashboards() {
  return [
    {
      id: 1,
      name: 'Dashboard A',
      panels: [
        {
          id: 10,
          devices: [
            makeDevice(1, '10.0.0.1', 'UP', 'GOOD', true),
            makeDevice(2, '10.0.0.2', 'DOWN', 'BAD', true),
            makeDevice(3, '10.0.0.3', 'FLICKERING', 'DEGRADED', false),
            makeDevice(4, null, 'UNKNOWN', 'GOOD', false),
          ],
        },
      ],
    },
    {
      id: 2,
      name: 'Dashboard B',
      panels: [
        {
          id: 20,
          devices: [
            // Shares an IP with a device in Dashboard A, while UP there too —
            // exercises cross-dashboard unique-IP dedup at fleet scope.
            makeDevice(5, '10.0.0.1', 'UP', 'GOOD', false),
            // Shares an IP with device 2 (DOWN, critical) but is itself UP —
            // exercises the critical-only IP bucket being independent of the
            // non-critical bucket for the same IP.
            makeDevice(6, '10.0.0.2', 'UP', 'BAD', true),
          ],
        },
      ],
    },
  ]
}

function expectMatchesFullRecompute(store) {
  const groundTruth = computeFleetStats(store.dashboards)
  for (const field of FLEET_FIELDS) {
    expect(store.fleetStats[field], `field "${field}"`).toBe(groundTruth[field])
  }
}

describe('applyFleetIncrementalChange vs computeFleetStats', () => {
  let store

  beforeEach(() => {
    setActivePinia(createPinia())
    store = useDashboardStore()

    const fixture = buildFixtureDashboards()
    store.dashboards = fixture
    store.deviceDashboardMap = { 1: 1, 2: 1, 3: 1, 4: 1, 5: 2, 6: 2 }
    // Priming: computeFleetStats both computes the initial stats and (as a
    // side effect) builds the fleet IP refcount caches the incremental path
    // relies on — mirroring what fetchDashboards does on a real load.
    store.fleetStats = computeFleetStats(fixture)
  })

  it('matches ground truth when the last UP device sharing a cross-dashboard IP goes DOWN', () => {
    // device 1 (dash A, UP) and device 5 (dash B, UP) share IP 10.0.0.1
    store.updateDeviceStatus(1, 'DOWN', 'BAD')
    expectMatchesFullRecompute(store)
    store.updateDeviceStatus(5, 'DOWN', 'BAD')
    expectMatchesFullRecompute(store)
  })

  it('matches ground truth when a critical DOWN device recovers to UP while a non-critical device shares its IP', () => {
    // device 2 (dash A, DOWN, critical) and device 6 (dash B, UP, critical) share 10.0.0.2
    store.updateDeviceStatus(2, 'UP', 'GOOD')
    expectMatchesFullRecompute(store)
  })

  it('matches ground truth for a quality-only change on a critical device', () => {
    store.updateDeviceStatus(6, 'UP', 'DEGRADED')
    expectMatchesFullRecompute(store)
  })

  it('matches ground truth for a device with no IP changing status', () => {
    store.updateDeviceStatus(4, 'UP', 'GOOD')
    expectMatchesFullRecompute(store)
  })

  it('matches ground truth across a long mixed sequence spanning both dashboards', () => {
    store.updateDeviceStatus(3, 'UP', 'GOOD')
    expectMatchesFullRecompute(store)
    store.updateDeviceStatus(1, 'FLICKERING', 'BAD')
    expectMatchesFullRecompute(store)
    store.updateDeviceStatus(2, 'UP', 'DEGRADED')
    expectMatchesFullRecompute(store)
    store.updateDeviceStatus(5, 'DOWN', 'BAD')
    expectMatchesFullRecompute(store)
    store.updateDeviceStatus(6, 'DOWN', 'BAD')
    expectMatchesFullRecompute(store)
    store.updateDeviceStatus(4, 'DOWN', 'BAD')
    expectMatchesFullRecompute(store)
    // Flip everything back
    store.updateDeviceStatus(1, 'UP', 'GOOD')
    store.updateDeviceStatus(2, 'DOWN', 'BAD')
    store.updateDeviceStatus(3, 'FLICKERING', 'DEGRADED')
    store.updateDeviceStatus(4, 'UNKNOWN', 'GOOD')
    store.updateDeviceStatus(5, 'UP', 'GOOD')
    store.updateDeviceStatus(6, 'UP', 'BAD')
    expectMatchesFullRecompute(store)
  })

  it('falls back to a full recompute when fleetStats was never primed', () => {
    // Fresh store: dashboards/deviceDashboardMap set directly without ever
    // calling computeFleetStats, so store.fleetStats is still null (cold).
    setActivePinia(createPinia())
    const cold = useDashboardStore()
    const fixture = buildFixtureDashboards()
    cold.dashboards = fixture
    cold.deviceDashboardMap = { 1: 1, 2: 1, 3: 1, 4: 1, 5: 2, 6: 2 }

    expect(cold.fleetStats).toBeNull()
    cold.updateDeviceStatus(3, 'UP', 'GOOD')
    expectMatchesFullRecompute(cold)
  })
})

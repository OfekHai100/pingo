import { defineStore } from 'pinia'
import apiService from '../services/api'
import { isAbortError } from '../utils/requestAbort'
import { translateApiError } from '../utils/apiErrors'

function normalizeStatus(status) {
  const value = String(status || 'UNKNOWN').toUpperCase()
  if (value === 'UP' || value === 'DOWN' || value === 'FLICKERING') return value
  return 'UNKNOWN'
}

function normalizeQuality(quality) {
  const value = String(quality || 'UNKNOWN').toUpperCase()
  if (value === 'GOOD' || value === 'DEGRADED' || value === 'BAD' || value === 'UNKNOWN') return value
  return 'UNKNOWN'
}

// capDisplayQuality applies the same cap the backend uses when CapQualityByStatus
// is enabled: DOWN always shows BAD, FLICKERING shows at most DEGRADED.
// Applied consistently on both REST and WebSocket paths so a REST refresh never
// shows a different quality than the live WebSocket value.
function capDisplayQuality(status, quality) {
  const s = normalizeStatus(status)
  const q = normalizeQuality(quality)
  if (s === 'DOWN') return 'BAD'
  if (s === 'FLICKERING' && q === 'GOOD') return 'DEGRADED'
  return q
}

function throwIfAborted(signal) {
  if (!signal?.aborted) return
  const error = new Error('Request aborted')
  error.name = 'AbortError'
  throw error
}

// ── Monotonic WebSocket revision ─────────────────────────────────────────────
// A module-level counter incremented on every WebSocket device update.
// Not stored in Pinia state — it is internal bookkeeping, not UI data.
//
// Race protection: before any REST fetch, snapshot the current revision.
// Immediately before committing the REST results, reapply the status/quality
// for every device whose WS revision is strictly greater than the snapshot.
// This is clock-free and handles arbitrarily slow or parallel responses.
let wsRevision = 0
const deviceWsRevisions = new Map() // deviceId (number) → wsRevision when last updated

// Fetched once after the first authenticated dashboard load.
let _runtimeConfigFetched = false

function computeMuteAggregate(devices) {
  const muted = devices.filter(d => d.notifications_muted === true)
  if (!muted.length) return { notificationsMutedAlways: false, notificationsMutedUntil: null }

  const always = muted.every(d => d.notifications_muted_always === true)
  if (always) return { notificationsMutedAlways: true, notificationsMutedUntil: null }

  const untilMsList = muted
    .filter(d => !d.notifications_muted_always && d.notifications_muted_until)
    .map(d => new Date(d.notifications_muted_until).getTime())
    .filter(ms => Number.isFinite(ms))
  if (!untilMsList.length) return { notificationsMutedAlways: true, notificationsMutedUntil: null }

  return { notificationsMutedAlways: false, notificationsMutedUntil: new Date(Math.min(...untilMsList)).toISOString() }
}

function recomputeDashboardCounts(dashboard) {
  const devices = (dashboard.panels || []).flatMap(p => Array.isArray(p.devices) ? p.devices : [])
  const critical = devices.filter(d => d.is_critical)
  primeDashboardIpRefCounts(dashboard.id, devices)
  const muteAggregate = computeMuteAggregate(devices)
  return {
    ...dashboard,
    totalDevices: devices.length,
    uniqueIPs: new Set(devices.map(d => d.ip).filter(Boolean)).size,
    upDevices: devices.filter(d => normalizeStatus(d.status) === 'UP').length,
    uniqueUpIPs: new Set(devices.filter(d => normalizeStatus(d.status) === 'UP').map(d => d.ip).filter(Boolean)).size,
    downDevices: devices.filter(d => normalizeStatus(d.status) === 'DOWN').length,
    uniqueDownIPs: new Set(devices.filter(d => normalizeStatus(d.status) === 'DOWN').map(d => d.ip).filter(Boolean)).size,
    flickeringDevices: devices.filter(d => normalizeStatus(d.status) === 'FLICKERING').length,
    uniqueFlickeringIPs: new Set(devices.filter(d => normalizeStatus(d.status) === 'FLICKERING').map(d => d.ip).filter(Boolean)).size,
    unknownDevices: devices.filter(d => normalizeStatus(d.status) === 'UNKNOWN').length,
    uniqueUnknownIPs: new Set(devices.filter(d => normalizeStatus(d.status) === 'UNKNOWN').map(d => d.ip).filter(Boolean)).size,
    criticalDevices: critical.length,
    criticalUpDevices: critical.filter(d => normalizeStatus(d.status) === 'UP').length,
    criticalDownDevices: critical.filter(d => normalizeStatus(d.status) === 'DOWN').length,
    criticalFlickeringDevices: critical.filter(d => normalizeStatus(d.status) === 'FLICKERING').length,
    criticalUnknownDevices: critical.filter(d => normalizeStatus(d.status) === 'UNKNOWN').length,
    upDegradedDevices: devices.filter(d => normalizeStatus(d.status) === 'UP' && normalizeQuality(d.quality) === 'DEGRADED').length,
    upBadDevices: devices.filter(d => normalizeStatus(d.status) === 'UP' && normalizeQuality(d.quality) === 'BAD').length,
    flickeringDegradedDevices: devices.filter(d => normalizeStatus(d.status) === 'FLICKERING' && normalizeQuality(d.quality) === 'DEGRADED').length,
    flickeringBadDevices: devices.filter(d => normalizeStatus(d.status) === 'FLICKERING' && normalizeQuality(d.quality) === 'BAD').length,
    unknownDegradedDevices: devices.filter(d => normalizeStatus(d.status) === 'UNKNOWN' && normalizeQuality(d.quality) === 'DEGRADED').length,
    unknownBadDevices: devices.filter(d => normalizeStatus(d.status) === 'UNKNOWN' && normalizeQuality(d.quality) === 'BAD').length,
    notificationsMuted: devices.length > 0 && devices.every(d => d.notifications_muted === true),
    notificationsMutedAlways: muteAggregate.notificationsMutedAlways,
    notificationsMutedUntil: muteAggregate.notificationsMutedUntil,
  }
}

// ── Incremental per-device count updates ─────────────────────────────────────
// recomputeDashboardCounts above re-derives every count field from scratch by
// re-filtering the dashboard's full device list (~20 passes). That's fine for
// a full REST fetch (already O(dashboard size) elsewhere), but it used to also
// run on every single WebSocket device_status_change message. The functions
// below apply just the delta for the one device that changed instead.
//
// dashboardIpRefCounts holds, per dashboard id, a live refcount of "how many
// devices with this IP are currently in this status", so unique-IP counts
// (e.g. uniqueUpIPs) can be updated in O(1): decrementing to zero removes the
// IP from that bucket, incrementing from zero adds it — without rescanning
// every device. It's primed (from scratch, once) by recomputeDashboardCounts
// and by the fetchDashboards enrichment pass, so it is always rebuilt exactly
// when the rest of a dashboard's counts are, and stays a pure cache: if it's
// ever missing for a dashboard (e.g. a dashboard was never through a full
// recompute), applyIncrementalStatusChange falls back to a full recompute
// rather than guessing, so correctness never depends on the cache being warm.
const dashboardIpRefCounts = new Map()

function primeDashboardIpRefCounts(dashboardId, devices) {
  const counts = { UP: new Map(), DOWN: new Map(), FLICKERING: new Map(), UNKNOWN: new Map() }
  for (const d of devices) {
    if (!d.ip) continue
    const bucket = counts[normalizeStatus(d.status)]
    bucket.set(d.ip, (bucket.get(d.ip) || 0) + 1)
  }
  dashboardIpRefCounts.set(Number(dashboardId), counts)
}

// Decrements an IP's refcount in a status bucket; returns true if that was
// the last device with this IP in the bucket (so the unique-IP count drops).
function releaseIpFromBucket(bucket, ip) {
  const current = bucket.get(ip) || 0
  if (current <= 1) {
    bucket.delete(ip)
    return true
  }
  bucket.set(ip, current - 1)
  return false
}

// Increments an IP's refcount in a status bucket; returns true if this IP was
// not already present (so the unique-IP count grows).
function claimIpInBucket(bucket, ip) {
  const current = bucket.get(ip) || 0
  bucket.set(ip, current + 1)
  return current === 0
}

const STATUS_COUNT_FIELD = { UP: 'upDevices', DOWN: 'downDevices', FLICKERING: 'flickeringDevices', UNKNOWN: 'unknownDevices' }
const STATUS_UNIQUE_IP_FIELD = { UP: 'uniqueUpIPs', DOWN: 'uniqueDownIPs', FLICKERING: 'uniqueFlickeringIPs', UNKNOWN: 'uniqueUnknownIPs' }
const CRITICAL_STATUS_COUNT_FIELD = { UP: 'criticalUpDevices', DOWN: 'criticalDownDevices', FLICKERING: 'criticalFlickeringDevices', UNKNOWN: 'criticalUnknownDevices' }
const QUALITY_COMBO_FIELD = {
  'UP:DEGRADED': 'upDegradedDevices',
  'UP:BAD': 'upBadDevices',
  'FLICKERING:DEGRADED': 'flickeringDegradedDevices',
  'FLICKERING:BAD': 'flickeringBadDevices',
  'UNKNOWN:DEGRADED': 'unknownDegradedDevices',
  'UNKNOWN:BAD': 'unknownBadDevices',
}

// Applies a single device's status/quality change to a dashboard's already-
// computed counts, instead of recomputing all of them from the full device
// list. `device` must be the (already-mutated-to-new-values) device object,
// used only for its `ip`/`is_critical`, which don't change here.
function applyIncrementalStatusChange(dashboard, device, oldStatus, oldQuality, newStatus, newQuality) {
  if (oldStatus === newStatus && oldQuality === newQuality) return dashboard

  const ipCounts = dashboardIpRefCounts.get(Number(dashboard.id))
  if (!ipCounts) return recomputeDashboardCounts(dashboard)

  const next = { ...dashboard }

  if (oldStatus !== newStatus) {
    next[STATUS_COUNT_FIELD[oldStatus]] -= 1
    next[STATUS_COUNT_FIELD[newStatus]] += 1

    if (device.ip) {
      if (releaseIpFromBucket(ipCounts[oldStatus], device.ip)) {
        next[STATUS_UNIQUE_IP_FIELD[oldStatus]] -= 1
      }
      if (claimIpInBucket(ipCounts[newStatus], device.ip)) {
        next[STATUS_UNIQUE_IP_FIELD[newStatus]] += 1
      }
    }

    if (device.is_critical) {
      next[CRITICAL_STATUS_COUNT_FIELD[oldStatus]] -= 1
      next[CRITICAL_STATUS_COUNT_FIELD[newStatus]] += 1
    }
  }

  const oldComboField = QUALITY_COMBO_FIELD[`${oldStatus}:${oldQuality}`]
  const newComboField = QUALITY_COMBO_FIELD[`${newStatus}:${newQuality}`]
  if (oldComboField !== newComboField) {
    if (oldComboField) next[oldComboField] -= 1
    if (newComboField) next[newComboField] += 1
  }

  return next
}

// ── Fleet-wide stats (all dashboards combined) ───────────────────────────────
// Dashboard.vue's overview "stats" used to be a Vue computed that iterated
// every dashboard/panel/device on every single WebSocket message, because it
// depends on the whole `dashboards` array and aggregates across all of it.
// Moving the aggregation here mirrors the per-dashboard incremental approach
// above: computeFleetStats does the full O(fleet) pass (used once per fetch,
// same cadence as the rest of the already-O(fleet) fetch work), and
// applyFleetIncrementalChange applies just one device's delta in O(1).
const fleetIpRefCounts = { UP: new Map(), FLICKERING: new Map(), DOWN: new Map() }
const fleetCriticalIpRefCounts = { UP: new Map(), FLICKERING: new Map(), DOWN: new Map() }

const FLEET_STATUS_FIELD = { UP: 'up', FLICKERING: 'flickering', DOWN: 'down' }
const FLEET_UNIQUE_IP_FIELD = { UP: 'uniqueUpIPs', FLICKERING: 'uniqueFlickeringIPs', DOWN: 'uniqueDownIPs' }
const FLEET_CRITICAL_STATUS_FIELD = { UP: 'criticalUp', FLICKERING: 'criticalFlickering', DOWN: 'criticalDown' }
const FLEET_CRITICAL_UNIQUE_IP_FIELD = { UP: 'uniqueCriticalUpIPs', FLICKERING: 'uniqueCriticalFlickeringIPs', DOWN: 'uniqueCriticalDownIPs' }
const FLEET_QUALITY_COMBO_FIELD = {
  'UP:DEGRADED': 'upDegraded', 'UP:BAD': 'upBad',
  'FLICKERING:DEGRADED': 'flickeringDegraded', 'FLICKERING:BAD': 'flickeringBad',
}
const FLEET_CRITICAL_QUALITY_COMBO_FIELD = {
  'UP:DEGRADED': 'criticalUpDegraded', 'UP:BAD': 'criticalUpBad',
  'FLICKERING:DEGRADED': 'criticalFlickeringDegraded', 'FLICKERING:BAD': 'criticalFlickeringBad',
}

const ZERO_FLEET_STATS = {
  dashboards: 0, panels: 0, total: 0, up: 0, flickering: 0, down: 0,
  uniqueIPs: 0, uniqueUpIPs: 0, uniqueFlickeringIPs: 0, uniqueDownIPs: 0,
  critical: 0, criticalUp: 0, criticalFlickering: 0, criticalDown: 0,
  uniqueCriticalIPs: 0, uniqueCriticalUpIPs: 0, uniqueCriticalFlickeringIPs: 0, uniqueCriticalDownIPs: 0,
  upDegraded: 0, upBad: 0, flickeringDegraded: 0, flickeringBad: 0,
  criticalUpDegraded: 0, criticalUpBad: 0, criticalFlickeringDegraded: 0, criticalFlickeringBad: 0,
}

// Full recompute across every dashboard/panel/device. Also (re)primes the
// fleet IP refcount maps as a side effect, exactly like recomputeDashboardCounts
// does for a single dashboard.
function computeFleetStats(dashboards) {
  const list = dashboards || []
  let totalPanels = 0, total = 0, up = 0, flickering = 0, down = 0
  let critical = 0, criticalUp = 0, criticalFlickering = 0, criticalDown = 0
  let upDegraded = 0, upBad = 0, flickeringDegraded = 0, flickeringBad = 0
  let criticalUpDegraded = 0, criticalUpBad = 0, criticalFlickeringDegraded = 0, criticalFlickeringBad = 0
  const allIPs = new Set(), upIPs = new Set(), flickeringIPs = new Set(), downIPs = new Set()
  const criticalIPs = new Set(), criticalUpIPs = new Set(), criticalFlickeringIPs = new Set(), criticalDownIPs = new Set()

  fleetIpRefCounts.UP.clear(); fleetIpRefCounts.FLICKERING.clear(); fleetIpRefCounts.DOWN.clear()
  fleetCriticalIpRefCounts.UP.clear(); fleetCriticalIpRefCounts.FLICKERING.clear(); fleetCriticalIpRefCounts.DOWN.clear()

  for (const dashboard of list) {
    for (const panel of (dashboard.panels || [])) {
      totalPanels++
      for (const device of (panel.devices || [])) {
        total++
        const st = normalizeStatus(device.status)
        const q = normalizeQuality(device.quality)
        if (device.ip) allIPs.add(device.ip)
        if (st === 'UP') {
          up++
          if (device.ip) { upIPs.add(device.ip); claimIpInBucket(fleetIpRefCounts.UP, device.ip) }
          if (q === 'DEGRADED') upDegraded++
          else if (q === 'BAD') upBad++
        } else if (st === 'FLICKERING') {
          flickering++
          if (device.ip) { flickeringIPs.add(device.ip); claimIpInBucket(fleetIpRefCounts.FLICKERING, device.ip) }
          if (q === 'DEGRADED') flickeringDegraded++
          else if (q === 'BAD') flickeringBad++
        } else if (st === 'DOWN') {
          down++
          if (device.ip) { downIPs.add(device.ip); claimIpInBucket(fleetIpRefCounts.DOWN, device.ip) }
        }
        if (device.is_critical) {
          critical++
          if (device.ip) criticalIPs.add(device.ip)
          if (st === 'UP') {
            criticalUp++
            if (device.ip) { criticalUpIPs.add(device.ip); claimIpInBucket(fleetCriticalIpRefCounts.UP, device.ip) }
            if (q === 'DEGRADED') criticalUpDegraded++
            else if (q === 'BAD') criticalUpBad++
          } else if (st === 'FLICKERING') {
            criticalFlickering++
            if (device.ip) { criticalFlickeringIPs.add(device.ip); claimIpInBucket(fleetCriticalIpRefCounts.FLICKERING, device.ip) }
            if (q === 'DEGRADED') criticalFlickeringDegraded++
            else if (q === 'BAD') criticalFlickeringBad++
          } else if (st === 'DOWN') {
            criticalDown++
            if (device.ip) { criticalDownIPs.add(device.ip); claimIpInBucket(fleetCriticalIpRefCounts.DOWN, device.ip) }
          }
        }
      }
    }
  }

  return {
    dashboards: list.length,
    panels: totalPanels,
    total, up, flickering, down,
    uniqueIPs: allIPs.size, uniqueUpIPs: upIPs.size, uniqueFlickeringIPs: flickeringIPs.size, uniqueDownIPs: downIPs.size,
    critical, criticalUp, criticalFlickering, criticalDown,
    uniqueCriticalIPs: criticalIPs.size, uniqueCriticalUpIPs: criticalUpIPs.size,
    uniqueCriticalFlickeringIPs: criticalFlickeringIPs.size, uniqueCriticalDownIPs: criticalDownIPs.size,
    upDegraded, upBad, flickeringDegraded, flickeringBad,
    criticalUpDegraded, criticalUpBad, criticalFlickeringDegraded, criticalFlickeringBad,
  }
}

// Applies a single device's status/quality change to already-computed fleet
// stats. `device` is used only for its `ip`/`is_critical`.
function applyFleetIncrementalChange(stats, device, oldStatus, oldQuality, newStatus, newQuality) {
  if (oldStatus === newStatus && oldQuality === newQuality) return stats

  const next = { ...stats }

  if (oldStatus !== newStatus) {
    if (FLEET_STATUS_FIELD[oldStatus]) next[FLEET_STATUS_FIELD[oldStatus]] -= 1
    if (FLEET_STATUS_FIELD[newStatus]) next[FLEET_STATUS_FIELD[newStatus]] += 1

    if (device.ip) {
      const oldBucket = fleetIpRefCounts[oldStatus]
      const newBucket = fleetIpRefCounts[newStatus]
      if (oldBucket && releaseIpFromBucket(oldBucket, device.ip)) next[FLEET_UNIQUE_IP_FIELD[oldStatus]] -= 1
      if (newBucket && claimIpInBucket(newBucket, device.ip)) next[FLEET_UNIQUE_IP_FIELD[newStatus]] += 1
    }

    if (device.is_critical) {
      if (FLEET_CRITICAL_STATUS_FIELD[oldStatus]) next[FLEET_CRITICAL_STATUS_FIELD[oldStatus]] -= 1
      if (FLEET_CRITICAL_STATUS_FIELD[newStatus]) next[FLEET_CRITICAL_STATUS_FIELD[newStatus]] += 1

      if (device.ip) {
        const oldCriticalBucket = fleetCriticalIpRefCounts[oldStatus]
        const newCriticalBucket = fleetCriticalIpRefCounts[newStatus]
        if (oldCriticalBucket && releaseIpFromBucket(oldCriticalBucket, device.ip)) next[FLEET_CRITICAL_UNIQUE_IP_FIELD[oldStatus]] -= 1
        if (newCriticalBucket && claimIpInBucket(newCriticalBucket, device.ip)) next[FLEET_CRITICAL_UNIQUE_IP_FIELD[newStatus]] += 1
      }
    }
  }

  const oldComboField = FLEET_QUALITY_COMBO_FIELD[`${oldStatus}:${oldQuality}`]
  const newComboField = FLEET_QUALITY_COMBO_FIELD[`${newStatus}:${newQuality}`]
  if (oldComboField !== newComboField) {
    if (oldComboField) next[oldComboField] -= 1
    if (newComboField) next[newComboField] += 1
  }

  if (device.is_critical) {
    const oldCriticalComboField = FLEET_CRITICAL_QUALITY_COMBO_FIELD[`${oldStatus}:${oldQuality}`]
    const newCriticalComboField = FLEET_CRITICAL_QUALITY_COMBO_FIELD[`${newStatus}:${newQuality}`]
    if (oldCriticalComboField !== newCriticalComboField) {
      if (oldCriticalComboField) next[oldCriticalComboField] -= 1
      if (newCriticalComboField) next[newCriticalComboField] += 1
    }
  }

  return next
}

export const useDashboardStore = defineStore('dashboard', {
  state: () => ({
    dashboards: [],
    currentDashboard: null,
    loading: false,
    error: null,
    deviceDashboardMap: {},
    deviceStatusMap: {},
    deviceQualityMap: {},
    deviceStatusSeq: {}, // per-device monotonic counter, incremented on every WS update
    capQualityByStatus: true, // mirrors backend cap_quality_by_status; default true for safety
    currentDashboardHistorical: false,
    fleetStats: null, // set by fetchDashboards; null until the first fetch completes
  }),

  getters: {
    getDashboardById: (state) => (id) => {
      return state.dashboards.find(dashboard => dashboard.id === parseInt(id, 10))
    },

    deviceStats: (state) => {
      if (!state.currentDashboard) return { up: 0, down: 0, flickering: 0, total: 0 }
      const panels = Array.isArray(state.currentDashboard.panels) ? state.currentDashboard.panels : []

      const stats = { up: 0, down: 0, flickering: 0, total: 0 }
      panels.forEach(panel => {
        const devices = Array.isArray(panel.devices) ? panel.devices : []
        devices.forEach(device => {
          stats.total++
          const status = normalizeStatus(device.status)
          if (status === 'UP') stats.up++
          else if (status === 'DOWN') stats.down++
          else if (status === 'FLICKERING') stats.flickering++
        })
      })
      return stats
    }
  },

  actions: {
    async fetchRuntimeConfig() {
      try {
        const resp = await apiService.getConfig()
        const val = resp.data?.cap_quality_by_status
        if (typeof val === 'boolean') this.capQualityByStatus = val
      } catch { /* keep default: true */ }
    },

    async fetchDashboards(options = {}) {
      // Fetch the backend policy once per session so capQualityByStatus matches.
      if (!_runtimeConfigFetched) {
        _runtimeConfigFetched = true
        this.fetchRuntimeConfig()
      }

      // Snapshot the revision BEFORE any await so every WS update that arrives
      // during the parallel fetch is captured and reapplied at commit time.
      const snapshotRevision = wsRevision
      const silent = Boolean(options.silent)
      const { signal } = options
      if (!silent) {
        this.loading = true
        this.error = null
      }

      try {
        const response = await apiService.getDashboards({ signal })
        throwIfAborted(signal)
        const dashboards = Array.isArray(response.data) ? response.data : []
        const nextDeviceDashboardMap = {}
        const nextDeviceStatusMap = {}
        const nextDeviceQualityMap = {}

        const enriched = await Promise.all(
          dashboards.map(async (dashboard) => {
            try {
              const detailResp = await apiService.getDashboard(dashboard.id, { signal })
              throwIfAborted(signal)
              const detail = detailResp.data || {}
              const panels = Array.isArray(detail.panels) ? detail.panels : []
              const devices = panels.flatMap(panel => Array.isArray(panel.devices) ? panel.devices : [])

              devices.forEach(device => {
                const deviceId = Number(device.id)
                if (!Number.isNaN(deviceId)) {
                  nextDeviceDashboardMap[deviceId] = Number(dashboard.id)
                  // Apply REST data with display-quality cap (only when policy is enabled).
                  // WS reapply happens below, after all parallel responses are collected.
                  const st = normalizeStatus(device.status)
                  const q = this.capQualityByStatus
                    ? capDisplayQuality(st, device.quality)
                    : normalizeQuality(device.quality)
                  nextDeviceStatusMap[deviceId] = st
                  nextDeviceQualityMap[deviceId] = q
                  device.status = st
                  device.quality = q
                }
              })

              const critical = devices.filter(d => d.is_critical)
              const muteAggregate = computeMuteAggregate(devices)
              return {
                ...dashboard,
                panels,
                panelCount: panels.length,
                totalDevices: devices.length,
                uniqueIPs: new Set(devices.map(d => d.ip).filter(Boolean)).size,
                upDevices: devices.filter(d => normalizeStatus(d.status) === 'UP').length,
                uniqueUpIPs: new Set(devices.filter(d => normalizeStatus(d.status) === 'UP').map(d => d.ip).filter(Boolean)).size,
                downDevices: devices.filter(d => normalizeStatus(d.status) === 'DOWN').length,
                uniqueDownIPs: new Set(devices.filter(d => normalizeStatus(d.status) === 'DOWN').map(d => d.ip).filter(Boolean)).size,
                flickeringDevices: devices.filter(d => normalizeStatus(d.status) === 'FLICKERING').length,
                uniqueFlickeringIPs: new Set(devices.filter(d => normalizeStatus(d.status) === 'FLICKERING').map(d => d.ip).filter(Boolean)).size,
                unknownDevices: devices.filter(d => normalizeStatus(d.status) === 'UNKNOWN').length,
                uniqueUnknownIPs: new Set(devices.filter(d => normalizeStatus(d.status) === 'UNKNOWN').map(d => d.ip).filter(Boolean)).size,
                criticalDevices: critical.length,
                criticalUpDevices: critical.filter(d => normalizeStatus(d.status) === 'UP').length,
                criticalDownDevices: critical.filter(d => normalizeStatus(d.status) === 'DOWN').length,
                criticalFlickeringDevices: critical.filter(d => normalizeStatus(d.status) === 'FLICKERING').length,
                criticalUnknownDevices: critical.filter(d => normalizeStatus(d.status) === 'UNKNOWN').length,
                upDegradedDevices: devices.filter(d => normalizeStatus(d.status) === 'UP' && normalizeQuality(d.quality) === 'DEGRADED').length,
                upBadDevices: devices.filter(d => normalizeStatus(d.status) === 'UP' && normalizeQuality(d.quality) === 'BAD').length,
                flickeringDegradedDevices: devices.filter(d => normalizeStatus(d.status) === 'FLICKERING' && normalizeQuality(d.quality) === 'DEGRADED').length,
                flickeringBadDevices: devices.filter(d => normalizeStatus(d.status) === 'FLICKERING' && normalizeQuality(d.quality) === 'BAD').length,
                unknownDegradedDevices: devices.filter(d => normalizeStatus(d.status) === 'UNKNOWN' && normalizeQuality(d.quality) === 'DEGRADED').length,
                unknownBadDevices: devices.filter(d => normalizeStatus(d.status) === 'UNKNOWN' && normalizeQuality(d.quality) === 'BAD').length,
                notificationsMuted: devices.length > 0 && devices.every(d => d.notifications_muted === true),
                notificationsMutedAlways: muteAggregate.notificationsMutedAlways,
                notificationsMutedUntil: muteAggregate.notificationsMutedUntil,
                loadFailed: false
              }
            } catch (error) {
              if (isAbortError(error)) throw error
              console.error(`Failed to load dashboard ${dashboard.id} (${dashboard.name}):`, error)

              // Prefer the last-known-good enriched dashboard (panels/counts) over
              // fabricating zeros: a transient per-dashboard failure (flaky network,
              // backend momentarily overloaded by this very N+1 fetch pattern)
              // should not make a populated dashboard look empty. loadFailed lets
              // the UI distinguish "genuinely 0 devices" from "failed to refresh".
              const previous = this.dashboards.find(d => Number(d.id) === Number(dashboard.id))
              if (previous) {
                return { ...previous, ...dashboard, panels: previous.panels, loadFailed: true }
              }
              return {
                ...dashboard,
                panelCount: 0, totalDevices: 0, uniqueIPs: 0,
                upDevices: 0, uniqueUpIPs: 0, downDevices: 0, uniqueDownIPs: 0,
                flickeringDevices: 0, uniqueFlickeringIPs: 0, unknownDevices: 0, uniqueUnknownIPs: 0,
                criticalDevices: 0, criticalUpDevices: 0, criticalDownDevices: 0,
                criticalFlickeringDevices: 0, criticalUnknownDevices: 0,
                upDegradedDevices: 0, upBadDevices: 0,
                flickeringDegradedDevices: 0, flickeringBadDevices: 0,
                unknownDegradedDevices: 0, unknownBadDevices: 0,
                notificationsMuted: false,
                notificationsMutedAlways: false,
                notificationsMutedUntil: null,
                loadFailed: true
              }
            }
          })
        )

        throwIfAborted(signal)

        // ── WS reapply pass ────────────────────────────────────────────────
        // Any WS update with revision > snapshotRevision arrived while the
        // parallel fetches were in-flight and is not reflected in the REST
        // data. Override those devices now, immediately before the single
        // atomic state assignment below, so no window remains.
        for (const dashboard of enriched) {
          let recompute = false
          for (const panel of (dashboard.panels || [])) {
            for (const device of (panel.devices || [])) {
              const deviceId = Number(device.id)
              if (Number.isNaN(deviceId)) continue
              const rev = deviceWsRevisions.get(deviceId) || 0
              if (rev > snapshotRevision && this.deviceStatusMap[deviceId]) {
                device.status = this.deviceStatusMap[deviceId]
                device.quality = this.deviceQualityMap[deviceId]
                nextDeviceStatusMap[deviceId] = device.status
                nextDeviceQualityMap[deviceId] = device.quality
                recompute = true
              }
            }
          }
          if (recompute) {
            Object.assign(dashboard, recomputeDashboardCounts(dashboard))
          }
        }

        // Prime the incremental-update IP refcount cache for every dashboard
        // (recomputeDashboardCounts above already did this for the ones the
        // WS-reapply pass touched; this covers the rest) so the next single-
        // device WebSocket update can apply its delta in O(1) instead of
        // falling back to a full recompute.
        for (const dashboard of enriched) {
          const devices = (dashboard.panels || []).flatMap(p => Array.isArray(p.devices) ? p.devices : [])
          primeDashboardIpRefCounts(dashboard.id, devices)
        }

        this.dashboards = enriched
        this.deviceDashboardMap = nextDeviceDashboardMap
        this.deviceStatusMap = nextDeviceStatusMap
        this.deviceQualityMap = nextDeviceQualityMap
        // computeFleetStats also (re)primes the fleet IP refcount maps used by
        // the incremental per-device update path in updateDeviceStatus.
        this.fleetStats = computeFleetStats(enriched)
      } catch (error) {
        if (isAbortError(error)) return
        if (silent) return  // don't wipe state or show errors on background refresh failures
        this.error = translateApiError(error, 'שגיאה בטעינת לוחות הבקרה')
        this.dashboards = []
        this.deviceDashboardMap = {}
        this.deviceStatusMap = {}
        this.deviceQualityMap = {}
        this.fleetStats = computeFleetStats([])
      } finally {
        if (!silent) {
          this.loading = false
        }
      }
    },

    async fetchDashboardById(id, options = {}) {
      // Snapshot revision BEFORE any await (issue 2 fix).
      const snapshotRevision = wsRevision
      const silent = Boolean(options.silent)
      const { signal } = options
      if (!silent) {
        this.loading = true
      }
      this.error = null

      try {
        const response = await apiService.getDashboard(id, { signal })
        throwIfAborted(signal)
        const dashboard = response.data || {}
        const panels = Array.isArray(dashboard.panels) ? dashboard.panels : []
        dashboard.panels = panels.map(panel => ({
          ...panel,
          devices: Array.isArray(panel.devices) ? panel.devices : []
        }))
        const nextDeviceDashboardMap = { ...this.deviceDashboardMap }
        const nextDeviceStatusMap = { ...this.deviceStatusMap }
        const nextDeviceQualityMap = { ...this.deviceQualityMap }

        dashboard.panels.forEach(panel => {
          panel.devices.forEach(device => {
            const deviceId = Number(device.id)
            if (!Number.isNaN(deviceId)) {
              nextDeviceDashboardMap[deviceId] = Number(dashboard.id)
              const st = normalizeStatus(device.status)
              const q = this.capQualityByStatus
                ? capDisplayQuality(st, device.quality)
                : normalizeQuality(device.quality)
              nextDeviceStatusMap[deviceId] = st
              nextDeviceQualityMap[deviceId] = q
              device.status = st
              device.quality = q
            }
          })
        })

        // WS reapply pass (same pattern as fetchDashboards).
        dashboard.panels.forEach(panel => {
          panel.devices.forEach(device => {
            const deviceId = Number(device.id)
            if (!Number.isNaN(deviceId)) {
              const rev = deviceWsRevisions.get(deviceId) || 0
              if (rev > snapshotRevision && this.deviceStatusMap[deviceId]) {
                device.status = this.deviceStatusMap[deviceId]
                device.quality = this.deviceQualityMap[deviceId]
                nextDeviceStatusMap[deviceId] = device.status
                nextDeviceQualityMap[deviceId] = device.quality
              }
            }
          })
        })

        throwIfAborted(signal)
        this.deviceDashboardMap = nextDeviceDashboardMap
        this.deviceStatusMap = nextDeviceStatusMap
        this.deviceQualityMap = nextDeviceQualityMap
        this.currentDashboard = dashboard
        this.currentDashboardHistorical = false
      } catch (error) {
        if (isAbortError(error)) return
        this.error = translateApiError(error, 'שגיאה בטעינת לוח הבקרה')
        if (!silent) {
          this.currentDashboard = null
        }
        if (error.response?.status === 404) {
          throw error
        }
      } finally {
        if (!silent) {
          this.loading = false
        }
      }
    },

    async fetchDashboardSnapshotById(id, at, options = {}) {
      const silent = Boolean(options.silent)
      const { signal } = options
      if (!silent) {
        this.loading = true
      }
      this.error = null

      try {
        const response = await apiService.getDashboardSnapshot(id, at, { signal })
        throwIfAborted(signal)
        const dashboard = response.data || {}
        const panels = Array.isArray(dashboard.panels) ? dashboard.panels : []
        dashboard.panels = panels.map(panel => ({
          ...panel,
          devices: Array.isArray(panel.devices) ? panel.devices : []
        }))
        const nextDeviceDashboardMap = { ...this.deviceDashboardMap }
        const nextDeviceStatusMap = { ...this.deviceStatusMap }
        const nextDeviceQualityMap = { ...this.deviceQualityMap }

        dashboard.panels.forEach(panel => {
          panel.devices.forEach(device => {
            const deviceId = Number(device.id)
            if (!Number.isNaN(deviceId)) {
              nextDeviceDashboardMap[deviceId] = Number(dashboard.id)
              const st = normalizeStatus(device.status)
              const q = this.capQualityByStatus
                ? capDisplayQuality(st, device.quality)
                : normalizeQuality(device.quality)
              nextDeviceStatusMap[deviceId] = st
              nextDeviceQualityMap[deviceId] = q
              device.status = st
              device.quality = q
            }
          })
        })

        throwIfAborted(signal)
        this.deviceDashboardMap = nextDeviceDashboardMap
        this.deviceStatusMap = nextDeviceStatusMap
        this.deviceQualityMap = nextDeviceQualityMap
        this.currentDashboard = dashboard
        this.currentDashboardHistorical = true
      } catch (error) {
        if (isAbortError(error)) return
        this.error = translateApiError(error, 'שגיאה בטעינת תמונת לוח הבקרה')
        if (!silent) {
          this.currentDashboard = null
        }
        if (error.response?.status === 404) {
          throw error
        }
      } finally {
        if (!silent) {
          this.loading = false
        }
      }
    },

    updateDeviceStatus(deviceId, newStatus, quality) {
      const normalizedDeviceId = Number(deviceId)
      if (Number.isNaN(normalizedDeviceId)) return

      const nextStatus = normalizeStatus(newStatus)
      const hasQuality = quality !== undefined && quality !== null && quality !== ''
      const nextQuality = hasQuality ? normalizeQuality(quality) : null
      const cappedQuality = nextQuality
        ? (this.capQualityByStatus ? capDisplayQuality(nextStatus, nextQuality) : nextQuality)
        : null

      this.deviceStatusMap[normalizedDeviceId] = nextStatus
      if (cappedQuality) {
        this.deviceQualityMap[normalizedDeviceId] = cappedQuality
      }
      // Monotonic counter watched by DeviceDetails — fires even when the status
      // value doesn't change (e.g. stale deviceStatusMap after a reconnect).
      this.deviceStatusSeq[normalizedDeviceId] = (this.deviceStatusSeq[normalizedDeviceId] || 0) + 1
      // Increment the global revision and record it for this device so any
      // in-flight REST fetch can detect that its data is stale for this device.
      wsRevision++
      deviceWsRevisions.set(normalizedDeviceId, wsRevision)

      // Update currentDashboard (panel detail view)
      if (this.currentDashboard && !this.currentDashboardHistorical) {
        const panels = Array.isArray(this.currentDashboard.panels) ? this.currentDashboard.panels : []
        panels.forEach(panel => {
          ;(Array.isArray(panel.devices) ? panel.devices : []).forEach(device => {
            if (Number(device.id) === normalizedDeviceId) {
              device.status = nextStatus
              if (cappedQuality) device.quality = cappedQuality
            }
          })
        })
      }

      // Update the one dashboard that contains this device, then recompute its
      // counts from the actual panel data so they never drift. A device only
      // ever belongs to a single panel/dashboard, so deviceDashboardMap (kept
      // authoritative by every fetchDashboards/fetchDashboardById call) gives
      // an O(1) lookup instead of scanning every dashboard's devices to find
      // it — this used to run on every single WebSocket status message and
      // scaled with the total device count across the whole fleet.
      const targetDashboardId = this.deviceDashboardMap[normalizedDeviceId]
      const targetIndex = targetDashboardId !== undefined
        ? this.dashboards.findIndex(d => Number(d.id) === Number(targetDashboardId))
        : -1

      // Tracks the matched device + its pre-update status/quality regardless
      // of which branch below finds it, so the fleet-wide stats update after
      // this if/else only has to be written once.
      let fleetDevice = null
      let fleetOldStatus = null
      let fleetOldQuality = null

      if (targetIndex !== -1) {
        const dashboard = this.dashboards[targetIndex]
        const panels = Array.isArray(dashboard.panels) ? dashboard.panels : []
        let matchedDevice = null
        let oldStatus = null
        let oldQuality = null
        for (const panel of panels) {
          for (const device of (panel.devices || [])) {
            if (Number(device.id) === normalizedDeviceId) {
              oldStatus = normalizeStatus(device.status)
              oldQuality = normalizeQuality(device.quality)
              device.status = nextStatus
              if (cappedQuality) device.quality = cappedQuality
              matchedDevice = device
            }
          }
        }
        if (matchedDevice) {
          const newQuality = normalizeQuality(matchedDevice.quality)
          this.dashboards.splice(
            targetIndex, 1,
            applyIncrementalStatusChange({ ...dashboard, panels }, matchedDevice, oldStatus, oldQuality, nextStatus, newQuality)
          )
          fleetDevice = matchedDevice
          fleetOldStatus = oldStatus
          fleetOldQuality = oldQuality
        }
      } else {
        // Fallback: deviceDashboardMap doesn't (yet) know this device — e.g. a
        // WS message arrived before the first dashboard fetch completed.
        // Fall back to the original full scan so no update is ever lost.
        this.dashboards = this.dashboards.map(dashboard => {
          const panels = Array.isArray(dashboard.panels) ? dashboard.panels : []
          let found = false
          for (const panel of panels) {
            for (const device of (panel.devices || [])) {
              if (Number(device.id) === normalizedDeviceId) {
                fleetOldStatus = normalizeStatus(device.status)
                fleetOldQuality = normalizeQuality(device.quality)
                device.status = nextStatus
                if (cappedQuality) device.quality = cappedQuality
                found = true
                fleetDevice = device
              }
            }
          }
          if (!found) return dashboard
          return recomputeDashboardCounts({ ...dashboard, panels })
        })
      }

      // Fleet-wide stats (Dashboard.vue's overview totals across every
      // dashboard) get the same O(1) incremental treatment as the single
      // dashboard above, with the same cache-miss safety net.
      if (fleetDevice) {
        const fleetNewQuality = normalizeQuality(fleetDevice.quality)
        this.fleetStats = this.fleetStats
          ? applyFleetIncrementalChange(this.fleetStats, fleetDevice, fleetOldStatus, fleetOldQuality, nextStatus, fleetNewQuality)
          : computeFleetStats(this.dashboards)
      }
    }
  }
})

// Exported for unit tests only, to verify the incremental update paths
// (applyIncrementalStatusChange, applyFleetIncrementalChange) always agree
// with the full recomputes they're meant to be faster equivalents of.
export const __testing = {
  recomputeDashboardCounts, applyIncrementalStatusChange,
  computeFleetStats, applyFleetIncrementalChange,
  normalizeStatus, normalizeQuality,
}

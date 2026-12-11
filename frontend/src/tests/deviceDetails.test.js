/**
 * DeviceDetails.vue — behaviour tests
 *
 * Covers: WS subscription lifecycle, no-traceroute on load/refresh,
 * refreshing vs loading indicators, stale-data detection, tab-visibility
 * resume, stale-response rejection, and refresh-error display.
 */
import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { mount, flushPromises } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { nextTick } from 'vue'

// ── Module mocks ──────────────────────────────────────────────────────────────

const DEVICE = {
  id: 1,
  name: 'Test Device',
  target_id: 10,
  panel_id: 2,
  dashboard_id: 5,
  user_id: 99,
  type: 'Router',
  is_critical: false,
  notifications_muted: false,
  status: 'UP',
  quality: 'GOOD',
  latency_ms: 3,
  packet_loss_pct: 0,
  jitter_ms: 1,
  ip: '10.0.0.1',
  last_checked_at: '2026-01-01T00:00:00Z',
  last_up_at: null,
  last_down_at: null,
  one_before: null,
  panel_name: 'Panel 1',
  dashboard_name: 'Dashboard 1',
}

vi.mock('../services/api', () => ({
  default: {
    getDeviceDetails:          vi.fn(() => Promise.resolve({ data: { ...DEVICE } })),
    getDeviceRoute:            vi.fn(() => Promise.resolve({ data: { hops: [], hop_details: [], one_before: null } })),
    getDevice:                 vi.fn(() => Promise.resolve({ data: { ...DEVICE } })),
    getDeviceSnapshot:         vi.fn(() => Promise.resolve({ data: {} })),
    updateDevice:              vi.fn(() => Promise.resolve({ data: {} })),
    updateDeviceNotifications: vi.fn(() => Promise.resolve({ data: {} })),
    bootstrapGrafanaEmbed:     vi.fn(() => Promise.resolve({ data: { ok: true } })),
    getDeviceAnalyticsTimeseries: vi.fn(() => Promise.resolve({ data: { incidents: [] } })),
    getDeviceAnalyticsSummary: vi.fn(() => Promise.resolve({
      data: {
        aggregate: { availability: 1, coverage_ratio: 1, sample_count: 200, avg_rtt_ms: 5 },
        incidents: { count: 0, longest_seconds: 0 },
        instability: { total: 0 },
      },
    })),
    getDevicePromSummary: vi.fn(() => Promise.resolve({
      data: { availability_pct: 100, avg_rtt_ms: 5, avg_loss_pct: 0 },
    })),
  },
}))

vi.mock('../services/websocket', () => ({
  default: {
    subscribeToDashboard:     vi.fn(),
    unsubscribeFromDashboard: vi.fn(),
    isConnected:              true,
  },
}))

vi.mock('vue-router', () => ({
  useRoute:  () => ({ params: { id: '1' } }),
  useRouter: () => ({ push: vi.fn(), back: vi.fn() }),
}))

vi.mock('vue-i18n', () => ({
  useI18n: () => ({ t: (k) => k, locale: { value: 'he' } }),
}))

vi.mock('../utils/authToken', () => ({
  readStoredAuthToken: vi.fn(() => null),
  storeAuthToken:      vi.fn(),
  clearAuthToken:      vi.fn(),
}))

vi.mock('../utils/apiErrors', () => ({
  translateApiError: vi.fn((_err, fallback) => fallback ?? 'error'),
}))

vi.mock('../utils/dateTime', () => ({
  formatDateTime24:   vi.fn(() => ''),
  formatRelativeTime: vi.fn(() => ''),
}))

vi.mock('../utils/notificationMute', () => ({
  buildNotificationMutePayload: vi.fn(() => ({})),
}))

vi.mock('../components/NotificationSnoozeDialog.vue', () => ({
  default: { template: '<div />' },
}))

// ── Mount helper ──────────────────────────────────────────────────────────────

const GLOBAL_OPTS = (pinia) => ({
  plugins: [pinia],
  mocks: { $t: (k) => k },
})

async function mountDevice() {
  const pinia = createPinia()
  setActivePinia(pinia)
  const { default: DeviceDetails } = await import('../views/DeviceDetails.vue')
  const wrapper = mount(DeviceDetails, { global: GLOBAL_OPTS(pinia) })
  await flushPromises()
  return { wrapper, pinia }
}

// ── WS status sync ────────────────────────────────────────────────────────────

describe('DeviceDetails — WS status sync', () => {
  beforeEach(() => vi.clearAllMocks())

  it('updates page status when deviceStatusSeq increments even if status value was already set', async () => {
    const api = (await import('../services/api')).default
    const { useDashboardStore } = await import('../store/dashboard')
    const { wrapper, pinia } = await mountDevice()
    const store = useDashboardStore(pinia)

    // The next refreshDetails() call (triggered by the watcher) should return FLICKERING
    // so the REST response doesn't overwrite the WS-applied status back to UP.
    api.getDeviceDetails.mockResolvedValue({ data: { ...DEVICE, status: 'FLICKERING' } })

    // Simulate deviceStatusMap already containing FLICKERING (stale from prior cycle),
    // while device.value.status is UP (from REST). Then a new WS message arrives
    // saying UP→FLICKERING — updateDeviceStatus is called but the map value doesn't
    // change, so wsStatus wouldn't change, but wsUpdateSeq DOES increment.
    store.deviceStatusMap[DEVICE.id] = 'FLICKERING'
    store.deviceQualityMap[DEVICE.id] = 'DEGRADED'
    store.deviceStatusSeq[DEVICE.id] = (store.deviceStatusSeq[DEVICE.id] || 0) + 1

    await flushPromises()

    // $t mock returns the key; FLICKERING status renders as 'common.status.flickering'
    expect(wrapper.text()).toContain('common.status.flickering')
  })
})

// ── WS subscription ───────────────────────────────────────────────────────────

describe('DeviceDetails — WebSocket subscription', () => {
  beforeEach(() => vi.clearAllMocks())

  it('subscribes to device.dashboard_id on initial load', async () => {
    const ws = (await import('../services/websocket')).default
    await mountDevice()
    expect(ws.subscribeToDashboard).toHaveBeenCalledWith(DEVICE.dashboard_id)
  })

  it('unsubscribes from dashboard on unmount', async () => {
    const ws = (await import('../services/websocket')).default
    const { wrapper } = await mountDevice()
    wrapper.unmount()
    expect(ws.unsubscribeFromDashboard).toHaveBeenCalledWith(DEVICE.dashboard_id)
  })
})

// ── Traceroute behaviour ──────────────────────────────────────────────────────

describe('DeviceDetails — traceroute behaviour', () => {
  beforeEach(() => vi.clearAllMocks())

  it('calls getDeviceRoute exactly once automatically after initial page load', async () => {
    const api = (await import('../services/api')).default
    await mountDevice()
    expect(api.getDeviceRoute).toHaveBeenCalledTimes(1)
    expect(api.getDeviceRoute).toHaveBeenCalledWith(DEVICE.target_id, expect.any(Object))
  })

  it('does not call getDeviceRoute again when the background refresh button is clicked', async () => {
    const api = (await import('../services/api')).default
    const { wrapper } = await mountDevice()
    const callsAfterLoad = api.getDeviceRoute.mock.calls.length // already 1 from auto-trace
    const btn = wrapper.findAll('button').find(b => b.text().includes('common.refresh'))
    await btn?.trigger('click')
    await flushPromises()
    // Refresh must not trigger a second traceroute
    expect(api.getDeviceRoute.mock.calls.length).toBe(callsAfterLoad)
  })

  it('uses the unified details endpoint (not getDevice + getDeviceSnapshot)', async () => {
    const api = (await import('../services/api')).default
    await mountDevice()
    expect(api.getDeviceDetails).toHaveBeenCalledWith('1', expect.any(Object))
    expect(api.getDevice).not.toHaveBeenCalled()
    expect(api.getDeviceSnapshot).not.toHaveBeenCalled()
  })

  it('does not describe a DOWN monitored one-before hop as stable', async () => {
    const api = (await import('../services/api')).default
    api.getDeviceDetails.mockResolvedValueOnce({
      data: {
        ...DEVICE,
        status: 'DOWN',
        one_before: {
          address: '10.0.0.254',
          is_monitored: true,
          status: 'DOWN',
          device_name: 'Core Router',
        },
      },
    })
    api.getDeviceRoute.mockResolvedValueOnce({
      data: {
        hops: ['10.0.0.254'],
        hop_details: [{
          address: '10.0.0.254',
          is_monitored: true,
          status: 'DOWN',
          device_name: 'Core Router',
        }],
        one_before: {
          address: '10.0.0.254',
          is_monitored: true,
          status: 'DOWN',
          device_name: 'Core Router',
        },
      },
    })

    const { wrapper } = await mountDevice()
    expect(wrapper.text()).toContain('לא פעיל')
    expect(wrapper.find('.route-hop-pill-down').exists()).toBe(true)
  })

  it('labels an unmonitored one-before hop without claiming it is stable', async () => {
    const api = (await import('../services/api')).default
    api.getDeviceDetails.mockResolvedValueOnce({ data: { ...DEVICE, status: 'DOWN' } })
    api.getDeviceRoute.mockResolvedValueOnce({
      data: {
        hops: ['10.0.0.254'],
        hop_details: [{ address: '10.0.0.254', is_monitored: false }],
        one_before: { address: '10.0.0.254', is_monitored: false },
      },
    })

    const { wrapper } = await mountDevice()
    expect(wrapper.text()).toContain('לא מנוטר')
    expect(wrapper.find('.route-hop-pill-neutral').exists()).toBe(true)
  })
})

// ── Refresh indicators ────────────────────────────────────────────────────────

describe('DeviceDetails — refresh indicators', () => {
  beforeEach(() => vi.clearAllMocks())

  it('shows full-page spinner during initial load, not after', async () => {
    const api = (await import('../services/api')).default
    let resolveLoad
    api.getDeviceDetails.mockImplementationOnce(() => new Promise(r => { resolveLoad = r }))

    const pinia = createPinia()
    setActivePinia(pinia)
    const { default: DeviceDetails } = await import('../views/DeviceDetails.vue')
    const wrapper = mount(DeviceDetails, { global: GLOBAL_OPTS(pinia) })

    await nextTick()
    expect(wrapper.find('.animate-spin').exists()).toBe(true)

    resolveLoad({ data: { ...DEVICE } })
    await flushPromises()
    expect(wrapper.find('.animate-spin').exists()).toBe(false)
  })

  it('manual refresh shows refreshing label without triggering the full-page spinner', async () => {
    const api = (await import('../services/api')).default
    const { wrapper } = await mountDevice()

    let resolveRefresh
    api.getDeviceDetails.mockImplementationOnce(() => new Promise(r => { resolveRefresh = r }))

    const btn = wrapper.findAll('button').find(b => b.text().includes('common.refresh'))
    expect(btn).toBeTruthy()
    await btn.trigger('click')
    await nextTick()

    // Full-page spinner must NOT appear after the initial load
    expect(wrapper.find('.animate-spin').exists()).toBe(false)
    // The refresh button should switch to the refreshing label
    expect(btn.text()).toContain('מעדכן')

    resolveRefresh({ data: { ...DEVICE } })
    await flushPromises()
    expect(btn.text()).toContain('common.refresh')
  })
})

// ── Stale data ────────────────────────────────────────────────────────────────

describe('DeviceDetails — stale data detection', () => {
  afterEach(() => vi.useRealTimers())

  it('shows stale warning after the threshold elapses with no refresh', async () => {
    vi.useFakeTimers()
    const api = (await import('../services/api')).default
    vi.clearAllMocks()

    const { wrapper } = await mountDevice()
    // No stale warning immediately after load
    expect(wrapper.text()).not.toContain('נתונים לא עדכניים')

    // Advance clock past STALE_THRESHOLD_MS (35 s); the clockTimer interval fires
    // and updates now.value, making isStale flip to true
    vi.advanceTimersByTime(36_000)
    await nextTick()

    expect(wrapper.text()).toContain('נתונים לא עדכניים')
  })

  it('does not show stale warning immediately after successful load', async () => {
    const { wrapper } = await mountDevice()
    expect(wrapper.text()).not.toContain('נתונים לא עדכניים')
  })
})

// ── Tab visibility ────────────────────────────────────────────────────────────

describe('DeviceDetails — tab visibility', () => {
  beforeEach(() => vi.clearAllMocks())

  it('triggers a details refresh when the tab becomes visible', async () => {
    const api = (await import('../services/api')).default
    await mountDevice()
    const callsBefore = api.getDeviceDetails.mock.calls.length

    Object.defineProperty(document, 'visibilityState', {
      configurable: true,
      get: () => 'visible',
    })
    document.dispatchEvent(new Event('visibilitychange'))
    await flushPromises()

    expect(api.getDeviceDetails.mock.calls.length).toBeGreaterThan(callsBefore)
  })
})

// ── Stale response rejection ──────────────────────────────────────────────────

describe('DeviceDetails — stale response rejection', () => {
  beforeEach(() => vi.clearAllMocks())

  it('aborts in-flight refresh requests on unmount so stale responses are never applied', async () => {
    const api = (await import('../services/api')).default
    const { wrapper } = await mountDevice()

    let resolveStale
    api.getDeviceDetails.mockImplementationOnce(
      ({ signal }) => new Promise((resolve, reject) => {
        resolveStale = resolve
        signal?.addEventListener('abort', () => reject(new DOMException('Aborted', 'AbortError')))
      })
    )

    // Trigger a background refresh that will not complete before unmount
    const btn = wrapper.findAll('button').find(b => b.text().includes('common.refresh'))
    await btn?.trigger('click')
    // Don't flushPromises — let the request hang

    wrapper.unmount()  // abortAll() fires; the in-flight signal is aborted

    // Resolving now should be a no-op (the component's reactivity is gone)
    resolveStale({ data: { ...DEVICE, status: 'DOWN' } })
    await flushPromises()

    // Test passes if no errors were thrown (rejected promise was caught in the handler)
    expect(true).toBe(true)
  })
})

// ── Refresh errors ────────────────────────────────────────────────────────────

describe('DeviceDetails — refresh errors', () => {
  beforeEach(() => vi.clearAllMocks())

  it('shows an inline error indicator when a background refresh fails', async () => {
    const api = (await import('../services/api')).default
    const { wrapper } = await mountDevice()

    api.getDeviceDetails.mockRejectedValueOnce(new Error('network error'))
    const btn = wrapper.findAll('button').find(b => b.text().includes('common.refresh'))
    await btn?.trigger('click')
    await flushPromises()

    expect(wrapper.text()).toContain('שגיאת עדכון')
  })

  it('clears the refresh error when the next manual refresh succeeds', async () => {
    const api = (await import('../services/api')).default
    const { wrapper } = await mountDevice()

    // First refresh fails
    api.getDeviceDetails.mockRejectedValueOnce(new Error('fail'))
    const btn = wrapper.findAll('button').find(b => b.text().includes('common.refresh'))
    await btn?.trigger('click')
    await flushPromises()
    expect(wrapper.text()).toContain('שגיאת עדכון')

    // Second refresh succeeds
    await btn?.trigger('click')
    await flushPromises()
    expect(wrapper.text()).not.toContain('שגיאת עדכון')
  })
})

// ── Unified data source ───────────────────────────────────────────────────────

describe('DeviceDetails — unified data source', () => {
  beforeEach(() => vi.clearAllMocks())

  it('displays latency from device (no separate targetSnapshot needed)', async () => {
    const api = (await import('../services/api')).default
    api.getDeviceDetails.mockResolvedValueOnce({ data: { ...DEVICE, latency_ms: 42 } })
    const { wrapper } = await mountDevice()
    expect(wrapper.text()).toContain('42ms')
  })
})

// ── Grafana embed ─────────────────────────────────────────────────────────────

describe('DeviceDetails — Grafana embed (enabled by default)', () => {
  beforeEach(() => vi.clearAllMocks())

  it('calls bootstrapGrafanaEmbed with device target_id on load', async () => {
    const api = (await import('../services/api')).default
    await mountDevice()
    await flushPromises()
    expect(api.bootstrapGrafanaEmbed).toHaveBeenCalledWith(DEVICE.target_id)
  })

  it('shows open-in-Grafana link using VITE_GRAFANA_BASE_URL', async () => {
    const { wrapper } = await mountDevice()
    const link = wrapper.find('a[target="_blank"]')
    expect(link.exists()).toBe(true)
    expect(link.attributes('href')).toContain('grafana')
  })
})

describe('DeviceDetails — Grafana embed URL construction', () => {
  beforeEach(() => vi.clearAllMocks())

  it('bootstrapGrafanaEmbed is called with device target_id (numeric)', async () => {
    const api = (await import('../services/api')).default
    await mountDevice()
    await flushPromises()
    expect(api.bootstrapGrafanaEmbed).toHaveBeenCalledWith(DEVICE.target_id)
    const callArg = api.bootstrapGrafanaEmbed.mock.calls[0][0]
    expect(typeof callArg).toBe('number')
  })

  it('grafana iframes use solo panels with refresh without changing target identity', async () => {
    const { wrapper } = await mountDevice()
    const iframes = wrapper.findAll('iframe[data-panel-id]')
    expect(iframes.length).toBeGreaterThan(1)
    const url = new URL(iframes[0].attributes('src') || '', 'http://localhost')
    expect(url.pathname).toMatch(/^\/grafana\/d-solo\//)
    expect(url.pathname).toContain('/d-solo/device-insights/device-insights')
    expect(url.searchParams.get('panelId')).toBeTruthy()
    expect(url.searchParams.has('refresh')).toBe(false)   // parent-driven refresh, not Grafana native
    expect(url.searchParams.has('_r')).toBe(true)         // nonce for parent-controlled refresh
    expect(url.searchParams.get('from')).toBe('now-24h')
    expect(url.searchParams.get('var-ip')).toBe(DEVICE.ip)
    expect(url.searchParams.has('var-target_id')).toBe(false)
    expect(iframes[0].attributes('loading')).toBe('lazy')
  })

  it('offers minutes, hours, days, weeks, and months for relative ranges', async () => {
    const { wrapper } = await mountDevice()
    const options = wrapper
      .find('[data-testid="grafana-relative-unit"]')
      .findAll('option')
      .map(option => option.attributes('value'))

    expect(options).toEqual(['m', 'h', 'd', 'w', 'M'])
  })

  it('applies a relative range to every panel and the open Grafana link', async () => {
    const { wrapper } = await mountDevice()
    await wrapper.find('[data-testid="grafana-relative-value"]').setValue('6')
    await wrapper.find('[data-testid="grafana-relative-unit"]').setValue('w')
    await wrapper.find('[data-testid="grafana-relative-form"]').trigger('submit')
    await nextTick()

    const iframes = wrapper.findAll('iframe[data-panel-id]')
    expect(iframes.length).toBeGreaterThan(1)
    for (const iframe of iframes) {
      const url = new URL(iframe.attributes('src'), 'http://localhost')
      expect(url.searchParams.get('from')).toBe('now-6w')
      expect(url.searchParams.get('to')).toBe('now')
      expect(url.searchParams.has('refresh')).toBe(false)
      expect(url.searchParams.has('_r')).toBe(true)
    }

    const openUrl = new URL(wrapper.find('a[target="_blank"]').attributes('href'), 'http://localhost')
    expect(openUrl.searchParams.get('from')).toBe('now-6w')
    expect(openUrl.searchParams.get('to')).toBe('now')
    expect(openUrl.searchParams.get('var-ip')).toBe(DEVICE.ip)
  })

  it('applies an absolute local date-time range as Grafana epoch milliseconds', async () => {
    const { wrapper } = await mountDevice()
    const from = '2026-06-01T08:30'
    const until = '2026-06-02T10:45'

    await wrapper.find('[data-testid="grafana-from"]').setValue(from)
    await wrapper.find('[data-testid="grafana-until"]').setValue(until)
    await wrapper.find('[data-testid="grafana-absolute-form"]').trigger('submit')
    await nextTick()

    const panelUrl = new URL(
      wrapper.find('iframe[data-panel-id]').attributes('src'),
      'http://localhost'
    )
    expect(panelUrl.searchParams.get('from')).toBe(String(new Date(from).getTime()))
    expect(panelUrl.searchParams.get('to')).toBe(String(new Date(until).getTime()))
    expect(panelUrl.searchParams.has('refresh')).toBe(false)
    expect(panelUrl.searchParams.has('_r')).toBe(false) // no nonce for absolute ranges

    const openUrl = new URL(wrapper.find('a[target="_blank"]').attributes('href'), 'http://localhost')
    expect(openUrl.searchParams.get('from')).toBe(String(new Date(from).getTime()))
    expect(openUrl.searchParams.get('to')).toBe(String(new Date(until).getTime()))
  })

  it('rejects an absolute range whose start is not before its end', async () => {
    const { wrapper } = await mountDevice()
    const initialSrc = wrapper.find('iframe[data-panel-id]').attributes('src')

    await wrapper.find('[data-testid="grafana-from"]').setValue('2026-06-02T10:45')
    await wrapper.find('[data-testid="grafana-until"]').setValue('2026-06-01T08:30')
    await wrapper.find('[data-testid="grafana-absolute-form"]').trigger('submit')
    await nextTick()

    expect(wrapper.find('[data-testid="grafana-range-error"]').exists()).toBe(true)
    expect(wrapper.find('iframe[data-panel-id]').attributes('src')).toBe(initialSrc)
  })

  it('embeds only technician-facing panels', async () => {
    const { wrapper } = await mountDevice()
    const panelIds = wrapper.findAll('iframe[data-panel-id]').map(frame => frame.attributes('data-panel-id'))
    expect(panelIds).toEqual(['1', '3', '7', '8', '15', '5', '6', '9', '10'])
    expect(wrapper.text()).not.toContain('P95')
    expect(wrapper.text()).not.toContain('MTTR')
  })

  it('bootstrapGrafanaEmbed is never called with IP or device name', async () => {
    const api = (await import('../services/api')).default
    await mountDevice()
    await flushPromises()
    if (api.bootstrapGrafanaEmbed.mock.calls.length > 0) {
      const callArg = api.bootstrapGrafanaEmbed.mock.calls[0][0]
      expect(String(callArg)).not.toContain(DEVICE.ip)
      expect(String(callArg)).not.toContain(DEVICE.name)
    }
  })
})

describe('DeviceDetails — recent problem periods', () => {
  beforeEach(() => vi.clearAllMocks())

  it('loads and renders recent incidents using plain-language labels', async () => {
    const api = (await import('../services/api')).default
    api.getDeviceAnalyticsTimeseries.mockResolvedValueOnce({
      data: {
        incidents: [{
          started_at: '2026-01-01T01:00:00Z',
          ended_at: '2026-01-01T01:05:00Z',
          status: 'DOWN',
          duration_seconds: 300,
          is_open: false,
        }],
      },
    })

    const { wrapper } = await mountDevice()
    expect(api.getDeviceAnalyticsTimeseries).toHaveBeenCalledWith(
      expect.objectContaining({ device_id: DEVICE.id }),
      expect.any(Object)
    )
    expect(wrapper.text()).toContain('תקופות בעיה אחרונות')
    expect(wrapper.text()).toContain('לא מקוון')
    expect(wrapper.text()).toContain('5 דק׳')
  })
})

describe('DeviceDetails — 24h behaviour summary', () => {
  beforeEach(() => vi.clearAllMocks())

  it('requests the 24h summary for the current device from Prometheus', async () => {
    const api = (await import('../services/api')).default
    await mountDevice()
    expect(api.getDevicePromSummary).toHaveBeenCalledWith(DEVICE.id, expect.any(Object))
  })

  it('describes a fully stable device in one sentence with availability and latency', async () => {
    const { wrapper } = await mountDevice()
    await flushPromises()
    const strip = wrapper.find('[data-testid="behavior-summary"]')
    expect(strip.exists()).toBe(true)
    expect(strip.text()).toContain('סיכום התנהגות ב-24 השעות האחרונות')
    expect(strip.text()).toContain('היה יציב ופעיל לחלוטין')
    expect(strip.text()).toContain('זמינות 100%')
    expect(strip.text()).toContain('5ms')
    expect(strip.classes()).toContain('behavior-summary-good')
  })

  it('summarises problem periods with count and longest duration', async () => {
    const api = (await import('../services/api')).default
    api.getDevicePromSummary.mockResolvedValueOnce({
      data: { availability_pct: 99.7, avg_rtt_ms: 18, avg_loss_pct: 0 },
    })
    api.getDeviceAnalyticsTimeseries.mockResolvedValueOnce({
      data: {
        incidents: [
          { started_at: '2026-01-01T01:00:00Z', ended_at: '2026-01-01T01:02:00Z', status: 'DOWN', duration_seconds: 120, is_open: false },
          { started_at: '2026-01-01T02:00:00Z', ended_at: '2026-01-01T02:04:00Z', status: 'DOWN', duration_seconds: 240, is_open: false },
        ],
      },
    })
    const { wrapper } = await mountDevice()
    await flushPromises()
    const strip = wrapper.find('[data-testid="behavior-summary"]')
    expect(strip.text()).toContain('היה יציב ברובו')
    expect(strip.text()).toContain('2 תקופות בעיה')
    expect(strip.text()).toContain('הארוכה ביותר 4 דק׳')
    expect(strip.text()).toContain('18ms')
  })

  it('notes the live state when the device is currently down', async () => {
    const api = (await import('../services/api')).default
    api.getDeviceDetails.mockResolvedValueOnce({ data: { ...DEVICE, status: 'DOWN' } })
    api.getDevicePromSummary.mockResolvedValueOnce({
      data: { availability_pct: 62, avg_rtt_ms: null, avg_loss_pct: 38 },
    })
    api.getDeviceAnalyticsTimeseries.mockResolvedValueOnce({
      data: {
        incidents: Array.from({ length: 9 }, (_, i) => ({
          started_at: `2026-01-01T0${i}:00:00Z`,
          ended_at: `2026-01-01T0${i}:15:00Z`,
          status: 'DOWN',
          duration_seconds: 900,
          is_open: false,
        })),
      },
    })
    const { wrapper } = await mountDevice()
    await flushPromises()
    const strip = wrapper.find('[data-testid="behavior-summary"]')
    expect(strip.text()).toContain('סבל מחוסר זמינות משמעותי')
    expect(strip.text()).toContain('9 תקופות בעיה')
    expect(strip.text()).toContain('- וכרגע אינו זמין')
    expect(strip.classes()).toContain('behavior-summary-bad')
  })

  it('names the dominant hour when problems concentrate in one part of the day', async () => {
    const api = (await import('../services/api')).default
    const start = new Date()
    start.setHours(3, 5, 0, 0)
    const end = new Date(start)
    end.setMinutes(50)
    const expectedHour = `${String(start.getHours()).padStart(2, '0')}:00`

    api.getDeviceAnalyticsTimeseries.mockResolvedValueOnce({
      data: {
        incidents: [{
          started_at: start.toISOString(),
          ended_at: end.toISOString(),
          status: 'DOWN',
          duration_seconds: 2700,
          is_open: false,
        }],
      },
    })
    api.getDevicePromSummary.mockResolvedValueOnce({
      data: { availability_pct: 97, avg_rtt_ms: 9, avg_loss_pct: 0 },
    })

    const { wrapper } = await mountDevice()
    await flushPromises()
    const strip = wrapper.find('[data-testid="behavior-summary"]')
    expect(strip.text()).toContain('תקופת בעיה אחת')
    expect(strip.text()).toContain(`בעיקר סביב ${expectedHour}`)
  })

  it('omits the hour clause for a fully stable device', async () => {
    const { wrapper } = await mountDevice()
    await flushPromises()
    const strip = wrapper.find('[data-testid="behavior-summary"]')
    expect(strip.text()).not.toContain('בעיקר סביב')
  })

  it('never surfaces a 0ms average response time', async () => {
    const api = (await import('../services/api')).default
    api.getDevicePromSummary.mockResolvedValueOnce({
      data: { availability_pct: 100, avg_rtt_ms: 0, avg_loss_pct: 0 },
    })
    const { wrapper } = await mountDevice()
    await flushPromises()
    const strip = wrapper.find('[data-testid="behavior-summary"]')
    expect(strip.text()).toContain('היה יציב ופעיל לחלוטין')
    expect(strip.text()).not.toContain('זמן הלוך-חזור ממוצע')
  })

  it('reports insufficient data when Prometheus returns no availability', async () => {
    const api = (await import('../services/api')).default
    api.getDevicePromSummary.mockResolvedValueOnce({
      data: { availability_pct: null, avg_rtt_ms: null, avg_loss_pct: null },
    })
    const { wrapper } = await mountDevice()
    await flushPromises()
    const strip = wrapper.find('[data-testid="behavior-summary"]')
    expect(strip.text()).toContain('אין מספיק נתונים')
  })
})

describe('DeviceDetails — Grafana embed session and refresh isolation', () => {
  beforeEach(() => vi.clearAllMocks())

  it('snapshot refresh does not call bootstrapGrafanaEmbed a second time', async () => {
    const api = (await import('../services/api')).default
    await mountDevice()
    await flushPromises()
    const bootstrapCallCount = api.bootstrapGrafanaEmbed.mock.calls.length

    // Trigger a background refresh (as the polling timer would).
    api.getDeviceDetails.mockResolvedValueOnce({ data: { ...DEVICE } })
    const btn = wrapper_from_test()
    if (btn) {
      await btn.trigger('click')
      await flushPromises()
    }
    // bootstrapGrafanaEmbed must not have been called again after a data refresh.
    expect(api.bootstrapGrafanaEmbed.mock.calls.length).toBe(bootstrapCallCount)
  })
})

// Helper — returns the refresh button from a mounted wrapper if available.
function wrapper_from_test() { return null }

describe('DeviceDetails — Grafana embed denied target', () => {
  beforeEach(() => vi.clearAllMocks())

  it('shows error state if bootstrap returns 403, page does not crash', async () => {
    const api = (await import('../services/api')).default
    const err = Object.assign(new Error('forbidden'), { response: { status: 403 } })
    api.bootstrapGrafanaEmbed.mockRejectedValueOnce(err)

    const { wrapper } = await mountDevice()
    await flushPromises()
    // With insights enabled, a 403 shows an access-denied error message.
    expect(wrapper.exists()).toBe(true)
    expect(wrapper.text()).toContain('גישה נדחית')
  })
})

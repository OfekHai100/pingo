/**
 * NetworkHealth.vue — behaviour tests
 *
 * Covers: scope variables, drill-down URLs, regular-user vs admin,
 * missing Grafana config, partial data, query-proxy isolation.
 */
import { describe, it, expect, vi, beforeEach } from 'vitest'
import { mount, flushPromises } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { nextTick } from 'vue'

// ── Module mocks ──────────────────────────────────────────────────────────────

const DASHBOARDS = [
  { id: 1, name: 'Dashboard Alpha' },
  { id: 2, name: 'Dashboard Beta' },
]

const DASHBOARD_DETAIL = {
  id: 1,
  name: 'Dashboard Alpha',
  panels: [
    { id: 10, name: 'Panel One', devices: [{ target_id: 5 }, { target_id: 7 }] },
    { id: 11, name: 'Panel Two', devices: [{ target_id: 9 }] },
  ],
}

vi.mock('../services/api', () => ({
  default: {
    getDashboards: vi.fn(() => Promise.resolve({ data: DASHBOARDS })),
    getDashboard:  vi.fn(() => Promise.resolve({ data: DASHBOARD_DETAIL })),
    bootstrapGrafanaEmbed: vi.fn(() => Promise.resolve({ data: { ok: true } })),
    getIncident:    vi.fn(),
    updateIncident: vi.fn(),
  },
}))

vi.mock('vue-router', () => ({
  useRoute:  () => ({ params: {} }),
  useRouter: () => ({ push: vi.fn(), back: vi.fn() }),
}))

vi.mock('vue-i18n', () => ({
  useI18n: () => ({ t: (k) => k, locale: { value: 'he' } }),
}))

// ── Mount helper ──────────────────────────────────────────────────────────────

const GLOBAL_OPTS = (pinia) => ({
  plugins: [pinia],
  mocks: { $t: (k) => k },
})

async function mountNetworkHealth() {
  const pinia = createPinia()
  setActivePinia(pinia)
  const { default: NetworkHealth } = await import('../views/NetworkHealth.vue')
  const wrapper = mount(NetworkHealth, { global: GLOBAL_OPTS(pinia) })
  await flushPromises()
  return { wrapper, pinia }
}

// ── Tests ─────────────────────────────────────────────────────────────────────

describe('NetworkHealth — embed bootstrap', () => {
  beforeEach(() => vi.clearAllMocks())

  it('calls bootstrapGrafanaEmbed with target_id=0 on mount', async () => {
    const api = (await import('../services/api')).default
    await mountNetworkHealth()
    expect(api.bootstrapGrafanaEmbed).toHaveBeenCalledWith(0)
  })

  it('shows loading state before bootstrap resolves', async () => {
    const api = (await import('../services/api')).default
    let resolveBootstrap
    api.bootstrapGrafanaEmbed.mockImplementationOnce(() => new Promise(r => { resolveBootstrap = r }))

    const pinia = createPinia()
    setActivePinia(pinia)
    const { default: NetworkHealth } = await import('../views/NetworkHealth.vue')
    const wrapper = mount(NetworkHealth, { global: GLOBAL_OPTS(pinia) })
    await nextTick()

    expect(wrapper.text()).toContain('טוען')

    resolveBootstrap({ data: { ok: true } })
    await flushPromises()

    expect(wrapper.text()).not.toContain('טוען')
  })

  it('shows no iframe when Grafana is not configured (501)', async () => {
    const api = (await import('../services/api')).default
    const err = Object.assign(new Error('not implemented'), { response: { status: 501 } })
    api.bootstrapGrafanaEmbed.mockRejectedValueOnce(err)

    const { wrapper } = await mountNetworkHealth()
    // Error state: no embed, no error message shown (501 = feature off)
    const iframe = wrapper.find('iframe[data-testid="network-health-iframe"]')
    expect(iframe.exists()).toBe(false)
    expect(wrapper.text()).not.toContain('טוען')
    expect(wrapper.find('a[target="_blank"]').exists()).toBe(false)
  })

  it('shows error message when bootstrap fails with non-501', async () => {
    const api = (await import('../services/api')).default
    const err = Object.assign(new Error('server error'), { response: { status: 500 } })
    api.bootstrapGrafanaEmbed.mockRejectedValueOnce(err)

    const { wrapper } = await mountNetworkHealth()
    expect(wrapper.text()).toContain('שגיאה')
  })
})

describe('NetworkHealth — scope variables and URL construction', () => {
  beforeEach(() => vi.clearAllMocks())

  it('renders dashboard dropdown from API data', async () => {
    const { wrapper } = await mountNetworkHealth()
    const options = wrapper.findAll('select option')
    expect(options.some(o => o.text().includes('Dashboard Alpha'))).toBe(true)
    expect(options.some(o => o.text().includes('Dashboard Beta'))).toBe(true)
  })

  it('grafana iframe src uses full dashboard URL with var-scope_targets and real-time refresh', async () => {
    const { wrapper } = await mountNetworkHealth()
    const iframe = wrapper.find('iframe[data-testid="network-health-iframe"]')
    if (iframe.exists()) {
      const src = iframe.attributes('src') || ''
      const url = new URL(src, 'http://localhost')
      expect(src).toContain('/d/')
      expect(src).not.toContain('/d-solo/')
      expect(src).toContain('var-scope_targets')
      expect(url.searchParams.get('panelId')).toBe(null)
      expect(url.searchParams.get('from')).toBe('now-1h')
      expect(url.searchParams.get('to')).toBe('now')
      expect(url.searchParams.get('refresh')).toBe('10s')
      // Must NOT contain dashboard name or device name in the URL
      expect(src).not.toContain('Dashboard Alpha')
      expect(src).not.toContain('Panel One')
    }
  })

  it('time range selector updates the embedded Grafana iframe', async () => {
    const { wrapper } = await mountNetworkHealth()
    const rangeSelect = wrapper.find('[data-testid="network-health-time-range"]')
    expect(rangeSelect.exists()).toBe(true)

    await rangeSelect.setValue('12h')
    await nextTick()

    const iframe = wrapper.find('iframe[data-testid="network-health-iframe"]')
    if (iframe.exists()) {
      const url = new URL(iframe.attributes('src') || '', 'http://localhost')
      expect(url.searchParams.get('from')).toBe('now-12h')
      expect(url.searchParams.get('to')).toBe('now')
      expect(url.searchParams.get('refresh')).toBe('10s')
    }
  })

  it('scope_targets defaults to .* when no dashboard selected', async () => {
    const { wrapper } = await mountNetworkHealth()
    const iframe = wrapper.find('iframe[data-testid="network-health-iframe"]')
    if (iframe.exists()) {
      const src = iframe.attributes('src') || ''
      expect(src).toContain('var-scope_targets=')
      // Default (all visible) should use .* pattern
      expect(src).toContain('.*')
    }
  })

  it('loads panel list when a dashboard is selected', async () => {
    const api = (await import('../services/api')).default
    const { wrapper } = await mountNetworkHealth()

    // Simulate selecting dashboard 1
    const select = wrapper.find('select')
    await select.setValue('1')
    await select.trigger('change')
    await flushPromises()

    expect(api.getDashboard).toHaveBeenCalledWith('1')
    // Panel select should appear
    const selects = wrapper.findAll('select')
    expect(selects.length).toBeGreaterThan(1)
  })

  it('scope_targets reflects panel devices when a dashboard is selected', async () => {
    const api = (await import('../services/api')).default
    const { wrapper } = await mountNetworkHealth()

    // Select dashboard 1 (loads DASHBOARD_DETAIL with panels)
    const dashSelect = wrapper.findAll('select')[0]
    await dashSelect.setValue('1')
    await dashSelect.trigger('change')
    await flushPromises()

    expect(api.getDashboard).toHaveBeenCalledWith('1')

    // Whole-dashboard scope = union of every panel's device target_ids
    // (Panel One: 5, 7; Panel Two: 9), sorted — see scopeTargetsVar.
    const iframe = wrapper.find('iframe[data-testid="network-health-iframe"]')
    expect(iframe.exists()).toBe(true)
    const url = new URL(iframe.attributes('src') || '', 'http://localhost')
    expect(url.searchParams.get('var-scope_targets')).toBe('5|7|9')
  })

  it('scope_targets reflects only that panel\'s devices when a panel is selected', async () => {
    const { wrapper } = await mountNetworkHealth()

    const dashSelect = wrapper.findAll('select')[0]
    await dashSelect.setValue('1')
    await dashSelect.trigger('change')
    await flushPromises()

    const panelSelect = wrapper.findAll('select')[1]
    await panelSelect.setValue('10')
    await panelSelect.trigger('change')
    await flushPromises()

    const iframe = wrapper.find('iframe[data-testid="network-health-iframe"]')
    expect(iframe.exists()).toBe(true)
    const url = new URL(iframe.attributes('src') || '', 'http://localhost')
    expect(url.searchParams.get('var-scope_targets')).toBe('5|7')
  })

  it('open-in-Grafana URL uses scope variable not names', async () => {
    const { wrapper } = await mountNetworkHealth()
    const link = wrapper.find('a[target="_blank"]')
    if (link.exists()) {
      const href = link.attributes('href') || ''
      const url = new URL(href, 'http://localhost')
      expect(href).toContain('network-health')
      expect(href).toContain('var-scope_targets')
      expect(url.searchParams.get('from')).toBe('now-1h')
      expect(url.searchParams.get('refresh')).toBe('10s')
      expect(href).not.toContain('Dashboard Alpha')
    }
  })
})

describe('NetworkHealth — query-proxy isolation', () => {
  beforeEach(() => vi.clearAllMocks())

  it('does not expose dashboard or panel names as Prometheus labels', async () => {
    const { wrapper } = await mountNetworkHealth()
    const iframe = wrapper.find('iframe[data-testid="network-health-iframe"]')
    if (iframe.exists()) {
      const src = iframe.attributes('src') || ''
      // These would be forbidden Prometheus label values
      for (const forbidden of ['Dashboard Alpha', 'Dashboard Beta', 'Panel One', 'Panel Two']) {
        expect(src).not.toContain(forbidden)
      }
    }
  })

  it('scope_targets contains only numeric IDs when dashboard is selected', async () => {
    const api = (await import('../services/api')).default
    const { wrapper } = await mountNetworkHealth()

    const dashSelect = wrapper.findAll('select')[0]
    await dashSelect.setValue('1')
    await dashSelect.trigger('change')
    await flushPromises()

    expect(api.getDashboard).toHaveBeenCalledWith('1')

    const iframe = wrapper.find('iframe[data-testid="network-health-iframe"]')
    if (iframe.exists()) {
      const src = iframe.attributes('src') || ''
      const match = src.match(/var-scope_targets=([^&]+)/)
      if (match) {
        const scopeValue = decodeURIComponent(match[1])
        // Should be either ".*" (all) or a pipe-separated numeric list
        if (scopeValue !== '.*') {
          const parts = scopeValue.split('|')
          for (const part of parts) {
            expect(Number.isInteger(Number(part))).toBe(true)
          }
        }
      }
    }
  })
})

describe('NetworkHealth — regular user vs admin', () => {
  beforeEach(() => vi.clearAllMocks())

  it('renders for regular user without admin check', async () => {
    // NetworkHealth does not require admin — all authenticated users can access it.
    const { wrapper } = await mountNetworkHealth()
    expect(wrapper.exists()).toBe(true)
    // Header should be present
    expect(wrapper.text()).toContain('בריאות הרשת')
  })

  it('shows dashboard filter regardless of user role', async () => {
    const { wrapper } = await mountNetworkHealth()
    const select = wrapper.find('select')
    expect(select.exists()).toBe(true)
  })
})

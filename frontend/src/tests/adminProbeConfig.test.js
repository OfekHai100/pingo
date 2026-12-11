import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'

const push = vi.fn()
const getAdminProbeConfig = vi.fn()

vi.mock('vue-router', () => ({
  useRouter: () => ({ push }),
}))

vi.mock('vue-i18n', () => ({
  useI18n: () => ({
    t: (key, values = {}) => Object.entries(values).reduce(
      (text, [name, value]) => `${text} ${name}=${value}`,
      key,
    ),
  }),
}))

vi.mock('../store/auth', () => ({
  useAuthStore: () => ({ isAdmin: true }),
}))

vi.mock('../store/admin', () => ({
  useAdminStore: () => ({ clearResetBadge: vi.fn(), clearAllBadges: vi.fn() }),
}))

vi.mock('../services/api', () => ({
  default: {
    getPendingRegistrations: vi.fn(() => Promise.resolve({ data: [] })),
    getAdminUsers: vi.fn(() => Promise.resolve({ data: [] })),
    getPasswordResetRequests: vi.fn(() => Promise.resolve({ data: [] })),
    getAdminProbeConfig,
  },
}))

const STATUS = {
  enabled: true,
  mode: 'adaptive',
  target_count: 1115,
  status_counts: { up: 1100, flickering: 10, down: 5 },
  workers: 256,
  worker_budget: 102.4,
  estimated_busy_workers: 34.3,
  worker_load_ratio: 0.134,
  effective_intervals: {
    up_seconds: 20,
    flickering_seconds: 10,
    down_min_seconds: 10,
    down_max_seconds: 60,
  },
  configured_intervals: {
    up_seconds: 30,
    flickering_seconds: 10,
    down_min_seconds: 10,
    down_max_seconds: 60,
  },
  recommended_intervals: {
    up_seconds: 20,
    flickering_seconds: 10,
    down_min_seconds: 10,
    down_max_seconds: 60,
  },
  adapted: true,
  ceilings: { up: false, flickering: false, down: false },
  limits: {
    target_busy_fraction: 0.4,
    max_spawn_rate: 400,
    up_min_seconds: 20,
    up_max_seconds: 120,
    flick_min_seconds: 10,
    down_min_floor_seconds: 10,
    down_max_floor_seconds: 60,
    down_max_ceiling_seconds: 600,
  },
  probe: { timeout_ms: 1200, burst: 3, burst_down: 1 },
  last_recomputed_at: '2026-06-19T10:47:33Z',
  retention: {
    enabled: true,
    app_data_budget_bytes: 38654705664,
    non_history_reserve_bytes: 8589934592,
    ping_history_budget_bytes: 30064771072,
    database_bytes: 7593849315,
    ping_history_bytes: 7503831040,
    projected_rows_per_day: 3067000,
    projected_daily_bytes: 613400000,
    projected_ping_history_bytes: 23309200000,
    projected_app_data_bytes: 31899134592,
    configured_retention_days: 30,
    effective_retention_days: 30,
    minimum_retention_days: 7,
    at_budget: false,
    minimum_cannot_fit: false,
    last_evaluated_at: '2026-06-19T11:00:00Z',
  },
}

describe('Admin probe scheduling status', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    getAdminProbeConfig.mockResolvedValue({ data: STATUS })
  })

  afterEach(() => {
    vi.useRealTimers()
  })

  it('shows the live fleet, load, and adapted intervals', async () => {
    const { default: Admin } = await import('../views/Admin.vue')
    const wrapper = mount(Admin, {
      global: {
        mocks: {
          $t: (key, values = {}) => Object.entries(values).reduce(
            (text, [name, value]) => `${text} ${name}=${value}`,
            key,
          ),
        },
      },
    })
    await flushPromises()

    expect(getAdminProbeConfig).toHaveBeenCalledOnce()
    expect(wrapper.get('[data-testid="probe-target-count"]').text()).toBe('1115')
    expect(wrapper.get('[data-testid="probe-status-active"]').classes()).toContain('text-green-300')
    expect(wrapper.get('[data-testid="probe-status-unstable"]').classes()).toContain('text-amber-300')
    expect(wrapper.get('[data-testid="probe-status-inactive"]').classes()).toContain('text-red-300')
    expect(wrapper.get('[data-testid="probe-interval-healthy"]').text()).toContain('20')
    expect(wrapper.get('[data-testid="probe-interval-healthy"]').text()).toContain('30')
    expect(wrapper.get('[data-testid="probe-interval-offline"]').text()).toMatch(/10.*60/)
    expect(wrapper.get('[data-testid="probe-interval-healthy"]').find('.text-green-300').exists()).toBe(true)
    expect(wrapper.get('[data-testid="probe-interval-unstable"]').find('.text-amber-300').exists()).toBe(true)
    expect(wrapper.get('[data-testid="probe-interval-offline"]').find('.text-red-300').exists()).toBe(true)
    expect(wrapper.text()).toContain('13.4%')
    expect(wrapper.text()).toContain('admin.offlineBaseRange')
    expect(wrapper.text()).toContain('admin.offlineBackoffCeiling')
    expect(wrapper.get('[data-testid="storage-protection"]').exists()).toBe(true)
    expect(wrapper.get('[data-testid="effective-retention-days"]').text()).toContain('30')

    const toggle = wrapper.get('[data-testid="probe-section-toggle"]')
    expect(toggle.attributes('aria-expanded')).toBe('true')
    await toggle.trigger('click')
    expect(toggle.attributes('aria-expanded')).toBe('false')
    expect(wrapper.get('[data-testid="probe-scheduling-content"]').attributes('style')).toContain('display: none')
    await wrapper.get('[data-testid="probe-section-toggle"]').trigger('click')
    expect(wrapper.get('[data-testid="probe-section-toggle"]').attributes('aria-expanded')).toBe('true')
    expect(wrapper.get('[data-testid="probe-scheduling-content"]').attributes('style') || '').not.toContain('display: none')

    wrapper.unmount()
  })

  it('shows a capacity warning when any interval reaches its ceiling', async () => {
    getAdminProbeConfig.mockResolvedValueOnce({
      data: { ...STATUS, ceilings: { up: true, flickering: false, down: false } },
    })
    const { default: Admin } = await import('../views/Admin.vue')
    const wrapper = mount(Admin, {
      global: {
        mocks: {
          $t: (key, values = {}) => Object.entries(values).reduce(
            (text, [name, value]) => `${text} ${name}=${value}`,
            key,
          ),
        },
      },
    })
    await flushPromises()

    expect(wrapper.find('[role="alert"]').exists()).toBe(true)
    wrapper.unmount()
  })
})

import { mount, flushPromises } from '@vue/test-utils'
import { setActivePinia, createPinia } from 'pinia'
import { describe, it, expect, vi, beforeEach } from 'vitest'
import { nextTick } from 'vue'
import SharedDashboards from '../views/SharedDashboards.vue'
import { useDashboardStore } from '../store/dashboard'

// ── Module mocks ──────────────────────────────────────────────────────────────

vi.mock('../services/api', () => ({
  default: {
    getMyShares: vi.fn(() => Promise.resolve({ data: [] })),
    getSharedWithMe: vi.fn(() => Promise.resolve({
      data: [{ id: 42, name: 'Shared Dashboard', user_id: 2, owner_username: 'alice' }],
    })),
    getDashboard: vi.fn(() => Promise.resolve({
      data: {
        id: 42,
        name: 'Shared Dashboard',
        user_id: 2,
        panels: [
          {
            id: 1,
            name: 'Panel A',
            devices: [{ id: 101, name: 'Server 1', status: 'UP', is_critical: false }],
          },
          {
            id: 2,
            name: 'Panel B',
            devices: [{ id: 102, name: 'Server 2', status: 'UP', is_critical: false }],
          },
        ],
      },
    })),
    getDashboards: vi.fn(() => Promise.resolve({ data: [] })),
  },
}))

vi.mock('../services/websocket', () => ({
  default: {
    subscribeToDashboard: vi.fn(),
    unsubscribeFromDashboard: vi.fn(),
  },
}))

vi.mock('vue-router', () => ({
  useRouter: () => ({ push: vi.fn() }),
}))

// auth store reads localStorage on init; jsdom provides an empty store so
// readStoredAuthToken returns null — that is fine for these tests.
vi.mock('../utils/authToken', () => ({
  readStoredAuthToken: vi.fn(() => null),
  storeAuthToken: vi.fn(),
  clearAuthToken: vi.fn(),
}))

// ── Tests ─────────────────────────────────────────────────────────────────────

describe('SharedDashboards — live card updates', () => {
  let pinia
  let dashboardStore

  beforeEach(() => {
    pinia = createPinia()
    setActivePinia(pinia)
    dashboardStore = useDashboardStore()
    vi.clearAllMocks()
  })

  it('updates shared dashboard card counts when a device status changes via WebSocket', async () => {
    const wrapper = mount(SharedDashboards, {
      global: { plugins: [pinia] },
    })

    // Wait for onMounted async load + Promise.all
    await flushPromises()

    // Both devices are UP initially → down count dot text should be "0"
    const downDot = wrapper.find('.bg-status-down')
    expect(downDot.exists()).toBe(true)
    expect(downDot.element.parentNode.textContent.trim()).toBe('0')

    const upDot = wrapper.find('.bg-status-up')
    expect(upDot.element.parentNode.textContent.trim()).toBe('2')

    // Simulate device 102 going DOWN via WebSocket (mirrors what dashboardStore.updateDeviceStatus does)
    dashboardStore.$patch(state => {
      state.deviceStatusMap[102] = 'DOWN'
    })

    // Let the watch fire and Vue re-render
    await nextTick()
    await nextTick()

    // Card should now show 1 UP, 1 DOWN — without any navigation or REST reload
    expect(wrapper.find('.bg-status-up').element.parentNode.textContent.trim()).toBe('1')
    expect(wrapper.find('.bg-status-down').element.parentNode.textContent.trim()).toBe('1')
  })

  it('subscribes each shared dashboard to WebSocket on mount', async () => {
    const wsService = (await import('../services/websocket')).default

    mount(SharedDashboards, { global: { plugins: [pinia] } })
    await flushPromises()

    expect(wsService.subscribeToDashboard).toHaveBeenCalledWith(42)
  })

  it('unsubscribes shared dashboards on unmount', async () => {
    const wsService = (await import('../services/websocket')).default

    const wrapper = mount(SharedDashboards, { global: { plugins: [pinia] } })
    await flushPromises()

    wrapper.unmount()

    expect(wsService.unsubscribeFromDashboard).toHaveBeenCalledWith(42)
  })
})

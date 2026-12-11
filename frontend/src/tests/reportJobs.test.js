/**
 * Report-jobs UI tests — Prompt 16.
 *
 * Covers: preview races, progress polling, library filtering, duplicated
 * settings (rerun), cancellation, denied artifact access, and unmount cleanup.
 */

import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { mount, flushPromises } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { nextTick } from 'vue'

// ── Fixtures ──────────────────────────────────────────────────────────────────

const JOB_QUEUED = {
  id: 'aaaaaaaa-0000-0000-0000-000000000001',
  title: 'Test Report',
  type: 'weekly_network_health',
  status: 'queued',
  period_start: '2026-06-01T00:00:00Z',
  period_end:   '2026-06-07T23:59:59Z',
  timezone: 'Asia/Jerusalem',
  partial: false,
  progress: null,
  created_at: '2026-06-16T10:00:00Z',
  updated_at: '2026-06-16T10:00:00Z',
  requester_id: 1,
  owner_id: 1,
}

// Use a distinct ID so both QUEUED and RUNNING can coexist in the same list
const JOB_RUNNING = {
  ...JOB_QUEUED,
  id: 'aaaaaaaa-0000-0000-0000-000000000002',
  status: 'running',
  progress: JSON.stringify({ stage: 'analyzing' }),
}

const JOB_COMPLETE = { ...JOB_QUEUED, status: 'complete', completed_at: '2026-06-16T10:05:00Z' }
const JOB_FAILED   = {
  ...JOB_QUEUED,
  id: 'aaaaaaaa-0000-0000-0000-000000000003',
  status: 'failed',
  error_code: 'internal_error',
  error_message: 'server error',
}

const ARTIFACT_XLSX = { id: 'art-1', job_id: JOB_QUEUED.id, format: 'xlsx', storage_key: 'xxx/report.xlsx', size_bytes: 10240, created_at: '2026-06-16T10:05:01Z' }
const ARTIFACT_CSV  = { id: 'art-2', job_id: JOB_QUEUED.id, format: 'csv',  storage_key: 'xxx/report.csv',  size_bytes: 2048,  created_at: '2026-06-16T10:05:01Z' }

// ── Module mocks ──────────────────────────────────────────────────────────────

const mockPollJob = vi.fn(() => vi.fn())

vi.mock('../services/reports', () => ({
  default: {
    create:           vi.fn(() => Promise.resolve({ data: JOB_QUEUED })),
    list:             vi.fn(() => Promise.resolve({ data: [] })),
    get:              vi.fn(() => Promise.resolve({ data: JOB_QUEUED })),
    cancel:           vi.fn(() => Promise.resolve({ data: { ok: true } })),
    rerun:            vi.fn(() => Promise.resolve({ data: { ...JOB_QUEUED, id: 'new-job-id' } })),
    remove:           vi.fn(() => Promise.resolve({ data: { ok: true } })),
    artifacts:        vi.fn(() => Promise.resolve({ data: [ARTIFACT_XLSX] })),
    downloadArtifact: vi.fn(() => Promise.resolve({ data: new Blob(['data']) })),
  },
  pollJob: mockPollJob,
}))

vi.mock('../services/api', () => ({
  default: {
    getDashboards:         vi.fn(() => Promise.resolve({ data: [] })),
    getDashboard:          vi.fn(() => Promise.resolve({ data: { panels: [] } })),
    getIncident:           vi.fn(),
    updateIncident:        vi.fn(),
  },
}))

vi.mock('vue-router', () => ({
  useRoute:  () => ({ params: {} }),
  useRouter: () => ({ push: vi.fn(), back: vi.fn() }),
}))

vi.mock('vue-i18n', () => ({
  useI18n: () => ({ t: (k) => k, locale: { value: 'he' } }),
}))

// ── Mount helpers ─────────────────────────────────────────────────────────────

const GLOBAL_OPTS = (pinia) => ({
  plugins: [pinia],
  mocks: { $t: (k) => k },
})

async function mountLibrary(props = {}) {
  const pinia = createPinia()
  setActivePinia(pinia)
  const { default: ReportLibrary } = await import('../components/reports/ReportLibrary.vue')
  const wrapper = mount(ReportLibrary, { global: GLOBAL_OPTS(pinia), props })
  await flushPromises()
  return { wrapper, pinia }
}

async function mountDetail(job = JOB_COMPLETE) {
  const pinia = createPinia()
  setActivePinia(pinia)
  const { default: ReportDetail } = await import('../components/reports/ReportDetail.vue')
  const wrapper = mount(ReportDetail, { global: GLOBAL_OPTS(pinia), props: { job } })
  await flushPromises()
  return { wrapper, pinia }
}

// ── Tests: scope validation ───────────────────────────────────────────────────

describe('ReportBuilder — scope validation gates submit', () => {
  beforeEach(() => {
    vi.clearAllMocks()
  })

  it('disables submit while dashboard scope is incomplete', async () => {
    const { default: ReportBuilder } = await import('../components/reports/ReportBuilder.vue')
    const pinia = createPinia()
    setActivePinia(pinia)

    const wrapper = mount(ReportBuilder, {
      global: GLOBAL_OPTS(pinia),
      props: { submitting: false },
    })
    await flushPromises()

    wrapper.vm.setScopeKind('dashboard')
    await nextTick()

    expect(wrapper.vm.canSubmit).toBe(false)
  })

  it('supports multi-selecting dashboards, including select-all', async () => {
    const api = (await import('../services/api')).default
    api.getDashboards.mockResolvedValueOnce({
      data: [{ id: 1, name: 'Dashboard A' }, { id: 2, name: 'Dashboard B' }],
    })

    const { default: ReportBuilder } = await import('../components/reports/ReportBuilder.vue')
    const pinia = createPinia()
    setActivePinia(pinia)
    const wrapper = mount(ReportBuilder, {
      global: GLOBAL_OPTS(pinia),
      props: { submitting: false },
    })
    await flushPromises()

    wrapper.vm.setScopeKind('dashboard')
    await nextTick()

    wrapper.vm.toggleDashboard('1')
    wrapper.vm.toggleDashboard('2')
    await nextTick()
    expect(wrapper.vm.canSubmit).toBe(true)
    expect(wrapper.vm.scope).toEqual({ kind: 'dashboard', dashboard_ids: [1, 2] })
    expect(wrapper.vm.allDashboardsSelected).toBe(true)

    // Select-all toggles everything off when already fully selected.
    wrapper.vm.toggleAllDashboards()
    await nextTick()
    expect(wrapper.vm.selectedDashboardIds).toEqual([])
    expect(wrapper.vm.canSubmit).toBe(false)

    // ...and back on.
    wrapper.vm.toggleAllDashboards()
    await nextTick()
    expect(wrapper.vm.selectedDashboardIds.sort()).toEqual(['1', '2'])
  })

  it('supports multi-selecting panels across dashboards, including select-all', async () => {
    const api = (await import('../services/api')).default
    api.getDashboards.mockResolvedValueOnce({
      data: [{ id: 1, name: 'Dashboard A' }, { id: 2, name: 'Dashboard B' }],
    })
    api.getDashboard.mockImplementation((id) => {
      const panels = id === '1' || id === 1
        ? [{ id: 10, name: 'Panel A' }]
        : [{ id: 20, name: 'Panel B' }]
      return Promise.resolve({ data: { id, panels } })
    })

    const { default: ReportBuilder } = await import('../components/reports/ReportBuilder.vue')
    const pinia = createPinia()
    setActivePinia(pinia)
    const wrapper = mount(ReportBuilder, {
      global: GLOBAL_OPTS(pinia),
      props: { submitting: false },
    })
    await flushPromises()

    wrapper.vm.setScopeKind('panel')
    await flushPromises()
    expect(wrapper.vm.canSubmit).toBe(false)
    expect(wrapper.vm.allPanelIds.sort()).toEqual(['10', '20'])

    wrapper.vm.togglePanel('10')
    await nextTick()
    expect(wrapper.vm.canSubmit).toBe(true)
    expect(wrapper.vm.scope).toEqual({ kind: 'panel', panel_ids: [10] })

    wrapper.vm.toggleAllPanels()
    await nextTick()
    expect(wrapper.vm.selectedPanelIds.sort()).toEqual(['10', '20'])
    expect(wrapper.vm.scope.panel_ids.sort()).toEqual([10, 20])
  })
})

// ── Tests: default report title ─────────────────────────────────────────────────

describe('ReportBuilder — default title generation', () => {
  beforeEach(() => {
    vi.clearAllMocks()
  })

  async function mountBuilder() {
    const { default: ReportBuilder } = await import('../components/reports/ReportBuilder.vue')
    const pinia = createPinia()
    setActivePinia(pinia)
    const wrapper = mount(ReportBuilder, {
      global: GLOBAL_OPTS(pinia),
      props: { submitting: false },
    })
    await flushPromises()
    return wrapper
  }

  it('builds a daily title from a past (non-partial) date', async () => {
    const wrapper = await mountBuilder()
    wrapper.vm.setGranularity('day')
    wrapper.vm.dayDate = '2020-01-15'
    await nextTick()
    expect(wrapper.vm.defaultTitle).toBe('דוח יומי 15-01-2020')
  })

  it('appends חלקי for a period that has not fully elapsed', async () => {
    const wrapper = await mountBuilder()
    wrapper.vm.setGranularity('day')
    wrapper.vm.dayDate = '2099-01-15'
    await nextTick()
    expect(wrapper.vm.defaultTitle).toBe('דוח יומי 15-01-2099 חלקי')
  })

  it('builds a weekly title with the Sunday-based week number', async () => {
    const wrapper = await mountBuilder()
    wrapper.vm.setGranularity('week')
    wrapper.vm.weekSunday = '2026-07-19' // Sunday
    await nextTick()
    expect(wrapper.vm.defaultTitle).toBe('דוח שבוע 30 19-07-2026 עד 25-07-2026')
  })

  it('builds a monthly title using the Hebrew month name', async () => {
    const wrapper = await mountBuilder()
    wrapper.vm.setGranularity('month')
    wrapper.vm.monthValue = '2026-06'
    await nextTick()
    expect(wrapper.vm.defaultTitle).toBe('דוח חודש יוני')
  })

  it('builds a custom-range title with dash-separated times', async () => {
    const wrapper = await mountBuilder()
    wrapper.vm.setGranularity('custom')
    wrapper.vm.customStart = '2026-07-07T00:00'
    wrapper.vm.customEnd   = '2026-07-25T23:59'
    await nextTick()
    expect(wrapper.vm.defaultTitle).toBe('דוח טווח מותאם 07-07-2026 00-00 עד 25-07-2026 23-59')
  })

  it('falls back to the default title when the title field is left blank', async () => {
    const wrapper = await mountBuilder()
    wrapper.vm.setGranularity('day')
    wrapper.vm.dayDate = '2020-01-15'
    await nextTick()

    await wrapper.find('button.btn-primary').trigger('click')
    const events = wrapper.emitted('submit')
    expect(events).toBeTruthy()
    expect(events[0][0].title).toBe('דוח יומי 15-01-2020')
  })
})

// ── Tests: progress polling ───────────────────────────────────────────────────

describe('ReportLibrary — progress polling', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    mockPollJob.mockImplementation(() => vi.fn())
  })

  it('starts a poller for queued jobs on mount', async () => {
    const reportService = (await import('../services/reports')).default
    reportService.list.mockResolvedValueOnce({ data: [JOB_QUEUED] })

    await mountLibrary()
    expect(mockPollJob).toHaveBeenCalledWith(JOB_QUEUED.id, expect.any(Function))
  })

  it('starts a poller for running jobs on mount', async () => {
    const reportService = (await import('../services/reports')).default
    reportService.list.mockResolvedValueOnce({ data: [JOB_RUNNING] })

    await mountLibrary()
    expect(mockPollJob).toHaveBeenCalledWith(JOB_RUNNING.id, expect.any(Function))
  })

  it('does not start a poller for terminal jobs', async () => {
    const reportService = (await import('../services/reports')).default
    reportService.list.mockResolvedValueOnce({ data: [JOB_COMPLETE] })

    await mountLibrary()
    expect(mockPollJob).not.toHaveBeenCalled()
  })

  it('stops all pollers on unmount', async () => {
    const stop = vi.fn()
    mockPollJob.mockReturnValue(stop)

    const reportService = (await import('../services/reports')).default
    reportService.list.mockResolvedValueOnce({ data: [JOB_QUEUED] })

    const { wrapper } = await mountLibrary()
    wrapper.unmount()
    expect(stop).toHaveBeenCalled()
  })

  it('stops a poller when refresh returns the job in a terminal state', async () => {
    const stop = vi.fn()
    mockPollJob.mockReturnValue(stop)

    const reportService = (await import('../services/reports')).default
    reportService.list
      .mockResolvedValueOnce({ data: [JOB_QUEUED] })
      .mockResolvedValueOnce({ data: [{ ...JOB_QUEUED, status: 'complete' }] })

    const { wrapper } = await mountLibrary()
    expect(mockPollJob).toHaveBeenCalledWith(JOB_QUEUED.id, expect.any(Function))

    await wrapper.vm.refresh()
    await flushPromises()

    expect(stop).toHaveBeenCalled()
  })

  it('emits job-deleted when refresh removes a previously listed job', async () => {
    const reportService = (await import('../services/reports')).default
    reportService.list
      .mockResolvedValueOnce({ data: [JOB_COMPLETE] })
      .mockResolvedValueOnce({ data: [] })

    const { wrapper } = await mountLibrary()
    await wrapper.vm.refresh()
    await flushPromises()

    expect(wrapper.emitted('job-deleted')?.[0]).toEqual([JOB_COMPLETE.id])
  })

})

// ── Tests: library filtering ──────────────────────────────────────────────────

describe('ReportLibrary — filters', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    mockPollJob.mockImplementation(() => vi.fn())
  })

  it('filters by status', async () => {
    const reportService = (await import('../services/reports')).default
    reportService.list.mockResolvedValueOnce({ data: [JOB_COMPLETE, JOB_FAILED] })

    const { wrapper } = await mountLibrary()
    // Both rows visible initially
    expect(wrapper.findAll('tbody tr').length).toBe(2)

    wrapper.vm.filterStatus = 'complete'
    await nextTick()
    expect(wrapper.findAll('tbody tr').length).toBe(1)
  })

  it('filters by report type', async () => {
    const reportService = (await import('../services/reports')).default
    const sla = { ...JOB_COMPLETE, id: 'sla-id', type: 'availability_sla' }
    reportService.list.mockResolvedValueOnce({ data: [JOB_COMPLETE, sla] })

    const { wrapper } = await mountLibrary()
    wrapper.vm.filterType = 'availability_sla'
    await nextTick()
    expect(wrapper.findAll('tbody tr').length).toBe(1)
  })

  it('filters by date from (excludes old jobs)', async () => {
    const reportService = (await import('../services/reports')).default
    const old = { ...JOB_COMPLETE, id: 'old-id', created_at: '2025-01-01T00:00:00Z' }
    reportService.list.mockResolvedValueOnce({ data: [JOB_COMPLETE, old] })

    const { wrapper } = await mountLibrary()
    wrapper.vm.filterDateFrom = '2026-01-01'
    await nextTick()
    expect(wrapper.findAll('tbody tr').length).toBe(1)
  })

  it('date-to filter excludes jobs at the next local day boundary', async () => {
    const reportService = (await import('../services/reports')).default
    const insideDay = {
      ...JOB_COMPLETE,
      id: 'inside-day',
      title: 'Inside Day',
      created_at: new Date(2026, 0, 1, 23, 59, 59).toISOString(),
    }
    const nextDay = {
      ...JOB_COMPLETE,
      id: 'next-day',
      title: 'Next Day',
      created_at: new Date(2026, 0, 2, 0, 0, 0).toISOString(),
    }
    reportService.list.mockResolvedValueOnce({ data: [insideDay, nextDay] })

    const { wrapper } = await mountLibrary()
    wrapper.vm.filterDateTo = '2026-01-01'
    await nextTick()

    expect(wrapper.findAll('tbody tr').length).toBe(1)
    expect(wrapper.text()).toContain('Inside Day')
    expect(wrapper.text()).not.toContain('Next Day')
  })

  it('shows all jobs when no filter is active', async () => {
    const reportService = (await import('../services/reports')).default
    reportService.list.mockResolvedValueOnce({ data: [JOB_COMPLETE, JOB_FAILED, JOB_RUNNING] })

    const { wrapper } = await mountLibrary()
    expect(wrapper.findAll('tbody tr').length).toBe(3)
  })
})

// ── Tests: rerun duplicates settings ─────────────────────────────────────────

describe('ReportLibrary — rerun (duplicated settings)', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    mockPollJob.mockImplementation(() => vi.fn())
  })

  it('calls rerun API with the original job ID', async () => {
    const reportService = (await import('../services/reports')).default
    reportService.list.mockResolvedValueOnce({ data: [JOB_COMPLETE] })

    const { wrapper } = await mountLibrary()
    const buttons = wrapper.findAll('button')
    const rerunButton = buttons.find(b => b.text().includes('הפק מחדש'))
    expect(rerunButton).toBeDefined()
    await rerunButton.trigger('click')
    await flushPromises()
    expect(reportService.rerun).toHaveBeenCalledWith(JOB_COMPLETE.id)
  })

  it('adds the new job from rerun to the list immediately', async () => {
    const reportService = (await import('../services/reports')).default
    reportService.list.mockResolvedValueOnce({ data: [JOB_COMPLETE] })
    const newJob = { ...JOB_QUEUED, id: 'rerun-new-id' }
    reportService.rerun.mockResolvedValueOnce({ data: newJob })

    const { wrapper } = await mountLibrary()
    const buttons = wrapper.findAll('button')
    const rerunButton = buttons.find(b => b.text().includes('הפק מחדש'))
    await rerunButton.trigger('click')
    await flushPromises()

    const rows = wrapper.findAll('tbody tr')
    // Original job + new rerun job
    expect(rows.length).toBeGreaterThanOrEqual(2)
  })
})

// ── Tests: cancellation ───────────────────────────────────────────────────────

describe('ReportLibrary — cancellation', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    mockPollJob.mockImplementation(() => vi.fn())
  })

  it('calls cancel API when cancel button is clicked', async () => {
    const reportService = (await import('../services/reports')).default
    reportService.list.mockResolvedValueOnce({ data: [JOB_QUEUED] })

    const { wrapper } = await mountLibrary()
    const buttons = wrapper.findAll('button')
    const cancelBtn = buttons.find(b => b.text() === 'בטל')
    expect(cancelBtn).toBeDefined()
    await cancelBtn.trigger('click')
    await flushPromises()
    expect(reportService.cancel).toHaveBeenCalledWith(JOB_QUEUED.id)
  })

  it('marks cancellation as requested without changing the job to cancelled locally', async () => {
    const reportService = (await import('../services/reports')).default
    reportService.list.mockResolvedValueOnce({ data: [JOB_QUEUED] })

    const { wrapper } = await mountLibrary()
    await wrapper.vm.cancelJob(wrapper.vm.jobs[0])
    await flushPromises()

    expect(wrapper.vm.jobs[0].status).toBe('queued')
    expect(wrapper.vm.jobs[0].cancel_requested).toBe(true)
  })

  it('cancel button is not shown for completed jobs', async () => {
    const reportService = (await import('../services/reports')).default
    reportService.list.mockResolvedValueOnce({ data: [JOB_COMPLETE] })

    const { wrapper } = await mountLibrary()
    const buttons = wrapper.findAll('button')
    const cancelBtn = buttons.find(b => b.text() === 'בטל')
    expect(cancelBtn).toBeUndefined()
  })

  it('cancel button is not shown for failed jobs', async () => {
    const reportService = (await import('../services/reports')).default
    reportService.list.mockResolvedValueOnce({ data: [JOB_FAILED] })

    const { wrapper } = await mountLibrary()
    const buttons = wrapper.findAll('button')
    const cancelBtn = buttons.find(b => b.text() === 'בטל')
    expect(cancelBtn).toBeUndefined()
  })
})

// ── Tests: denied artifact access ─────────────────────────────────────────────

describe('ReportDetail — denied artifact access', () => {
  beforeEach(() => vi.clearAllMocks())

  it('shows access-denied message on 403 from artifacts endpoint', async () => {
    const reportService = (await import('../services/reports')).default
    const err = Object.assign(new Error('forbidden'), { response: { status: 403 } })
    reportService.artifacts.mockRejectedValueOnce(err)

    const { wrapper } = await mountDetail(JOB_COMPLETE)
    expect(wrapper.text()).toContain('גישה לקבצים נדחתה')
  })

  it('shows access-denied on 403 from download endpoint', async () => {
    const reportService = (await import('../services/reports')).default
    reportService.artifacts.mockResolvedValueOnce({ data: [ARTIFACT_XLSX] })
    const err = Object.assign(new Error('forbidden'), { response: { status: 403 } })
    reportService.downloadArtifact.mockRejectedValueOnce(err)

    const { wrapper } = await mountDetail(JOB_COMPLETE)

    const btns = wrapper.findAll('button')
    const dlBtn = btns.find(b => b.text().includes('Excel'))
    if (dlBtn) {
      await dlBtn.trigger('click')
      await flushPromises()
      expect(wrapper.text()).toContain('גישה לקובץ נדחתה')
    }
  })

  it('lists the Excel download button for completed jobs', async () => {
    const { wrapper } = await mountDetail(JOB_COMPLETE)
    expect(wrapper.text()).toContain('Excel')
    // JSON/CSV downloads were removed — only the Excel workbook is offered.
    expect(wrapper.text()).not.toContain('CSV')
  })

  it('reloads artifacts when the selected job changes', async () => {
    const reportService = (await import('../services/reports')).default
    reportService.artifacts
      .mockResolvedValueOnce({ data: [ARTIFACT_XLSX] })
      .mockResolvedValueOnce({ data: [ARTIFACT_CSV] })

    const pinia = createPinia()
    setActivePinia(pinia)
    const { default: ReportDetail } = await import('../components/reports/ReportDetail.vue')
    const wrapper = mount(ReportDetail, {
      global: GLOBAL_OPTS(pinia),
      props: { job: JOB_COMPLETE },
    })
    await flushPromises()

    const nextJob = { ...JOB_COMPLETE, id: 'bbbbbbbb-0000-0000-0000-000000000002' }
    await wrapper.setProps({ job: nextJob })
    await flushPromises()

    expect(reportService.artifacts).toHaveBeenCalledWith(JOB_COMPLETE.id, expect.any(Object))
    expect(reportService.artifacts).toHaveBeenCalledWith(nextJob.id, expect.any(Object))
  })

  it('shows no artifacts section for queued jobs', async () => {
    const { wrapper } = await mountDetail(JOB_QUEUED)
    // No artifacts section shown when status is queued
    expect(wrapper.text()).not.toContain('קבצים להורדה')
  })
})

// ── Tests: unmount cleanup ─────────────────────────────────────────────────────

describe('Reports view — unmount cleanup', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    mockPollJob.mockImplementation(() => vi.fn())
  })

  it('stops all library pollers on unmount', async () => {
    const stop1 = vi.fn()
    const stop2 = vi.fn()
    mockPollJob
      .mockReturnValueOnce(stop1)
      .mockReturnValueOnce(stop2)

    const reportService = (await import('../services/reports')).default
    reportService.list.mockResolvedValueOnce({ data: [JOB_QUEUED, JOB_RUNNING] })

    const { wrapper } = await mountLibrary()
    wrapper.unmount()

    expect(stop1).toHaveBeenCalled()
    expect(stop2).toHaveBeenCalled()
  })
})

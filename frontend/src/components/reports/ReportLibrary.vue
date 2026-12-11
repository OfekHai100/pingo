<template>
  <div class="card p-5">
    <!-- Header + Refresh -->
    <div class="flex items-center justify-between mb-4">
      <h2 class="text-xl font-semibold text-dark-text">ספריית דוחות</h2>
      <button class="btn-secondary text-base" @click="refresh">רענן</button>
    </div>

    <!-- Bulk actions -->
    <Transition enter-active-class="transition duration-150 ease-out" enter-from-class="opacity-0 -translate-y-1" enter-to-class="opacity-100 translate-y-0">
      <div v-if="selectedIds.size > 0" class="flex items-center gap-3 mb-4 bg-blue-900/30 border border-blue-700/50 rounded px-4 py-2.5">
        <span class="text-sm text-blue-200">{{ selectedIds.size }} דוחות נבחרו</span>
        <button
          class="btn-primary text-sm py-1.5 px-3"
          :disabled="zipping"
          @click="downloadSelectedZip"
        >
          {{ zipping ? 'מוריד...' : `הורד ${selectedIds.size} נבחרים כ-ZIP` }}
        </button>
        <button class="text-sm text-dark-muted hover:text-dark-text underline underline-offset-2" @click="clearSelection">
          נקה בחירה
        </button>
        <span v-if="zipError" class="text-sm text-red-400">{{ zipError }}</span>
      </div>
    </Transition>

    <!-- Filters -->
    <div class="flex flex-wrap gap-3 mb-4 items-end">
      <div>
        <label class="text-sm text-dark-muted block mb-1">סוג</label>
        <select v-model="filterType" class="form-input text-base w-auto">
          <option value="">הכל</option>
          <option value="daily">יומי</option>
          <option value="weekly">שבועי</option>
          <option value="monthly">חודשי</option>
          <option value="custom">מותאם</option>
        </select>
      </div>

      <div>
        <label class="text-sm text-dark-muted block mb-1">סטטוס</label>
        <select v-model="filterStatus" class="form-input text-base w-auto">
          <option value="">הכל</option>
          <option value="queued">ממתין</option>
          <option value="running">מעבד</option>
          <option value="complete">הושלם</option>
          <option value="partial">חלקי</option>
          <option value="failed">נכשל</option>
          <option value="cancelled">בוטל</option>
        </select>
      </div>

      <div>
        <label class="text-sm text-dark-muted block mb-1">מקור</label>
        <select v-model="filterSource" class="form-input text-base w-auto">
          <option value="">הכל</option>
          <option value="scheduled">מתוזמן</option>
          <option value="manual">ידני</option>
        </select>
      </div>

      <div>
        <label class="text-sm text-dark-muted block mb-1">מתאריך</label>
        <input v-model="filterDateFrom" type="date" class="form-input text-base">
      </div>

      <div>
        <label class="text-sm text-dark-muted block mb-1">עד תאריך</label>
        <input v-model="filterDateTo" type="date" class="form-input text-base">
      </div>

      <button
        v-if="filterType || filterStatus || filterSource || filterDateFrom || filterDateTo"
        class="text-sm text-dark-muted hover:text-dark-text pb-2 underline underline-offset-2"
        @click="filterType = ''; filterStatus = ''; filterSource = ''; filterDateFrom = ''; filterDateTo = ''"
      >
        נקה סינון
      </button>
    </div>

    <!-- Loading -->
    <div v-if="loading" class="flex justify-center items-center h-20">
      <div class="animate-spin rounded-full h-6 w-6 border-b-2 border-blue-500"></div>
    </div>

    <!-- Error -->
    <div v-else-if="listError" class="bg-red-900/30 border border-red-700 text-red-300 text-base p-3 rounded">
      {{ listError }}
    </div>

    <!-- Empty -->
    <div v-else-if="filteredJobs.length === 0" class="text-center py-8 text-dark-muted text-base">
      אין דוחות זמינים
    </div>

    <!-- Table -->
    <div v-else class="overflow-x-auto">
      <table class="min-w-full divide-y divide-dark-border text-base">
        <thead class="bg-dark-surface">
          <tr>
            <th class="px-4 py-2 text-right w-8">
              <input
                type="checkbox"
                class="rounded w-4 h-4"
                :checked="allSelectableSelected"
                :disabled="!selectableJobs.length"
                @click.stop
                @change="toggleSelectAll"
              >
            </th>
            <th class="px-4 py-2 text-right text-sm font-medium text-dark-muted">כותרת / סוג</th>
            <th class="px-4 py-2 text-right text-sm font-medium text-dark-muted">תקופה</th>
            <th class="px-4 py-2 text-right text-sm font-medium text-dark-muted">סטטוס</th>
            <th class="px-4 py-2 text-right text-sm font-medium text-dark-muted">נוצר</th>
            <th class="px-4 py-2 text-right text-sm font-medium text-dark-muted">פעולות</th>
          </tr>
        </thead>
        <tbody class="bg-dark-card divide-y divide-dark-border">
          <tr
            v-for="job in filteredJobs"
            :key="job.id"
            class="hover:bg-dark-surface/50 transition-colors cursor-pointer"
            @click="$emit('select', job)"
          >
            <td class="px-4 py-3 text-right" @click.stop>
              <input
                v-if="isDownloadable(job)"
                type="checkbox"
                class="rounded w-4 h-4"
                :checked="selectedIds.has(job.id)"
                @change="toggleSelect(job.id)"
              >
            </td>
            <td class="px-4 py-3 text-right">
              <div class="flex items-center gap-2">
                <span class="font-medium text-dark-text">{{ job.title || typeLabel(job.type) }}</span>
                <span v-if="job.schedule_id" class="shrink-0 px-1.5 py-0.5 rounded text-xs font-medium bg-purple-900/50 text-purple-300">
                  מתוזמן
                </span>
              </div>
              <div class="text-sm text-dark-muted">{{ typeLabel(job.type) }}</div>
            </td>
            <td class="px-4 py-3 text-right text-dark-muted whitespace-nowrap">
              {{ periodLabel(job) }}
            </td>
            <td class="px-4 py-3 text-right whitespace-nowrap">
              <span :class="statusClass(job.status)" class="px-2 py-0.5 rounded-full text-sm font-medium">
                {{ statusLabel(job.status) }}
              </span>
              <div v-if="job.status === 'failed' && job.error_code" class="text-sm text-red-400 mt-0.5">
                {{ errorCodeLabel(job.error_code) }}
              </div>
              <div v-else-if="job.status === 'running' && progressStage(job)" class="text-sm text-dark-muted mt-0.5">
                {{ progressStage(job) }}
              </div>
            </td>
            <td class="px-4 py-3 text-right text-dark-muted whitespace-nowrap text-sm">
              {{ formatDateTime(job.created_at) }}
            </td>
            <td class="px-4 py-3 text-right whitespace-nowrap" @click.stop>
              <div class="flex gap-2 justify-end items-center">
                <button
                  v-if="isDownloadable(job)"
                  class="text-green-400 hover:text-green-300 text-sm"
                  :disabled="downloadingQuick[job.id]"
                  @click="quickDownload(job)"
                >
                  {{ downloadingQuick[job.id] ? '...' : 'הורד' }}
                </button>
                <span
                  v-if="isActiveJob(job) && job.cancel_requested"
                  class="text-dark-muted text-sm"
                >
                  ביטול נשלח
                </span>
                <button
                  v-else-if="isActiveJob(job)"
                  class="text-yellow-400 hover:text-yellow-300 text-sm"
                  :disabled="cancelling[job.id]"
                  @click="cancelJob(job)"
                >
                  {{ cancelling[job.id] ? '...' : 'בטל' }}
                </button>
                <button
                  class="text-blue-400 hover:text-blue-300 text-sm"
                  :disabled="rerunning[job.id]"
                  @click="rerunJob(job)"
                >
                  {{ rerunning[job.id] ? '...' : 'הפק מחדש' }}
                </button>
                <button
                  class="text-red-400 hover:text-red-300 text-sm"
                  :disabled="deleting[job.id]"
                  @click="deleteJob(job)"
                >
                  {{ deleting[job.id] ? '...' : 'מחק' }}
                </button>
              </div>
            </td>
          </tr>
        </tbody>
      </table>
    </div>
  </div>
</template>

<script setup>
import { ref, computed, watch, onMounted, onUnmounted } from 'vue'
import reportService, { pollJob } from '../../services/reports'
import { isAbortError, createRequestAbortManager } from '../../utils/requestAbort'
import { translateApiError } from '../../utils/apiErrors'
import { formatDateTime24 } from '../../utils/dateTime'
import { reportingWeekNumber } from '../../utils/reportingWeek'
import { pickSaveHandle, writeBlobToHandle, downloadBlob, reportFileBaseName } from '../../utils/saveFile'

const emit = defineEmits(['select', 'new-job', 'job-updated', 'job-deleted'])

const props = defineProps({
  newJob: { type: Object, default: null },
})

// ── State ─────────────────────────────────────────────────────────────────────

const jobs      = ref([])
const loading   = ref(true)
const listError = ref(null)

const filterType     = ref('')
const filterStatus   = ref('')
const filterSource   = ref('')
const filterDateFrom = ref('')
const filterDateTo   = ref('')

const cancelling = ref({})
const rerunning  = ref({})
const deleting   = ref({})
const downloadingQuick = ref({})

// Map of jobId → stop function for active pollers
const pollers = new Map()
const requests = createRequestAbortManager()

function isActiveJob(job) {
  return job?.status === 'queued' || job?.status === 'running'
}

// isDownloadable mirrors what artifactDownloadHandler will actually serve —
// only complete/partial jobs have a written artifact.
function isDownloadable(job) {
  return job?.status === 'complete' || job?.status === 'partial'
}

// ── Selection (for bulk ZIP download) ──────────────────────────────────────────

const selectedIds = ref(new Set())

const selectableJobs = computed(() => filteredJobs.value.filter(isDownloadable))

const allSelectableSelected = computed(() =>
  selectableJobs.value.length > 0 && selectableJobs.value.every(j => selectedIds.value.has(j.id)))

function toggleSelect(jobId) {
  const next = new Set(selectedIds.value)
  if (next.has(jobId)) next.delete(jobId)
  else next.add(jobId)
  selectedIds.value = next
}

function toggleSelectAll() {
  if (allSelectableSelected.value) {
    selectedIds.value = new Set()
  } else {
    selectedIds.value = new Set(selectableJobs.value.map(j => j.id))
  }
}

function clearSelection() {
  selectedIds.value = new Set()
}

function localDateStartMs(value) {
  if (!value) return null
  const [year, month, day] = value.split('-').map(Number)
  if (!year || !month || !day) return null
  return new Date(year, month - 1, day).getTime()
}

// ── Filtering ─────────────────────────────────────────────────────────────────

const filteredJobs = computed(() => {
  let list = jobs.value
  if (filterType.value) list = list.filter(j => j.type === filterType.value)
  if (filterStatus.value) list = list.filter(j => j.status === filterStatus.value)
  if (filterSource.value === 'scheduled') list = list.filter(j => !!j.schedule_id)
  else if (filterSource.value === 'manual') list = list.filter(j => !j.schedule_id)
  if (filterDateFrom.value) {
    const from = localDateStartMs(filterDateFrom.value)
    if (from != null) list = list.filter(j => new Date(j.created_at).getTime() >= from)
  }
  if (filterDateTo.value) {
    const to = localDateStartMs(filterDateTo.value)
    if (to != null) list = list.filter(j => new Date(j.created_at).getTime() < to + 86400_000)
  }
  return list.slice().sort((a, b) => new Date(b.created_at) - new Date(a.created_at))
})

// ── Labels ────────────────────────────────────────────────────────────────────

function typeLabel(t) {
  const m = {
    daily:   'דוח יומי',
    weekly:  'דוח שבועי',
    monthly: 'דוח חודשי',
    custom:  'דוח מותאם',
    weekly_network_health: 'בריאות רשת שבועית',
    availability_sla:      'דוח זמינות',
  }
  return m[t] || t
}

// periodLabel shows the period; weekly reports are prefixed with their
// Sunday-based week number.
function periodLabel(job) {
  const base = `${formatDate(job.period_start)} – ${formatDate(job.period_end)}`
  if (job.type === 'weekly' || job.type === 'weekly_network_health') {
    const tz = job.timezone || 'UTC'
    const localIso = new Intl.DateTimeFormat('en-CA', { timeZone: tz }).format(new Date(job.period_start))
    return `שבוע ${reportingWeekNumber(localIso)} · ${base}`
  }
  return base
}

const STATUS_LABELS = {
  queued: 'ממתין', running: 'מעבד', complete: 'הושלם',
  partial: 'חלקי', failed: 'נכשל', cancelled: 'בוטל',
}

function statusLabel(s) { return STATUS_LABELS[s] || s }

const STATUS_CLASSES = {
  queued:    'bg-slate-700 text-slate-300',
  running:   'bg-blue-900/60 text-blue-300',
  complete:  'bg-green-900/60 text-green-300',
  partial:   'bg-yellow-900/60 text-yellow-300',
  failed:    'bg-red-900/60 text-red-300',
  cancelled: 'bg-slate-700 text-slate-400',
}

function statusClass(s) { return STATUS_CLASSES[s] || 'bg-slate-700 text-slate-300' }

const ERROR_LABELS = {
  invalid_period: 'תקופה לא תקינה',
  scope_forbidden: 'היקף מוגבל',
  internal_error: 'שגיאה פנימית',
}

function errorCodeLabel(code) { return ERROR_LABELS[code] || code }

function progressStage(job) {
  try {
    const p = typeof job.progress === 'string' ? JSON.parse(job.progress) : job.progress
    if (p?.stage === 'fetching_data') return 'מאחזר נתונים...'
    if (p?.stage === 'analyzing') return 'מנתח...'
    if (p?.stage === 'writing_artifact') return 'שומר קבצים...'
    return ''
  } catch { return '' }
}

function parseJSONField(value) {
  if (!value) return null
  if (typeof value === 'object') return value
  try {
    return JSON.parse(value)
  } catch {
    return null
  }
}

function formatPercent(value) {
  if (!Number.isFinite(value)) return ''
  return `${Math.round(value * 100)}%`
}

function formatDate(iso) {
  if (!iso) return '-'
  const d = new Date(iso)
  return `${d.getDate().toString().padStart(2, '0')}/${(d.getMonth() + 1).toString().padStart(2, '0')}/${d.getFullYear()}`
}

function formatDateTime(iso) { return formatDateTime24(iso) }

// ── Polling helpers ───────────────────────────────────────────────────────────

function upsertJob(updated) {
  const idx = jobs.value.findIndex(j => j.id === updated.id)
  if (idx >= 0) {
    jobs.value[idx] = updated
  } else {
    jobs.value.unshift(updated)
  }
  emit('job-updated', updated)
}

function startPollerIfActive(job) {
  if (!isActiveJob(job)) return
  if (pollers.has(job.id)) return
  const stop = pollJob(job.id, (updated) => {
    upsertJob(updated)
    if (!isActiveJob(updated)) {
      pollers.get(job.id)?.()
      pollers.delete(job.id)
    }
  })
  pollers.set(job.id, stop)
}

function syncPollers(nextJobs) {
  const activeIds = new Set(nextJobs.filter(isActiveJob).map(job => job.id))
  for (const [jobId, stop] of pollers.entries()) {
    if (!activeIds.has(jobId)) {
      stop()
      pollers.delete(jobId)
    }
  }
  nextJobs.forEach(startPollerIfActive)
}

function stopAllPollers() {
  pollers.forEach(stop => stop())
  pollers.clear()
}

// ── Data loading ──────────────────────────────────────────────────────────────

async function refresh() {
  const controller = requests.begin('list')
  try {
    loading.value = true
    listError.value = null
    const res = await reportService.list({ signal: controller.signal })
    if (!requests.isCurrent('list', controller)) return
    const fetched = Array.isArray(res.data) ? res.data : []
    const previousIds = new Set(jobs.value.map(job => job.id))
    const fetchedIds = new Set(fetched.map(job => job.id))
    jobs.value = fetched
    previousIds.forEach((jobId) => {
      if (!fetchedIds.has(jobId)) emit('job-deleted', jobId)
    })
    fetched.forEach(job => emit('job-updated', job))
    syncPollers(fetched)
  } catch (err) {
    if (isAbortError(err) || !requests.isCurrent('list', controller)) return
    listError.value = translateApiError(err, 'שגיאה בטעינת הדוחות')
  } finally {
    if (requests.isCurrent('list', controller)) loading.value = false
    requests.clear('list', controller)
  }
}

// ── Job actions ───────────────────────────────────────────────────────────────

async function cancelJob(job) {
  cancelling.value = { ...cancelling.value, [job.id]: true }
  try {
    await reportService.cancel(job.id)
    upsertJob({ ...job, cancel_requested: true })
    startPollerIfActive({ ...job, cancel_requested: true })
  } catch {
    // Non-fatal: status will correct on next refresh
  } finally {
    const c = { ...cancelling.value }
    delete c[job.id]
    cancelling.value = c
  }
}

async function rerunJob(job) {
  rerunning.value = { ...rerunning.value, [job.id]: true }
  try {
    const res = await reportService.rerun(job.id)
    const newJob = res.data
    upsertJob(newJob)
    startPollerIfActive(newJob)
    emit('new-job', newJob)
  } catch {
    // Non-fatal
  } finally {
    const r = { ...rerunning.value }
    delete r[job.id]
    rerunning.value = r
  }
}

async function deleteJob(job) {
  deleting.value = { ...deleting.value, [job.id]: true }
  try {
    await reportService.remove(job.id)
    jobs.value = jobs.value.filter(j => j.id !== job.id)
    pollers.get(job.id)?.()
    pollers.delete(job.id)
    if (selectedIds.value.has(job.id)) {
      const next = new Set(selectedIds.value)
      next.delete(job.id)
      selectedIds.value = next
    }
    emit('job-deleted', job.id)
  } catch {
    // Non-fatal
  } finally {
    const d = { ...deleting.value }
    delete d[job.id]
    deleting.value = d
  }
}

// ── Downloads ─────────────────────────────────────────────────────────────────

const XLSX_MIME = 'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet'
const ARTIFACT_MIME_MAP = { json: 'application/json', xlsx: XLSX_MIME, csv: 'text/csv' }

// quickDownload lets a user download a job's report directly from the
// library row, without opening the detail view first. Every job today has
// exactly one artifact (xlsx), so the save dialog is opened assuming that —
// see pickSaveHandle's doc comment for why it must run before any await.
async function quickDownload(job) {
  const filename = `${reportFileBaseName(job)}.xlsx`
  const handle = await pickSaveHandle(filename, XLSX_MIME, 'xlsx')
  if (handle === null) return // user cancelled the save dialog

  downloadingQuick.value = { ...downloadingQuick.value, [job.id]: true }
  try {
    const artRes = await reportService.artifacts(job.id)
    const art = (artRes.data || [])[0]
    if (!art) return
    const mime = ARTIFACT_MIME_MAP[art.format] || 'application/octet-stream'
    const res = await reportService.downloadArtifact(job.id, art.id)
    const blob = new Blob([res.data], { type: mime })
    if (handle) await writeBlobToHandle(handle, blob)
    else downloadBlob(blob, filename)
  } catch {
    // Non-fatal — user can retry
  } finally {
    const d = { ...downloadingQuick.value }
    delete d[job.id]
    downloadingQuick.value = d
  }
}

const zipping  = ref(false)
const zipError = ref(null)

async function downloadSelectedZip() {
  const jobIds = Array.from(selectedIds.value)
  if (!jobIds.length || zipping.value) return

  const filename = 'reports.zip'
  const handle = await pickSaveHandle(filename, 'application/zip', 'zip')
  if (handle === null) return // user cancelled the save dialog

  zipping.value = true
  zipError.value = null
  try {
    const res = await reportService.downloadZip(jobIds)
    const blob = new Blob([res.data], { type: 'application/zip' })
    if (handle) await writeBlobToHandle(handle, blob)
    else downloadBlob(blob, filename)
    clearSelection()
  } catch (err) {
    zipError.value = translateApiError(err, 'שגיאה בהורדת הקובץ המרוכז')
  } finally {
    zipping.value = false
  }
}

// ── React to newly submitted job ──────────────────────────────────────────────

watch(() => props.newJob, (job) => {
  if (job) {
    upsertJob(job)
    startPollerIfActive(job)
  }
})

// ── Lifecycle ─────────────────────────────────────────────────────────────────

onMounted(refresh)

onUnmounted(() => {
  stopAllPollers()
  requests.abortAll()
})
</script>

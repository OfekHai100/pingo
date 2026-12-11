<template>
  <div class="card p-5 space-y-5">
    <!-- Header -->
    <div class="flex items-start justify-between gap-3">
      <div>
        <div class="flex items-center gap-2 mb-0.5">
          <button
            class="text-dark-muted hover:text-dark-text text-sm flex items-center gap-1 transition-colors"
            @click="$emit('close')"
          >
            ← חזרה לרשימה
          </button>
        </div>
        <h2 class="text-lg font-semibold text-dark-text">{{ job.title || typeLabel(job.type) }}</h2>
        <p class="text-sm text-dark-muted mt-0.5">{{ typeLabel(job.type) }} · {{ periodLabel }}</p>
      </div>
      <span :class="statusClass(job.status)" class="px-2 py-0.5 rounded-full text-sm font-medium shrink-0 mt-5">
        {{ statusLabel(job.status) }}
      </span>
    </div>

    <!-- Metadata grid -->
    <div class="grid grid-cols-2 md:grid-cols-4 gap-3 text-base border-t border-dark-border pt-4">
      <div>
        <div class="text-sm text-dark-muted mb-0.5">תקופה</div>
        <div class="text-dark-text text-sm">{{ formatDate(job.period_start) }} – {{ formatDate(job.period_end) }}</div>
      </div>
      <div>
        <div class="text-sm text-dark-muted mb-0.5">נוצר</div>
        <div class="text-dark-text text-sm">{{ formatDateTime(job.created_at) }}</div>
      </div>
      <div v-if="job.completed_at">
        <div class="text-sm text-dark-muted mb-0.5">הושלם</div>
        <div class="text-dark-text text-sm">{{ formatDateTime(job.completed_at) }}</div>
      </div>
      <div v-if="job.status === 'failed'">
        <div class="text-sm text-dark-muted mb-0.5">שגיאה</div>
        <div class="text-sm text-red-400">{{ errorMsg }}</div>
      </div>
    </div>

    <!-- Report settings -->
    <div class="flex flex-wrap gap-2 text-sm">
      <span class="px-2 py-0.5 rounded bg-dark-surface border border-dark-border text-dark-muted">
        היקף: {{ scopeLabel }}
      </span>
      <span v-if="job.critical_only" class="px-2 py-0.5 rounded bg-amber-900/40 border border-amber-700/60 text-amber-300">
        כתובות קריטיות בלבד
      </span>
      <span v-if="job.exclude_muted" class="px-2 py-0.5 rounded bg-slate-700/60 border border-slate-600/60 text-slate-300">
        ללא כתובות מושתקות
      </span>
      <template v-if="reportAdditions.length">
        <span class="px-2 py-0.5 rounded bg-blue-900/30 border border-blue-700/50 text-blue-300"
              v-for="a in reportAdditions" :key="a">{{ a }}</span>
      </template>
    </div>

    <!-- Running progress indicator -->
    <div v-if="job.status === 'running'" class="flex items-center gap-2 text-base text-dark-muted">
      <div class="animate-spin rounded-full h-4 w-4 border-b-2 border-blue-500"></div>
      <span>{{ progressLabel }}</span>
    </div>

    <!-- Artifacts -->
    <div v-if="job.status === 'complete' || job.status === 'partial'">
      <div class="text-sm font-semibold text-dark-muted mb-2">קבצים להורדה</div>
      <div v-if="loadingArtifacts" class="text-sm text-dark-muted">טוען...</div>
      <div v-else-if="artifactError" class="text-sm text-red-400">{{ artifactError }}</div>
      <div v-else-if="artifacts.length === 0" class="text-sm text-dark-muted">אין קבצים זמינים עדיין</div>
      <div v-else class="flex flex-wrap gap-2">
        <button
          v-for="art in artifacts"
          :key="art.id"
          class="btn-secondary text-sm flex items-center gap-1"
          :disabled="downloading[art.id]"
          @click="downloadArtifact(art)"
        >
          {{ downloading[art.id] ? 'מוריד...' : formatLabel(art) }}
          <span v-if="art.size_bytes" class="text-dark-muted">({{ formatSize(art.size_bytes) }})</span>
        </button>
      </div>
      <p v-if="downloadError" class="text-sm text-red-400 mt-1">{{ downloadError }}</p>
    </div>

  </div>
</template>

<script setup>
import { ref, computed, watch, onUnmounted } from 'vue'
import reportService from '../../services/reports'
import { formatDateTime24 } from '../../utils/dateTime'
import { reportingWeekNumber } from '../../utils/reportingWeek'
import { createRequestAbortManager, isAbortError } from '../../utils/requestAbort'
import { pickSaveHandle, writeBlobToHandle, downloadBlob, reportFileBaseName } from '../../utils/saveFile'

const props = defineProps({
  job: { type: Object, required: true },
})

defineEmits(['close'])

const requests = createRequestAbortManager()

// ── Artifacts ─────────────────────────────────────────────────────────────────

const artifacts      = ref([])
const loadingArtifacts = ref(false)
const artifactError  = ref(null)
const downloading    = ref({})
const downloadError  = ref(null)

const FORMAT_LABELS = { xlsx: 'Excel' }

function formatLabel(art) {
  return FORMAT_LABELS[art.format] || art.format.toUpperCase()
}

function formatSize(bytes) {
  if (!bytes) return ''
  if (bytes < 1024) return `${bytes} B`
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`
  return `${(bytes / 1024 / 1024).toFixed(1)} MB`
}

async function loadArtifacts() {
  if (props.job.status !== 'complete' && props.job.status !== 'partial') return
  const controller = requests.begin('artifacts')
  const jobId = props.job.id
  loadingArtifacts.value = true
  artifactError.value = null
  try {
    const res = await reportService.artifacts(jobId, { signal: controller.signal })
    if (!requests.isCurrent('artifacts', controller) || props.job.id !== jobId) return
    artifacts.value = Array.isArray(res.data) ? res.data : []
  } catch (err) {
    if (isAbortError(err) || !requests.isCurrent('artifacts', controller) || props.job.id !== jobId) return
    const status = err?.response?.status
    if (status === 403) {
      artifactError.value = 'גישה לקבצים נדחתה'
    } else {
      artifactError.value = 'שגיאה בטעינת הקבצים'
    }
  } finally {
    if (requests.isCurrent('artifacts', controller)) loadingArtifacts.value = false
    requests.clear('artifacts', controller)
  }
}

async function downloadArtifact(art) {
  downloadError.value = null
  const mimeMap = {
    json: 'application/json',
    xlsx: 'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet',
    csv:  'text/csv',
  }
  const mime = mimeMap[art.format] || 'application/octet-stream'
  const ext  = art.format || 'bin'
  const filename = `${downloadFileBaseName.value}.${ext}`

  // Ask where to save BEFORE fetching the file, so the picker call stays
  // inside this click's user-gesture window (the File System Access API
  // requires that). null means the user cancelled the dialog.
  const handle = await pickSaveHandle(filename, mime, ext)
  if (handle === null) return

  downloading.value = { ...downloading.value, [art.id]: true }
  try {
    const res = await reportService.downloadArtifact(props.job.id, art.id)
    const blob = new Blob([res.data], { type: mime })
    if (handle) {
      await writeBlobToHandle(handle, blob)
    } else {
      downloadBlob(blob, filename)
    }
  } catch (err) {
    const status = err?.response?.status
    if (status === 403 || status === 404) {
      downloadError.value = 'גישה לקובץ נדחתה'
    } else {
      downloadError.value = 'שגיאה בהורדת הקובץ'
    }
  } finally {
    const d = { ...downloading.value }
    delete d[art.id]
    downloading.value = d
  }
}

// ── Misc helpers ──────────────────────────────────────────────────────────────

const downloadFileBaseName = computed(() => reportFileBaseName(props.job))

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

// periodLabel builds a friendly Hebrew period label in the report's timezone,
// including the Sunday-based week number for weekly reports.
const periodLabel = computed(() => {
  const tz = props.job.timezone || 'UTC'
  const fmt = (iso) => new Date(iso).toLocaleDateString('he-IL', {
    day: '2-digit', month: '2-digit', year: 'numeric', timeZone: tz,
  })
  const localIso = (iso) => new Intl.DateTimeFormat('en-CA', { timeZone: tz }).format(new Date(iso))
  const t = props.job.type
  if (t === 'weekly' || t === 'weekly_network_health') {
    return `שבוע ${reportingWeekNumber(localIso(props.job.period_start))} · ${fmt(props.job.period_start)}–${fmt(props.job.period_end)} (ראשון–שבת)`
  }
  if (t === 'daily') return fmt(props.job.period_start)
  if (t === 'monthly') {
    return new Date(props.job.period_start).toLocaleDateString('he-IL', { month: 'long', year: 'numeric', timeZone: tz })
  }
  return `${fmt(props.job.period_start)} – ${fmt(props.job.period_end)}`
})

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
  if (!Number.isFinite(value)) return '-'
  return `${Math.round(value * 100)}%`
}

const scopeLabel = computed(() => {
  const s = parseJSONField(props.job.scope)
  switch (s?.kind) {
    case 'dashboard': return 'לוח בקרה'
    case 'panel':     return 'פאנל'
    case 'device':    return 'התקן'
    default:          return 'כל הכתובות'
  }
})

const reportAdditions = computed(() => {
  const out = []
  if (props.job.include_comparison) out.push('השוואה לתקופה קודמת')
  if (props.job.include_baseline)   out.push('ניתוח בסיס היסטורי')
  return out
})

const errorMsg = computed(() => {
  if (!props.job.error_code) return props.job.error_message || ''
  const labels = {
    invalid_period:  'תקופה לא תקינה',
    scope_forbidden: 'היקף מוגבל – חלק מהכתובות אינן נגישות',
    internal_error:  'שגיאה פנימית בשרת',
  }
  return labels[props.job.error_code] || props.job.error_code
})

const progressLabel = computed(() => {
  try {
    const p = typeof props.job.progress === 'string'
      ? JSON.parse(props.job.progress) : props.job.progress
    if (p?.stage === 'fetching_data')   return 'מאחזר נתונים...'
    if (p?.stage === 'analyzing')       return 'מנתח...'
    if (p?.stage === 'writing_artifact') return 'שומר קבצים...'
  } catch { /* ignore */ }
  return 'מעבד...'
})

function formatDate(iso) {
  if (!iso) return '-'
  return new Date(iso).toLocaleString('he-IL', { day: '2-digit', month: '2-digit', year: 'numeric' })
}

function formatDateTime(iso) { return formatDateTime24(iso) }

// ── Watch for job status changes (externally updated) ─────────────────────────

watch(() => [props.job.id, props.job.status], () => {
  requests.abort('artifacts')
  artifacts.value = []
  artifactError.value = null
  downloadError.value = null
  downloading.value = {}
  loadingArtifacts.value = false

  if (props.job.status === 'complete' || props.job.status === 'partial') {
    loadArtifacts()
  }
}, { immediate: true })

// ── Lifecycle ─────────────────────────────────────────────────────────────────

onUnmounted(() => {
  requests.abortAll()
})
</script>

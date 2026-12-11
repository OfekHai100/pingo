<template>
  <div class="space-y-4">
    <!-- Create schedule -->
    <div class="card p-4 space-y-4">
      <div>
        <h2 class="text-xl font-semibold text-dark-text">תזמון דוח חדש</h2>
        <p class="text-sm text-dark-muted mt-1">הדוח יופק אוטומטית בכל מחזור, ויישמר בספריית הדוחות כמו דוח שהופק ידנית.</p>
      </div>

      <div class="grid grid-cols-1 lg:grid-cols-2 gap-x-10 gap-y-6">
        <div class="space-y-4">
          <!-- Recurrence -->
          <div>
            <label class="block text-base font-semibold text-dark-text mb-2">תדירות</label>
            <div class="flex flex-wrap gap-2">
              <button
                v-for="r in RECUR_PERIODS"
                :key="r.value"
                type="button"
                class="px-4 py-2 rounded text-base border transition-colors"
                :class="recurPeriod === r.value
                  ? 'bg-blue-600 border-blue-500 text-white'
                  : 'bg-dark-surface border-dark-border text-dark-muted hover:text-dark-text'"
                @click="recurPeriod = r.value"
              >
                {{ r.label }}
              </button>
            </div>
            <p class="text-sm text-dark-muted mt-2">{{ recurHelp }}</p>
          </div>

          <!-- Title -->
          <div>
            <label class="block text-base font-semibold text-dark-text mb-2">כותרת</label>
            <input
              v-model="title"
              type="text"
              class="form-input w-full text-base"
              :placeholder="defaultTitle"
            >
            <p class="text-sm text-dark-muted mt-1">אם לא תוזן כותרת, ישמש השם: <span class="text-dark-text">{{ defaultTitle }}</span></p>
          </div>
        </div>

        <div class="space-y-4">
          <!-- Scope -->
          <div>
            <label class="block text-base font-semibold text-dark-text mb-2">היקף</label>
            <div class="flex flex-wrap gap-2 mb-3">
              <button
                v-for="sk in SCOPE_KINDS"
                :key="sk.value"
                type="button"
                class="px-4 py-2 rounded text-base border transition-colors"
                :class="scopeKind === sk.value
                  ? 'bg-blue-600 border-blue-500 text-white'
                  : 'bg-dark-surface border-dark-border text-dark-muted hover:text-dark-text'"
                @click="setScopeKind(sk.value)"
              >
                {{ sk.label }}
              </button>
            </div>

            <div v-if="scopeKind === 'dashboard'" class="border border-dark-border rounded p-3 max-h-56 overflow-y-auto">
              <label v-if="dashboards.length" class="flex items-center gap-2 text-base font-medium text-dark-text pb-2 mb-2 border-b border-dark-border cursor-pointer">
                <input type="checkbox" class="rounded w-4 h-4" :checked="allDashboardsSelected" @change="toggleAllDashboards">
                בחר הכל ({{ dashboards.length }})
              </label>
              <label v-for="d in dashboards" :key="d.id" class="flex items-center gap-2 text-base text-dark-muted py-1 cursor-pointer">
                <input
                  type="checkbox"
                  class="rounded w-4 h-4"
                  :checked="selectedDashboardIds.includes(String(d.id))"
                  @change="toggleDashboard(String(d.id))"
                >
                {{ d.name }}
              </label>
              <p v-if="!dashboards.length" class="text-sm text-dark-muted">אין לוחות בקרה זמינים.</p>
            </div>

            <div v-else-if="scopeKind === 'panel'" class="border border-dark-border rounded p-3 max-h-56 overflow-y-auto">
              <p v-if="panelsLoading" class="text-sm text-dark-muted">טוען פאנלים...</p>
              <template v-else>
                <label v-if="allPanelIds.length" class="flex items-center gap-2 text-base font-medium text-dark-text pb-2 mb-2 border-b border-dark-border cursor-pointer">
                  <input type="checkbox" class="rounded w-4 h-4" :checked="allPanelsSelected" @change="toggleAllPanels">
                  בחר הכל ({{ allPanelIds.length }})
                </label>
                <div v-for="grp in panelGroups" :key="grp.dashboardId">
                  <div v-if="grp.panels.length" class="text-sm font-semibold text-dark-muted mt-2 mb-1">{{ grp.dashboardName }}</div>
                  <label v-for="p in grp.panels" :key="p.id" class="flex items-center gap-2 text-base text-dark-muted py-1 cursor-pointer">
                    <input
                      type="checkbox"
                      class="rounded w-4 h-4"
                      :checked="selectedPanelIds.includes(String(p.id))"
                      @change="togglePanel(String(p.id))"
                    >
                    {{ p.name }}
                  </label>
                </div>
                <p v-if="!allPanelIds.length" class="text-sm text-dark-muted">אין פאנלים זמינים.</p>
              </template>
            </div>
          </div>

          <!-- Filters -->
          <div>
            <div class="text-base font-semibold text-dark-text mb-2">סינון ותוספות</div>
            <div class="grid grid-cols-1 sm:grid-cols-2 gap-x-4 gap-y-3">
              <label class="flex items-center gap-2 text-base text-dark-text cursor-pointer">
                <input v-model="criticalOnly" type="checkbox" class="rounded w-4 h-4">
                כתובות קריטיות בלבד
              </label>
              <label class="flex items-center gap-2 text-base text-dark-text cursor-pointer">
                <input v-model="excludeMuted" type="checkbox" class="rounded w-4 h-4">
                ללא כתובות מושתקות
              </label>
              <label class="flex items-center gap-2 text-base text-dark-text cursor-pointer">
                <input v-model="includeComparison" type="checkbox" class="rounded w-4 h-4">
                השוואה לתקופה הקודמת
              </label>
              <label class="flex items-center gap-2 text-base text-dark-text cursor-pointer">
                <input v-model="includeBaseline" type="checkbox" class="rounded w-4 h-4">
                מגמה מול 30 הימים האחרונים
              </label>
            </div>
          </div>
        </div>
      </div>

      <div class="flex gap-3 items-center flex-wrap pt-2">
        <button type="button" class="btn-primary text-base px-6 py-2" :disabled="!canSubmit || submitting" @click="submitSchedule">
          {{ submitting ? 'יוצר תזמון...' : 'צור תזמון' }}
        </button>
        <span v-if="!hasValidScope" class="text-sm text-yellow-400">יש לבחור לפחות פריט אחד בהיקף</span>
      </div>
      <div v-if="submitError" class="bg-red-900/30 border border-red-700 text-red-300 text-base p-3 rounded">
        {{ submitError }}
      </div>
      <div v-if="submitSuccess" class="bg-green-900/30 border border-green-700 text-green-300 text-base p-3 rounded">
        התזמון נוצר בהצלחה
      </div>
    </div>

    <!-- Existing schedules -->
    <div class="card p-5">
      <div class="flex items-center justify-between mb-4">
        <h2 class="text-xl font-semibold text-dark-text">תזמונים פעילים</h2>
        <button class="btn-secondary text-base" @click="refresh">רענן</button>
      </div>

      <div v-if="loading" class="flex justify-center items-center h-20">
        <div class="animate-spin rounded-full h-6 w-6 border-b-2 border-blue-500"></div>
      </div>
      <div v-else-if="listError" class="bg-red-900/30 border border-red-700 text-red-300 text-base p-3 rounded">
        {{ listError }}
      </div>
      <div v-else-if="schedules.length === 0" class="text-center py-8 text-dark-muted text-base">
        אין תזמונים מוגדרים
      </div>
      <div v-else class="overflow-x-auto">
        <table class="min-w-full divide-y divide-dark-border text-base">
          <thead class="bg-dark-surface">
            <tr>
              <th class="px-4 py-2 text-right text-sm font-medium text-dark-muted">כותרת</th>
              <th class="px-4 py-2 text-right text-sm font-medium text-dark-muted">תדירות</th>
              <th class="px-4 py-2 text-right text-sm font-medium text-dark-muted">הרצה הבאה</th>
              <th class="px-4 py-2 text-right text-sm font-medium text-dark-muted">הרצה אחרונה</th>
              <th class="px-4 py-2 text-right text-sm font-medium text-dark-muted">סטטוס</th>
              <th class="px-4 py-2 text-right text-sm font-medium text-dark-muted">פעולות</th>
            </tr>
          </thead>
          <tbody class="bg-dark-card divide-y divide-dark-border">
            <tr v-for="sc in schedules" :key="sc.id" class="hover:bg-dark-surface/50 transition-colors">
              <td class="px-4 py-3 text-right">
                <div class="font-medium text-dark-text">{{ sc.title }}</div>
                <div class="text-sm text-dark-muted">{{ scopeLabel(sc.scope) }}</div>
              </td>
              <td class="px-4 py-3 text-right text-dark-muted whitespace-nowrap">
                {{ recurLabel(sc.recur_period) }}
              </td>
              <td class="px-4 py-3 text-right text-dark-muted whitespace-nowrap text-sm">
                {{ sc.paused ? '-' : formatDateTime(sc.next_run_at) }}
              </td>
              <td class="px-4 py-3 text-right text-dark-muted whitespace-nowrap text-sm">
                {{ sc.last_run_at ? formatDateTime(sc.last_run_at) : 'טרם רץ' }}
              </td>
              <td class="px-4 py-3 text-right whitespace-nowrap">
                <span
                  class="px-2 py-0.5 rounded-full text-sm font-medium"
                  :class="sc.paused ? 'bg-slate-700 text-slate-400' : lastRunOk(sc) ? 'bg-green-900/60 text-green-300' : 'bg-red-900/60 text-red-300'"
                >
                  {{ sc.paused ? 'מושהה' : lastRunOk(sc) ? 'פעיל' : 'שגיאה בהרצה אחרונה' }}
                </span>
                <div v-if="!sc.paused && sc.last_error_msg" class="text-sm text-red-400 mt-0.5">{{ sc.last_error_msg }}</div>
              </td>
              <td class="px-4 py-3 text-right whitespace-nowrap">
                <div class="flex gap-2 justify-end">
                  <button
                    class="text-blue-400 hover:text-blue-300 text-sm"
                    :disabled="toggling[sc.id]"
                    @click="togglePause(sc)"
                  >
                    {{ toggling[sc.id] ? '...' : (sc.paused ? 'הפעל' : 'השהה') }}
                  </button>
                  <button
                    class="text-red-400 hover:text-red-300 text-sm"
                    :disabled="deleting[sc.id]"
                    @click="deleteSchedule(sc)"
                  >
                    {{ deleting[sc.id] ? '...' : 'מחק' }}
                  </button>
                </div>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
    </div>
  </div>
</template>

<script setup>
import { ref, computed, onMounted, onUnmounted } from 'vue'
import apiService from '../../services/api'
import { scheduleService } from '../../services/reports'
import { createRequestAbortManager, isAbortError } from '../../utils/requestAbort'
import { translateApiError } from '../../utils/apiErrors'
import { formatDateTime24 } from '../../utils/dateTime'

const requests = createRequestAbortManager()

// ── Recurrence ────────────────────────────────────────────────────────────────

const RECUR_PERIODS = [
  { value: 'shift_12h',     label: 'כל משמרת' },
  { value: 'daily',         label: 'יומי' },
  { value: 'weekly_sunday', label: 'שבועי (ראשון–שבת)' },
  { value: 'monthly',       label: 'חודשי' },
]

const RECUR_HELP = {
  shift_12h:     'דוח יופק בכל תחלופת משמרת, על המשמרת שהסתיימה זה עתה (יום 09:00–21:00, לילה 21:00–09:00).',
  daily:         'דוח יופק כל יום בבוקר, על היום הקלנדרי שהסתיים.',
  weekly_sunday: 'דוח יופק כל יום שני, על השבוע שהסתיים (ראשון עד שבת).',
  monthly:       'דוח יופק ב-1 לחודש, על החודש הקלנדרי שהסתיים.',
}

const RECUR_LABELS = Object.fromEntries(RECUR_PERIODS.map(r => [r.value, r.label]))

const recurPeriod = ref('weekly_sunday')
const recurHelp = computed(() => RECUR_HELP[recurPeriod.value] || '')
function recurLabel(v) { return RECUR_LABELS[v] || v }

// ── Title ─────────────────────────────────────────────────────────────────────

const title = ref('')
const defaultTitle = computed(() => `דוח ${RECUR_LABELS[recurPeriod.value] || ''}`.trim())

// ── Filters ───────────────────────────────────────────────────────────────────

const criticalOnly      = ref(false)
const excludeMuted      = ref(false)
const includeComparison = ref(true)
const includeBaseline   = ref(true)

// ── Scope (mirrors ReportBuilder.vue) ──────────────────────────────────────────

const SCOPE_KINDS = [
  { value: 'all',       label: 'כל הכתובות' },
  { value: 'dashboard', label: 'לוח בקרה' },
  { value: 'panel',     label: 'פאנל' },
]

const scopeKind             = ref('all')
const selectedDashboardIds  = ref([])
const selectedPanelIds      = ref([])
const dashboards            = ref([])
const panelGroups           = ref([])
const panelsLoading         = ref(false)
const panelsLoaded          = ref(false)

let panelsLoadSeq = 0

const allPanelIds = computed(() =>
  panelGroups.value.flatMap(g => g.panels.map(p => String(p.id))))

const allDashboardsSelected = computed(() =>
  dashboards.value.length > 0 && selectedDashboardIds.value.length === dashboards.value.length)

const allPanelsSelected = computed(() =>
  allPanelIds.value.length > 0 && selectedPanelIds.value.length === allPanelIds.value.length)

const scope = computed(() => {
  if (scopeKind.value === 'dashboard' && selectedDashboardIds.value.length) {
    return { kind: 'dashboard', dashboard_ids: selectedDashboardIds.value.map(Number) }
  }
  if (scopeKind.value === 'panel' && selectedPanelIds.value.length) {
    return { kind: 'panel', panel_ids: selectedPanelIds.value.map(Number) }
  }
  return { kind: 'all' }
})

const hasValidScope = computed(() => {
  if (scopeKind.value === 'dashboard') return selectedDashboardIds.value.length > 0
  if (scopeKind.value === 'panel') return selectedPanelIds.value.length > 0
  return true
})

function setScopeKind(kind) {
  scopeKind.value = kind
  selectedDashboardIds.value = []
  selectedPanelIds.value = []
  if (kind === 'panel' && !panelsLoaded.value) loadAllPanels()
}

function toggleDashboard(id) {
  const idx = selectedDashboardIds.value.indexOf(id)
  if (idx === -1) selectedDashboardIds.value = [...selectedDashboardIds.value, id]
  else selectedDashboardIds.value = selectedDashboardIds.value.filter(x => x !== id)
}

function toggleAllDashboards() {
  selectedDashboardIds.value = allDashboardsSelected.value
    ? []
    : dashboards.value.map(d => String(d.id))
}

function togglePanel(id) {
  const idx = selectedPanelIds.value.indexOf(id)
  if (idx === -1) selectedPanelIds.value = [...selectedPanelIds.value, id]
  else selectedPanelIds.value = selectedPanelIds.value.filter(x => x !== id)
}

function toggleAllPanels() {
  selectedPanelIds.value = allPanelsSelected.value ? [] : [...allPanelIds.value]
}

async function loadAllPanels() {
  const seq = ++panelsLoadSeq
  panelsLoading.value = true
  try {
    const results = await Promise.all(dashboards.value.map(async (d) => {
      try {
        const res = await apiService.getDashboard(d.id)
        return {
          dashboardId: d.id,
          dashboardName: d.name,
          panels: (res.data?.panels || []).map(p => ({ id: p.id, name: p.name })),
        }
      } catch {
        return { dashboardId: d.id, dashboardName: d.name, panels: [] }
      }
    }))
    if (seq !== panelsLoadSeq) return
    panelGroups.value = results
    panelsLoaded.value = true
  } finally {
    if (seq === panelsLoadSeq) panelsLoading.value = false
  }
}

// scopeLabel renders a schedule's already-saved scope for the list table.
function scopeLabel(rawScope) {
  let s = rawScope
  if (typeof s === 'string') {
    try { s = JSON.parse(s) } catch { s = null }
  }
  if (!s || s.kind === 'all') return 'כל הכתובות'
  if (s.kind === 'dashboard') return `${(s.dashboard_ids || []).length} לוחות בקרה`
  if (s.kind === 'panel') return `${(s.panel_ids || []).length} פאנלים`
  return s.kind || ''
}

// ── Create schedule ───────────────────────────────────────────────────────────

const submitting    = ref(false)
const submitError   = ref(null)
const submitSuccess = ref(false)

const canSubmit = computed(() => hasValidScope.value)

async function submitSchedule() {
  if (!canSubmit.value) return
  const controller = requests.begin('create')
  submitting.value    = true
  submitError.value   = null
  submitSuccess.value = false
  try {
    const input = {
      title:              title.value.trim() || defaultTitle.value,
      recur_period:       recurPeriod.value,
      scope:              scope.value,
      timezone:           Intl.DateTimeFormat().resolvedOptions().timeZone || 'UTC',
      include_comparison: includeComparison.value,
      include_baseline:   includeBaseline.value,
      critical_only:      criticalOnly.value,
      exclude_muted:      excludeMuted.value,
    }
    await scheduleService.create(input, { signal: controller.signal })
    if (!requests.isCurrent('create', controller)) return
    submitSuccess.value = true
    title.value = ''
    await refresh()
  } catch (err) {
    if (isAbortError(err) || !requests.isCurrent('create', controller)) return
    submitError.value = translateApiError(err, 'שגיאה ביצירת התזמון')
  } finally {
    if (requests.isCurrent('create', controller)) submitting.value = false
    requests.clear('create', controller)
  }
}

// ── Existing schedules ────────────────────────────────────────────────────────

const schedules = ref([])
const loading   = ref(true)
const listError = ref(null)
const toggling  = ref({})
const deleting  = ref({})

function lastRunOk(sc) {
  return !sc.last_run_at || !sc.last_error_code
}

function formatDateTime(iso) { return formatDateTime24(iso) }

async function refresh() {
  const controller = requests.begin('list')
  try {
    loading.value = true
    listError.value = null
    const res = await scheduleService.list({ signal: controller.signal })
    if (!requests.isCurrent('list', controller)) return
    schedules.value = Array.isArray(res.data) ? res.data : []
  } catch (err) {
    if (isAbortError(err) || !requests.isCurrent('list', controller)) return
    listError.value = translateApiError(err, 'שגיאה בטעינת התזמונים')
  } finally {
    if (requests.isCurrent('list', controller)) loading.value = false
    requests.clear('list', controller)
  }
}

async function togglePause(sc) {
  toggling.value = { ...toggling.value, [sc.id]: true }
  try {
    const res = sc.paused ? await scheduleService.resume(sc.id) : await scheduleService.pause(sc.id)
    const idx = schedules.value.findIndex(s => s.id === sc.id)
    if (idx >= 0) schedules.value[idx] = res.data
  } catch {
    // Non-fatal: list will correct on next refresh
  } finally {
    const t = { ...toggling.value }
    delete t[sc.id]
    toggling.value = t
  }
}

async function deleteSchedule(sc) {
  deleting.value = { ...deleting.value, [sc.id]: true }
  try {
    await scheduleService.remove(sc.id)
    schedules.value = schedules.value.filter(s => s.id !== sc.id)
  } catch {
    // Non-fatal
  } finally {
    const d = { ...deleting.value }
    delete d[sc.id]
    deleting.value = d
  }
}

// ── Lifecycle ─────────────────────────────────────────────────────────────────

onMounted(async () => {
  try {
    const res = await apiService.getDashboards()
    dashboards.value = res.data || []
  } catch {
    // Non-fatal
  }
  refresh()
})

onUnmounted(() => {
  requests.abortAll()
})
</script>

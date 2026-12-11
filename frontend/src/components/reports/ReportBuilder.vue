<template>
  <div class="card p-4 space-y-4">
    <div class="grid grid-cols-1 lg:grid-cols-2 gap-x-10 gap-y-6">
      <div class="space-y-4">
        <!-- Granularity -->
        <div>
          <label class="block text-base font-semibold text-dark-text mb-2">סוג הדוח</label>
          <div class="flex flex-wrap gap-2">
            <button
              v-for="g in GRANULARITIES"
              :key="g.value"
              type="button"
              class="px-4 py-2 rounded text-base border transition-colors"
              :class="granularity === g.value
                ? 'bg-blue-600 border-blue-500 text-white'
                : 'bg-dark-surface border-dark-border text-dark-muted hover:text-dark-text'"
              @click="setGranularity(g.value)"
            >
              {{ g.label }}
            </button>
          </div>
        </div>

        <!-- Period picker (depends on granularity) -->
        <div>
          <label class="block text-base font-semibold text-dark-text mb-2">תקופה</label>

          <!-- Day -->
          <div v-if="granularity === 'day'" class="flex items-center gap-2">
            <button type="button" class="nav-btn" @click="shiftDay(-1)">‹</button>
            <input v-model="dayDate" type="date" class="form-input w-48 text-base">
            <button type="button" class="nav-btn" :disabled="!canGoNextDay" @click="shiftDay(1)">›</button>
          </div>

          <!-- Week (Sunday–Saturday, with week number) -->
          <div v-else-if="granularity === 'week'" class="flex items-center gap-2 flex-wrap">
            <button type="button" class="nav-btn" @click="shiftWeek(-1)">‹</button>
            <input v-model="weekSunday" type="date" step="7" class="form-input w-48 text-base" @change="onWeekDateChange">
            <button type="button" class="nav-btn" :disabled="!canGoNextWeek" @click="shiftWeek(1)">›</button>
            <span class="text-base font-medium text-blue-300">שבוע {{ weekNumber }}</span>
          </div>

          <!-- Month -->
          <div v-else-if="granularity === 'month'" class="flex items-center gap-2">
            <button type="button" class="nav-btn" @click="shiftMonth(-1)">‹</button>
            <input v-model="monthValue" type="month" class="form-input w-48 text-base">
            <button type="button" class="nav-btn" :disabled="!canGoNextMonth" @click="shiftMonth(1)">›</button>
          </div>

          <!-- Custom -->
          <div v-else class="grid grid-cols-1 md:grid-cols-2 gap-3">
            <div>
              <label class="text-sm text-dark-muted mb-1 block">התחלה</label>
              <input v-model="customStart" type="datetime-local" class="form-input w-full text-base">
            </div>
            <div>
              <label class="text-sm text-dark-muted mb-1 block">סיום</label>
              <input v-model="customEnd" type="datetime-local" class="form-input w-full text-base">
            </div>
          </div>

          <!-- Resolved period summary -->
          <p v-if="periodLabel" class="text-sm mt-2" :class="isPartial ? 'text-yellow-400' : 'text-dark-muted'">
            {{ periodLabel }}<span v-if="isPartial"> · תקופה חלקית (טרם הסתיימה)</span>
          </p>
          <p v-else class="text-sm text-red-400 mt-2">טווח לא תקין</p>
        </div>

        <!-- Title -->
        <div>
          <label class="block text-base font-semibold text-dark-text mb-2">כותרת (אופציונלי)</label>
          <input
            v-model="title"
            type="text"
            class="form-input w-full text-base"
            :placeholder="defaultTitle || 'שם מותאם אישית לדוח'"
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

          <!-- Dashboard multi-select -->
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

          <!-- Panel multi-select (grouped by dashboard) -->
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

        <!-- Filters & analysis options -->
        <div>
          <div class="text-base font-semibold text-dark-text mb-2">סינון ותוספות</div>
          <div class="grid grid-cols-1 sm:grid-cols-2 gap-x-4 gap-y-3">
            <div>
              <label class="flex items-center gap-2 text-base text-dark-text cursor-pointer">
                <input v-model="criticalOnly" type="checkbox" class="rounded w-4 h-4">
                כתובות קריטיות בלבד
              </label>
              <p class="text-sm text-dark-muted mr-6">רק כתובות המסומנות כקריטיות ייכללו בדוח.</p>
            </div>
            <div>
              <label class="flex items-center gap-2 text-base text-dark-text cursor-pointer">
                <input v-model="excludeMuted" type="checkbox" class="rounded w-4 h-4">
                ללא כתובות מושתקות
              </label>
              <p class="text-sm text-dark-muted mr-6">כתובות מושתקות לא ייכללו בדוח.</p>
            </div>
            <div>
              <label class="flex items-center gap-2 text-base text-dark-text cursor-pointer">
                <input v-model="includeComparison" type="checkbox" class="rounded w-4 h-4">
                השוואה לתקופה הקודמת
              </label>
              <p class="text-sm text-dark-muted mr-6">משווה את הדוח כולו לתקופה הזהה שקדמה לתקופה הנבחרת.</p>
            </div>
            <div>
              <label class="flex items-center gap-2 text-base text-dark-text cursor-pointer">
                <input v-model="includeBaseline" type="checkbox" class="rounded w-4 h-4">
                מגמה מול 30 הימים האחרונים
              </label>
              <p class="text-sm text-dark-muted mr-6">משווה כל כתובת למצב הרגיל שלה ב-30 הימים האחרונים.</p>
            </div>
          </div>
        </div>
      </div>
    </div>

    <!-- Actions -->
    <div class="flex gap-3 items-center flex-wrap pt-2">
      <button type="button" class="btn-primary text-base px-6 py-2" :disabled="!canSubmit || submitting" @click="emitSubmit">
        {{ submitting ? 'שולח...' : 'הפק דוח' }}
      </button>
    </div>
  </div>
</template>

<script setup>
import { ref, computed, onMounted } from 'vue'
import apiService from '../../services/api'
import { toDatetimeLocal, fromDatetimeLocal } from '../../utils/periodPresets'
import {
  currentReportingSunday,
  reportingWeekSaturday,
  reportingWeekNumber,
  addReportingDays,
} from '../../utils/reportingWeek'

const emit = defineEmits(['submit'])

defineProps({
  submitting: Boolean,
})

// ── Form state ────────────────────────────────────────────────────────────────

const granularity = ref('week')
const dayDate     = ref(isoDayLocal(-1))                       // default: yesterday
const weekSunday  = ref(addReportingDays(currentReportingSunday(), -7)) // last full week
const monthValue  = ref(isoMonthLocal(0))                      // default: this month
const customStart = ref('')
const customEnd   = ref('')

const criticalOnly      = ref(false)
const excludeMuted      = ref(false)
const includeComparison = ref(true)
const includeBaseline   = ref(true)
const title             = ref('')

const scopeKind           = ref('all')
const selectedDashboardIds = ref([])
const selectedPanelIds     = ref([])
const dashboards           = ref([])
const panelGroups          = ref([]) // [{ dashboardId, dashboardName, panels: [{id, name}] }]
const panelsLoading        = ref(false)
const panelsLoaded         = ref(false)

let panelsLoadSeq = 0

const GRANULARITIES = [
  { value: 'day',    label: 'יום' },
  { value: 'week',   label: 'שבוע' },
  { value: 'month',  label: 'חודש' },
  { value: 'custom', label: 'טווח מותאם' },
]

const SCOPE_KINDS = [
  { value: 'all',       label: 'כל הכתובות' },
  { value: 'dashboard', label: 'לוח בקרה' },
  { value: 'panel',     label: 'פאנל' },
]

const HE_MONTHS = [
  'ינואר', 'פברואר', 'מרץ', 'אפריל', 'מאי', 'יוני',
  'יולי', 'אוגוסט', 'ספטמבר', 'אוקטובר', 'נובמבר', 'דצמבר',
]

// ── Local date helpers ──────────────────────────────────────────────────────────

function pad(n) { return String(n).padStart(2, '0') }

// isoDayLocal returns YYYY-MM-DD for "today + offset days" in local time.
function isoDayLocal(offset) {
  const d = new Date()
  d.setDate(d.getDate() + offset)
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`
}

// isoMonthLocal returns YYYY-MM for "this month + offset months" in local time.
function isoMonthLocal(offset) {
  const d = new Date()
  d.setMonth(d.getMonth() + offset)
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}`
}

// dmy/hm render a Date as DD-MM-YYYY / HH-MM (dash-separated, not colon —
// this feeds the default report title, which doubles as a download filename).
function dmy(d) { return `${pad(d.getDate())}-${pad(d.getMonth() + 1)}-${d.getFullYear()}` }
function hm(d)  { return `${pad(d.getHours())}-${pad(d.getMinutes())}` }

// ── Derived period ────────────────────────────────────────────────────────────

const resolvedPeriod = computed(() => {
  if (granularity.value === 'day') {
    if (!dayDate.value) return null
    const [y, m, d] = dayDate.value.split('-').map(Number)
    return {
      start: new Date(y, m - 1, d, 0, 0, 0, 0),
      end:   new Date(y, m - 1, d, 23, 59, 59, 999),
    }
  }
  if (granularity.value === 'week') {
    if (!weekSunday.value) return null
    const [y, m, d] = weekSunday.value.split('-').map(Number)
    return {
      start: new Date(y, m - 1, d, 0, 0, 0, 0),
      end:   new Date(y, m - 1, d + 6, 23, 59, 59, 999),
    }
  }
  if (granularity.value === 'month') {
    if (!monthValue.value) return null
    const [y, m] = monthValue.value.split('-').map(Number)
    return {
      start: new Date(y, m - 1, 1, 0, 0, 0, 0),
      end:   new Date(y, m, 0, 23, 59, 59, 999), // day 0 of next month = last day of this month
    }
  }
  // custom
  const start = fromDatetimeLocal(customStart.value)
  const end   = fromDatetimeLocal(customEnd.value)
  if (!start || !end || end <= start) return null
  return { start, end }
})

const isPartial = computed(() => {
  const p = resolvedPeriod.value
  return Boolean(p) && p.end.getTime() > Date.now()
})

const weekNumber = computed(() =>
  weekSunday.value ? reportingWeekNumber(weekSunday.value) : '')

const periodLabel = computed(() => {
  const p = resolvedPeriod.value
  if (!p) return ''
  const fmtDmy = (d) => d.toLocaleDateString('he-IL', { day: '2-digit', month: '2-digit', year: 'numeric' })
  if (granularity.value === 'day') {
    return p.start.toLocaleDateString('he-IL', { weekday: 'long', day: '2-digit', month: '2-digit', year: 'numeric' })
  }
  if (granularity.value === 'week') {
    return `שבוע ${weekNumber.value} · ${fmtDmy(p.start)}–${reportingWeekSaturday(weekSunday.value).split('-').reverse().join('/')} (ראשון–שבת)`
  }
  if (granularity.value === 'month') {
    return p.start.toLocaleDateString('he-IL', { month: 'long', year: 'numeric' })
  }
  const dt = (d) => d.toLocaleString('he-IL', { day: '2-digit', month: '2-digit', year: 'numeric', hour: '2-digit', minute: '2-digit' })
  return `${dt(p.start)} – ${dt(p.end)}`
})

// defaultTitle mirrors the report's own naming convention (used as both the
// title placeholder and the eventual download filename when the user leaves
// the title field blank): "דוח יומי DD-MM-YYYY", "דוח שבוע N start עד end",
// "דוח חודש <שם החודש>", "דוח טווח מותאם start HH-MM עד end HH-MM" — with
// " חלקי" appended whenever the period hasn't fully elapsed yet.
const defaultTitle = computed(() => {
  const p = resolvedPeriod.value
  if (!p) return ''
  let base
  if (granularity.value === 'day') {
    base = `דוח יומי ${dmy(p.start)}`
  } else if (granularity.value === 'week') {
    base = `דוח שבוע ${weekNumber.value} ${dmy(p.start)} עד ${dmy(p.end)}`
  } else if (granularity.value === 'month') {
    base = `דוח חודש ${HE_MONTHS[p.start.getMonth()]}`
  } else {
    base = `דוח טווח מותאם ${dmy(p.start)} ${hm(p.start)} עד ${dmy(p.end)} ${hm(p.end)}`
  }
  return isPartial.value ? `${base} חלקי` : base
})

// Disable "next" navigation once the next period would start in the future.
const canGoNextDay = computed(() => {
  const [y, m, d] = (dayDate.value || isoDayLocal(0)).split('-').map(Number)
  return new Date(y, m - 1, d + 1, 0, 0, 0, 0).getTime() <= Date.now()
})
const canGoNextWeek = computed(() => {
  const [y, m, d] = (weekSunday.value || currentReportingSunday()).split('-').map(Number)
  return new Date(y, m - 1, d + 7, 0, 0, 0, 0).getTime() <= Date.now()
})
const canGoNextMonth = computed(() => {
  const [y, m] = (monthValue.value || isoMonthLocal(0)).split('-').map(Number)
  return new Date(y, m, 1, 0, 0, 0, 0).getTime() <= Date.now()
})

// ── Scope ─────────────────────────────────────────────────────────────────────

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

// ── Validation ────────────────────────────────────────────────────────────────

const canSubmit = computed(() => Boolean(resolvedPeriod.value) && hasValidScope.value)

// ── Build input payload ───────────────────────────────────────────────────────

// UI granularity → backend report type. The backend validates against
// daily/weekly/monthly/custom; the UI uses the shorter day/week/month/custom.
const GRANULARITY_TO_TYPE = {
  day:    'daily',
  week:   'weekly',
  month:  'monthly',
  custom: 'custom',
}

function buildInput() {
  const p = resolvedPeriod.value
  if (!p || !hasValidScope.value) return null
  return {
    title:              title.value.trim() || defaultTitle.value,
    type:               GRANULARITY_TO_TYPE[granularity.value] || granularity.value,
    scope:              scope.value,
    period_start:       p.start.toISOString(),
    period_end:         p.end.toISOString(),
    timezone:           Intl.DateTimeFormat().resolvedOptions().timeZone || 'UTC',
    partial:            isPartial.value,
    include_comparison: includeComparison.value,
    include_baseline:   includeBaseline.value,
    critical_only:      criticalOnly.value,
    exclude_muted:      excludeMuted.value,
  }
}

// ── Actions ───────────────────────────────────────────────────────────────────

function emitSubmit() {
  const input = buildInput()
  if (input) emit('submit', input)
}

// ── Granularity / period navigation ─────────────────────────────────────────────

function setGranularity(g) {
  granularity.value = g
  if (g === 'custom' && !customStart.value) {
    const [y, m, d] = weekSunday.value.split('-').map(Number)
    customStart.value = toDatetimeLocal(new Date(y, m - 1, d, 0, 0, 0, 0))
    customEnd.value   = toDatetimeLocal(new Date(y, m - 1, d + 6, 23, 59, 59, 0))
  }
}

function shiftDay(n)   { dayDate.value = addReportingDays(dayDate.value, n) }
function shiftWeek(n)  { weekSunday.value = addReportingDays(weekSunday.value, n * 7) }
function shiftMonth(n) { const [y, m] = monthValue.value.split('-').map(Number); monthValue.value = isoMonthFrom(y, m - 1 + n) }

function isoMonthFrom(year, monthIndex) {
  const d = new Date(year, monthIndex, 1)
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}`
}

// Snap an arbitrary chosen date back to the Sunday that starts its week.
function onWeekDateChange() {
  if (!weekSunday.value) return
  const [y, m, d] = weekSunday.value.split('-').map(Number)
  const dow = new Date(Date.UTC(y, m - 1, d)).getUTCDay()
  if (dow !== 0) weekSunday.value = addReportingDays(weekSunday.value, -dow)
}

// ── Scope handlers ──────────────────────────────────────────────────────────────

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

// loadAllPanels fetches every dashboard's panels in parallel so the panel
// scope can offer a flat, multi-select list across the whole network (not
// just one dashboard at a time). Fetched once and cached for the component's
// lifetime — dashboards/panels rarely change mid-session, and re-fetching on
// every scope-kind toggle would be wasteful.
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

// ── Lifecycle ─────────────────────────────────────────────────────────────────

onMounted(async () => {
  try {
    const res = await apiService.getDashboards()
    dashboards.value = res.data || []
  } catch {
    // Non-fatal
  }
})
</script>

<style scoped>
.nav-btn {
  @apply px-2 py-1 rounded border border-dark-border bg-dark-surface text-dark-muted hover:text-dark-text disabled:opacity-40 disabled:cursor-not-allowed text-lg leading-none;
}
</style>

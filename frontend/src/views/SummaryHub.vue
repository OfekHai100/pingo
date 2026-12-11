<template>
  <div class="w-full px-4 py-6" dir="rtl">
    <div class="flex flex-col md:flex-row md:items-center md:justify-between gap-3 mb-6">
      <div>
        <h1 class="text-2xl font-bold text-dark-text">סיכום רשת</h1>
        <p class="text-sm text-dark-muted mt-1">בחרו את סוג הסיכום לפתיחה</p>
      </div>
      <button class="btn-secondary self-start md:self-auto" @click="$router.back()">חזרה</button>
    </div>

    <div class="insights-section">
      <div class="insights-section-header">
        <button
          type="button"
          class="insights-collapse-toggle"
          :aria-expanded="insightsExpanded"
          aria-controls="insights-grid-content"
          @click="insightsExpanded = !insightsExpanded"
        >
          <span
            class="transition-transform duration-200"
            :class="{ '-rotate-90': !insightsExpanded }"
            aria-hidden="true"
          >▾</span>
          <h2 class="insights-heading">תובנות מהירות</h2>
        </button>
        <div v-show="insightsExpanded" class="insights-toggles">
          <label class="insights-mute-toggle">
            <input v-model="excludeMuted" type="checkbox" class="h-4 w-4">
            <span>התעלם ממושתקים</span>
          </label>
          <label class="insights-mute-toggle">
            <input v-model="criticalOnly" type="checkbox" class="h-4 w-4">
            <span>התעלם מלא קריטיים</span>
          </label>
        </div>
      </div>
      <div class="insights-collapsible" :class="{ 'is-expanded': insightsExpanded }">
      <div class="insights-collapsible-inner">
      <div id="insights-grid-content" class="insights-grid">
        <div class="card insight-card insight-card-active">
          <div class="insight-card-header">
            <span class="insight-card-title">תקלות והתאוששויות במשמרת נוכחית</span>
            <span class="insight-card-desc">{{ shiftLabel }}</span>
          </div>
          <div v-if="shiftLoading" class="insight-card-state">טוען...</div>
          <div v-else-if="shiftError" class="insight-card-state insight-card-state-error">{{ shiftError }}</div>
          <template v-else>
            <DonutChart
              v-if="shiftTotal > 0"
              :labels="shiftChartLabels"
              :values="shiftChartValues"
              :colors="shiftChartColors"
              :center-value="shiftTotal"
              center-label="תקלות במשמרת"
            />
            <div v-else class="insight-card-state">אין תקלות במשמרת 🎉</div>
            <div class="shift-summary-row">
              <div class="shift-summary-item">
                <span class="shift-summary-value" style="color: #ef4444">{{ shiftTotal }}</span>
                <span class="shift-summary-label">סה״כ תקלות במשמרת</span>
              </div>
              <div class="shift-summary-item">
                <span class="shift-summary-value" style="color: #10b981">{{ shiftRecoveredCount }}</span>
                <span class="shift-summary-label">מכשירים ייחודיים חזרו לפעילות</span>
              </div>
            </div>
          </template>
        </div>

        <div class="card insight-card insight-card-active">
          <div class="insight-card-header">
            <span class="insight-card-title">השבתות, ריצודים והתאוששויות לאורך המשמרת</span>
            <span class="insight-card-desc">{{ shiftLabel }}</span>
          </div>
          <div v-if="shiftLoading" class="insight-card-state">טוען...</div>
          <div v-else-if="shiftError" class="insight-card-state insight-card-state-error">{{ shiftError }}</div>
          <div v-else-if="shiftTimelineTotal === 0" class="insight-card-state">אין תקלות במשמרת 🎉</div>
          <template v-else>
            <div class="insight-card-avg">
              <span v-for="a in shiftTimelineAverages" :key="a.label" class="insight-card-avg-item">
                <span class="insight-card-avg-dot" :style="{ background: a.color }"></span>
                {{ a.label }}: {{ formatNum(a.avg) }}
              </span>
            </div>
            <BarTrendChart
              :labels="shiftTimelineLabels"
              :series="shiftTimelineSeries"
            />
          </template>
        </div>

        <div class="card insight-card insight-card-active">
          <div class="insight-card-header">
            <span class="insight-card-title">תקלות והתאוששויות בסוף השבוע הנוכחי</span>
            <span class="insight-card-desc">{{ weekendLabel }}</span>
          </div>
          <div v-if="weekendLoading" class="insight-card-state">טוען...</div>
          <div v-else-if="weekendError" class="insight-card-state insight-card-state-error">{{ weekendError }}</div>
          <template v-else>
            <DonutChart
              v-if="weekendTotal > 0"
              :labels="weekendChartLabels"
              :values="weekendChartValues"
              :colors="weekendChartColors"
              :center-value="weekendTotal"
              center-label="תקלות בסוף השבוע"
            />
            <div v-else class="insight-card-state">אין תקלות בסוף השבוע 🎉</div>
            <div class="shift-summary-row">
              <div class="shift-summary-item">
                <span class="shift-summary-value" style="color: #ef4444">{{ weekendTotal }}</span>
                <span class="shift-summary-label">סה״כ תקלות בסוף השבוע</span>
              </div>
              <div class="shift-summary-item">
                <span class="shift-summary-value" style="color: #10b981">{{ weekendRecoveredCount }}</span>
                <span class="shift-summary-label">מכשירים ייחודיים חזרו לפעילות</span>
              </div>
            </div>
          </template>
        </div>

        <div class="card insight-card insight-card-active">
          <div class="insight-card-header">
            <span class="insight-card-title">השבתות, ריצודים והתאוששויות ביום</span>
            <span class="insight-card-desc">30 הימים האחרונים</span>
          </div>
          <div v-if="dailyStatusLoading" class="insight-card-state">טוען...</div>
          <div v-else-if="dailyStatusError" class="insight-card-state insight-card-state-error">{{ dailyStatusError }}</div>
          <div v-else-if="dailyStatusTotal === 0" class="insight-card-state">אין תקלות בטווח הזה 🎉</div>
          <template v-else>
            <div class="insight-card-avg">
              <span v-for="a in dailyStatusAverages" :key="a.label" class="insight-card-avg-item">
                <span class="insight-card-avg-dot" :style="{ background: a.color }"></span>
                {{ a.label }}: {{ formatNum(a.avg) }}
              </span>
            </div>
            <BarTrendChart
              :labels="dailyStatusLabels"
              :series="dailyStatusSeries"
            />
          </template>
        </div>

        <div class="card insight-card insight-card-active">
          <div class="insight-card-header">
            <span class="insight-card-title">תקלות: משמרת יום מול משמרת לילה</span>
            <span class="insight-card-desc">30 הימים האחרונים</span>
          </div>
          <div v-if="shiftTypeLoading" class="insight-card-state">טוען...</div>
          <div v-else-if="shiftTypeError" class="insight-card-state insight-card-state-error">{{ shiftTypeError }}</div>
          <div v-else-if="shiftTypeTotal === 0" class="insight-card-state">אין תקלות בטווח הזה 🎉</div>
          <template v-else>
            <div class="insight-card-avg">
              <span v-for="a in shiftTypeAverages" :key="a.label" class="insight-card-avg-item">
                <span class="insight-card-avg-dot" :style="{ background: a.color }"></span>
                {{ a.label }}: {{ formatNum(a.avg) }}
              </span>
            </div>
            <BarTrendChart
              :labels="shiftTypeLabels"
              :series="shiftTypeSeries"
            />
          </template>
        </div>

        <div class="card insight-card insight-card-active">
          <div class="insight-card-header">
            <span class="insight-card-title">תקלות והתאוששויות לאורך סופי השבוע האחרונים</span>
            <span class="insight-card-desc">{{ weekendTrendCount }} סופי השבוע אחרונים</span>
          </div>
          <div v-if="weekendTrendLoading" class="insight-card-state">טוען...</div>
          <div v-else-if="weekendTrendError" class="insight-card-state insight-card-state-error">{{ weekendTrendError }}</div>
          <div v-else-if="weekendTrendTotal === 0" class="insight-card-state">אין תקלות בטווח הזה 🎉</div>
          <template v-else>
            <div class="insight-card-avg">
              <span v-for="a in weekendTrendAverages" :key="a.label" class="insight-card-avg-item">
                <span class="insight-card-avg-dot" :style="{ background: a.color }"></span>
                {{ a.label }}: {{ formatNum(a.avg) }}
              </span>
            </div>
            <BarTrendChart
              :labels="weekendTrendLabels"
              :series="weekendTrendSeries"
            />
          </template>
        </div>

        <div class="card insight-card insight-card-active">
          <div class="insight-card-header">
            <span class="insight-card-title">מגמת זמן התאוששות</span>
            <span class="insight-card-desc">זמן ההתאוששות הממוצע בדקות, לפי יום ב-30 הימים האחרונים</span>
          </div>
          <div v-if="recoveryLoading" class="insight-card-state">טוען...</div>
          <div v-else-if="recoveryError" class="insight-card-state insight-card-state-error">{{ recoveryError }}</div>
          <div v-else-if="recoveryIncidentTotal === 0" class="insight-card-state">אין תקלות שנפתרו בטווח הזה 🎉</div>
          <template v-else>
            <div class="insight-card-avg">
              <span class="insight-card-avg-item">ממוצע: {{ formatNum(recoveryOverallAvgMinutes) }} דק׳</span>
            </div>
            <BarTrendChart
              :labels="recoveryLabels"
              :values="recoveryValues"
              value-suffix=" דק׳"
            />
          </template>
        </div>

        <div class="card insight-card insight-card-active">
          <div class="insight-card-header">
            <span class="insight-card-title">מפת חום תקלות (שעה × יום)</span>
            <span class="insight-card-desc">מספר תקלות (מכשיר שהיה תקין וירד), 30 הימים האחרונים</span>
          </div>
          <div v-if="heatmapLoading" class="insight-card-state">טוען...</div>
          <div v-else-if="heatmapError" class="insight-card-state insight-card-state-error">{{ heatmapError }}</div>
          <div v-else-if="heatmapTotal === 0" class="insight-card-state">אין תקלות בטווח הזה 🎉</div>
          <HeatmapChart
            v-else
            :x-labels="heatmapHourLabels"
            :y-labels="heatmapWeekdayLabels"
            :cells="heatmapCells"
            value-suffix=" תקלות"
          />
        </div>

        <div class="card insight-card insight-card-active">
          <div class="insight-card-header">
            <span class="insight-card-title">התפלגות משך תקלות</span>
            <span class="insight-card-desc">כמה תקלות סגורות בכל טווח משך, 30 הימים האחרונים</span>
          </div>
          <div v-if="durationLoading" class="insight-card-state">טוען...</div>
          <div v-else-if="durationError" class="insight-card-state insight-card-state-error">{{ durationError }}</div>
          <div v-else-if="durationTotal === 0" class="insight-card-state">אין תקלות שנסגרו בטווח הזה 🎉</div>
          <BarTrendChart
            v-else
            :labels="durationLabels"
            :values="durationValues"
            color="#f97316"
            value-suffix=" תקלות"
          />
        </div>

        <div class="card insight-card insight-card-active">
          <div class="insight-card-header">
            <span class="insight-card-title">הכי הרבה תקלות לפי לוח בקרה</span>
            <span class="insight-card-desc">פילוח תקלות בין לוחות הבקרה, 30 הימים האחרונים</span>
          </div>
          <div v-if="dashboardIncidentsLoading" class="insight-card-state">טוען...</div>
          <div v-else-if="dashboardIncidentsError" class="insight-card-state insight-card-state-error">{{ dashboardIncidentsError }}</div>
          <div v-else-if="dashboardIncidentsTotal === 0" class="insight-card-state">אין תקלות בטווח הזה 🎉</div>
          <template v-else>
            <div class="insight-card-avg">
              <span class="insight-card-avg-item">ממוצע ללוח בקרה: {{ formatNum(dashboardIncidentsAvg) }} תקלות</span>
            </div>
            <BarTrendChart
              :labels="dashboardIncidentsLabels"
              :values="dashboardIncidentsValues"
              color="#22d3ee"
              value-suffix=" תקלות"
              horizontal
              :height="220"
            />
          </template>
        </div>

        <div class="card insight-card insight-card-active">
          <div class="insight-card-header">
            <span class="insight-card-title">יציבות: קריטי מול רגיל</span>
            <span class="insight-card-desc">ממוצע תקלות למכשיר, 30 הימים האחרונים</span>
          </div>
          <div v-if="stabilityLoading" class="insight-card-state">טוען...</div>
          <div v-else-if="stabilityError" class="insight-card-state insight-card-state-error">{{ stabilityError }}</div>
          <div v-else-if="stabilityTotal === 0" class="insight-card-state">אין תקלות בטווח הזה 🎉</div>
          <BarTrendChart
            v-else
            :labels="stabilityLabels"
            :values="stabilityValues"
            color="#f43f5e"
            value-suffix=" תקלות/מכשיר"
          />
        </div>

        <div class="card insight-card insight-card-active">
          <div class="insight-card-header">
            <span class="insight-card-title">מכשירים עם ההתאוששות האיטית ביותר</span>
            <span class="insight-card-desc">המכשירים עם משך התקלה הבודדת הארוך ביותר עד חזרה לפעילות, 30 הימים האחרונים</span>
          </div>
          <div v-if="slowestLoading" class="insight-card-state">טוען...</div>
          <div v-else-if="slowestError" class="insight-card-state insight-card-state-error">{{ slowestError }}</div>
          <div v-else-if="slowestDevices.length === 0" class="insight-card-state">אין מספיק תקלות סגורות בטווח הזה 🎉</div>
          <template v-else>
            <div class="insight-card-avg">
              <span class="insight-card-avg-item">ממוצע זמן תקלה: {{ formatNum(slowestOverallAvgMinutes) }} דק׳</span>
            </div>
            <BarTrendChart
              :labels="slowestLabels"
              :values="slowestValues"
              color="#a855f7"
              value-suffix=" דק׳"
              horizontal
              :height="220"
            />
          </template>
        </div>
      </div>
      </div>
      </div>
    </div>

    <div class="summary-grid">
      <button
        v-for="item in primaryItems"
        :key="item.path"
        type="button"
        class="card summary-card"
        @click="router.push(item.path)"
      >
        <span class="summary-card-title">{{ item.title }}</span>
        <span class="summary-card-desc">{{ item.description }}</span>
      </button>

      <button
        type="button"
        class="card summary-card summary-card-history"
        @click="router.push(historyItem.path)"
      >
        <span class="summary-card-title">{{ historyItem.title }}</span>
        <span class="summary-card-desc">{{ historyItem.description }}</span>
      </button>
    </div>
  </div>
</template>

<script setup>
import { computed, onMounted, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import apiService from '../services/api'
import { translateApiError } from '../utils/apiErrors'
import BarTrendChart from '../components/charts/BarTrendChart.vue'
import HeatmapChart from '../components/charts/HeatmapChart.vue'
import DonutChart from '../components/charts/DonutChart.vue'
import { activeShiftWindow, activeWeekendWindow, toTimeText, listSummaryPeriods } from '../utils/summaryPeriods'

const router = useRouter()

// תובנות מהירות section is collapsed by default to keep the page compact;
// all cards still fetch in the background on mount so data is ready the
// moment the user expands it.
const insightsExpanded = ref(false)

// "התעלם ממושתקים" toggle for the תובנות מהירות section — defaults to true
// since muted devices are typically known/expected issues that would
// otherwise dominate the charts. Passed as exclude_muted to every insights
// endpoint below; toggling it refetches all of them.
const excludeMuted = ref(true)
function withExcludeMuted(params) {
  return excludeMuted.value ? { ...params, exclude_muted: 'true' } : params
}

// "התעלם מלא קריטיים" toggle — defaults to false (show everything). Passed
// as critical_only to every insights endpoint EXCEPT יציבות: קריטי מול רגיל,
// whose entire purpose is comparing critical vs regular targets — narrowing
// to critical-only would eliminate the "regular" side of that comparison,
// so its fetch call intentionally uses withExcludeMuted (not this) below.
const criticalOnly = ref(false)
function withInsightFilters(params) {
  return withExcludeMuted(criticalOnly.value ? { ...params, critical_only: 'true' } : params)
}

// Converts an ISO "YYYY-MM-DD" date string to "DD/MM" (day first, matching
// the rest of the app's date display convention rather than the American
// month-first order).
function isoDateToDDMM(iso) {
  const [, mm, dd] = iso.split('-')
  return `${dd}/${mm}`
}

// Rounds to 1 decimal place for display in average badges.
function formatNum(n) {
  return Math.round((n || 0) * 10) / 10
}

// Reduces a BarTrendChart `series` array (each { label, values, color }) to
// one average per series, for the "average" badge shown above multi-series
// trend charts.
function averagesForSeries(series) {
  return series.map(s => ({
    label: s.label,
    color: s.color,
    avg: s.values.length ? s.values.reduce((a, b) => a + b, 0) / s.values.length : 0,
  }))
}

// ── Recovery time trend ──────────────────────────────────────────────────────
const recoveryLoading = ref(true)
const recoveryError = ref(null)
const recoveryDays = ref([])

const recoveryLabels = computed(() =>
  recoveryDays.value.map(d => isoDateToDDMM(d.day))
)
const recoveryValues = computed(() =>
  recoveryDays.value.map(d => Math.round(d.avg_recovery_minutes * 10) / 10)
)
const recoveryIncidentTotal = computed(() =>
  recoveryDays.value.reduce((sum, d) => sum + (d.incident_count || 0), 0)
)
// Weighted by each day's incident count (not a plain mean of the daily
// averages) so days with zero closed incidents — which report 0 minutes,
// not "no data" — don't pull the overall average down.
const recoveryOverallAvgMinutes = computed(() => {
  let totalMinutes = 0
  let totalIncidents = 0
  for (const d of recoveryDays.value) {
    const cnt = d.incident_count || 0
    totalMinutes += (d.avg_recovery_minutes || 0) * cnt
    totalIncidents += cnt
  }
  return totalIncidents > 0 ? totalMinutes / totalIncidents : 0
})

async function fetchRecoveryTrend() {
  recoveryLoading.value = true
  recoveryError.value = null
  try {
    const response = await apiService.getRecoveryTrend(withInsightFilters({ days: 30 }))
    recoveryDays.value = response.data?.days ?? []
  } catch (err) {
    recoveryError.value = translateApiError(err, 'שגיאה בטעינת מגמת ההתאוששות')
  } finally {
    recoveryLoading.value = false
  }
}

onMounted(fetchRecoveryTrend)

// ── Outage heatmap (weekday × hour-of-day) ───────────────────────────────────
const heatmapLoading = ref(true)
const heatmapError = ref(null)
const heatmapGrid = ref([]) // [weekday][hour] incident-start counts, from the API

const heatmapHourLabels = Array.from({ length: 24 }, (_, h) => String(h).padStart(2, '0'))
const heatmapWeekdayLabels = ['ראשון', 'שני', 'שלישי', 'רביעי', 'חמישי', 'שישי', 'שבת']

const heatmapCells = computed(() => {
  const cells = []
  heatmapGrid.value.forEach((hours, weekday) => {
    hours.forEach((count, hour) => {
      cells.push([hour, weekday, count])
    })
  })
  return cells
})
const heatmapTotal = computed(() => heatmapCells.value.reduce((sum, c) => sum + c[2], 0))

async function fetchOutageHeatmap() {
  heatmapLoading.value = true
  heatmapError.value = null
  try {
    const response = await apiService.getOutageHeatmap(withInsightFilters({ days: 30 }))
    heatmapGrid.value = response.data?.incidents_by_weekday_hour ?? []
  } catch (err) {
    heatmapError.value = translateApiError(err, 'שגיאה בטעינת מפת החום')
  } finally {
    heatmapLoading.value = false
  }
}

onMounted(fetchOutageHeatmap)

// ── Outage duration distribution ─────────────────────────────────────────────
const durationLoading = ref(true)
const durationError = ref(null)
const durationBuckets = ref([])

const durationBucketNames = {
  under_1m: 'עד דקה',
  '1_5m': '1-5 דק׳',
  '5_15m': '5-15 דק׳',
  '15_60m': '15-60 דק׳',
  '60_120m': '1-2 שעות',
  '120_180m': '2-3 שעות',
  over_180m: '3 שעות ומעלה',
}

const durationLabels = computed(() => durationBuckets.value.map(b => durationBucketNames[b.label] || b.label))
const durationValues = computed(() => durationBuckets.value.map(b => b.count))
const durationTotal = computed(() => durationValues.value.reduce((sum, v) => sum + v, 0))

async function fetchDurationDistribution() {
  durationLoading.value = true
  durationError.value = null
  try {
    const response = await apiService.getDurationDistribution(withInsightFilters({ days: 30 }))
    durationBuckets.value = response.data?.buckets ?? []
  } catch (err) {
    durationError.value = translateApiError(err, 'שגיאה בטעינת התפלגות משך התקלות')
  } finally {
    durationLoading.value = false
  }
}

onMounted(fetchDurationDistribution)

// ── Slowest-to-recover devices leaderboard ───────────────────────────────────
const slowestLoading = ref(true)
const slowestError = ref(null)
const slowestDevices = ref([])
// Mean recovery time across every unique IP with at least one closed
// incident in range (not just the top-10 shown below) — a reference point
// for how the leaderboard's worst offenders compare to everyone else.
const slowestOverallAvgMinutes = ref(0)

const slowestLabels = computed(() => slowestDevices.value.map(d => d.ip))
const slowestValues = computed(() => slowestDevices.value.map(d => Math.round(d.longest_recovery_minutes * 10) / 10))

async function fetchSlowestRecovery() {
  slowestLoading.value = true
  slowestError.value = null
  try {
    const response = await apiService.getSlowestRecovery(withInsightFilters({ days: 30, limit: 10 }))
    slowestDevices.value = response.data?.devices ?? []
    slowestOverallAvgMinutes.value = response.data?.overall_avg_recovery_minutes ?? 0
  } catch (err) {
    slowestError.value = translateApiError(err, 'שגיאה בטעינת דירוג המכשירים')
  } finally {
    slowestLoading.value = false
  }
}

onMounted(fetchSlowestRecovery)

// ── Incidents by dashboard ────────────────────────────────────────────────────
const dashboardIncidentsLoading = ref(true)
const dashboardIncidentsError = ref(null)
const dashboardIncidents = ref([])

const dashboardIncidentsLabels = computed(() => dashboardIncidents.value.map(d => d.name))
const dashboardIncidentsValues = computed(() => dashboardIncidents.value.map(d => d.incident_count))
const dashboardIncidentsTotal = computed(() => dashboardIncidentsValues.value.reduce((sum, v) => sum + v, 0))
const dashboardIncidentsAvg = computed(() => {
  const vals = dashboardIncidentsValues.value
  return vals.length ? vals.reduce((a, b) => a + b, 0) / vals.length : 0
})

async function fetchIncidentsByDashboard() {
  dashboardIncidentsLoading.value = true
  dashboardIncidentsError.value = null
  try {
    const response = await apiService.getIncidentsByDashboard(withInsightFilters({ days: 30 }))
    dashboardIncidents.value = response.data?.dashboards ?? []
  } catch (err) {
    dashboardIncidentsError.value = translateApiError(err, 'שגיאה בטעינת פילוח התקלות')
  } finally {
    dashboardIncidentsLoading.value = false
  }
}

onMounted(fetchIncidentsByDashboard)

// ── Stability: critical vs regular devices ───────────────────────────────────
const stabilityLoading = ref(true)
const stabilityError = ref(null)
const stabilityCritical = ref({ device_count: 0, total_incidents: 0, avg_incidents_per_device: 0 })
const stabilityRegular = ref({ device_count: 0, total_incidents: 0, avg_incidents_per_device: 0 })

const stabilityLabels = computed(() => [
  `קריטי (${stabilityCritical.value.device_count})`,
  `רגיל (${stabilityRegular.value.device_count})`,
])
const stabilityValues = computed(() => [
  Math.round(stabilityCritical.value.avg_incidents_per_device * 100) / 100,
  Math.round(stabilityRegular.value.avg_incidents_per_device * 100) / 100,
])
const stabilityTotal = computed(() =>
  stabilityCritical.value.total_incidents + stabilityRegular.value.total_incidents
)

async function fetchStabilityByCriticality() {
  stabilityLoading.value = true
  stabilityError.value = null
  try {
    const response = await apiService.getStabilityByCriticality(withExcludeMuted({ days: 30 }))
    stabilityCritical.value = response.data?.critical ?? stabilityCritical.value
    stabilityRegular.value = response.data?.regular ?? stabilityRegular.value
  } catch (err) {
    stabilityError.value = translateApiError(err, 'שגיאה בטעינת השוואת היציבות')
  } finally {
    stabilityLoading.value = false
  }
}

onMounted(fetchStabilityByCriticality)

// ── Daily status counts (השבתות/ריצודים per day, last 7 days) ───────────────
const dailyStatusLoading = ref(true)
const dailyStatusError = ref(null)
const dailyStatusDays = ref([])

const dailyStatusLabels = computed(() =>
  dailyStatusDays.value.map(d => isoDateToDDMM(d.day))
)
const dailyStatusSeries = computed(() => [
  { label: 'השבתות', values: dailyStatusDays.value.map(d => d.down_count), color: '#ef4444' },
  { label: 'ריצודים', values: dailyStatusDays.value.map(d => d.flickering_count), color: '#facc15' },
  { label: 'התאוששויות', values: dailyStatusDays.value.map(d => d.recovered_count), color: '#10b981' },
])
const dailyStatusTotal = computed(() =>
  dailyStatusDays.value.reduce((sum, d) => sum + d.down_count + d.flickering_count + d.recovered_count, 0)
)
const dailyStatusAverages = computed(() => averagesForSeries(dailyStatusSeries.value))

async function fetchDailyStatusCounts() {
  dailyStatusLoading.value = true
  dailyStatusError.value = null
  try {
    const response = await apiService.getDailyStatusCounts(withInsightFilters({ days: 30 }))
    dailyStatusDays.value = response.data?.days ?? []
  } catch (err) {
    dailyStatusError.value = translateApiError(err, 'שגיאה בטעינת תקלות יומיות')
  } finally {
    dailyStatusLoading.value = false
  }
}

onMounted(fetchDailyStatusCounts)

// ── Current shift snapshot ────────────────────────────────────────────────────
// Reuses the existing /network-summary endpoint (same one the shift page
// itself uses), but with activeShiftWindow() rather than currentShiftWindow()
// — this card should reflect the shift in progress right now, not the last
// completed one that NetworkSummary.vue's report page shows.
const shiftLoading = ref(true)
const shiftError = ref(null)
const shiftSummary = ref(null)
const shiftWindow = activeShiftWindow()

const shiftLabel = shiftWindow.label
const shiftChartLabels = ['השבתות', 'ריצודים']
const shiftChartColors = ['#ef4444', '#facc15']

// A "תקלה" is a unique IP that was UP and transitioned to DOWN/FLICKERING —
// computed from the per-device change log the endpoint already returns,
// rather than the backend's devices_down/devices_flickering counters, which
// count any transition into that status (e.g. FLICKERING→DOWN too) and
// aren't specific to a prior UP state.
const shiftIncidentCounts = computed(() => {
  const downIPs = new Set()
  const flickeringIPs = new Set()
  for (const dash of shiftSummary.value?.dashboards || []) {
    for (const panel of dash.panels || []) {
      for (const device of panel.devices || []) {
        if (criticalOnly.value && !device.is_critical) continue
        for (const change of device.changes || []) {
          if (change.previous_status !== 'UP') continue
          if (change.new_status === 'DOWN') downIPs.add(device.ip)
          else if (change.new_status === 'FLICKERING') flickeringIPs.add(device.ip)
        }
      }
    }
  }
  return { down: downIPs.size, flickering: flickeringIPs.size }
})
const shiftChartValues = computed(() => [shiftIncidentCounts.value.down, shiftIncidentCounts.value.flickering])
const shiftTotal = computed(() => shiftChartValues.value.reduce((a, b) => a + b, 0))

// A recovery is a unique IP that went UP from a known non-UP state (DOWN or
// FLICKERING) — same shape as the backend's own devices_recovered rule, just
// deduped by IP instead of internal target_id and computed from the same
// already-fetched change log used for shiftIncidentCounts above.
const shiftRecoveredCount = computed(() => {
  const upIPs = new Set()
  for (const dash of shiftSummary.value?.dashboards || []) {
    for (const panel of dash.panels || []) {
      for (const device of panel.devices || []) {
        if (criticalOnly.value && !device.is_critical) continue
        for (const change of device.changes || []) {
          if (change.new_status === 'UP' && change.previous_status !== 'UP' && change.previous_status !== '') {
            upIPs.add(device.ip)
          }
        }
      }
    }
  }
  return upIPs.size
})

// Hourly breakdown across the shift — same change log and same unique-IP
// dedup rules as shiftIncidentCounts/shiftRecoveredCount above, just bucketed
// by the hour each change fell in instead of collapsed into one shift-wide
// total. No extra fetch: reuses the already-fetched shiftSummary.
const shiftHourlyBuckets = computed(() => {
  const hourMs = 60 * 60 * 1000
  const hourStarts = []
  for (let t = shiftWindow.from.getTime(); t < shiftWindow.to.getTime(); t += hourMs) {
    hourStarts.push(new Date(t))
  }

  const downSets = hourStarts.map(() => new Set())
  const flickeringSets = hourStarts.map(() => new Set())
  const recoveredSets = hourStarts.map(() => new Set())

  function bucketIndex(timestamp) {
    const idx = Math.floor((new Date(timestamp).getTime() - shiftWindow.from.getTime()) / hourMs)
    return idx >= 0 && idx < hourStarts.length ? idx : -1
  }

  for (const dash of shiftSummary.value?.dashboards || []) {
    for (const panel of dash.panels || []) {
      for (const device of panel.devices || []) {
        if (criticalOnly.value && !device.is_critical) continue
        for (const change of device.changes || []) {
          const idx = bucketIndex(change.timestamp)
          if (idx === -1) continue
          if (change.previous_status === 'UP' && change.new_status === 'DOWN') {
            downSets[idx].add(device.ip)
          } else if (change.previous_status === 'UP' && change.new_status === 'FLICKERING') {
            flickeringSets[idx].add(device.ip)
          } else if (change.new_status === 'UP' && change.previous_status !== 'UP' && change.previous_status !== '') {
            recoveredSets[idx].add(device.ip)
          }
        }
      }
    }
  }

  return {
    labels: hourStarts.map(h => toTimeText(h)),
    down: downSets.map(s => s.size),
    flickering: flickeringSets.map(s => s.size),
    recovered: recoveredSets.map(s => s.size),
  }
})
const shiftTimelineLabels = computed(() => shiftHourlyBuckets.value.labels)
const shiftTimelineSeries = computed(() => [
  { label: 'השבתות', values: shiftHourlyBuckets.value.down, color: '#ef4444' },
  { label: 'ריצודים', values: shiftHourlyBuckets.value.flickering, color: '#facc15' },
  { label: 'התאוששויות', values: shiftHourlyBuckets.value.recovered, color: '#10b981' },
])
const shiftTimelineTotal = computed(() =>
  shiftHourlyBuckets.value.down.reduce((a, b) => a + b, 0) +
  shiftHourlyBuckets.value.flickering.reduce((a, b) => a + b, 0) +
  shiftHourlyBuckets.value.recovered.reduce((a, b) => a + b, 0)
)
const shiftTimelineAverages = computed(() => averagesForSeries(shiftTimelineSeries.value))

async function fetchShiftSnapshot() {
  shiftLoading.value = true
  shiftError.value = null
  try {
    const from = Math.floor(shiftWindow.from.getTime() / 1000)
    const to = Math.floor(shiftWindow.to.getTime() / 1000)
    const response = await apiService.getNetworkSummary(from, to, excludeMuted.value)
    shiftSummary.value = response.data ?? null
  } catch (err) {
    shiftError.value = translateApiError(err, 'שגיאה בטעינת נתוני המשמרת')
  } finally {
    shiftLoading.value = false
  }
}

onMounted(fetchShiftSnapshot)

// ── Day shift vs night shift comparison, per day ─────────────────────────────
const shiftTypeLoading = ref(true)
const shiftTypeError = ref(null)
const shiftTypeDays = ref([])

const shiftTypeLabels = computed(() =>
  shiftTypeDays.value.map(d => isoDateToDDMM(d.date))
)
const shiftTypeSeries = computed(() => [
  { label: 'יום', values: shiftTypeDays.value.map(d => d.day_count), color: '#60a5fa' },
  { label: 'לילה', values: shiftTypeDays.value.map(d => d.night_count), color: '#a855f7' },
])
const shiftTypeTotal = computed(() =>
  shiftTypeDays.value.reduce((sum, d) => sum + d.day_count + d.night_count, 0)
)
const shiftTypeAverages = computed(() => averagesForSeries(shiftTypeSeries.value))

async function fetchShiftTypeComparison() {
  shiftTypeLoading.value = true
  shiftTypeError.value = null
  try {
    const response = await apiService.getShiftTypeComparison(withInsightFilters({ days: 30 }))
    shiftTypeDays.value = response.data?.days ?? []
  } catch (err) {
    shiftTypeError.value = translateApiError(err, 'שגיאה בטעינת השוואת המשמרות')
  } finally {
    shiftTypeLoading.value = false
  }
}

onMounted(fetchShiftTypeComparison)

// Counts unique IPs (device.ip) per transition category from a
// /network-summary response's per-device change log. Shared by the current-
// weekend snapshot and the multi-weekend trend below (and mirrors the same
// logic the shift cards use, just factored out since the trend needs to
// call it once per fetched weekend rather than reactively over one ref).
function summarizeIncidentChanges(summary, onlyCritical = false) {
  const downIPs = new Set()
  const flickeringIPs = new Set()
  const upIPs = new Set()
  for (const dash of summary?.dashboards || []) {
    for (const panel of dash.panels || []) {
      for (const device of panel.devices || []) {
        if (onlyCritical && !device.is_critical) continue
        for (const change of device.changes || []) {
          if (change.previous_status === 'UP' && change.new_status === 'DOWN') {
            downIPs.add(device.ip)
          } else if (change.previous_status === 'UP' && change.new_status === 'FLICKERING') {
            flickeringIPs.add(device.ip)
          } else if (change.new_status === 'UP' && change.previous_status !== 'UP' && change.previous_status !== '') {
            upIPs.add(device.ip)
          }
        }
      }
    }
  }
  return { down: downIPs.size, flickering: flickeringIPs.size, recovered: upIPs.size }
}

// ── Current weekend snapshot ──────────────────────────────────────────────────
// Mirrors the shift donut above exactly: same /network-summary endpoint and
// same client-side unique-IP change-log bucketing, just with
// activeWeekendWindow() instead of currentShiftWindow(). activeWeekendWindow
// shows the in-progress weekend (Thu 12:30 → Sun 12:30) live, falling back to
// the last completed one only outside that window — unlike
// currentWeekendWindow(), which WeekendSummary.vue relies on always being
// the last completed weekend.
const weekendLoading = ref(true)
const weekendError = ref(null)
const weekendSummary = ref(null)
const weekendWindow = activeWeekendWindow()

const weekendLabel = weekendWindow.label
const weekendChartLabels = ['השבתות', 'ריצודים']
const weekendChartColors = ['#ef4444', '#facc15']

const weekendCounts = computed(() => summarizeIncidentChanges(weekendSummary.value, criticalOnly.value))
const weekendChartValues = computed(() => [weekendCounts.value.down, weekendCounts.value.flickering])
const weekendTotal = computed(() => weekendChartValues.value.reduce((a, b) => a + b, 0))
const weekendRecoveredCount = computed(() => weekendCounts.value.recovered)

async function fetchWeekendSnapshot() {
  weekendLoading.value = true
  weekendError.value = null
  try {
    const from = Math.floor(weekendWindow.from.getTime() / 1000)
    const to = Math.floor(weekendWindow.to.getTime() / 1000)
    const response = await apiService.getNetworkSummary(from, to, excludeMuted.value)
    weekendSummary.value = response.data ?? null
  } catch (err) {
    weekendError.value = translateApiError(err, 'שגיאה בטעינת נתוני סוף השבוע')
  } finally {
    weekendLoading.value = false
  }
}

onMounted(fetchWeekendSnapshot)

// ── Trend across the last several weekends ───────────────────────────────────
// Reuses listSummaryPeriods() — the same weekend-window list the summary
// history page already generates — filtered to weekend-type entries, then
// fetches /network-summary once per weekend (a handful of calls, not one per
// day) and reduces each to unique-IP counts via summarizeIncidentChanges.
const weekendTrendLoading = ref(true)
const weekendTrendError = ref(null)
const weekendTrendPoints = ref([])

const weekendTrendCount = computed(() => weekendTrendPoints.value.length)
const weekendTrendLabels = computed(() => weekendTrendPoints.value.map(p => p.label))
const weekendTrendSeries = computed(() => [
  { label: 'השבתות', values: weekendTrendPoints.value.map(p => p.down), color: '#ef4444' },
  { label: 'ריצודים', values: weekendTrendPoints.value.map(p => p.flickering), color: '#facc15' },
  { label: 'התאוששויות', values: weekendTrendPoints.value.map(p => p.recovered), color: '#10b981' },
])
const weekendTrendTotal = computed(() =>
  weekendTrendPoints.value.reduce((sum, p) => sum + p.down + p.flickering + p.recovered, 0)
)
const weekendTrendAverages = computed(() => averagesForSeries(weekendTrendSeries.value))

async function fetchWeekendTrend() {
  weekendTrendLoading.value = true
  weekendTrendError.value = null
  try {
    const periods = listSummaryPeriods(new Date(), 50)
      .filter(p => p.type === 'weekend')
      .slice(0, 6)
      .reverse() // oldest first, left-to-right chronological
    const pad = n => String(n).padStart(2, '0')
    const points = await Promise.all(periods.map(async p => {
      const from = Math.floor(p.from.getTime() / 1000)
      const to = Math.floor(p.to.getTime() / 1000)
      const response = await apiService.getNetworkSummary(from, to, excludeMuted.value)
      return {
        label: `${pad(p.from.getDate())}/${pad(p.from.getMonth() + 1)}`,
        ...summarizeIncidentChanges(response.data, criticalOnly.value),
      }
    }))
    weekendTrendPoints.value = points
  } catch (err) {
    weekendTrendError.value = translateApiError(err, 'שגיאה בטעינת מגמת סופי השבוע')
  } finally {
    weekendTrendLoading.value = false
  }
}

onMounted(fetchWeekendTrend)

// Toggling "התעלם ממושתקים" refetches every insights card so they all
// reflect the new filter consistently.
watch([excludeMuted, criticalOnly], () => {
  fetchRecoveryTrend()
  fetchOutageHeatmap()
  fetchDurationDistribution()
  fetchSlowestRecovery()
  fetchIncidentsByDashboard()
  fetchStabilityByCriticality()
  fetchDailyStatusCounts()
  fetchShiftSnapshot()
  fetchShiftTypeComparison()
  fetchWeekendSnapshot()
  fetchWeekendTrend()
})

const primaryItems = [
  {
    title: 'סיכום משמרת',
    description: 'יום או לילה לפי חלון המשמרת האחרון',
    path: '/network-summary',
  },
  {
    title: 'סיכום סוף שבוע',
    description: 'חמישי 12:30 עד ראשון 12:30',
    path: '/weekend-summary',
  },
]

const historyItem = {
  title: 'היסטוריית סיכומים',
  description: 'משמרות וסופי שבוע מ-30 הימים האחרונים',
  path: '/summary-history',
}
</script>

<style scoped>
.insights-section {
  margin-bottom: 1.75rem;
}

.insights-section-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: 0.5rem;
  margin-bottom: 0.75rem;
}

.insights-heading {
  font-size: 1rem;
  font-weight: 600;
  color: #e2e8f0;
  margin: 0;
}

.insights-collapse-toggle {
  display: inline-flex;
  align-items: center;
  gap: 0.5rem;
  background: none;
  border: none;
  padding: 0;
  cursor: pointer;
  color: inherit;
}

.insights-toggles {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 1rem;
}

.insights-mute-toggle {
  display: inline-flex;
  align-items: center;
  gap: 0.4rem;
  font-size: 0.85rem;
  color: #cbd5e1;
  cursor: pointer;
}

.insights-mute-toggle input {
  cursor: pointer;
}

.insights-collapsible {
  display: grid;
  grid-template-rows: 0fr;
  transition: grid-template-rows 0.4s cubic-bezier(0.4, 0, 0.2, 1);
}

.insights-collapsible.is-expanded {
  grid-template-rows: 1fr;
}

.insights-collapsible-inner {
  overflow: hidden;
  min-height: 0;
  opacity: 0;
  transform: translateY(-8px);
  transition: opacity 0.31s ease, transform 0.31s ease;
}

.insights-collapsible.is-expanded .insights-collapsible-inner {
  opacity: 1;
  transform: translateY(0);
  transition: opacity 0.35s ease 0.11s, transform 0.35s ease 0.11s;
}

.insights-grid {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 1.25rem;
  padding-top: 0.1rem;
}

.insight-card {
  display: flex;
  flex-direction: column;
  min-height: 310px;
  padding: 1.35rem;
}

.insight-card-header {
  display: flex;
  flex-direction: column;
  gap: 0.2rem;
  margin-bottom: 0.85rem;
  text-align: center;
}

.insight-card-title {
  font-size: 1.15rem;
  font-weight: 600;
  color: #e2e8f0;
}

.insight-card-desc {
  font-size: 0.85rem;
  color: #94a3b8;
}

.insight-card-state {
  flex: 1;
  display: flex;
  align-items: center;
  justify-content: center;
  text-align: center;
  color: #94a3b8;
  font-size: 1rem;
}

.insight-card-state-error {
  color: #ef4444;
}

.insight-card-avg {
  display: flex;
  flex-wrap: wrap;
  justify-content: center;
  gap: 0.35rem 0.9rem;
  margin-bottom: 0.5rem;
  font-size: 0.85rem;
  font-weight: 600;
  color: #cbd5e1;
}

.insight-card-avg-item {
  display: inline-flex;
  align-items: center;
  gap: 0.3rem;
}

.insight-card-avg-dot {
  width: 0.5rem;
  height: 0.5rem;
  border-radius: 9999px;
  flex-shrink: 0;
}

.insight-card-active {
  justify-content: flex-start;
}

.shift-summary-row {
  display: flex;
  gap: 1rem;
  margin-top: 0.75rem;
  padding-top: 0.75rem;
  border-top: 1px solid rgba(148, 163, 184, 0.15);
  width: 100%;
}

.shift-summary-item {
  flex: 1;
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 0.15rem;
}

.shift-summary-value {
  font-size: 1.7rem;
  font-weight: 700;
  line-height: 1;
}

.shift-summary-label {
  font-size: 0.8rem;
  color: #94a3b8;
  text-align: center;
}

@media (max-width: 1024px) {
  .insights-grid {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
}

@media (max-width: 640px) {
  .insights-grid {
    grid-template-columns: 1fr;
  }
}

.summary-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 1rem;
}

.summary-card {
  display: flex;
  min-height: 176px;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 1rem;
  padding: 1.25rem;
  text-align: center;
  transition: border-color 0.15s ease, transform 0.15s ease, background 0.15s ease;
}

.summary-card:hover {
  border-color: rgba(96, 165, 250, 0.8);
  background: rgba(30, 41, 59, 0.92);
  transform: translateY(-1px);
}

.summary-card-history {
  grid-column: 1 / -1;
  min-height: 156px;
}

.summary-card-title {
  font-size: 1.25rem;
  font-family: inherit;
  font-weight: 600;
  color: #e2e8f0;
}

.summary-card-desc {
  font-size: 0.875rem;
  line-height: 1.6;
  color: #94a3b8;
}

@media (max-width: 640px) {
  .summary-grid {
    grid-template-columns: 1fr;
  }

  .summary-card,
  .summary-card-history {
    min-height: 140px;
  }
}
</style>

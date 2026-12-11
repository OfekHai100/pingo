<template>
  <div class="w-full px-4 py-6" dir="rtl">
    <div class="flex flex-col md:flex-row md:items-center md:justify-between gap-3 mb-6">
      <div>
        <h1 class="text-2xl font-bold text-dark-text">היסטוריית סיכומים</h1>
        <p class="text-sm text-dark-muted mt-1">מוצגים סיכומים מ-30 הימים האחרונים, וכן סיכומים שנשמרו</p>
      </div>
      <button class="btn-secondary self-start md:self-auto" @click="$router.back()">חזרה</button>
    </div>

    <div class="card px-4 py-3 mb-4 flex flex-wrap items-center gap-2">
      <button
        v-for="option in filterOptions"
        :key="option.value"
        type="button"
        class="filter-btn"
        :class="{ active: filter === option.value }"
        @click="filter = option.value"
      >
        {{ option.label }}
      </button>
    </div>

    <div v-if="!filteredPeriods.length" class="card p-6 text-center text-dark-muted">
      לא נמצאו סיכומים להצגה
    </div>

    <div v-else class="card p-0 overflow-hidden">
      <div
        v-for="period in filteredPeriods"
        :key="`${period.type}-${period.query.from}-${period.query.to}`"
        class="history-item"
      >
        <div
          class="history-row"
          role="button"
          tabindex="0"
          @click="openPeriod(period)"
          @keydown.enter="openPeriod(period)"
        >
          <button
            type="button"
            class="save-toggle"
            :class="{ saved: isSaved(period) }"
            :disabled="savingKey === savedKey(period)"
            :title="isSaved(period) ? 'הסר משמורים' : 'שמור סיכום זה לצמיתות'"
            @click.stop="toggleSaved(period)"
          >{{ isSaved(period) ? '★' : '☆' }}</button>
          <span class="type-chip" :class="period.type === 'weekend' ? 'weekend' : 'shift'">
            {{ typeLabel(period.type) }}
          </span>
          <span class="history-label">
            <template v-for="(part, idx) in labelParts(period.label)" :key="idx">
              <strong v-if="part.bold" class="week-label">{{ part.text }}</strong>
              <span v-else>{{ part.text }}</span>
            </template>
          </span>
          <span class="history-range" dir="ltr">{{ dateRange(period) }}</span>
        </div>
        <div
          v-if="noteFor(period)"
          class="history-note"
        >{{ noteFor(period) }}</div>
      </div>
    </div>
  </div>
</template>

<script setup>
import { computed, ref, onMounted } from 'vue'
import { useRouter } from 'vue-router'
import { listSummaryPeriods, periodFromSaved, splitWeekLabel } from '../utils/summaryPeriods'
import apiService from '../services/api'

const router = useRouter()
const filter = ref('all')
const generatedPeriods = ref(listSummaryPeriods(new Date(), 30))
const savedPeriods = ref([])
const savedSet = ref(new Set())
const savingKey = ref('')

function savedKey(period) {
  return `${period.type}:${period.query.from}:${period.query.to}`
}

function isSaved(period) {
  return savedSet.value.has(savedKey(period))
}

// Union of the generated (last-30-days) periods and any saved periods that
// have fallen outside that window, deduplicated by period identity.
const periods = computed(() => {
  const map = new Map()
  for (const period of generatedPeriods.value) map.set(savedKey(period), period)
  for (const period of savedPeriods.value) {
    const key = savedKey(period)
    if (!map.has(key)) map.set(key, period)
  }
  return [...map.values()].sort((a, b) => b.to.getTime() - a.to.getTime())
})

async function toggleSaved(period) {
  const key = savedKey(period)
  if (savingKey.value) return
  savingKey.value = key
  try {
    if (savedSet.value.has(key)) {
      await apiService.unsaveSummary(period.query.from, period.query.to, period.type)
      const next = new Set(savedSet.value)
      next.delete(key)
      savedSet.value = next
      savedPeriods.value = savedPeriods.value.filter(p => savedKey(p) !== key)
    } else {
      await apiService.saveSummary(period.query.from, period.query.to, period.type)
      const next = new Set(savedSet.value)
      next.add(key)
      savedSet.value = next
      if (!generatedPeriods.value.some(p => savedKey(p) === key)) {
        savedPeriods.value = [...savedPeriods.value, period]
      }
    }
  } catch {
    // saving is best-effort — user can retry
  } finally {
    savingKey.value = ''
  }
}

// noteMap: "fromUnix:toUnix" → content string
const noteMap = ref({})

function noteFor(period) {
  return noteMap.value[`${period.query.from}:${period.query.to}`] || ''
}

onMounted(async () => {
  try {
    const res = await apiService.listSavedSummaries()
    const entries = res.data || []
    savedSet.value = new Set(entries.map(e => `${e.type}:${e.period_from}:${e.period_to}`))
    savedPeriods.value = entries.map(periodFromSaved)
  } catch {
    // saved summaries are best-effort — silently ignore
  }

  if (!generatedPeriods.value.length) return
  const sorted = [...generatedPeriods.value].sort((a, b) => a.from - b.from)
  const rangeFrom = Math.floor(sorted[0].from.getTime() / 1000)
  const rangeTo   = Math.floor(sorted[sorted.length - 1].to.getTime() / 1000)
  try {
    const res = await apiService.listSummaryNotes(rangeFrom, rangeTo)
    const map = {}
    for (const entry of (res.data || [])) {
      map[`${entry.period_from}:${entry.period_to}`] = entry.content
    }
    noteMap.value = map
  } catch {
    // notes are best-effort — silently ignore
  }
})

const filterOptions = [
  { value: 'all', label: 'הכל' },
  { value: 'shift', label: 'משמרות' },
  { value: 'weekend', label: 'סופי שבוע' },
  { value: 'saved', label: 'שמורים' },
]

const filteredPeriods = computed(() => {
  if (filter.value === 'all') return periods.value
  if (filter.value === 'saved') return periods.value.filter(period => isSaved(period))
  return periods.value.filter(period => period.type === filter.value)
})

function typeLabel(type) {
  return type === 'weekend' ? 'סוף שבוע' : 'משמרת'
}

function formatDateTime(date) {
  return new Intl.DateTimeFormat('he-IL', {
    day: '2-digit',
    month: '2-digit',
    year: '2-digit',
    hour: '2-digit',
    minute: '2-digit',
    hour12: false,
  }).format(date)
}

function dateRange(period) {
  return `${formatDateTime(period.from)} ← ${formatDateTime(period.to)}`
}

function labelParts(label) {
  return splitWeekLabel(label)
}

function openPeriod(period) {
  router.push({ path: period.route, query: period.query })
}
</script>

<style scoped>
.filter-btn {
  border: 1px solid rgba(71, 85, 105, 0.7);
  border-radius: 0.5rem;
  color: #94a3b8;
  font-size: 0.875rem;
  font-family: inherit;
  font-weight: 500;
  padding: 0.35rem 0.75rem;
  transition: border-color 0.15s ease, color 0.15s ease, background 0.15s ease;
}

.filter-btn:hover,
.filter-btn.active {
  background: rgba(59, 130, 246, 0.16);
  border-color: rgba(96, 165, 250, 0.75);
  color: #e2e8f0;
}

.history-item {
  border-bottom: 1px solid rgba(51, 65, 85, 0.7);
}

.history-item:last-child {
  border-bottom: 0;
}

.history-row {
  display: grid;
  grid-template-columns: auto auto minmax(0, 1fr) auto;
  align-items: center;
  gap: 0.85rem;
  width: 100%;
  padding: 0.9rem 1rem;
  text-align: right;
  cursor: pointer;
  transition: background 0.15s ease;
}

.history-row:hover {
  background: rgba(30, 41, 59, 0.72);
}

.save-toggle {
  font-size: 1.15rem;
  line-height: 1;
  color: #64748b;
  padding: 0.15rem;
  transition: color 0.15s ease, transform 0.11s ease;
}

.save-toggle:hover {
  color: #fbbf24;
}

.save-toggle:disabled {
  opacity: 0.5;
  cursor: default;
}

.save-toggle.saved {
  color: #fbbf24;
}

.history-note {
  padding: 0 1rem 0.65rem 1rem;
  font-size: 0.8rem;
  color: #94a3b8;
  white-space: pre-wrap;
  direction: rtl;
  text-align: right;
  line-height: 1.5;
}

.type-chip {
  border-radius: 9999px;
  font-family: inherit;
  font-size: 0.8125rem;
  font-weight: 500;
  padding: 0.2rem 0.55rem;
  white-space: nowrap;
}

.type-chip.shift {
  background: rgba(59, 130, 246, 0.18);
  color: #93c5fd;
}

.type-chip.weekend {
  background: rgba(16, 185, 129, 0.15);
  color: #6ee7b7;
}

.history-label {
  color: #e2e8f0;
  font-size: 0.95rem;
  font-family: inherit;
  font-weight: 500;
  min-width: 0;
}

.week-label {
  font-weight: 700;
}

.history-range {
  color: #94a3b8;
  font-size: 0.8rem;
  white-space: nowrap;
}

@media (max-width: 640px) {
  .history-row {
    grid-template-columns: auto auto minmax(0, 1fr);
  }

  .history-range {
    grid-column: 3;
    justify-self: start;
    white-space: normal;
  }
}
</style>

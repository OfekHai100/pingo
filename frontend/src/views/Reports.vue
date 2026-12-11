<template>
  <div class="w-full px-4 py-6">
    <h1 class="text-3xl font-bold mb-4 text-dark-text">{{ $t('reports.title') }}</h1>

      <!-- Tabs -->
      <div class="flex gap-2 mb-5 border-b border-dark-border">
        <button
          v-for="tab in TABS"
          :key="tab.key"
          class="px-4 py-2 text-base font-medium border-b-2 transition-colors"
          :class="activeTab === tab.key
            ? 'border-blue-500 text-blue-400'
            : 'border-transparent text-dark-muted hover:text-dark-text'"
          @click="activeTab = tab.key"
        >
          {{ tab.label }}
        </button>
      </div>

      <!-- Build tab -->
      <div v-if="activeTab === 'build'" class="w-full space-y-3">
        <ReportBuilder
          :submitting="submitting"
          @submit="submitJob"
        />
        <div v-if="submitError" class="bg-red-900/30 border border-red-700 text-red-300 text-base p-3 rounded">
          {{ submitError }}
        </div>
        <div v-if="submitSuccess" class="bg-green-900/30 border border-green-700 text-green-300 text-base p-3 rounded">
          הדוח נוסף לתור לעיבוד
        </div>
      </div>

      <!-- Library tab: detail replaces list when a job is selected -->
      <div v-if="activeTab === 'library'">
        <ReportDetail
          v-if="selectedJob"
          :key="selectedJob.id"
          :job="selectedJob"
          @close="selectedJob = null"
        />
        <!-- keep mounted so pollers keep running; hide while detail is open -->
        <ReportLibrary
          v-show="!selectedJob"
          :new-job="latestNewJob"
          @select="onSelectJob"
          @new-job="onNewJob"
          @job-updated="onJobUpdated"
          @job-deleted="onJobDeleted"
        />
      </div>

      <!-- Schedules tab -->
      <div v-if="activeTab === 'schedules'">
        <ReportSchedules />
      </div>
  </div>
</template>

<script setup>
import { ref, onUnmounted } from 'vue'
import reportService from '../services/reports'
import { createRequestAbortManager, isAbortError } from '../utils/requestAbort'
import { translateApiError } from '../utils/apiErrors'
import ReportBuilder   from '../components/reports/ReportBuilder.vue'
import ReportLibrary   from '../components/reports/ReportLibrary.vue'
import ReportDetail    from '../components/reports/ReportDetail.vue'
import ReportSchedules from '../components/reports/ReportSchedules.vue'

const requests  = createRequestAbortManager()

const TABS = [
  { key: 'build',     label: 'הפק דוח' },
  { key: 'library',   label: 'ספריית דוחות' },
  { key: 'schedules', label: 'תזמונים' },
]

const activeTab = ref('build')

// ── Submit ────────────────────────────────────────────────────────────────────

const submitting    = ref(false)
const submitError   = ref(null)
const submitSuccess = ref(false)
const latestNewJob  = ref(null)

async function submitJob(input) {
  const controller = requests.begin('submit')
  submitting.value    = true
  submitError.value   = null
  submitSuccess.value = false
  try {
    const res = await reportService.create(input, { signal: controller.signal })
    if (!requests.isCurrent('submit', controller)) return
    const job = res.data
    latestNewJob.value  = job
    submitSuccess.value = true
    // Switch to library tab so the user sees the new job immediately
    activeTab.value = 'library'
  } catch (err) {
    if (isAbortError(err) || !requests.isCurrent('submit', controller)) return
    const code = err?.response?.data?.error_code
    const msg  = err?.response?.data?.message
    if (code === 'scope_forbidden') {
      submitError.value = 'היקף מוגבל – חלק מהכתובות אינן נגישות'
    } else if (code === 'invalid_period') {
      submitError.value = msg || 'תקופה לא תקינה'
    } else {
      submitError.value = translateApiError(err, 'שגיאה בשליחת הדוח')
    }
  } finally {
    if (requests.isCurrent('submit', controller)) submitting.value = false
    requests.clear('submit', controller)
  }
}

// ── Library interaction ───────────────────────────────────────────────────────

const selectedJob = ref(null)

function onSelectJob(job) {
  selectedJob.value = job
}

function onNewJob(job) {
  latestNewJob.value = job
}

function onJobUpdated(job) {
  if (selectedJob.value?.id === job.id) {
    selectedJob.value = job
  }
}

function onJobDeleted(jobId) {
  if (selectedJob.value?.id === jobId) {
    selectedJob.value = null
  }
}

// ── Cleanup ───────────────────────────────────────────────────────────────────

onUnmounted(() => {
  requests.abortAll()
})
</script>

<template>
  <div class="app-container">
    <AlertManager ref="alertManager" />
    <StatusChangeNotifications v-if="authStore.isAuthenticated" />
    <CorrelatedOutageNotifications v-if="authStore.isAuthenticated" />
    <HostNetworkStatusBanner v-if="authStore.isAuthenticated" />
    <input
      ref="importInput"
      type="file"
      accept=".json,application/json"
      class="hidden"
      @change="handleImportFileChange"
    >
    <div v-if="authStore.isAuthenticated" :class="['nav-shell', { 'nav-shell--panel': isAutoHideNavPage, 'nav-shell--open': isAutoHideNavPage && chromeOpen }]">
    <header :class="['app-header bg-dark-card border-b border-dark-border px-4 py-0.5', { 'app-header--autohide': isAutoHideNavPage }]">
      <div class="app-header-inner w-full flex items-center justify-between gap-3">
        <div class="flex items-center gap-1 min-w-0">
          <button class="app-brand" @click="go('/dashboard')" title="Pingo">
            <img src="/pingo-wordmark.png" alt="Pingo" class="app-brand-name" />
          </button>
          <span class="nav-divider" aria-hidden="true"></span>
          <nav class="flex items-center gap-1 min-w-0">
            <template v-for="item in visibleNavItems" :key="item.name">
              <span v-if="item.groupStart" class="nav-divider" aria-hidden="true"></span>
              <button
                class="nav-item"
                :class="{ 'nav-item--active': isActive(item) }"
                :title="item.label"
                @click="go(item.path)"
              >
                <span class="relative inline-flex">
                  <svg class="nav-item-icon" viewBox="0 0 20 20" fill="currentColor" aria-hidden="true">
                    <path fill-rule="evenodd" clip-rule="evenodd" :d="item.icon" />
                  </svg>
                  <span
                    v-if="item.name === 'Admin' && adminStore.totalPendingCount > 0"
                    class="admin-pending-badge"
                  >{{ adminStore.totalPendingCount > 9 ? '9+' : adminStore.totalPendingCount }}</span>
                </span>
                <span class="nav-item-label">{{ item.label }}</span>
              </button>
            </template>
          </nav>
        </div>
        <div class="flex items-center gap-2 shrink-0">
          <div class="relative" ref="accountMenuRef">
            <button class="account-trigger" @click="toggleAccountMenu">
              <svg class="account-trigger-icon" viewBox="0 0 20 20" fill="currentColor" aria-hidden="true">
                <path fill-rule="evenodd" clip-rule="evenodd" d="M10 9a3 3 0 100-6 3 3 0 000 6zm-7 9a7 7 0 1114 0H3z"/>
              </svg>
              <span class="account-trigger-name">{{ authStore.username }}</span>
              <svg class="account-chevron" viewBox="0 0 20 20" fill="currentColor" aria-hidden="true">
                <path fill-rule="evenodd" clip-rule="evenodd" d="M5.293 7.293a1 1 0 011.414 0L10 10.586l3.293-3.293a1 1 0 111.414 1.414l-4 4a1 1 0 01-1.414 0l-4-4a1 1 0 010-1.414z"/>
              </svg>
            </button>
            <div v-if="accountMenuOpen" class="account-menu">
              <button
                v-if="authStore.isAdmin"
                class="account-menu-item"
                @click="openChangePasswordDialog"
              >
                שנה סיסמה
              </button>
              <button
                v-else
                class="account-menu-item"
                @click="openRequestResetDialog"
              >
                בקש איפוס סיסמה
              </button>
              <div class="account-menu-separator"></div>
              <button class="account-menu-item account-menu-item-danger" @click="handleLogout">
                {{ $t('nav.logout') }}
              </button>
            </div>
          </div>
        </div>

        <!-- Change password dialog (admins) -->
        <AppDialog
          :show="showChangePasswordDialog"
          title="שינוי סיסמה"
          @close="closeChangePasswordDialog"
        >
          <form class="space-y-3" @submit.prevent="submitChangePassword">
            <div class="space-y-1">
              <label class="block text-sm text-dark-muted">סיסמה נוכחית</label>
              <input
                v-model="cpForm.current"
                class="form-input w-full text-right"
                type="password"
                autocomplete="current-password"
                required
              >
            </div>
            <div class="space-y-1">
              <label class="block text-sm text-dark-muted">סיסמה חדשה</label>
              <input
                v-model="cpForm.newPwd"
                class="form-input w-full text-right"
                type="password"
                autocomplete="new-password"
                minlength="8"
                required
              >
            </div>
            <div class="space-y-1">
              <label class="block text-sm text-dark-muted">אימות סיסמה חדשה</label>
              <input
                v-model="cpForm.confirm"
                class="form-input w-full text-right"
                type="password"
                autocomplete="new-password"
                required
              >
            </div>
            <div v-if="cpError" class="rounded border border-red-700 bg-red-900/30 px-3 py-2 text-sm text-red-200">
              {{ cpError }}
            </div>
            <div v-if="cpSuccess" class="rounded border border-green-700 bg-green-900/30 px-3 py-2 text-sm text-green-200">
              הסיסמה עודכנה בהצלחה
            </div>
          </form>
          <template #actions>
            <button class="btn-secondary" :disabled="cpWorking" @click="closeChangePasswordDialog">ביטול</button>
            <button
              class="btn-primary"
              :disabled="cpWorking || !cpForm.current || !cpForm.newPwd || !cpForm.confirm"
              @click="submitChangePassword"
            >
              {{ cpWorking ? 'שומר...' : 'שמור' }}
            </button>
          </template>
        </AppDialog>

        <!-- Request password reset dialog (regular users) -->
        <AppDialog
          :show="showRequestResetDialog"
          title="בקשת איפוס סיסמה"
          @close="closeRequestResetDialog"
        >
          <div v-if="!requestResetSent" class="text-sm text-dark-muted leading-6">
            לאחר שליחת הבקשה, אדמין יוכל לאפס את סיסמתך ולהודיע לך.
          </div>
          <div v-else class="rounded border border-green-700 bg-green-900/30 px-3 py-2 text-sm text-green-200">
            הבקשה נשלחה לאדמין בהצלחה
          </div>
          <div v-if="requestResetError" class="mt-2 rounded border border-red-700 bg-red-900/30 px-3 py-2 text-sm text-red-200">
            {{ requestResetError }}
          </div>
          <template #actions>
            <button class="btn-secondary" @click="closeRequestResetDialog">
              {{ requestResetSent ? 'סגור' : 'ביטול' }}
            </button>
            <button
              v-if="!requestResetSent"
              class="btn-primary"
              :disabled="requestResetWorking"
              @click="submitRequestReset"
            >
              {{ requestResetWorking ? 'שולח...' : 'שלח בקשה' }}
            </button>
          </template>
        </AppDialog>
      </div>
    </header>
    </div>
    <main class="app-main">
      <router-view />
    </main>

    <div
      v-if="importPreviewState && importPreviewSummary"
      class="import-preview-overlay"
      @click.self="closeImportPreview"
    >
      <div
        class="import-preview-dialog"
        dir="rtl"
        role="dialog"
        aria-modal="true"
        aria-labelledby="import-preview-title"
      >
        <h2 id="import-preview-title" class="import-preview-title">אישור ייבוא מהפינגווין</h2>
        <div class="import-preview-subtitle">{{ importPreviewState.fileName }}</div>

        <div class="import-preview-grid">
          <section class="import-preview-card">
            <div class="import-preview-card-title">מה נמצא בקובץ</div>
            <div class="import-preview-metric"><span>לוחות</span><strong>{{ importPreviewSummary.totalDashboards }}</strong></div>
            <div class="import-preview-metric"><span>פאנלים</span><strong>{{ importPreviewSummary.totalPanels }}</strong></div>
            <div class="import-preview-metric"><span>מכשירים</span><strong>{{ importPreviewSummary.totalDevices }}</strong></div>
          </section>

          <section class="import-preview-card">
            <div class="import-preview-card-title">מה יקרה בייבוא</div>
            <div class="import-preview-metric"><span>לוחות חדשים</span><strong>{{ importPreviewSummary.createdDashboards }}</strong></div>
            <div class="import-preview-metric"><span>פאנלים חדשים</span><strong>{{ importPreviewSummary.createdPanels }}</strong></div>
            <div class="import-preview-metric"><span>מכשירים חדשים</span><strong>{{ importPreviewSummary.createdDevices }}</strong></div>
            <div class="import-preview-metric">
              <span>{{ importDuplicateMode === 'overwrite' ? 'מכשירים שיעודכנו' : 'מכשירים שידולגו' }}</span>
              <strong>{{ importDuplicateMode === 'overwrite' ? importPreviewSummary.updatedDevices : importPreviewSummary.skippedDevices }}</strong>
            </div>
          </section>
        </div>

        <section class="import-preview-card import-preview-duplicates">
          <div class="import-preview-card-title">טיפול בכפילויות</div>
          <label class="import-preview-option">
            <input v-model="importDuplicateMode" type="radio" value="merge">
            <span>
              <span class="import-preview-option-title">מיזוג</span>
              <span class="import-preview-option-description">שומר מכשירים קיימים כמו שהם, ומוסיף רק מה שחסר.</span>
            </span>
          </label>
          <label class="import-preview-option">
            <input v-model="importDuplicateMode" type="radio" value="overwrite">
            <span>
              <span class="import-preview-option-title">דריסה</span>
              <span class="import-preview-option-description">מעדכן מכשירים כפולים לפי הנתונים שבקובץ.</span>
            </span>
          </label>
        </section>

        <div class="import-preview-note">
          לוחות ופאנלים קיימים תמיד ימוזגו לפי השם. הבחירה כאן משפיעה על מכשירים כפולים בתוך אותו פאנל.
        </div>
        <div class="import-preview-note" v-if="importPreviewSummary.existingDashboards || importPreviewSummary.existingPanels || importPreviewSummary.duplicateDevices">
          נמצאו {{ importPreviewSummary.existingDashboards }} לוחות קיימים, {{ importPreviewSummary.existingPanels }} פאנלים קיימים,
          ו-{{ importPreviewSummary.duplicateDevices }} מכשירים כפולים.
        </div>
        <div class="import-preview-note" v-else>
          לא נמצאו כפילויות מול הנתונים הקיימים. כל הפריטים בקובץ ייווצרו כחדשים.
        </div>

        <div class="import-preview-actions">
          <button class="btn-secondary app-header-btn" :disabled="importing" @click="closeImportPreview">ביטול</button>
          <button class="btn-primary app-header-btn" :disabled="importing" @click="confirmImport">
            {{ importing ? 'מייבא...' : 'אישור וייבוא' }}
          </button>
        </div>
      </div>
    </div>
  </div>
</template>

<script setup>
import { computed, onMounted, onUnmounted, provide, reactive, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { useAuthStore } from './store/auth'
import { useDashboardStore } from './store/dashboard'
import { useAdminStore } from './store/admin'
import apiService from './services/api'
import { isAbortError } from './utils/requestAbort'
import AlertManager from './components/AlertManager.vue'
import StatusChangeNotifications from './components/StatusChangeNotifications.vue'
import CorrelatedOutageNotifications from './components/CorrelatedOutageNotifications.vue'
import HostNetworkStatusBanner from './components/HostNetworkStatusBanner.vue'
import AppDialog from './components/AppDialog.vue'
import { DEVICE_TYPE_VALUES } from './constants/deviceTypes'

const router = useRouter()
const route = useRoute()
const authStore = useAuthStore()
const adminStore = useAdminStore()
const isAutoHideNavPage = computed(() => route.name === 'Panel' || route.name === 'TopologyEditor')
const dashboardStore = useDashboardStore()

async function fetchAdminPendingCounts() {
  if (!authStore.isAdmin) return
  try {
    const [regRes, resetRes] = await Promise.all([
      apiService.getPendingRegistrations(),
      apiService.getPasswordResetRequests(),
    ])
    adminStore.setInitialCounts(
      Array.isArray(regRes.data)   ? regRes.data.length   : 0,
      Array.isArray(resetRes.data) ? resetRes.data.length : 0,
    )
  } catch {
    // best-effort — badge just stays at 0
  }
}

watch(() => authStore.isAdmin, (isAdmin) => {
  if (isAdmin) fetchAdminPendingCounts()
}, { immediate: true })
const alertManager = ref(null)

// ── Primary navigation ────────────────────────────────────────────────────────
// Single source of truth for the top-bar nav. `match` lists the route names that
// should light up the item (so drill-down pages keep their section highlighted);
// `groupStart` renders a subtle divider before the item; `adminOnly` hides it
// from non-admins (the matching routes are already guarded admin-only).
const navItems = [
  { name: 'SummaryHub', path: '/summary', label: 'סיכום רשת',
    match: ['SummaryHub', 'NetworkSummary', 'WeekendSummary', 'SummaryHistory'],
    icon: 'M2 11a1 1 0 011-1h2a1 1 0 011 1v5a1 1 0 01-1 1H3a1 1 0 01-1-1v-5zM8 7a1 1 0 011-1h2a1 1 0 011 1v9a1 1 0 01-1 1H9a1 1 0 01-1-1V7zM14 4a1 1 0 011-1h2a1 1 0 011 1v12a1 1 0 01-1 1h-2a1 1 0 01-1-1V4z' },
  { name: 'NetworkHealth', path: '/network-health', label: 'בריאות הרשת',
    icon: 'M3.172 5.172a4 4 0 015.656 0L10 6.343l1.172-1.171a4 4 0 115.656 5.656L10 17.657l-6.828-6.829a4 4 0 010-5.656z' },
  { name: 'Topologies', path: '/topologies', label: 'טופולוגיות',
    match: ['Topologies', 'TopologyEditor'],
    icon: 'M7.8 4.8H12.2V9.2H7.8Z M1.2 5.2H4.8V8.8H1.2Z M15.2 5.2H18.8V8.8H15.2Z M8.2 14.2H11.8V17.8H8.2Z M4.8 6.4H7.8V7.6H4.8Z M12.2 6.4H15.2V7.6H12.2Z M9.4 9.2H10.6V13.2H9.4Z' },
  { name: 'StatusHistory', path: '/status-history', label: 'שינויי סטטוס', groupStart: true,
    icon: 'M11.3 1.046A1 1 0 0112 2v5h4a1 1 0 01.82 1.573l-7 10A1 1 0 018 18v-5H4a1 1 0 01-.82-1.573l7-10a1 1 0 011.12-.38z' },
  { name: 'History', path: '/history', label: 'שינויי תצורה',
    icon: 'M13.586 3.586a2 2 0 112.828 2.828l-.793.793-2.828-2.828.793-.793zM11.379 5.793L3 14.172V17h2.828l8.38-8.379-2.83-2.828z' },
  { name: 'SharedDashboards', path: '/shared', label: 'שיתוף לוחות', groupStart: true,
    icon: 'M15 8a3 3 0 10-2.977-2.63l-4.94 2.47a3 3 0 100 4.319l4.94 2.47a3 3 0 10.895-1.789l-4.94-2.47a3.027 3.027 0 000-.74l4.94-2.47C13.456 7.68 14.19 8 15 8z' },
  { name: 'Reports', path: '/reports', label: 'דוחות',
    icon: 'M4 4a2 2 0 012-2h8a2 2 0 012 2v12a2 2 0 01-2 2H6a2 2 0 01-2-2V4zm4 9a1 1 0 10-2 0v2a1 1 0 102 0v-2zm3-4a1 1 0 10-2 0v6a1 1 0 102 0V9zm3-2a1 1 0 10-2 0v8a1 1 0 102 0V7z' },
  { name: 'Admin', path: '/admin', label: 'ניהול', adminOnly: true,
    icon: 'M11.49 3.17c-.38-1.56-2.6-1.56-2.98 0a1.532 1.532 0 01-2.286.948c-1.372-.836-2.942.734-2.106 2.106.54.886.061 2.042-.947 2.287-1.561.379-1.561 2.6 0 2.978a1.532 1.532 0 01.947 2.287c-.836 1.372.734 2.942 2.106 2.106a1.532 1.532 0 012.287.947c.379 1.561 2.6 1.561 2.978 0a1.533 1.533 0 012.287-.947c1.372.836 2.942-.734 2.106-2.106a1.533 1.533 0 01.947-2.287c1.561-.379 1.561-2.6 0-2.978a1.532 1.532 0 01-.947-2.287c.836-1.372-.734-2.942-2.106-2.106a1.532 1.532 0 01-2.287-.947zM10 13a3 3 0 100-6 3 3 0 000 6z' },
  { name: 'Tutorial', path: '/tutorial', label: 'הדרכה', groupStart: true,
    icon: 'M10.394 2.08a1 1 0 00-.788 0l-7 3a1 1 0 000 1.84L5.25 8.051a.999.999 0 01.356-.257l4-1.714a1 1 0 11.788 1.838L7.667 9.088l1.94.831a1 1 0 00.787 0l7-3a1 1 0 000-1.838l-7-3zM3.31 9.397L5 10.12v4.102a8.969 8.969 0 00-1.05-.174 1 1 0 01-.89-.89 11.115 11.115 0 01.25-3.762zM9.3 16.573A9.026 9.026 0 007 14.935v-3.957l1.818.78a3 3 0 002.364 0l5.508-2.361a11.026 11.026 0 01.25 3.762 1 1 0 01-.89.89 8.968 8.968 0 00-5.35 2.524 1 1 0 01-1.4 0z' },
]

const visibleNavItems = computed(() =>
  navItems.filter(item => !item.adminOnly || authStore.isAdmin)
)

function isActive(item) {
  return (item.match || [item.name]).includes(route.name)
}

// ── Board/topology-page nav reveal ────────────────────────────────────────────
// On /panel and topology-editor pages, only the nav header is lifted off-screen —
// the page's own toolbar stays visible. The nav slides back in when the cursor
// hits the very top edge or is over the nav itself. Reserving the nav's height
// while open (so content is pushed down instead of covered) is purely a CSS
// side effect of `nav-shell` being a normal in-flow flex child above `app-main` —
// no coordination needed from the page component itself. The nav's own
// :hover/:focus-within (see CSS) hold it open for the account dropdown and
// keyboard users. Hovering the page's own toolbar does NOT summon the nav.
const chromeOpen = ref(false)

function onChromePointerMove(event) {
  if (!isAutoHideNavPage.value) {
    if (chromeOpen.value) chromeOpen.value = false
    return
  }
  const next = event.clientY <= 6 || !!event.target?.closest?.('.app-header')
  if (next !== chromeOpen.value) chromeOpen.value = next
}

// ── Account menu ──────────────────────────────────────────────────────────────
const accountMenuRef = ref(null)
const accountMenuOpen = ref(false)

function toggleAccountMenu() {
  accountMenuOpen.value = !accountMenuOpen.value
}

function closeAccountMenu(e) {
  if (accountMenuRef.value && !accountMenuRef.value.contains(e.target)) {
    accountMenuOpen.value = false
  }
}

// ── Change password (admins) ──────────────────────────────────────────────────
const showChangePasswordDialog = ref(false)
const cpWorking = ref(false)
const cpError = ref(null)
const cpSuccess = ref(false)
const cpForm = reactive({ current: '', newPwd: '', confirm: '' })

function openChangePasswordDialog() {
  accountMenuOpen.value = false
  cpForm.current = ''
  cpForm.newPwd = ''
  cpForm.confirm = ''
  cpError.value = null
  cpSuccess.value = false
  showChangePasswordDialog.value = true
}

function closeChangePasswordDialog() {
  if (cpWorking.value) return
  showChangePasswordDialog.value = false
}

async function submitChangePassword() {
  cpError.value = null
  if (cpForm.newPwd !== cpForm.confirm) {
    cpError.value = 'הסיסמאות החדשות אינן תואמות'
    return
  }
  if (cpForm.newPwd.trim().length < 8) {
    cpError.value = 'הסיסמה החדשה חייבת להכיל לפחות 8 תווים'
    return
  }
  cpWorking.value = true
  try {
    await apiService.changePassword({ current_password: cpForm.current, new_password: cpForm.newPwd })
    cpSuccess.value = true
  } catch (err) {
    cpError.value = err?.response?.data?.error || 'שגיאה בשינוי הסיסמה'
  } finally {
    cpWorking.value = false
  }
}

// ── Request password reset (regular users) ────────────────────────────────────
const showRequestResetDialog = ref(false)
const requestResetWorking = ref(false)
const requestResetSent = ref(false)
const requestResetError = ref(null)

function openRequestResetDialog() {
  accountMenuOpen.value = false
  requestResetSent.value = false
  requestResetError.value = null
  showRequestResetDialog.value = true
}

function closeRequestResetDialog() {
  showRequestResetDialog.value = false
}

async function submitRequestReset() {
  requestResetWorking.value = true
  requestResetError.value = null
  try {
    await apiService.forgotPassword({ username: authStore.username })
    requestResetSent.value = true
  } catch (err) {
    requestResetError.value = err?.response?.data?.error || 'שגיאה בשליחת הבקשה'
  } finally {
    requestResetWorking.value = false
  }
}
const importInput = ref(null)
const preparingImportPreview = ref(false)
const importing = ref(false)
const importPreviewState = ref(null)
const importDuplicateMode = ref('merge')
let importRequestController = null

const VALID_DEVICE_TYPES = DEVICE_TYPE_VALUES

const importBusy = computed(() => preparingImportPreview.value || importing.value)
const importButtonLabel = computed(() => {
  if (importing.value) return 'מייבא...'
  if (preparingImportPreview.value) return 'טוען...'
  return 'ייבוא מהפינגווין'
})

const importPreviewSummary = computed(() => {
  if (!importPreviewState.value) return null
  return buildImportPreview(
    importPreviewState.value.dashboards,
    importPreviewState.value.existingSnapshot,
    importDuplicateMode.value
  )
})

provide('showToast', (message, type = 'info', duration = 5000) => {
  if (alertManager.value) {
    alertManager.value.addToast(message, type, duration)
  }
})

provide('triggerImport', () => {
  if (!importBusy.value) triggerImport()
})

onMounted(() => {
  authStore.checkAuth()
  document.addEventListener('click', closeAccountMenu)
  document.addEventListener('mousemove', onChromePointerMove)
})

onUnmounted(() => {
  abortImportRequest()
  document.removeEventListener('click', closeAccountMenu)
  document.removeEventListener('mousemove', onChromePointerMove)
})

function go(path) {
  router.push(path)
}

function showToast(message, type = 'info', duration = 5000) {
  if (alertManager.value) {
    alertManager.value.addToast(message, type, duration)
  }
}

function handleLogout() {
  authStore.logout()
  router.push('/login')
}

function triggerImport() {
  if (importBusy.value) return
  importInput.value?.click()
}

function createAbortError() {
  const error = new Error('Request aborted')
  error.name = 'AbortError'
  return error
}

function throwIfAborted(signal) {
  if (signal?.aborted) {
    throw createAbortError()
  }
}

function abortImportRequest() {
  if (!importRequestController) return
  importRequestController.abort()
  importRequestController = null
}

function beginImportRequest() {
  abortImportRequest()
  importRequestController = new AbortController()
  return importRequestController
}

function isCurrentImportRequest(controller) {
  return importRequestController === controller && !controller.signal.aborted
}

function clearImportRequest(controller) {
  if (importRequestController === controller) {
    importRequestController = null
  }
}

function isRecord(value) {
  return value != null && typeof value === 'object' && !Array.isArray(value)
}

function normalizeEntityName(value) {
  const normalized = String(value || '')
    .trim()
    .replace(/[\u05f4\u201c\u201d]/g, '"')

  return normalized
    // Some source exports a leading Hebrew letter plus a quoted acronym suffix
    // near the end, e.g. ב 115 - 1"אל -> אל"ב 115 - 1.
    .replace(
      /^([א-ת])\s+(.+?)\s*-\s*(\d+)"([א-ת]{1,})(.*)$/u,
      (_, left, middle, trailingNumber, right, suffix) => `${right}"${left} ${middle} - ${trailingNumber}${suffix}`
    )
    // Some source exports reverse Hebrew acronym parts around the quote, e.g.
    // ב"אל -> אל"ב. Normalize those during import so names are stored correctly.
    .replace(/([א-ת])"([א-ת]{2,})/gu, (_, left, right) => `${right}"${left}`)
}

function normalizeEntityIP(value) {
  return String(value || '').trim()
}

function normalizeDeviceType(rawType) {
  const value = String(rawType || '').trim()
  if (VALID_DEVICE_TYPES.has(value)) return value

  const compact = value.toLowerCase().replace(/\s+/g, '')
  switch (compact) {
    case 'switch':
      return 'Switch'
    case 'firewall':
      return 'Firewall'
    case 'server':
      return 'Server'
    case 'enddevice':
      return 'End Device'
    case 'router':
    default:
      return 'Router'
  }
}

function normalizeMockImport(rawData) {
  if (!isRecord(rawData)) {
    throw new Error('קובץ ה-JSON חייב להכיל אובייקט של לוחות ברמה העליונה')
  }

  const dashboards = []
  for (const [dashboardName, dashboardValue] of Object.entries(rawData)) {
    const trimmedDashboardName = normalizeEntityName(dashboardName)
    if (!trimmedDashboardName) continue

    const panelsValue = isRecord(dashboardValue?.panels) ? dashboardValue.panels : {}
    const panels = []

    for (const [panelName, panelValue] of Object.entries(panelsValue)) {
      const trimmedPanelName = normalizeEntityName(panelName)
      if (!trimmedPanelName) continue

      const devicesValue = isRecord(panelValue?.devices) ? panelValue.devices : {}
      const devices = []

      for (const [deviceName, deviceValue] of Object.entries(devicesValue)) {
        const trimmedDeviceName = normalizeEntityName(deviceName)
        // Pinguin exports have used both `address` and `ip` over time. Keep
        // the original value untouched here; the API applies the same target
        // address normalization as the regular device form (IP, hostname,
        // domain, or URL).
        const address = normalizeEntityIP(
          deviceValue?.address ?? deviceValue?.ip ?? deviceValue?.hostname ?? deviceValue?.url
        )
        if (!trimmedDeviceName || !address) continue

        devices.push({
          name: trimmedDeviceName,
          ip: address,
          type: normalizeDeviceType(deviceValue?.type),
          isCritical: Boolean(deviceValue?.isEmergency),
        })
      }

      panels.push({
        name: trimmedPanelName,
        devices,
      })
    }

    dashboards.push({
      name: trimmedDashboardName,
      panels,
    })
  }

  if (dashboards.length === 0) {
    throw new Error('לא נמצאו לוחות תקינים לייבוא בקובץ')
  }

  return dashboards
}

function cloneDeviceSnapshot(device) {
  return {
    id: device?.id ?? null,
    name: normalizeEntityName(device?.name),
    ip: normalizeEntityIP(device?.ip),
    type: normalizeDeviceType(device?.type),
    isCritical: Boolean(device?.isCritical ?? device?.is_critical),
  }
}

function clonePanelSnapshot(panel) {
  return {
    id: panel?.id ?? null,
    name: normalizeEntityName(panel?.name),
    devices: Array.isArray(panel?.devices) ? panel.devices.map(cloneDeviceSnapshot) : [],
  }
}

function cloneDashboardSnapshot(dashboard) {
  return {
    id: dashboard?.id ?? null,
    name: normalizeEntityName(dashboard?.name),
    panels: Array.isArray(dashboard?.panels) ? dashboard.panels.map(clonePanelSnapshot) : [],
  }
}

function findDashboardByName(dashboards, dashboardName) {
  const normalizedName = normalizeEntityName(dashboardName)
  return dashboards.find(dashboard => normalizeEntityName(dashboard?.name) === normalizedName) || null
}

function findPanelByName(panels, panelName) {
  const normalizedName = normalizeEntityName(panelName)
  return panels.find(panel => normalizeEntityName(panel?.name) === normalizedName) || null
}

function findMatchingDevice(existingDevices, importedDevice) {
  const importedName = normalizeEntityName(importedDevice?.name)
  const importedIP = normalizeEntityIP(importedDevice?.ip)

  const exactMatch = existingDevices.find(device =>
    normalizeEntityName(device?.name) === importedName &&
    normalizeEntityIP(device?.ip) === importedIP
  )
  if (exactMatch) return exactMatch

  const nameMatches = existingDevices.filter(device => normalizeEntityName(device?.name) === importedName)
  const ipMatches = existingDevices.filter(device => normalizeEntityIP(device?.ip) === importedIP)

  if (nameMatches.length === 1 && ipMatches.length === 0) {
    return nameMatches[0]
  }

  if (ipMatches.length === 1 && nameMatches.length === 0) {
    return ipMatches[0]
  }

  if (nameMatches.length === 1 && ipMatches.length === 1 && nameMatches[0].id === ipMatches[0].id) {
    return nameMatches[0]
  }

  return null
}

function applyImportedDeviceToSnapshot(targetDevice, importedDevice) {
  targetDevice.name = normalizeEntityName(importedDevice?.name)
  targetDevice.ip = normalizeEntityIP(importedDevice?.ip)
  targetDevice.type = normalizeDeviceType(importedDevice?.type)
  targetDevice.isCritical = Boolean(importedDevice?.isCritical)
}

function buildImportPreview(dashboardsToImport, existingSnapshot, duplicateMode) {
  const simulatedDashboards = Array.isArray(existingSnapshot)
    ? existingSnapshot.map(cloneDashboardSnapshot)
    : []

  const summary = {
    totalDashboards: dashboardsToImport.length,
    totalPanels: 0,
    totalDevices: 0,
    existingDashboards: 0,
    existingPanels: 0,
    duplicateDevices: 0,
    createdDashboards: 0,
    createdPanels: 0,
    createdDevices: 0,
    updatedDevices: 0,
    skippedDevices: 0,
  }

  for (const dashboardToImport of dashboardsToImport) {
    summary.totalPanels += dashboardToImport.panels.length

    let dashboardEntry = findDashboardByName(simulatedDashboards, dashboardToImport.name)
    if (dashboardEntry) {
      summary.existingDashboards += 1
    } else {
      dashboardEntry = {
        id: null,
        name: normalizeEntityName(dashboardToImport.name),
        panels: [],
      }
      simulatedDashboards.push(dashboardEntry)
      summary.createdDashboards += 1
    }

    for (const panelToImport of dashboardToImport.panels) {
      summary.totalDevices += panelToImport.devices.length

      let panelEntry = findPanelByName(dashboardEntry.panels, panelToImport.name)
      if (panelEntry) {
        summary.existingPanels += 1
      } else {
        panelEntry = {
          id: null,
          name: normalizeEntityName(panelToImport.name),
          devices: [],
        }
        dashboardEntry.panels.push(panelEntry)
        summary.createdPanels += 1
      }

      for (const deviceToImport of panelToImport.devices) {
        const existingMatch = findMatchingDevice(panelEntry.devices, deviceToImport)
        if (existingMatch) {
          summary.duplicateDevices += 1
          if (duplicateMode === 'overwrite') {
            applyImportedDeviceToSnapshot(existingMatch, deviceToImport)
            summary.updatedDevices += 1
          } else {
            summary.skippedDevices += 1
          }
          continue
        }

        panelEntry.devices.push(cloneDeviceSnapshot(deviceToImport))
        summary.createdDevices += 1
      }
    }
  }

  return summary
}

async function buildExistingImportSnapshot(signal) {
  const dashboardsResponse = await apiService.getDashboards({ signal })
  throwIfAborted(signal)
  const existingDashboards = Array.isArray(dashboardsResponse.data) ? dashboardsResponse.data : []

  const dashboardDetails = await Promise.all(
    existingDashboards.map(async dashboard => {
      const response = await apiService.getDashboard(dashboard.id, { signal })
      throwIfAborted(signal)
      return cloneDashboardSnapshot(response.data || dashboard)
    })
  )

  throwIfAborted(signal)
  return dashboardDetails
}

async function getDashboardDetailCached(dashboardId, cache, signal) {
  throwIfAborted(signal)
  if (cache.has(dashboardId)) {
    return cache.get(dashboardId)
  }

  const response = await apiService.getDashboard(dashboardId, { signal })
  throwIfAborted(signal)
  const dashboard = response.data || {}
  dashboard.panels = Array.isArray(dashboard.panels)
    ? dashboard.panels.map(panel => ({
        ...panel,
        name: normalizeEntityName(panel.name),
        devices: Array.isArray(panel.devices)
          ? panel.devices.map(device => ({
              ...device,
              name: normalizeEntityName(device.name),
              ip: normalizeEntityIP(device.ip),
            }))
          : [],
      }))
    : []
  throwIfAborted(signal)
  cache.set(dashboardId, dashboard)
  return dashboard
}

async function importDashboards(dashboardsToImport, duplicateMode, signal) {
  const dashboardsResponse = await apiService.getDashboards({ signal })
  throwIfAborted(signal)
  const existingDashboards = Array.isArray(dashboardsResponse.data) ? dashboardsResponse.data : []
  const dashboardByName = new Map(
    existingDashboards
      .map(dashboard => [normalizeEntityName(dashboard?.name), dashboard])
      .filter(([name]) => Boolean(name))
  )
  const dashboardDetailCache = new Map()
  const summary = {
    createdDashboards: 0,
    createdPanels: 0,
    createdDevices: 0,
    updatedDevices: 0,
    skippedDevices: 0,
  }

  for (const dashboardToImport of dashboardsToImport) {
    throwIfAborted(signal)
    let dashboardEntry = dashboardByName.get(normalizeEntityName(dashboardToImport.name))
    if (!dashboardEntry) {
      const createDashboardResponse = await apiService.createDashboard({ name: dashboardToImport.name }, { signal })
      throwIfAborted(signal)
      dashboardEntry = createDashboardResponse.data
      dashboardByName.set(normalizeEntityName(dashboardToImport.name), dashboardEntry)
      dashboardDetailCache.set(dashboardEntry.id, {
        ...dashboardEntry,
        panels: [],
      })
      summary.createdDashboards += 1
    }

    const dashboardDetail = await getDashboardDetailCached(dashboardEntry.id, dashboardDetailCache, signal)
    const panelByName = new Map(
      (dashboardDetail.panels || [])
        .map(panel => [normalizeEntityName(panel?.name), panel])
        .filter(([name]) => Boolean(name))
    )

    for (const panelToImport of dashboardToImport.panels) {
      throwIfAborted(signal)
      let panelEntry = panelByName.get(normalizeEntityName(panelToImport.name))
      if (!panelEntry) {
        const createPanelResponse = await apiService.createPanel({
          dashboard_id: dashboardEntry.id,
          name: panelToImport.name,
        }, { signal })
        throwIfAborted(signal)
        panelEntry = {
          ...createPanelResponse.data,
          name: normalizeEntityName(createPanelResponse.data?.name || panelToImport.name),
          devices: [],
        }
        panelByName.set(normalizeEntityName(panelToImport.name), panelEntry)
        dashboardDetail.panels.push(panelEntry)
        summary.createdPanels += 1
      }

      for (const deviceToImport of panelToImport.devices) {
        throwIfAborted(signal)
        const existingMatch = findMatchingDevice(panelEntry.devices || [], deviceToImport)
        if (existingMatch) {
          if (duplicateMode === 'overwrite') {
            await apiService.updateDevice(existingMatch.id, {
              panel_id: panelEntry.id,
              name: deviceToImport.name,
              ip: deviceToImport.ip,
              type: deviceToImport.type,
              is_critical: deviceToImport.isCritical,
            }, { signal })
            throwIfAborted(signal)
            applyImportedDeviceToSnapshot(existingMatch, deviceToImport)
            existingMatch.panel_id = panelEntry.id
            summary.updatedDevices += 1
          } else {
            summary.skippedDevices += 1
          }
          continue
        }

        const createDeviceResponse = await apiService.createDevice({
          panel_id: panelEntry.id,
          name: deviceToImport.name,
          ip: deviceToImport.ip,
          type: deviceToImport.type,
          is_critical: deviceToImport.isCritical,
        }, { signal })
        throwIfAborted(signal)

        panelEntry.devices.push({
          ...createDeviceResponse.data,
          name: normalizeEntityName(createDeviceResponse.data?.name || deviceToImport.name),
          ip: normalizeEntityIP(createDeviceResponse.data?.ip || deviceToImport.ip),
        })
        summary.createdDevices += 1
      }
    }
  }

  await dashboardStore.fetchDashboards({ signal })
  throwIfAborted(signal)
  return summary
}

function closeImportPreview() {
  if (importing.value) return
  importPreviewState.value = null
  importDuplicateMode.value = 'merge'
}

function resetImportPreview() {
  importPreviewState.value = null
  importDuplicateMode.value = 'merge'
}

async function handleImportFileChange(event) {
  const file = event?.target?.files?.[0]
  if (!file) return

  const controller = beginImportRequest()
  const { signal } = controller
  try {
    preparingImportPreview.value = true
    const rawText = await file.text()
    throwIfAborted(signal)
    const rawJson = JSON.parse(rawText)
    const dashboardsToImport = normalizeMockImport(rawJson)
    const existingSnapshot = await buildExistingImportSnapshot(signal)
    if (!isCurrentImportRequest(controller)) return

    importDuplicateMode.value = 'merge'
    importPreviewState.value = {
      fileName: file.name,
      dashboards: dashboardsToImport,
      existingSnapshot,
    }
  } catch (error) {
    if (isAbortError(error) || signal.aborted) return
    const message = error?.response?.data?.error || error?.message || 'הכנת הייבוא נכשלה'
    showToast(message, 'error', 9000)
  } finally {
    if (isCurrentImportRequest(controller)) {
      preparingImportPreview.value = false
    }
    clearImportRequest(controller)
    if (event?.target) {
      event.target.value = ''
    }
  }
}

async function confirmImport() {
  if (!importPreviewState.value || importing.value) return

  const controller = beginImportRequest()
  const { signal } = controller
  try {
    importing.value = true
    const summary = await importDashboards(importPreviewState.value.dashboards, importDuplicateMode.value, signal)
    if (!isCurrentImportRequest(controller)) return

    if (route.name === 'Panel') {
      const activeDashboardId = Number(route.params.id)
      const dashboardStillExists = Number.isFinite(activeDashboardId) &&
        dashboardStore.dashboards.some(dashboard => Number(dashboard.id) === activeDashboardId)

      if (dashboardStillExists) {
        await dashboardStore.fetchDashboardById(activeDashboardId, { silent: true, signal })
        throwIfAborted(signal)
      }
    }
    if (!isCurrentImportRequest(controller)) return

    const messageParts = [
      'הייבוא הושלם',
      `נוספו ${summary.createdDashboards} לוחות`,
      `${summary.createdPanels} פאנלים`,
      `${summary.createdDevices} מכשירים`,
    ]
    if (summary.updatedDevices > 0) {
      messageParts.push(`עודכנו ${summary.updatedDevices} מכשירים קיימים`)
    }
    if (summary.skippedDevices > 0) {
      messageParts.push(`דולגו ${summary.skippedDevices} מכשירים קיימים`)
    }

    resetImportPreview()
    showToast(messageParts.join(' | '), 'success', 8000)
  } catch (error) {
    if (isAbortError(error) || signal.aborted) return
    const message = error?.response?.data?.error || error?.message || 'הייבוא נכשל'
    showToast(message, 'error', 9000)
  } finally {
    if (isCurrentImportRequest(controller)) {
      importing.value = false
    }
    clearImportRequest(controller)
  }
}
</script>

<style>
.app-container {
  direction: rtl;
  font-family: "Segoe UI Variable Text", "Segoe UI", Tahoma, Arial, sans-serif;
  display: flex;
  flex-direction: column;
  height: 100vh;
  overflow: hidden;
}

.app-header {
  min-height: 42px;
}

/* ── Board/topology-page nav autohide ─────────────────────────────────────────
   The shell is an in-flow flex child whose HEIGHT animates 0 → nav-height.
   That directly pushes app-main (and thus the page's own toolbar) down — no
   overlap ever. The header inside slides with transform so it appears to come
   from above. overflow:visible lets the account dropdown escape the 0-height
   shell while hidden (app-container clips anything above y=0 naturally). */
:root {
  --board-nav-h: 44px;
}

.nav-shell {
  flex-shrink: 0;
}

.nav-shell--panel {
  height: 0;
  overflow: visible;
  transition: height 0.24s cubic-bezier(0.25, 0.46, 0.45, 0.94);
}

.nav-shell--open {
  height: var(--board-nav-h);
}

.app-header--autohide {
  transform: translateY(-100%);
  transition: transform 0.24s cubic-bezier(0.25, 0.46, 0.45, 0.94);
}

.nav-shell--open .app-header--autohide,
.nav-shell--panel:hover .app-header--autohide,
.nav-shell--panel:focus-within .app-header--autohide {
  transform: translateY(0);
}

/* keep hover/focus-within in sync with chromeOpen height */
.nav-shell--panel:hover,
.nav-shell--panel:focus-within {
  height: var(--board-nav-h);
}

.app-header-btn {
  padding: 0.35rem 0.85rem;
  font-size: 0.82rem;
  line-height: 1.1;
}

/* ── Primary navigation ─────────────────────────────────────────────────────── */
.app-brand {
  display: inline-flex;
  align-items: center;
  gap: 0.45rem;
  flex-shrink: 0;
  padding: 0 0.55rem;
  border-radius: 0.7rem;
  transition: background 0.15s ease;
}
.app-brand:hover {
  background: rgba(96, 165, 250, 0.1);
}
.app-brand-name {
  display: block;
  height: 2rem;
  width: auto;
  flex-shrink: 0;
}

.nav-divider {
  flex-shrink: 0;
  width: 1px;
  height: 22px;
  margin: 0 0.3rem;
  background: rgba(71, 85, 105, 0.55);
}

.nav-item {
  display: inline-flex;
  align-items: center;
  gap: 0.4rem;
  padding: 0.42rem 0.6rem;
  border-radius: 0.65rem;
  font-size: 0.82rem;
  font-weight: 600;
  line-height: 1.1;
  white-space: nowrap;
  color: #94a3b8;
  transition: background 0.15s ease, color 0.15s ease, transform 0.1s ease;
}
.nav-item:hover {
  background: rgba(51, 65, 85, 0.55);
  color: #e2e8f0;
}
.nav-item:active {
  transform: scale(0.96);
}
.nav-item--active {
  background: rgba(37, 99, 235, 0.16);
  color: #93c5fd;
}
.nav-item--active:hover {
  background: rgba(37, 99, 235, 0.24);
  color: #bfdbfe;
}
.nav-item-icon {
  width: 16px;
  height: 16px;
  flex-shrink: 0;
}

.admin-pending-badge {
  position: absolute;
  top: -5px;
  right: -6px;
  min-width: 14px;
  height: 14px;
  padding: 0 3px;
  border-radius: 9999px;
  background: #ef4444;
  color: #fff;
  font-size: 9px;
  font-weight: 700;
  line-height: 14px;
  text-align: center;
  pointer-events: none;
}

.account-trigger {
  display: inline-flex;
  align-items: center;
  gap: 0.4rem;
  padding: 0.42rem 0.6rem;
  border-radius: 0.65rem;
  font-size: 0.82rem;
  font-weight: 600;
  white-space: nowrap;
  color: #cbd5e1;
  transition: background 0.15s ease, color 0.15s ease, transform 0.1s ease;
}
.account-trigger:hover {
  background: rgba(51, 65, 85, 0.55);
  color: #e2e8f0;
}
.account-trigger:active {
  transform: scale(0.96);
}
.account-trigger-icon {
  width: 17px;
  height: 17px;
  flex-shrink: 0;
  color: #94a3b8;
}
.account-chevron {
  width: 12px;
  height: 12px;
  flex-shrink: 0;
  opacity: 0.65;
}

@media (max-width: 1199px) {
  .nav-item-label {
    display: none;
  }
  .nav-item {
    padding: 0.42rem 0.5rem;
  }
}
@media (max-width: 640px) {
  .app-brand-name,
  .account-trigger-name {
    display: none;
  }
}

.account-menu {
  position: absolute;
  top: calc(100% + 4px);
  left: 0;
  min-width: 160px;
  padding: 0.3rem 0;
  border-radius: 0.85rem;
  border: 1px solid rgba(71, 85, 105, 0.85);
  background: rgba(15, 23, 42, 0.97);
  box-shadow: 0 16px 40px rgba(0, 0, 0, 0.35);
  backdrop-filter: blur(8px);
  z-index: 200;
}

.account-menu-item {
  width: 100%;
  padding: 0.55rem 0.9rem;
  text-align: right;
  font-size: 0.85rem;
  font-weight: 600;
  color: #e2e8f0;
  transition: background 0.12s;
}

.account-menu-item:hover {
  background: rgba(96, 165, 250, 0.12);
}

.account-menu-item-danger {
  color: #f87171;
}

.account-menu-item-danger:hover {
  background: rgba(248, 113, 113, 0.1);
}

.account-menu-separator {
  height: 1px;
  background: rgba(71, 85, 105, 0.5);
  margin: 0.3rem 0;
}

.app-main {
  flex: 1;
  min-height: 0;
  overflow: auto;
}

.import-preview-overlay {
  position: fixed;
  inset: 0;
  z-index: 80;
  display: flex;
  align-items: center;
  justify-content: center;
  padding: 1rem;
  background: rgba(2, 6, 23, 0.72);
}

.import-preview-dialog {
  width: min(560px, 100%);
  border: 1px solid var(--color-dark-border, #334155);
  border-radius: 16px;
  background: var(--color-dark-card, #172033);
  box-shadow: 0 24px 64px rgba(0, 0, 0, 0.35);
  padding: 1rem;
  color: #e5eef9;
}

.import-preview-title {
  font-size: 1.05rem;
  font-weight: 700;
}

.import-preview-subtitle {
  margin-top: 0.2rem;
  font-size: 0.84rem;
  color: rgb(148 163 184 / 1);
  word-break: break-all;
}

.import-preview-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 0.75rem;
  margin-top: 1rem;
}

.import-preview-card {
  border: 1px solid var(--color-dark-border, #334155);
  border-radius: 12px;
  background: rgba(255, 255, 255, 0.03);
  padding: 0.75rem;
}

.import-preview-card-title {
  margin-bottom: 0.45rem;
  font-size: 0.8rem;
  font-weight: 600;
  color: rgb(148 163 184 / 1);
}

.import-preview-metric {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 0.75rem;
  font-size: 0.92rem;
  line-height: 1.65;
}

.import-preview-duplicates {
  margin-top: 0.9rem;
}

.import-preview-option {
  display: flex;
  align-items: flex-start;
  gap: 0.55rem;
  margin-top: 0.55rem;
  cursor: pointer;
}

.import-preview-option input {
  margin-top: 0.18rem;
}

.import-preview-option-title {
  display: block;
  font-weight: 700;
}

.import-preview-option-description {
  display: block;
  margin-top: 0.12rem;
  font-size: 0.82rem;
  color: rgb(148 163 184 / 1);
}

.import-preview-note {
  margin-top: 0.7rem;
  font-size: 0.84rem;
  line-height: 1.55;
  color: rgb(203 213 225 / 1);
}

.import-preview-actions {
  display: flex;
  align-items: center;
  justify-content: flex-start;
  gap: 0.7rem;
  margin-top: 1.15rem;
}

@media (max-width: 640px) {
  .import-preview-grid {
    grid-template-columns: 1fr;
  }
}
</style>

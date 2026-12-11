<template>
  <div class="w-full px-4 py-3">
    <div class="flex justify-between items-center mb-3">
      <button class="btn-secondary" @click="goBack">{{ $t('common.back') }}</button>
      <div class="flex items-center gap-3">
        <div class="flex items-center gap-2 text-xs text-dark-muted">
          <span v-if="isStale" class="text-amber-400 font-semibold">⚠ נתונים לא עדכניים</span>
          <span v-else-if="lastUpdatedAt" class="text-dark-muted">עודכן {{ displayLastPageUpdate }}</span>
          <span v-if="refreshError" class="text-red-400 max-w-xs truncate" :title="refreshError">שגיאת עדכון</span>
        </div>
        <button
          class="btn-secondary"
          :disabled="loading || refreshing"
          @click="handleManualRefresh"
        >
          <span v-if="refreshing">מעדכן...</span>
          <span v-else>{{ $t('common.refresh') }}</span>
        </button>
        <!-- embedNotConfigured: the backend answered 501 (no grafana_url
             configured, e.g. minimal offline install) — the link would be
             dead even though this build was compiled with a Grafana URL. -->
        <a
          v-if="grafanaBaseUrl && !embedNotConfigured"
          class="btn-primary"
          :href="grafanaDeviceDashboardUrl || grafanaBaseUrl"
          target="_blank"
          rel="noopener noreferrer"
        >
          {{ $t('device.openGrafana') }}
        </a>
      </div>
    </div>

    <div v-if="loading" class="flex justify-center items-center h-64">
      <div class="animate-spin rounded-full h-12 w-12 border-b-2 border-blue-500"></div>
    </div>

    <div v-else-if="error" class="bg-red-900/30 border-r-4 border-red-500 text-red-300 p-4 rounded">
      <p>{{ error }}</p>
    </div>

    <div v-else-if="device" class="space-y-3">
      <div class="bg-dark-card rounded-lg border border-dark-border px-4 py-3">
        <div class="flex flex-wrap items-center justify-between gap-x-6 gap-y-3">
          <!-- Device name + status -->
          <div class="min-w-0">
            <div class="flex items-center gap-2">
              <h1 class="bidi-text text-xl font-bold leading-snug">{{ device.name }}</h1>
              <button class="text-xs text-blue-400 hover:text-blue-300 flex-shrink-0" @click="openDeviceEditDialog">ערוך</button>
            </div>
            <div class="flex items-center gap-2 mt-1">
              <span :class="['w-2.5 h-2.5 rounded-full flex-shrink-0', statusClass]"></span>
              <span :class="['text-sm font-semibold', statusTextClass]">{{ statusText }}</span>
            </div>
          </div>
          <!-- Metadata strip -->
          <div class="flex flex-wrap items-start gap-x-6 gap-y-2">
            <div>
              <p class="text-xs text-dark-muted mb-0.5">{{ $t('device.type') }}</p>
              <p class="text-sm font-semibold">{{ $t(`device.types.${deviceTypeKey}`) }}</p>
            </div>
            <div>
              <p class="text-xs text-dark-muted mb-0.5">{{ $t('device.ip') }}</p>
              <p class="text-sm font-mono font-semibold tracking-wide">{{ displayIP }}</p>
            </div>
            <div>
              <p class="text-xs text-dark-muted mb-0.5">{{ $t('device.critical') }}</p>
              <button
                type="button"
                :class="['critical-toggle', device.is_critical ? 'critical-toggle-on' : 'critical-toggle-off']"
                :disabled="criticalSaving"
                @click="requestCriticalToggle"
              >
                <span class="critical-toggle-knob"></span>
                <span class="critical-toggle-text">{{ device.is_critical ? 'פעיל' : 'כבוי' }}</span>
              </button>
            </div>
            <div>
              <p class="text-xs text-dark-muted mb-0.5">התראות</p>
              <button
                type="button"
                :class="['notifications-toggle', device.notifications_muted ? 'notifications-toggle-muted' : 'notifications-toggle-on']"
                :disabled="muteSaving"
                @click="requestMuteToggle"
              >
                <span class="notifications-toggle-knob"></span>
                <span class="notifications-toggle-text">{{ device.notifications_muted ? 'מושתק' : 'פעיל' }}</span>
              </button>
              <p v-if="muteStatusText" class="text-xs text-dark-muted mt-1">{{ muteStatusText }}</p>
            </div>
          </div>
        </div>
        <!-- Note field -->
        <div class="mt-3 pt-3 border-t border-dark-border/50">
          <p class="text-xs text-dark-muted mb-1">הערה</p>
          <div v-if="!noteEditing" class="flex items-start gap-3">
            <p
              v-if="device.note"
              class="flex-1 text-sm text-dark-text bidi-text whitespace-pre-wrap break-words text-right"
            >{{ device.note }}</p>
            <p v-else class="flex-1 text-sm text-dark-muted italic">אין הערה</p>
            <button class="text-xs text-blue-400 hover:text-blue-300 flex-shrink-0" @click="startNoteEdit">{{ device.note ? 'ערוך' : 'הוסף הערה' }}</button>
          </div>
          <div v-else class="space-y-2">
            <textarea
              v-model="noteInput"
              class="form-input text-right w-full resize-none"
              rows="3"
              maxlength="1000"
              placeholder="הוסף הערה..."
              autofocus
            ></textarea>
            <div class="flex gap-2 justify-end">
              <button class="btn-secondary text-xs px-3 py-1" :disabled="noteSaving" @click="cancelNoteEdit">ביטול</button>
              <button class="btn-primary text-xs px-3 py-1" :disabled="noteSaving" @click="saveNote">{{ noteSaving ? 'שומר...' : 'שמור' }}</button>
            </div>
          </div>
        </div>
      </div>

      <div
        v-if="behaviorSummary || summaryLoading"
        class="bg-dark-card rounded-lg p-3 flex items-start gap-3 behavior-summary-card"
        :class="`behavior-summary-${behaviorTone}`"
        data-testid="behavior-summary"
      >
        <span class="behavior-summary-icon">{{ behaviorIcon }}</span>
        <div>
          <h2 class="behavior-summary-label">סיכום התנהגות ב-24 השעות האחרונות</h2>
          <p v-if="behaviorSummary" class="behavior-summary-text" v-html="behaviorSummary"></p>
          <p v-else class="behavior-summary-text behavior-summary-loading">מנתח את התנהגות המכשיר…</p>
        </div>
      </div>

      <div v-if="siblingDevices.length" class="bg-dark-card rounded-lg border border-dark-border p-3">
        <h2 class="text-sm font-semibold text-dark-muted mb-2">
          התקנים נוספים עם אותה כתובת IP ({{ displayIP }})
        </h2>
        <div class="flex flex-col gap-2">
          <router-link
            v-for="sibling in siblingDevices"
            :key="sibling.id"
            :to="`/device/${sibling.id}`"
            class="flex items-center justify-between gap-3 bg-dark-surface rounded px-3 py-1.5 hover:bg-dark-border transition-colors"
          >
            <span class="bidi-text font-semibold text-sm truncate">{{ sibling.name }}</span>
            <span class="text-xs text-dark-muted shrink-0 text-left">
              {{ sibling.dashboard_name }} / {{ sibling.panel_name }}
            </span>
          </router-link>
        </div>
      </div>

      <div v-if="isDegradedStatus && oneBeforeAddress" class="bg-dark-card rounded-lg border border-dark-border p-3">
        <h2 class="text-sm font-semibold text-dark-muted mb-2">כתובת לפני נפילה</h2>
        <div class="flex items-center gap-3 flex-wrap">
          <span class="font-mono font-semibold text-dark-text">{{ oneBeforeAddress }}</span>
          <span :class="['route-hop-pill', oneBeforeStateClass(activeOneBefore)]">
            {{ oneBeforeStateText(activeOneBefore) }}
          </span>
          <router-link v-if="oneBeforeIsMonitored && oneBeforeDeviceName && oneBeforeDeviceId"
            :to="`/device/${oneBeforeDeviceId}`"
            class="bidi-text text-xs text-blue-200 route-hop-device-link"
          >{{ oneBeforeDeviceName }}</router-link>
          <span v-else-if="oneBeforeIsMonitored && oneBeforeDeviceName" class="bidi-text text-xs text-blue-200">{{ oneBeforeDeviceName }}</span>
        </div>
      </div>

      <div>
        <div class="flex items-center gap-2 mb-2">
          <span class="relative flex h-2 w-2">
            <span class="animate-ping absolute inline-flex h-full w-full rounded-full bg-green-400 opacity-75"></span>
            <span class="relative inline-flex rounded-full h-2 w-2 bg-green-500"></span>
          </span>
          <span class="text-sm text-dark-muted">מדדים בזמן אמת</span>
        </div>
        <div :class="['grid gap-3', metricsGridCols]">
          <div class="bg-dark-card border border-dark-border rounded-lg p-3">
            <h3 class="text-sm text-dark-muted mb-1">{{ $t('device.connectionQuality') }}</h3>
            <div :class="['device-quality-indicator', qualityIndicatorClass]" :title="qualityExplanationText">
              {{ displayQualityText }}
            </div>
          </div>
          <div class="bg-dark-card border border-dark-border rounded-lg p-3">
            <h3 class="text-sm text-dark-muted mb-1">{{ $t('device.packetLoss') }}</h3>
            <p :class="['text-2xl font-semibold', lossColorClass]">{{ displayLoss }}</p>
          </div>
          <div class="bg-dark-card border border-dark-border rounded-lg p-3">
            <h3 class="text-sm text-dark-muted mb-1">{{ $t('device.latency') }}</h3>
            <p :class="['text-2xl font-semibold', latencyColorClass]">{{ displayLatency }}</p>
          </div>
          <div class="bg-dark-card border border-dark-border rounded-lg p-3">
            <h3 class="text-sm text-dark-muted mb-1">{{ $t('device.jitter') }}</h3>
            <p :class="['text-2xl font-semibold', jitterColorClass]">{{ displayJitter }}</p>
          </div>
          <div v-if="showLastFlickeringInfo" class="bg-dark-card border border-dark-border rounded-lg p-3">
            <h3 class="text-sm text-dark-muted mb-1">לא יציב לאחרונה</h3>
            <p :class="['text-xl font-semibold', device?.last_flickering_at ? 'text-status-flickering' : 'text-green-400']">{{ displayLastFlickering }}</p>
            <p v-if="displayLastFlickeringElapsed" class="text-xs text-dark-muted mt-0.5">{{ displayLastFlickeringElapsed }}</p>
          </div>
          <div v-if="showLastUpInfo" class="bg-dark-card border border-dark-border rounded-lg p-3">
            <h3 class="text-sm text-dark-muted mb-1">פעיל לאחרונה</h3>
            <p :class="['text-xl font-semibold', device?.last_up_at ? 'text-green-400' : 'text-red-400']">{{ displayLastUp }}</p>
            <p v-if="displayLastUpElapsed" class="text-xs text-dark-muted mt-0.5">{{ displayLastUpElapsed }}</p>
          </div>
          <div v-if="showLastDownInfo" class="bg-dark-card border border-dark-border rounded-lg p-3">
            <h3 class="text-sm text-dark-muted mb-1">לא פעיל לאחרונה</h3>
            <p class="text-xl font-semibold text-red-400">{{ displayLastDown }}</p>
            <p v-if="displayLastDownElapsed" class="text-xs text-dark-muted mt-0.5">{{ displayLastDownElapsed }}</p>
          </div>
          <div class="bg-dark-card border border-dark-border rounded-lg p-3">
            <h3 class="text-sm text-dark-muted mb-1">{{ $t('device.lastChecked') }}</h3>
            <p class="text-xl font-semibold">{{ displayLastCheckedAbsolute }}</p>
            <p v-if="displayLastChecked" class="text-xs text-dark-muted mt-0.5">{{ displayLastChecked }}</p>
          </div>
        </div>
      </div>

      <div class="bg-dark-card border border-dark-border rounded-lg p-3">
        <h2 class="text-base font-semibold mb-2">{{ $t('device.metrics') }}</h2>

        <!-- Device Insights: direct solo panels avoid loading the full Grafana shell. -->
        <template v-if="device?.target_id && grafanaEmbedsEnabled && !embedNotConfigured">
          <div
            class="bg-dark-surface border border-dark-border rounded-lg p-2 mb-3"
            data-testid="grafana-time-filter"
          >
            <div class="flex flex-wrap items-end gap-4">
              <form
                class="flex flex-wrap items-end gap-2"
                data-testid="grafana-relative-form"
                @submit.prevent="applyRelativeGrafanaRange"
              >
                <div>
                  <label class="block text-xs text-dark-muted mb-1" for="grafana-relative-value">
                    אחרונים
                  </label>
                  <input
                    id="grafana-relative-value"
                    v-model.number="relativeRangeValue"
                    data-testid="grafana-relative-value"
                    type="number"
                    min="1"
                    max="9999"
                    step="1"
                    class="form-input text-sm w-24"
                  />
                </div>
                <div>
                  <label class="block text-xs text-dark-muted mb-1" for="grafana-relative-unit">
                    יחידה
                  </label>
                  <select
                    id="grafana-relative-unit"
                    v-model="relativeRangeUnit"
                    data-testid="grafana-relative-unit"
                    class="form-input text-sm min-w-28"
                  >
                    <option
                      v-for="unit in grafanaRelativeUnits"
                      :key="unit.value"
                      :value="unit.value"
                    >
                      {{ unit.label }}
                    </option>
                  </select>
                </div>
                <button
                  type="submit"
                  class="btn-secondary text-sm py-2 px-3"
                  data-testid="grafana-apply-relative"
                >
                  החל
                </button>
              </form>

              <div class="hidden lg:block h-10 border-r border-dark-border"></div>

              <form
                class="flex flex-wrap items-end gap-2"
                data-testid="grafana-absolute-form"
                @submit.prevent="applyAbsoluteGrafanaRange"
              >
                <div>
                  <label class="block text-xs text-dark-muted mb-1" for="grafana-from">
                    מתאריך ושעה
                  </label>
                  <input
                    id="grafana-from"
                    v-model="absoluteRangeFrom"
                    data-testid="grafana-from"
                    type="datetime-local"
                    class="form-input text-sm"
                  />
                </div>
                <div>
                  <label class="block text-xs text-dark-muted mb-1" for="grafana-until">
                    עד תאריך ושעה
                  </label>
                  <input
                    id="grafana-until"
                    v-model="absoluteRangeUntil"
                    data-testid="grafana-until"
                    type="datetime-local"
                    class="form-input text-sm"
                  />
                </div>
                <button
                  type="submit"
                  class="btn-secondary text-sm py-2 px-3"
                  data-testid="grafana-apply-absolute"
                >
                  החל
                </button>
              </form>
            </div>
            <div class="flex flex-wrap items-center gap-3 mt-2 text-xs">
              <span class="text-dark-muted">
                טווח פעיל: <span class="text-dark-text font-semibold">{{ activeGrafanaRangeLabel }}</span>
              </span>
              <span v-if="appliedGrafanaRange.mode === 'relative'" class="text-dark-muted">
                <span v-if="grafanaPanelsHovered" class="text-amber-400">⏸ רענון מושהה בזמן עיון</span>
                <span v-else>↻ מתרענן כל 5 דק׳</span>
              </span>
              <span v-if="grafanaRangeError" class="text-red-400" data-testid="grafana-range-error">
                {{ grafanaRangeError }}
              </span>
            </div>
          </div>

          <div v-if="embedError" class="bg-dark-surface rounded p-4 text-sm text-red-400">
            {{ embedError }}
          </div>
          <div v-else-if="!embedReady" class="bg-dark-surface rounded p-4 text-sm text-dark-muted flex items-center gap-2">
            <div class="animate-spin rounded-full h-4 w-4 border-b-2 border-blue-500"></div>
            <span>טוען מדדים...</span>
          </div>
          <!-- dir="ltr": Grafana UI is always LTR regardless of app locale -->
          <div
            v-else
            dir="ltr"
            class="grid grid-cols-1 md:grid-cols-2 xl:grid-cols-3 gap-3"
            @mouseenter="grafanaPanelsHovered = true"
            @mouseleave="grafanaPanelsHovered = false"
          >
            <iframe
              v-for="panel in grafanaPanelUrls"
              :key="panel.id"
              :src="panel.url"
              :class="['w-full border-0 rounded', panel.wide ? 'md:col-span-2 xl:col-span-3' : '']"
              :style="{ height: `${panel.height}px` }"
              :title="panel.title"
              loading="lazy"
              referrerpolicy="no-referrer-when-downgrade"
              :data-target-id="device.target_id"
              :data-panel-id="panel.id"
            ></iframe>
          </div>
        </template>
      </div>

      <div class="bg-dark-card border border-dark-border rounded-lg p-3">
        <div class="flex items-center justify-between gap-3 mb-3">
          <div>
            <h2 class="text-base font-semibold">תקופות בעיה אחרונות</h2>
            <p class="text-xs text-dark-muted mt-0.5">חמש התקופות האחרונות ב-24 השעות האחרונות</p>
          </div>
          <button
            type="button"
            class="btn-secondary text-xs px-2 py-1"
            :disabled="incidentsLoading || !device?.id"
            @click="loadRecentIncidents(device.id)"
          >
            {{ incidentsLoading ? 'טוען...' : 'רענן' }}
          </button>
        </div>

        <div class="grid grid-cols-1 sm:grid-cols-3 md:grid-cols-5 gap-2 mb-3">
          <div class="bg-dark-surface rounded p-2">
            <div class="text-xs text-dark-muted">מספר תקופות בעיה</div>
            <div class="text-lg font-semibold mt-0.5">{{ incidentsLoading ? '...' : problemPeriodCount }}</div>
          </div>
          <div class="bg-dark-surface rounded p-2">
            <div class="text-xs text-dark-muted">תקופת הבעיה הארוכה ביותר</div>
            <div class="text-lg font-semibold mt-0.5">{{ incidentsLoading ? '...' : longestProblemDuration }}</div>
          </div>
          <div class="bg-dark-surface rounded p-2">
            <div class="text-xs text-dark-muted">ממוצע תקופת בעיה</div>
            <div class="text-lg font-semibold mt-0.5">{{ incidentsLoading ? '...' : averageProblemDuration }}</div>
          </div>
          <div class="bg-dark-surface rounded p-2">
            <div class="text-xs text-dark-muted">זמן התאוששות ממוצע</div>
            <div class="text-lg font-semibold mt-0.5">{{ incidentsLoading ? '...' : averageRecoveryDuration }}</div>
          </div>
          <div class="bg-dark-surface rounded p-2">
            <div class="text-xs text-dark-muted">אורך זמן התאוששות אחרון</div>
            <div class="text-lg font-semibold mt-0.5">{{ incidentsLoading ? '...' : lastRecoveryDuration }}</div>
          </div>
        </div>

        <div v-if="incidentsLoading && recentIncidents.length === 0" class="text-sm text-dark-muted py-4">
          טוען תקופות בעיה...
        </div>
        <div v-else-if="incidentsError" class="text-sm text-red-300 py-3">
          {{ incidentsError }}
        </div>
        <div v-else-if="recentIncidents.length === 0" class="text-sm text-green-300 py-3">
          לא נמצאו תקופות בעיה ב-24 השעות האחרונות.
        </div>
        <div v-else class="overflow-x-auto">
          <table class="w-full text-sm">
            <thead class="bg-dark-surface text-dark-muted">
              <tr>
                <th class="px-3 py-2 text-right font-medium">התחלה</th>
                <th class="px-3 py-2 text-right font-medium">סיום</th>
                <th class="px-3 py-2 text-right font-medium">משך</th>
                <th class="px-3 py-2 text-right font-medium">סוג הבעיה</th>
              </tr>
            </thead>
            <tbody class="divide-y divide-dark-border">
              <tr v-for="incident in recentIncidents" :key="incident.key">
                <td class="px-3 py-2 whitespace-nowrap">{{ incident.started }}</td>
                <td class="px-3 py-2 whitespace-nowrap">
                  <span v-if="incident.isOpen" class="text-red-300 font-semibold">נמשך כעת</span>
                  <span v-else>{{ incident.ended }}</span>
                </td>
                <td class="px-3 py-2 whitespace-nowrap font-semibold">{{ incident.duration }}</td>
                <td class="px-3 py-2 whitespace-nowrap">
                  <span :class="['problem-type-pill', incident.status === 'DOWN' ? 'problem-type-down' : 'problem-type-flickering']">
                    {{ incident.label }}
                  </span>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
      </div>

      <div class="bg-dark-card border border-dark-border rounded-lg p-3">
        <div class="flex items-center justify-between mb-3">
          <h2 class="text-base font-semibold">תצוגת נתיב</h2>
          <button class="btn-secondary text-xs px-2 py-1" :disabled="routeLoading || !device?.target_id" @click="refreshRoute">
            {{ routeLoading ? 'סורק...' : 'עקוב אחר נתיב' }}
          </button>
        </div>
        <div v-if="routeError" class="text-sm text-red-300 mb-3">{{ routeError }}</div>
        <div v-if="routeLoading" class="text-sm text-dark-muted mb-3">סורק נתיב...</div>
        <div class="overflow-x-auto">
          <div class="inline-flex items-center gap-2 min-w-full">
            <template v-for="(hop, index) in routeHops" :key="hop.key">
              <div class="route-hop">
                <div class="route-hop-label">{{ hop.label }}</div>
                <div class="route-hop-address">{{ hop.address }}</div>
                <router-link v-if="hop.isMonitored && hop.deviceName && hop.deviceId"
                  :to="`/device/${hop.deviceId}`"
                  class="route-hop-device bidi-text route-hop-device-link"
                  @click.stop
                >{{ hop.deviceName }}</router-link>
                <div v-else-if="hop.isMonitored && hop.deviceName" class="route-hop-device bidi-text">{{ hop.deviceName }}</div>
                <div v-if="hop.isOneBefore" class="route-hop-meta">
                  <span :class="['route-hop-pill', oneBeforeStateClass(hop)]">
                    {{ oneBeforeStateText(hop) }}
                  </span>
                </div>
              </div>
              <span v-if="index < routeHops.length - 1" class="route-hop-arrow">-&gt;</span>
            </template>
          </div>
        </div>
      </div>

    </div>

    <div v-else class="bg-dark-card p-6 rounded-lg text-center border border-dark-border">
      <p class="text-dark-muted">{{ $t('device.notFound') }}</p>
    </div>

    <div
      v-if="pendingCriticalChange"
      class="critical-confirm-overlay"
      @click.self="cancelCriticalToggle"
    >
      <div
        class="critical-confirm-dialog"
        dir="rtl"
        role="dialog"
        aria-modal="true"
        aria-labelledby="critical-confirm-title"
      >
        <h2 id="critical-confirm-title" class="critical-confirm-title">אישור שינוי קריטיות מכשיר</h2>
        <p class="critical-confirm-text">
          האם אתה בטוח שברצונך
          {{ pendingCriticalChange.nextValue ? 'להפעיל' : 'לכבות' }}
          את הקריטיות של המכשיר "<span class="bidi-text">{{ pendingCriticalChange.deviceName }}</span>"?
        </p>
        <div class="critical-confirm-actions">
          <button
            type="button"
            class="critical-confirm-btn critical-confirm-btn-no"
            :disabled="criticalSaving"
            @click="cancelCriticalToggle"
          >
            לא
          </button>
          <button
            type="button"
            class="critical-confirm-btn critical-confirm-btn-yes"
            :disabled="criticalSaving"
            @click="confirmCriticalToggle"
          >
            כן
          </button>
        </div>
      </div>
    </div>

    <div
      v-if="pendingMuteChange"
      class="critical-confirm-overlay"
      @click.self="cancelMuteToggle"
    >
      <div
        class="critical-confirm-dialog"
        dir="rtl"
        role="dialog"
        aria-modal="true"
        aria-labelledby="mute-confirm-title"
      >
        <h2 id="mute-confirm-title" class="critical-confirm-title">אישור שינוי מצב התראות</h2>
        <p class="critical-confirm-text">
          האם אתה בטוח שברצונך
          {{ pendingMuteChange.nextValue ? 'להשתיק' : 'להפעיל' }}
          התראות עבור המכשיר "<span class="bidi-text">{{ pendingMuteChange.deviceName }}</span>"?
        </p>
        <div class="critical-confirm-actions">
          <button
            type="button"
            class="critical-confirm-btn critical-confirm-btn-no"
            :disabled="muteSaving"
            @click="cancelMuteToggle"
          >
            לא
          </button>
          <button
            type="button"
            class="critical-confirm-btn critical-confirm-btn-yes"
            :disabled="muteSaving"
            @click="confirmMuteToggle"
          >
            כן
          </button>
        </div>
      </div>
    </div>

    <NotificationSnoozeDialog
      :show="Boolean(mutePromptState)"
      :subject-name="mutePromptState?.deviceName || ''"
      @close="closeMutePrompt"
      @select="confirmMuteToggle"
    />

    <AppDialog
      :show="Boolean(deviceEditState)"
      :title="$t('common.edit')"
      width="min(460px, calc(100vw - 2rem))"
      @close="closeDeviceEditDialog"
    >
      <form class="space-y-4" @submit.prevent="saveDeviceEdit">
        <div class="space-y-2">
          <label class="block text-sm font-semibold text-dark-text" for="device-edit-name-input">{{ $t('device.name') }}</label>
          <input
            id="device-edit-name-input"
            v-model="deviceEditState.name"
            class="form-input text-right"
            type="text"
            maxlength="255"
            required
          >
        </div>
        <div class="space-y-2">
          <label class="block text-sm font-semibold text-dark-text" for="device-edit-ip-input">{{ $t('device.ip') }}</label>
          <input
            id="device-edit-ip-input"
            v-model="deviceEditState.ip"
            class="form-input text-left font-mono"
            type="text"
            maxlength="2048"
            :placeholder="$t('device.addressHint')"
            required
          >
        </div>
        <div class="space-y-2">
          <label class="block text-sm font-semibold text-dark-text" for="device-edit-type-input">{{ $t('device.type') }}</label>
          <select
            id="device-edit-type-input"
            v-model="deviceEditState.type"
            class="form-input text-right"
          >
            <option
              v-for="option in deviceTypeOptions"
              :key="option.value"
              :value="option.value"
            >
              {{ $t(`device.types.${option.key}`) }}
            </option>
          </select>
        </div>
        <div v-if="deviceEditError" class="rounded-lg border border-red-700 bg-red-900/30 px-3 py-2 text-sm text-red-200">
          {{ deviceEditError }}
        </div>
      </form>
      <template #actions>
        <button class="btn-secondary" :disabled="deviceEditSaving" @click="closeDeviceEditDialog">{{ $t('common.cancel') }}</button>
        <button
          class="btn-primary"
          :disabled="deviceEditSaving || !deviceEditState?.name?.trim() || !deviceEditState?.ip?.trim()"
          @click="saveDeviceEdit"
        >
          {{ deviceEditSaving ? 'שומר...' : $t('common.save') }}
        </button>
      </template>
    </AppDialog>
  </div>
</template>

<script setup>
import { ref, computed, onMounted, onUnmounted, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { storeToRefs } from 'pinia'
import { useDashboardStore } from '../store/dashboard'
import apiService from '../services/api'
import websocketService from '../services/websocket'
import { formatDateTime24, formatRelativeTime } from '../utils/dateTime'
import { createRequestAbortManager, isAbortError } from '../utils/requestAbort'
import NotificationSnoozeDialog from '../components/NotificationSnoozeDialog.vue'
import AppDialog from '../components/AppDialog.vue'
import { buildNotificationMutePayload } from '../utils/notificationMute'
import { translateApiError } from '../utils/apiErrors'
import { DEVICE_TYPE_OPTIONS } from '../constants/deviceTypes'

const deviceTypeOptions = DEVICE_TYPE_OPTIONS

function normalizeDeviceType(rawType) {
  const value = String(rawType || '').trim()
  if (deviceTypeOptions.some(option => option.value === value)) return value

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

const { t } = useI18n()
const route = useRoute()
const router = useRouter()

const device = ref(null)
const loading = ref(true)       // true only during the initial page load
const refreshing = ref(false)   // true during background/manual refreshes
const error = ref(null)
const refreshError = ref(null)  // non-fatal; shown inline near the refresh button
const lastUpdatedAt = ref(0)    // Date.now() of last successful REST fetch
const routeTrace = ref([])
const routeHopDetails = ref([])
const routeOneBefore = ref(null)
const routeLoading = ref(false)
const routeError = ref(null)
const recentIncidentRows = ref([])
const incidentsLoading = ref(false)
const incidentsError = ref(null)
const summary24h = ref(null)       // GET /analytics/device/:id/summary aggregate for the last 24h
const summaryLoading = ref(false)
const pendingCriticalChange = ref(null)
const criticalSaving = ref(false)
const pendingMuteChange = ref(null)
const mutePromptState = ref(null)
const muteSaving = ref(false)
const noteEditing = ref(false)
const noteInput = ref('')
const noteSaving = ref(false)
const deviceEditState = ref(null)
const deviceEditSaving = ref(false)
const deviceEditError = ref(null)
const siblingDevices = ref([])
const requests = createRequestAbortManager()
const now = ref(Date.now())
let clockTimer = null
let snapshotTimer = null
let panelRefreshTimer = null
let subscribedDashboardId = null

const POLL_INTERVAL_MS = 12_000
const STALE_THRESHOLD_MS = 35_000
const INCIDENT_LOOKBACK_MS = 24 * 60 * 60 * 1000

// ── WebSocket dashboard subscription ────────────────────────────────────────
function subscribeToDeviceDashboard(dashId) {
  if (dashId === subscribedDashboardId) return
  if (subscribedDashboardId != null) {
    websocketService.unsubscribeFromDashboard(subscribedDashboardId)
  }
  subscribedDashboardId = dashId != null ? dashId : null
  if (dashId != null) {
    websocketService.subscribeToDashboard(dashId)
  }
}

// ── Background details refresh ───────────────────────────────────────────────
// Fetches the unified /details endpoint and applies all live fields atomically.
// Uses the 'refresh' request slot so concurrent calls self-cancel.
async function refreshDetails() {
  const deviceId = normalizeDeviceIdParam(route.params.id)
  if (!deviceId || !device.value) return

  const controller = requests.begin('refresh')
  try {
    const resp = await apiService.getDeviceDetails(deviceId, { signal: controller.signal })
    if (!requests.isCurrent('refresh', controller) || normalizeDeviceIdParam(route.params.id) !== deviceId) return
    const data = resp.data
    // Atomically update all live metric fields from the single authoritative response.
    device.value = {
      ...device.value,
      status:           data.status,
      quality:          data.quality,
      latency_ms:       data.latency_ms,
      packet_loss_pct:  data.packet_loss_pct,
      jitter_ms:        data.jitter_ms,
      last_checked_at:  data.last_checked_at,
      last_up_at:         data.last_up_at,
      last_down_at:       data.last_down_at,
      last_degraded_at:   data.last_degraded_at,
      last_flickering_at: data.last_flickering_at,
      one_before:       data.one_before,
      is_critical:      data.is_critical,
      notifications_muted:        data.notifications_muted,
      notifications_muted_always: data.notifications_muted_always,
      notifications_muted_until:  data.notifications_muted_until,
    }
    lastUpdatedAt.value = Date.now()
    refreshError.value = null
  } catch (err) {
    if (isAbortError(err) || !requests.isCurrent('refresh', controller)) return
    refreshError.value = translateApiError(err, t('common.error'))
  } finally {
    if (requests.isCurrent('refresh', controller)) {
      refreshing.value = false
    }
    requests.clear('refresh', controller)
  }
}

function handleManualRefresh() {
  refreshError.value = null
  refreshing.value = true
  refreshDetails()
  if (device.value?.id) {
    loadRecentIncidents(device.value.id)
    loadBehaviorSummary(device.value.id)
  }
}

// ── Polling ──────────────────────────────────────────────────────────────────
function startPolling() {
  stopPolling()
  snapshotTimer = setInterval(refreshDetails, POLL_INTERVAL_MS)
}

function stopPolling() {
  if (snapshotTimer) {
    clearInterval(snapshotTimer)
    snapshotTimer = null
  }
}

function startPanelRefresh() {
  stopPanelRefresh()
  panelRefreshTimer = setInterval(() => {
    if (!grafanaPanelsHovered.value) {
      grafanaPanelRefreshNonce.value++
      if (device.value?.id) loadBehaviorSummary(device.value.id)
    }
  }, PANEL_REFRESH_INTERVAL_MS)
}

function stopPanelRefresh() {
  if (panelRefreshTimer) {
    clearInterval(panelRefreshTimer)
    panelRefreshTimer = null
  }
}

// ── Tab visibility ────────────────────────────────────────────────────────────
function onVisibilityChange() {
  if (document.visibilityState === 'visible') {
    refreshDetails()
    startPolling()
    if (embedReady.value && appliedGrafanaRange.value.mode === 'relative') startPanelRefresh()
  } else {
    stopPolling()
    stopPanelRefresh()
  }
}

// ── Live status/quality from WebSocket ──────────────────────────────────────
// deviceStatusMap and deviceQualityMap are updated by the WebSocket handler
// on every device_status_change message.  The page must subscribe to the
// device's dashboard (see subscribeToDeviceDashboard) so these maps are kept
// current.  On any status change we apply the new values immediately for
// responsiveness, then fire a background refreshDetails to pick up the updated
// latency/loss/jitter/last_checked_at atomically.
const dashboardStore = useDashboardStore()
const { deviceStatusMap, deviceQualityMap, deviceStatusSeq } = storeToRefs(dashboardStore)

// Monotonic counter: increments on every WS update for this device, regardless
// of whether the status value itself changed. Watching the counter (not the
// value) guarantees the page syncs even when deviceStatusMap[id] was already
// 'FLICKERING' but device.value.status was stale (e.g. after a reconnect that
// missed the recovery WS message).
const wsUpdateSeq = computed(() => {
  const id = Number(device.value?.id)
  return id ? (deviceStatusSeq.value[id] || 0) : 0
})

watch(wsUpdateSeq, () => {
  const id = Number(device.value?.id)
  if (!id || !device.value) return
  const newStatus = deviceStatusMap.value[id]
  const newQuality = deviceQualityMap.value[id]
  if (!newStatus) return
  device.value = {
    ...device.value,
    status: newStatus,
    ...(newQuality ? { quality: newQuality } : {}),
  }
  refreshDetails()
})
// ────────────────────────────────────────────────────────────────────────────

const grafanaInsightsDashboardUid = import.meta.env.VITE_GRAFANA_DEVICE_INSIGHTS_UID || 'device-insights'
// VITE_GRAFANA_BASE_URL must be explicit to avoid broken Grafana links.
const grafanaBaseUrl = import.meta.env.VITE_GRAFANA_BASE_URL
  ? import.meta.env.VITE_GRAFANA_BASE_URL.replace(/\/$/, '')
  : ''
const grafanaEmbedsEnabled = import.meta.env.VITE_GRAFANA_DEVICE_INSIGHTS_ENABLED === 'true' && Boolean(grafanaBaseUrl)

const grafanaRelativeUnits = [
  { value: 'm', label: 'דקות' },
  { value: 'h', label: 'שעות' },
  { value: 'd', label: 'ימים' },
  { value: 'w', label: 'שבועות' },
  { value: 'M', label: 'חודשים' },
]
const relativeRangeValue = ref(24)
const relativeRangeUnit = ref('h')
const absoluteRangeFrom = ref(toDateTimeLocalValue(Date.now() - (24 * 60 * 60 * 1000)))
const absoluteRangeUntil = ref(toDateTimeLocalValue(Date.now()))
const appliedGrafanaRange = ref({
  mode: 'relative',
  from: 'now-24h',
  to: 'now',
  value: 24,
  unit: 'h',
})
const grafanaRangeError = ref(null)

// Embed state — managed separately from the details refresh so that
// snapshot refreshes never reload the Grafana iframe.
const embedReady = ref(false)
const embedError = ref(null)
const embedNotConfigured = ref(false)
// Stable keys: set once per device load; never change on details refresh.
const embedTargetId = ref(null)
const embedTargetIP = ref(null)
const grafanaPanelRefreshNonce = ref(0) // incremented every 30 s (paused on hover)
const grafanaPanelsHovered = ref(false)
const PANEL_REFRESH_INTERVAL_MS = 5 * 60_000

const statusText = computed(() => {
  const status = String(device.value?.status || 'UNKNOWN').toUpperCase()
  const key = status === 'UP' || status === 'DOWN' || status === 'FLICKERING' ? status.toLowerCase() : 'unknown'
  return t(`common.status.${key}`)
})

const statusClass = computed(() => {
  switch (device.value?.status) {
    case 'UP': return 'bg-status-up'
    case 'DOWN': return 'bg-status-down'
    case 'FLICKERING': return 'bg-status-flickering'
    default: return 'bg-gray-500'
  }
})

const statusTextClass = computed(() => {
  switch (device.value?.status) {
    case 'UP': return 'text-green-400'
    case 'DOWN': return 'text-red-400'
    case 'FLICKERING': return 'text-amber-400'
    default: return 'text-gray-400'
  }
})

const deviceTypeKey = computed(() => {
  const raw = device.value?.type || 'Router'
  const normalized = raw.replace(/\s+/g, '').toLowerCase()
  return normalized === 'enddevice' ? 'endDevice' : normalized
})

// device is now the single authoritative source — no separate targetSnapshot.
const displayIP = computed(() => device.value?.ip || '-')
const displayLatency = computed(() => {
  if (device.value?.status === 'DOWN') return 'לא ידוע'
  const v = device.value?.latency_ms
  return v == null ? '-' : `${v}ms`
})
const displayLoss = computed(() => {
  const v = device.value?.packet_loss_pct
  return v == null ? '-' : `${Number(v).toFixed(1)}%`
})
const displayJitter = computed(() => {
  if (device.value?.status === 'DOWN') return 'לא ידוע'
  const v = device.value?.jitter_ms
  return v == null ? '-' : `${v}ms`
})
const latencyColorClass = computed(() => {
  if (device.value?.status === 'DOWN') return 'text-red-400'
  const v = device.value?.latency_ms
  if (v == null) return ''
  if (v <= 100) return 'text-green-400'
  if (v <= 300) return 'text-amber-400'
  return 'text-red-400'
})
const lossColorClass = computed(() => {
  const v = device.value?.packet_loss_pct
  if (v == null) return ''
  if (v === 0) return 'text-green-400'
  if (v < 20) return 'text-amber-400'
  return 'text-red-400'
})
const jitterColorClass = computed(() => {
  if (device.value?.status === 'DOWN') return 'text-red-400'
  const v = device.value?.jitter_ms
  if (v == null) return ''
  if (v < 100) return 'text-green-400'
  if (v < 250) return 'text-amber-400'
  return 'text-red-400'
})
const displayQuality = computed(() => {
  const quality = String(device.value?.quality ?? 'UNKNOWN').toUpperCase()
  if (quality === 'GOOD' || quality === 'DEGRADED' || quality === 'BAD' || quality === 'UNKNOWN') return quality
  return 'UNKNOWN'
})
const displayQualityText = computed(() => t(`device.qualityLevels.${displayQuality.value.toLowerCase()}`))
const qualityIndicatorClass = computed(() => {
  switch (displayQuality.value) {
    case 'BAD': return 'device-quality-indicator-bad'
    case 'DEGRADED': return 'device-quality-indicator-degraded'
    case 'UNKNOWN': return 'device-quality-indicator-unknown'
    default: return 'device-quality-indicator-good'
  }
})

// Real backend thresholds (config.yaml: loss_pct/bad_loss_pct, jitter_ms/bad_jitter_ms).
// Latency has no fixed-ms threshold server-side (it's judged by drift % against a
// rolling window average), so we only surface it as context, not a pass/fail cutoff.
const QUALITY_LOSS_DEGRADED_PCT = 20
const QUALITY_LOSS_BAD_PCT = 50
const QUALITY_JITTER_DEGRADED_MS = 100
const QUALITY_JITTER_BAD_MS = 250

const qualityExplanationText = computed(() => {
  const status = normalizedStatus.value
  if (status === 'DOWN') {
    return 'המכשיר מנותק - לכן האיכות תמיד מוצגת כ"גרועה", ללא קשר למדדים.'
  }

  const lines = []
  if (status === 'FLICKERING') {
    lines.push('המכשיר לא יציב - לכן האיכות המוצגת מוגבלת ל"ירודה" לכל היותר, גם אם המדדים תקינים.')
  }

  const loss = device.value?.packet_loss_pct
  if (loss != null) {
    const lossNum = Number(loss)
    if (lossNum >= QUALITY_LOSS_BAD_PCT) lines.push(`אובדן חבילות ${lossNum.toFixed(1)}% - מעל סף ${QUALITY_LOSS_BAD_PCT}% (גורם ל"גרועה")`)
    else if (lossNum >= QUALITY_LOSS_DEGRADED_PCT) lines.push(`אובדן חבילות ${lossNum.toFixed(1)}% - מעל סף ${QUALITY_LOSS_DEGRADED_PCT}% (גורם ל"ירודה")`)
    else lines.push(`אובדן חבילות ${lossNum.toFixed(1)}% - תקין (מתחת ל-${QUALITY_LOSS_DEGRADED_PCT}%)`)
  }

  const jitter = device.value?.jitter_ms
  if (jitter != null) {
    if (jitter >= QUALITY_JITTER_BAD_MS) lines.push(`ג'יטר ${jitter}ms - מעל סף ${QUALITY_JITTER_BAD_MS}ms (גורם ל"גרועה")`)
    else if (jitter >= QUALITY_JITTER_DEGRADED_MS) lines.push(`ג'יטר ${jitter}ms - מעל סף ${QUALITY_JITTER_DEGRADED_MS}ms (גורם ל"ירודה")`)
    else lines.push(`ג'יטר ${jitter}ms - תקין (מתחת ל-${QUALITY_JITTER_DEGRADED_MS}ms)`)
  }

  const latency = device.value?.latency_ms
  if (latency != null) {
    lines.push(`זמן הלוך-חזור נוכחי: ${latency}ms`)
  }

  lines.push('* האיכות מחושבת לפי ממוצע ומגמה על פני מספר הבדיקות האחרונות, לא רק לפי הרגע הנוכחי.')
  return lines.join('\n')
})
const displayLastChecked = computed(() => formatRelativeTime(device.value?.last_checked_at, now.value, ''))
const displayLastCheckedAbsolute = computed(() => formatDateTime24(device.value?.last_checked_at, '-'))
const displayLastPageUpdate = computed(() => formatRelativeTime(new Date(lastUpdatedAt.value), now.value, ''))
const isStale = computed(() => lastUpdatedAt.value > 0 && (now.value - lastUpdatedAt.value) > STALE_THRESHOLD_MS)
const isDegradedStatus = computed(() => {
  const status = String(device.value?.status || '').toUpperCase()
  return status === 'DOWN' || status === 'FLICKERING'
})
const activeOneBefore = computed(() => {
  if (!isDegradedStatus.value) return null

  const routeCandidate = routeOneBefore.value
  if (routeCandidate?.address) return routeCandidate

  const snapshotCandidate = device.value?.one_before
  if (snapshotCandidate?.address) return snapshotCandidate

  return null
})
const oneBeforeAddress = computed(() => activeOneBefore.value?.address || '')
const oneBeforeIsFlapping = computed(() => activeOneBefore.value?.is_flapping === true)
const oneBeforeIsMonitored = computed(() => activeOneBefore.value?.is_monitored === true)
const oneBeforeDeviceName = computed(() => activeOneBefore.value?.device_name || '')
const oneBeforeDeviceId = computed(() => activeOneBefore.value?.device_id ?? null)
const oneBeforeStatus = computed(() => {
  const status = String(activeOneBefore.value?.status || '').toUpperCase()
  return status || ''
})
const hostAddress = computed(() => {
  if (typeof window === 'undefined') return 'host'
  return window.location.hostname || 'host'
})
const routeOneBeforeAddress = computed(() => routeOneBefore.value?.address || '')
function oneBeforeStateText(meta) {
  if (meta?.isMonitored !== true && meta?.is_monitored !== true) return 'לא מנוטר'
  const status = String(meta?.status || '').toUpperCase()
  if (status === 'FLICKERING' || meta?.isFlapping === true || meta?.is_flapping === true) return 'לא יציב'
  if (status === 'DOWN') return 'לא פעיל'
  if (status === 'UP') return 'פעיל ויציב'
  return 'מצב לא ידוע'
}

function oneBeforeStateClass(meta) {
  if (meta?.isMonitored !== true && meta?.is_monitored !== true) return 'route-hop-pill-neutral'
  const status = String(meta?.status || '').toUpperCase()
  if (status === 'FLICKERING' || meta?.isFlapping === true || meta?.is_flapping === true) return 'route-hop-pill-warn'
  if (status === 'DOWN') return 'route-hop-pill-down'
  if (status === 'UP') return 'route-hop-pill-ok'
  return 'route-hop-pill-neutral'
}

const routeHops = computed(() => {
  const currentStatus = String(device.value?.status || '').toUpperCase()
  const isDeviceDown = currentStatus === 'DOWN'
  const canShowOneBeforeInRoute = currentStatus === 'DOWN' || currentStatus === 'FLICKERING'
  const hops = [
    { key: 'host', label: 'מקור', address: hostAddress.value, isOneBefore: false, isMonitored: false, deviceName: '', status: '', isFlapping: false },
  ]

  const tracedHopsRaw = Array.isArray(routeTrace.value) ? routeTrace.value : []
  const tracedHopDetailsRaw = Array.isArray(routeHopDetails.value) ? routeHopDetails.value : []
  let tracedHops = tracedHopsRaw
  let tracedHopDetails = tracedHopDetailsRaw
  if (isDeviceDown && displayIP.value) {
    const destinationIndex = tracedHopsRaw.indexOf(displayIP.value)
    if (destinationIndex >= 0) {
      tracedHops = tracedHopsRaw.slice(0, destinationIndex)
      tracedHopDetails = tracedHopDetailsRaw.slice(0, destinationIndex)
    }
  }

  if (tracedHops.length > 0) {
    tracedHops.forEach((address, index) => {
      const detail = tracedHopDetails[index] && typeof tracedHopDetails[index] === 'object'
        ? tracedHopDetails[index]
        : {}
      const isMonitored = detail.is_monitored === true
      const deviceName = isMonitored ? String(detail.device_name || '') : ''
      const deviceId = isMonitored && detail.device_id ? detail.device_id : null
      const hopStatus = String(detail.status || '').toUpperCase()
      const hopIsFlapping = detail.is_flapping === true || hopStatus === 'FLICKERING'
      const isOneBefore = canShowOneBeforeInRoute &&
        routeOneBeforeAddress.value &&
        address === routeOneBeforeAddress.value
      hops.push({
        key: `trace-${index}-${address}`,
        label: isOneBefore ? 'כתובת לפני נפילה' : `קפיצה ${index + 1}`,
        address,
        isOneBefore,
        isMonitored,
        deviceName,
        deviceId,
        status: hopStatus,
        isFlapping: hopIsFlapping
      })
    })

    const hasTargetInTrace = displayIP.value && tracedHops.includes(displayIP.value)
    if (!isDeviceDown && !hasTargetInTrace && displayIP.value) {
      hops.push({ key: 'target-fallback', label: 'התקן', address: displayIP.value, isOneBefore: false, isMonitored: false, deviceName: '', status: '', isFlapping: false })
    }
    return hops
  }

  if (canShowOneBeforeInRoute && routeOneBeforeAddress.value) {
    hops.push({
      key: 'one-before-fallback',
      label: 'כתובת לפני נפילה',
      address: routeOneBeforeAddress.value,
      isOneBefore: true,
      isMonitored: oneBeforeIsMonitored.value,
      deviceName: oneBeforeDeviceName.value,
      deviceId: routeOneBefore.value?.device_id ?? null,
      status: oneBeforeStatus.value,
      isFlapping: oneBeforeIsFlapping.value
    })
  }

  if (!isDeviceDown) {
    hops.push({ key: 'target', label: 'התקן', address: displayIP.value || '-', isOneBefore: false, isMonitored: false, deviceName: '', status: '', isFlapping: false })
  }
  return hops
})
const displayLastUp = computed(() => {
  const ts = device.value?.last_up_at
  return formatDateTime24(ts, 'אף פעם')
})
function elapsedDurationText(ts) {
  if (!ts) return ''
  const ms = new Date(ts).getTime()
  if (!Number.isFinite(ms)) return ''
  const totalSeconds = Math.max(0, Math.round((now.value - ms) / 1000))
  return formatDuration(totalSeconds)
}
function remainingDurationText(ts) {
  if (!ts) return ''
  const ms = new Date(ts).getTime()
  if (!Number.isFinite(ms)) return ''
  const totalSeconds = Math.max(0, Math.round((ms - now.value) / 1000))
  return formatDuration(totalSeconds)
}
const muteStatusText = computed(() => {
  if (!device.value?.notifications_muted) return ''
  if (device.value?.notifications_muted_always || !device.value?.notifications_muted_until) return 'מושתק לתמיד'
  const remaining = remainingDurationText(device.value.notifications_muted_until)
  const untilText = formatDateTime24(device.value.notifications_muted_until, '')
  return remaining ? `מושתק עד ${untilText} (עוד ${remaining})` : `מושתק עד ${untilText}`
})
const displayLastUpElapsed = computed(() => elapsedDurationText(device.value?.last_up_at))
const lastDownTs = computed(() => (
  // When UP, prefer last_degraded_at (most recent DOWN or FLICKERING transition).
  // When FLICKERING, fall back to last_down_at (the card shows the last DOWN event).
  normalizedStatus.value === 'UP'
    ? (device.value?.last_degraded_at ?? device.value?.last_down_at)
    : device.value?.last_down_at
))
const displayLastDown = computed(() => formatDateTime24(lastDownTs.value, 'אף פעם'))
const displayLastDownElapsed = computed(() => elapsedDurationText(lastDownTs.value))
const displayLastFlickering = computed(() => formatDateTime24(device.value?.last_flickering_at, 'אף פעם'))
const displayLastFlickeringElapsed = computed(() => elapsedDurationText(device.value?.last_flickering_at))
const normalizedStatus = computed(() => String(device.value?.status || '').toUpperCase())
const showLastUpInfo = computed(() => normalizedStatus.value === 'DOWN' || normalizedStatus.value === 'FLICKERING')
const showLastDownInfo = computed(() => normalizedStatus.value === 'UP' || normalizedStatus.value === 'FLICKERING')
const showLastFlickeringInfo = computed(() => normalizedStatus.value === 'UP' || normalizedStatus.value === 'DOWN')
const showLastTransitionInfo = computed(() => showLastUpInfo.value || showLastDownInfo.value)
const metricsGridCols = computed(() => {
  const extra = (showLastUpInfo.value ? 1 : 0) + (showLastDownInfo.value ? 1 : 0) + (showLastFlickeringInfo.value ? 1 : 0)
  if (extra === 2) return 'grid-cols-2 sm:grid-cols-4 md:grid-cols-7'
  if (extra === 1) return 'grid-cols-2 sm:grid-cols-3 md:grid-cols-6'
  return 'grid-cols-2 sm:grid-cols-3 md:grid-cols-5'
})
const recentIncidents = computed(() => {
  return recentIncidentRows.value
    .slice()
    .sort((a, b) => new Date(b?.started_at || 0).getTime() - new Date(a?.started_at || 0).getTime())
    .slice(0, 5)
    .map((incident, index) => {
      const status = String(incident?.status || '').toUpperCase()
      const startedAt = incident?.started_at || null
      const endedAt = incident?.ended_at || null
      return {
        key: `${startedAt || 'unknown'}-${status}-${index}`,
        status,
        label: status === 'DOWN' ? 'לא מקוון' : 'לא יציב',
        started: formatDateTime24(startedAt, '-'),
        ended: formatDateTime24(endedAt, '-'),
        duration: formatDuration(incident?.duration_seconds),
        isOpen: incident?.is_open === true || !endedAt,
      }
    })
})
const problemPeriodCount = computed(() => recentIncidentRows.value.length)
const longestProblemDuration = computed(() => {
  const longestSeconds = recentIncidentRows.value.reduce(
    (longest, incident) => Math.max(longest, Number(incident?.duration_seconds) || 0),
    0
  )
  return formatDuration(longestSeconds)
})
const averageProblemDuration = computed(() => {
  const rows = recentIncidentRows.value
  if (rows.length === 0) return formatDuration(0)
  const totalSeconds = rows.reduce((sum, incident) => sum + (Number(incident?.duration_seconds) || 0), 0)
  return formatDuration(totalSeconds / rows.length)
})
// "Recovery" = the device actually came back UP (excludes the still-open incident, if any),
// since an incident with no end has no recovery time to measure yet.
const recoveredIncidentRows = computed(() => (
  recentIncidentRows.value.filter(incident => incident?.is_open !== true && incident?.ended_at)
))
const averageRecoveryDuration = computed(() => {
  const rows = recoveredIncidentRows.value
  if (rows.length === 0) return '-'
  const totalSeconds = rows.reduce((sum, incident) => sum + (Number(incident?.duration_seconds) || 0), 0)
  return formatDuration(totalSeconds / rows.length)
})
const lastRecoveryDuration = computed(() => {
  const rows = recoveredIncidentRows.value
  if (rows.length === 0) return '-'
  const latest = rows.reduce((newest, incident) => (
    new Date(incident?.ended_at || 0).getTime() > new Date(newest?.ended_at || 0).getTime() ? incident : newest
  ))
  return formatDuration(latest?.duration_seconds)
})

// ── 24h behaviour summary (one-sentence verbal description) ──────────────────
// Built client-side from the /analytics/device/:id/summary aggregate so the
// Hebrew phrasing lives alongside the rest of the page's copy.
function formatAvailabilityPct(fraction) {
  const pct = fraction * 100
  if (pct >= 99.95) return '100%'
  return `${pct.toFixed(1)}%`
}

function problemPeriodsText(count) {
  if (count === 1) return 'תקופת בעיה אחת'
  return `${count} תקופות בעיה`
}

// Joins clauses as natural Hebrew: "a, b, וc".
function joinHebrewClauses(parts) {
  if (parts.length <= 1) return parts[0] || ''
  return `${parts.slice(0, -1).join(', ')}, ו${parts[parts.length - 1]}`
}

// Joins hour labels as Hebrew: "03:00 ו-14:00".
function joinHourLabels(labels) {
  if (labels.length <= 1) return labels[0] || ''
  return `${labels.slice(0, -1).join(', ')} ו-${labels[labels.length - 1]}`
}

// problemHourLabels distributes each incident's duration across the local
// hours-of-day it spans, then returns the one or two hours that dominate the
// problem time — but only when they form a real concentration (≥50% of the
// total). When problems are spread evenly across the day it returns [], so the
// sentence stays quiet rather than naming an arbitrary hour. Date.now() is read
// untracked so an open incident's growing tail never re-runs this every second.
const problemHourLabels = computed(() => {
  const rows = recentIncidentRows.value
  if (!Array.isArray(rows) || rows.length === 0) return []

  const nowMs = Date.now()
  const hourSeconds = new Array(24).fill(0)
  let total = 0

  for (const inc of rows) {
    const startMs = Date.parse(inc?.started_at)
    if (Number.isNaN(startMs)) continue
    let endMs = inc?.ended_at ? Date.parse(inc.ended_at) : nowMs
    if (Number.isNaN(endMs)) endMs = nowMs

    // Zero/negative span (instantaneous blip): credit a nominal second to its hour.
    if (endMs <= startMs) {
      hourSeconds[new Date(startMs).getHours()] += 1
      total += 1
      continue
    }

    let cursor = startMs
    while (cursor < endMs) {
      const d = new Date(cursor)
      const boundary = new Date(d)
      boundary.setMinutes(60, 0, 0) // start of the next local hour
      const sliceEnd = Math.min(endMs, boundary.getTime())
      const secs = (sliceEnd - cursor) / 1000
      hourSeconds[d.getHours()] += secs
      total += secs
      cursor = sliceEnd
    }
  }

  if (total <= 0) return []

  const ranked = hourSeconds
    .map((s, h) => ({ s, h }))
    .filter(o => o.s > 0)
    .sort((a, b) => b.s - a.s)
  if (ranked.length === 0) return []

  const selected = [ranked[0]]
  if (ranked[1] && ranked[1].s >= 0.6 * ranked[0].s) selected.push(ranked[1])

  const share = selected.reduce((sum, o) => sum + o.s, 0) / total
  if (share < 0.5) return []

  return selected
    .map(o => o.h)
    .sort((a, b) => a - b)
    .map(h => `${String(h).padStart(2, '0')}:00`)
})

// good/warn/bad/neutral — drives the accent colour and icon. A live DOWN status
// always reads as bad regardless of the 24h average.
const behaviorTone = computed(() => {
  const availPct = Number(summary24h.value?.availability_pct)
  if (!summary24h.value || summary24h.value.availability_pct == null || !Number.isFinite(availPct)) return 'neutral'
  if (normalizedStatus.value === 'DOWN') return 'bad'
  const count = recentIncidentRows.value.length
  if (availPct >= 99.9 && count === 0) return 'good'
  if (availPct >= 99) return 'good'
  if (availPct >= 95) return 'warn'
  return 'bad'
})

const behaviorIcon = computed(() => {
  switch (behaviorTone.value) {
    case 'good': return '✓'
    case 'warn': return '⚠'
    case 'bad': return '✕'
    default: return 'ℹ'
  }
})

const behaviorSummary = computed(() => {
  const s = summary24h.value
  if (!s) return ''

  const availPct = Number(s.availability_pct)
  if (s.availability_pct == null || !Number.isFinite(availPct) || availPct < 0) {
    return 'אין מספיק נתונים כדי לתאר את התנהגות המכשיר ב-24 השעות האחרונות.'
  }

  // Incidents come from recentIncidentRows — already loaded for the incidents table.
  const rows = recentIncidentRows.value
  const count = rows.length
  const longestSeconds = rows.reduce((max, inc) => Math.max(max, Number(inc?.duration_seconds) || 0), 0)

  let lead, leadColor
  if (availPct >= 99.9 && count === 0) { lead = 'היה יציב ופעיל לחלוטין'; leadColor = '#86efac' }
  else if (availPct >= 99) { lead = 'היה יציב ברובו'; leadColor = '#a3e635' }
  else if (availPct >= 95) { lead = 'חווה מספר תקלות נקודתיות'; leadColor = '#facc15' }
  else if (availPct >= 80) { lead = 'חווה בעיות חוזרות'; leadColor = '#fb923c' }
  else { lead = 'סבל מחוסר זמינות משמעותי'; leadColor = '#fca5a5' }

  let availColor
  if (availPct >= 99.9) availColor = '#86efac'
  else if (availPct >= 99) availColor = '#a3e635'
  else if (availPct >= 95) availColor = '#facc15'
  else if (availPct >= 80) availColor = '#fb923c'
  else availColor = '#fca5a5'

  let periodsHtml
  if (count === 0) {
    periodsHtml = `<span style="color:#86efac">ללא תקופות בעיה</span>`
  } else {
    const hours = problemHourLabels.value
    const hoursText = hours.length ? `, בעיקר סביב ${joinHourLabels(hours)}` : ''
    periodsHtml = `<span style="color:#fca5a5">עם <b>${problemPeriodsText(count)}</b> (הארוכה ביותר <b>${formatDuration(longestSeconds)}</b>)</span>${hoursText}`
  }

  const avgRtt = Number(s.avg_rtt_ms)
  const roundedRtt = Math.round(avgRtt)
  let rttHtml = ''
  if (s.avg_rtt_ms != null && Number.isFinite(avgRtt) && roundedRtt > 0) {
    const rttColor = roundedRtt < 50 ? '#86efac' : roundedRtt < 150 ? '#facc15' : '#fca5a5'
    rttHtml = `בזמן הלוך-חזור ממוצע של <span style="color:${rttColor}"><b>${roundedRtt}ms</b></span>`
  }

  let nowHtml = ''
  if (normalizedStatus.value === 'DOWN') nowHtml = ` - וכרגע <span style="color:#fca5a5">אינו זמין</span>`
  else if (normalizedStatus.value === 'FLICKERING') nowHtml = ` - וכרגע <span style="color:#facc15">אינו יציב</span>`

  const detailParts = [periodsHtml]
  if (rttHtml) detailParts.push(rttHtml)
  const detailHtml = detailParts.length <= 1
    ? (detailParts[0] || '')
    : `${detailParts.slice(0, -1).join(', ')}, ו${detailParts[detailParts.length - 1]}`

  return `ב-24 השעות האחרונות המכשיר <span style="color:${leadColor}">${lead}</span> (זמינות <span style="color:${availColor}"><b>${formatAvailabilityPct(availPct / 100)}</b></span>), ${detailHtml}${nowHtml}.`
})

function toDateTimeLocalValue(value) {
  const date = new Date(value)
  if (Number.isNaN(date.getTime())) return ''
  const pad = (part) => String(part).padStart(2, '0')
  return [
    date.getFullYear(),
    '-',
    pad(date.getMonth() + 1),
    '-',
    pad(date.getDate()),
    'T',
    pad(date.getHours()),
    ':',
    pad(date.getMinutes()),
  ].join('')
}

function applyRelativeGrafanaRange() {
  const value = Number(relativeRangeValue.value)
  const validUnit = grafanaRelativeUnits.some((unit) => unit.value === relativeRangeUnit.value)
  if (!Number.isInteger(value) || value < 1 || value > 9999 || !validUnit) {
    grafanaRangeError.value = 'יש להזין מספר שלם בין 1 ל-9999'
    return
  }

  grafanaRangeError.value = null
  appliedGrafanaRange.value = {
    mode: 'relative',
    from: `now-${value}${relativeRangeUnit.value}`,
    to: 'now',
    value,
    unit: relativeRangeUnit.value,
  }
  if (embedReady.value) startPanelRefresh()
}

function applyAbsoluteGrafanaRange() {
  const from = new Date(absoluteRangeFrom.value).getTime()
  const until = new Date(absoluteRangeUntil.value).getTime()
  if (!Number.isFinite(from) || !Number.isFinite(until)) {
    grafanaRangeError.value = 'יש לבחור תאריך ושעה התחלתיים וסופיים'
    return
  }
  if (from >= until) {
    grafanaRangeError.value = 'תאריך ההתחלה חייב להיות מוקדם מתאריך הסיום'
    return
  }

  grafanaRangeError.value = null
  stopPanelRefresh()
  appliedGrafanaRange.value = {
    mode: 'absolute',
    from: String(from),
    to: String(until),
    fromLocal: absoluteRangeFrom.value,
    untilLocal: absoluteRangeUntil.value,
  }
}

const activeGrafanaRangeLabel = computed(() => {
  const range = appliedGrafanaRange.value
  if (range.mode === 'relative') {
    const unit = grafanaRelativeUnits.find((candidate) => candidate.value === range.unit)
    return `${range.value} ${unit?.label || ''}`
  }
  return `${range.fromLocal.replace('T', ' ')} – ${range.untilLocal.replace('T', ' ')}`
})

const grafanaRangeParams = computed(() => ({
  from: appliedGrafanaRange.value.from,
  to: appliedGrafanaRange.value.to,
}))

function formatDuration(value) {
  const totalSeconds = Math.max(0, Math.round(Number(value) || 0))
  if (totalSeconds < 60) return `${totalSeconds} שנ׳`

  const days = Math.floor(totalSeconds / 86400)
  const hours = Math.floor((totalSeconds % 86400) / 3600)
  const minutes = Math.floor((totalSeconds % 3600) / 60)
  const seconds = totalSeconds % 60
  const parts = []
  if (days) parts.push(`${days} ימים`)
  if (hours) parts.push(`${hours} ש׳`)
  if (minutes) parts.push(`${minutes} דק׳`)
  if (!days && !hours && seconds) parts.push(`${seconds} שנ׳`)
  return parts.slice(0, 2).join(' ')
}

// Device Insights: secured same-origin d-solo embeds avoid the full Grafana shell.
// The panel URLs stay stable for a target; snapshot refreshes do not reload them.
const grafanaPanelUrls = computed(() => {
  const tid = embedTargetId.value
  const ip = embedTargetIP.value
  if (!tid || !ip || !grafanaBaseUrl) return []
  const base = `${grafanaBaseUrl}/d-solo/${grafanaInsightsDashboardUid}/device-insights`
  const build = (id, title, height = 220, wide = false) => {
    const params = new URLSearchParams({
      orgId: '1',
      from: grafanaRangeParams.value.from,
      to: grafanaRangeParams.value.to,
      timezone: Intl.DateTimeFormat().resolvedOptions().timeZone || 'browser',
      theme: 'dark',
      panelId: String(id),
      [`var-ip`]: String(ip),
    })
    if (appliedGrafanaRange.value.mode === 'relative') {
      params.set('_r', String(grafanaPanelRefreshNonce.value))
    }
    return { id, title, height, wide, url: `${base}?${params.toString()}` }
  }
  return [
    build(1, 'היסטוריית חיבור', 260, true),
    build(3, 'אחוז זמן פעילות', 165),
    build(7, 'זמן פעילות', 165),
    build(8, 'זמן חוסר פעילות', 165),
    build(15, 'זמן חוסר יציבות', 165),
    build(5, 'זמן תגובה ממוצע', 165),
    build(6, 'שיא אובדן תגובות', 165),
    build(9, 'זמן תגובה', 330, true),
    build(10, 'אובדן תגובות', 330, true),
  ]
})

const grafanaDeviceDashboardUrl = computed(() => {
  const ip = embedTargetIP.value || device.value?.ip
  if (!grafanaBaseUrl || !ip) return grafanaBaseUrl

  const params = new URLSearchParams({
    orgId: '1',
    from: grafanaRangeParams.value.from,
    to: grafanaRangeParams.value.to,
    timezone: Intl.DateTimeFormat().resolvedOptions().timeZone || 'browser',
    theme: 'dark',
    [`var-ip`]: String(ip),
  })
  if (appliedGrafanaRange.value.mode === 'relative') {
    params.set('refresh', '30s')
  }
  return `${grafanaBaseUrl}/d/${grafanaInsightsDashboardUid}/device-insights?${params.toString()}`
})

// The bootstrap issues the short-lived cookie required by the same-origin
// /grafana proxy before any iframe is mounted.
async function bootstrapGrafanaEmbed(targetId, targetIP) {
  if (!targetId || !targetIP || !grafanaEmbedsEnabled) return
  embedReady.value = false
  embedError.value = null
  embedNotConfigured.value = false
  embedTargetId.value = null
  embedTargetIP.value = null
  try {
    await apiService.bootstrapGrafanaEmbed(targetId)
    embedTargetId.value = targetId
    embedTargetIP.value = targetIP
    embedReady.value = true
    if (appliedGrafanaRange.value.mode === 'relative') startPanelRefresh()
  } catch (err) {
    const status = err?.response?.status
    if (status === 403) {
      embedError.value = 'גישה נדחית לנתוני התקן זה'
    } else if (status === 501) {
      // Grafana not configured — hide embed section gracefully
      embedNotConfigured.value = true
    } else {
      embedError.value = 'שגיאה בטעינת מדדי Grafana'
    }
  }
}

function goBack() {
  const dashboardId = device.value?.dashboard_id
  if (dashboardId) {
    router.push(`/panel/${dashboardId}`)
  } else if (window.history.length > 1) {
    router.back()
  } else {
    router.push('/dashboard')
  }
}

async function loadRecentIncidents(deviceId) {
  if (!deviceId) {
    recentIncidentRows.value = []
    incidentsError.value = null
    return
  }

  const controller = requests.begin('incidents')
  const to = new Date()
  const from = new Date(to.getTime() - INCIDENT_LOOKBACK_MS)
  try {
    incidentsLoading.value = true
    incidentsError.value = null
    const response = await apiService.getDeviceAnalyticsTimeseries({
      device_id: deviceId,
      from: from.toISOString(),
      to: to.toISOString(),
      timezone: Intl.DateTimeFormat().resolvedOptions().timeZone || 'UTC',
    }, { signal: controller.signal })
    if (!requests.isCurrent('incidents', controller)) return
    recentIncidentRows.value = Array.isArray(response.data?.incidents)
      ? response.data.incidents
      : []
  } catch (err) {
    if (isAbortError(err) || !requests.isCurrent('incidents', controller)) return
    incidentsError.value = translateApiError(err, 'שגיאה בטעינת תקופות הבעיה')
  } finally {
    if (requests.isCurrent('incidents', controller)) {
      incidentsLoading.value = false
    }
    requests.clear('incidents', controller)
  }
}

// Fetches the 24h aggregate summary used to build the one-sentence behaviour
// description. Best-effort: on failure the summary strip is simply hidden.
async function loadBehaviorSummary(deviceId) {
  if (!deviceId) {
    summary24h.value = null
    return
  }

  const controller = requests.begin('summary')
  try {
    summaryLoading.value = true
    const response = await apiService.getDevicePromSummary(deviceId, { signal: controller.signal })
    if (!requests.isCurrent('summary', controller)) return
    summary24h.value = response.data || null
  } catch (err) {
    if (isAbortError(err) || !requests.isCurrent('summary', controller)) return
    summary24h.value = null
  } finally {
    if (requests.isCurrent('summary', controller)) {
      summaryLoading.value = false
    }
    requests.clear('summary', controller)
  }
}

async function loadRoute(targetId) {
  if (!targetId) {
    routeTrace.value = []
    routeHopDetails.value = []
    routeOneBefore.value = null
    routeError.value = null
    return
  }

  const controller = requests.begin('route')
  try {
    routeLoading.value = true
    routeError.value = null
    const response = await apiService.getDeviceRoute(targetId, { signal: controller.signal })
    if (!requests.isCurrent('route', controller)) return
    routeTrace.value = Array.isArray(response.data?.hops) ? response.data.hops : []
    routeHopDetails.value = Array.isArray(response.data?.hop_details) ? response.data.hop_details : []
    routeOneBefore.value = response.data?.one_before && typeof response.data.one_before === 'object'
      ? response.data.one_before
      : null
  } catch (err) {
    if (isAbortError(err) || !requests.isCurrent('route', controller)) return
    routeError.value = translateApiError(err, 'שגיאה במעקב אחר הנתיב')
    routeTrace.value = []
    routeHopDetails.value = []
    routeOneBefore.value = null
  } finally {
    if (requests.isCurrent('route', controller)) {
      routeLoading.value = false
    }
    requests.clear('route', controller)
  }
}

function refreshRoute() {
  if (!device.value?.target_id) return
  loadRoute(device.value.target_id)
}

async function loadSiblings(ip, currentDeviceId) {
  if (!ip || ip === '-') {
    siblingDevices.value = []
    return
  }
  try {
    const resp = await apiService.getDevicesByIP(ip)
    siblingDevices.value = (resp.data || []).filter(d => d.id !== currentDeviceId)
  } catch {
    siblingDevices.value = []
  }
}

function normalizeDeviceIdParam(idParam) {
  const rawId = Array.isArray(idParam) ? idParam[0] : idParam
  return rawId == null ? '' : String(rawId)
}

// Whether `controller` is still the in-flight load this component cares
// about - i.e. no *newer* loadData() call has started since. Deliberately
// does NOT also re-check route.params.id: that's a reactive value updated by
// Vue Router as part of resolving a navigation, while the watcher below that
// actually calls loadData() for the new id only runs on the next reactivity
// flush - a brief window where route.params.id already points at the new
// device but the request tracked as 'current' is still the old one. Gating
// on that extra check could wrongly treat a genuinely-still-current request
// as stale in that window, leaving nothing left to ever flip loading back to
// false. requests.isCurrent() alone is a complete, timing-independent answer:
// it's only ever true for the single most recent begin('load') call.
function isCurrentLoadRequest(controller) {
  return requests.isCurrent('load', controller)
}

function requestCriticalToggle() {
  if (!device.value || criticalSaving.value) return

  pendingCriticalChange.value = {
    deviceId: device.value.id,
    deviceName: device.value.name,
    nextValue: !device.value.is_critical,
  }
}

function cancelCriticalToggle() {
  if (criticalSaving.value) return
  pendingCriticalChange.value = null
}

async function confirmCriticalToggle() {
  if (!device.value || !pendingCriticalChange.value) return

  const controller = requests.begin('critical')
  try {
    criticalSaving.value = true
    error.value = null
    await apiService.updateDevice(device.value.id, {
      name: device.value.name,
      ip: displayIP.value && displayIP.value !== '-' ? displayIP.value : device.value.ip,
      type: device.value.type,
      is_critical: pendingCriticalChange.value.nextValue,
    }, { signal: controller.signal })
    if (!requests.isCurrent('critical', controller)) return
    pendingCriticalChange.value = null
    await refreshDetails()
  } catch (err) {
    if (isAbortError(err) || !requests.isCurrent('critical', controller)) return
    error.value = translateApiError(err, t('common.error'))
  } finally {
    if (requests.isCurrent('critical', controller)) {
      criticalSaving.value = false
    }
    requests.clear('critical', controller)
  }
}

function startNoteEdit() {
  noteInput.value = device.value?.note || ''
  noteEditing.value = true
}

function cancelNoteEdit() {
  noteEditing.value = false
  noteInput.value = ''
}

async function saveNote() {
  if (!device.value || noteSaving.value) return
  const controller = requests.begin('note')
  try {
    noteSaving.value = true
    await apiService.updateDeviceNote(device.value.id, { note: noteInput.value.trim() }, { signal: controller.signal })
    if (!requests.isCurrent('note', controller)) return
    device.value = { ...device.value, note: noteInput.value.trim() || undefined }
    noteEditing.value = false
  } catch (err) {
    if (isAbortError(err) || !requests.isCurrent('note', controller)) return
  } finally {
    if (requests.isCurrent('note', controller)) noteSaving.value = false
    requests.clear('note', controller)
  }
}

function openDeviceEditDialog() {
  if (!device.value) return
  deviceEditError.value = null
  deviceEditState.value = {
    name: device.value.name || '',
    ip: device.value.ip || '',
    type: normalizeDeviceType(device.value.type),
  }
}

function closeDeviceEditDialog() {
  if (deviceEditSaving.value) return
  deviceEditError.value = null
  deviceEditState.value = null
}

async function saveDeviceEdit() {
  if (!device.value || !deviceEditState.value || deviceEditSaving.value) return
  const name = deviceEditState.value.name?.trim()
  const ip = deviceEditState.value.ip?.trim()
  if (!name || !ip) return
  const payload = {
    name,
    ip,
    type: normalizeDeviceType(deviceEditState.value.type),
    is_critical: Boolean(device.value.is_critical),
  }
  deviceEditSaving.value = true
  deviceEditError.value = null
  try {
    await apiService.updateDevice(device.value.id, payload)
    device.value = { ...device.value, ...payload }
    deviceEditState.value = null
    await refreshDetails()
  } catch (err) {
    deviceEditError.value = translateApiError(err, t('common.error'))
  } finally {
    deviceEditSaving.value = false
  }
}

async function requestMuteToggle() {
  if (!device.value || muteSaving.value) return

  if (device.value.notifications_muted === true) {
    await updateDeviceNotifications({
      notifications_muted: false,
    })
    return
  }

  mutePromptState.value = {
    deviceId: device.value.id,
    deviceName: device.value.name,
  }
}

function cancelMuteToggle() {
  if (muteSaving.value) return
  pendingMuteChange.value = null
}

function closeMutePrompt() {
  if (muteSaving.value) return
  mutePromptState.value = null
}

async function confirmMuteToggle(mode) {
  if (!device.value || !mutePromptState.value) return

  await updateDeviceNotifications(buildNotificationMutePayload(mode))
}

async function updateDeviceNotifications(payload) {
  if (!device.value) return
  const controller = requests.begin('mute')
  try {
    muteSaving.value = true
    error.value = null
    await apiService.updateDeviceNotifications(device.value.id, payload, { signal: controller.signal })
    if (!requests.isCurrent('mute', controller)) return
    pendingMuteChange.value = null
    mutePromptState.value = null
    await refreshDetails()
  } catch (err) {
    if (isAbortError(err) || !requests.isCurrent('mute', controller)) return
    error.value = translateApiError(err, t('common.error'))
  } finally {
    if (requests.isCurrent('mute', controller)) {
      muteSaving.value = false
    }
    requests.clear('mute', controller)
  }
}

// loadData is called on initial mount and on navigation to a new device.
// It shows the full-page loader, sets up the WS subscription, and kicks off
// a single automatic traceroute once the device details have arrived.
async function loadData(targetDeviceId = normalizeDeviceIdParam(route.params.id)) {
  targetDeviceId = normalizeDeviceIdParam(targetDeviceId)
  if (!targetDeviceId) {
    // Defensive: never leave the spinner up for a request that never
    // actually starts - nothing else would ever clear it.
    loading.value = false
    device.value = null
    return
  }

  const controller = requests.begin('load')
  requests.abort('refresh')
  requests.abort('route')
  requests.abort('incidents')
  requests.abort('summary')
  try {
    loading.value = true
    error.value = null
    refreshError.value = null
    // Clear the previous device immediately, before awaiting the new one's
    // response - otherwise, for as long as this fetch is in flight, stale
    // `device.value` (still the PREVIOUS device) is visible to refreshDetails()
    // and the WS-driven wsUpdateSeq watcher, both of which key off
    // device.value.id/route.params.id independently and could otherwise splice
    // the new device's live fields onto the old device's object.
    device.value = null
    routeTrace.value = []
    routeHopDetails.value = []
    routeOneBefore.value = null
    routeError.value = null
    recentIncidentRows.value = []
    incidentsError.value = null
    summary24h.value = null
    siblingDevices.value = []

    const resp = await apiService.getDeviceDetails(targetDeviceId, { signal: controller.signal })
    if (!isCurrentLoadRequest(controller)) return

    device.value = resp.data
    lastUpdatedAt.value = Date.now()

    subscribeToDeviceDashboard(resp.data?.dashboard_id ?? null)

    // Bootstrap Grafana embed once per device load (not on background refresh).
    // Authorization uses target_id, while dashboard filtering uses the IP label.
    // Embed state stays separate so refreshDetails() never reloads the iframe.
    if (resp.data?.target_id && resp.data?.ip) {
      bootstrapGrafanaEmbed(resp.data.target_id, resp.data.ip)
    }

    // Run traceroute automatically once after the page finishes loading.
    // loadRoute uses the 'route' request slot, so navigating to another device
    // (which calls requests.abort('route')) cancels this automatically.
    if (resp.data?.target_id) {
      loadRoute(resp.data.target_id)
    }

    if (resp.data?.id) {
      loadRecentIncidents(resp.data.id)
      loadBehaviorSummary(resp.data.id)
    }

    if (resp.data?.ip) {
      loadSiblings(resp.data.ip, resp.data.id)
    }
  } catch (err) {
    if (isAbortError(err) || !isCurrentLoadRequest(controller)) return
    error.value = translateApiError(err, t('common.error'))
  } finally {
    if (isCurrentLoadRequest(controller)) {
      loading.value = false
    }
    requests.clear('load', controller)
  }
}

watch(() => route.params.id, (nextDeviceId) => {
  // Unsubscribe from the previous device's dashboard before loading the next.
  subscribeToDeviceDashboard(null)
  stopPolling()
  stopPanelRefresh()
  // Reset embed state so the new device gets a fresh bootstrap.
  embedReady.value = false
  embedError.value = null
  embedNotConfigured.value = false
  embedTargetId.value = null
  embedTargetIP.value = null
  loadData(nextDeviceId).then(() => {
    if (document.visibilityState === 'visible') startPolling()
  })
})

onMounted(() => {
  loadData(route.params.id).then(() => {
    if (document.visibilityState === 'visible') startPolling()
  })
  clockTimer = setInterval(() => { now.value = Date.now() }, 1000)
  document.addEventListener('visibilitychange', onVisibilityChange)
})

onUnmounted(() => {
  requests.abortAll()
  stopPolling()
  stopPanelRefresh()
  clearInterval(clockTimer)
  document.removeEventListener('visibilitychange', onVisibilityChange)
  subscribeToDeviceDashboard(null)
})
</script>

<style scoped>
.route-hop {
  min-width: 168px;
  border-radius: 0.69rem;
  border: 1px solid rgb(55 65 81 / 1);
  background: rgb(31 41 55 / 0.5);
  padding: 0.5rem 0.625rem;
}

.route-hop-label {
  font-size: 13px;
  color: rgb(156 163 175 / 1);
  margin-bottom: 0.2rem;
}

.route-hop-address {
  font-family: ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, "Liberation Mono", "Courier New", monospace;
  font-size: 14px;
  color: rgb(243 244 246 / 1);
  font-weight: 600;
  word-break: break-all;
}

.route-hop-device {
  margin-top: 0.25rem;
  font-size: 13px;
  color: rgb(147 197 253 / 1);
  font-weight: 600;
}
.route-hop-device-link {
  text-decoration: underline;
  text-underline-offset: 2px;
  text-decoration-color: rgb(147 197 253 / 0.45);
  cursor: pointer;
}
.route-hop-device-link:hover {
  text-decoration-color: rgb(147 197 253 / 1);
}

.route-hop-meta {
  margin-top: 0.35rem;
  font-size: 11px;
}

.route-hop-pill {
  display: inline-flex;
  align-items: center;
  border-radius: 9999px;
  padding: 2px 8px;
  font-size: 12px;
  font-weight: 700;
}

.route-hop-pill-warn {
  background: rgb(245 158 11 / 0.2);
  color: rgb(253 230 138 / 1);
}

.route-hop-pill-ok {
  background: rgb(34 197 94 / 0.2);
  color: rgb(134 239 172 / 1);
}

.route-hop-pill-down {
  background: rgb(239 68 68 / 0.2);
  color: rgb(254 202 202 / 1);
}

.route-hop-pill-neutral {
  background: rgb(100 116 139 / 0.22);
  color: rgb(203 213 225 / 1);
}

.problem-type-pill {
  display: inline-flex;
  align-items: center;
  border-radius: 9999px;
  padding: 2px 8px;
  font-size: 11px;
  font-weight: 700;
}

.problem-type-down {
  background: rgb(239 68 68 / 0.18);
  color: rgb(254 202 202 / 1);
}

.problem-type-flickering {
  background: rgb(245 158 11 / 0.18);
  color: rgb(253 230 138 / 1);
}

.route-hop-arrow {
  color: rgb(107 114 128 / 1);
  font-size: 14px;
  font-weight: 700;
  flex-shrink: 0;
}

.device-quality-indicator {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  min-width: 88px;
  padding: 0.3rem 0.75rem;
  border-radius: 9999px;
  border: 1px solid transparent;
  font-family: inherit;
  font-size: 1.25rem;
  font-weight: 700;
  line-height: 1.2;
}

.device-quality-indicator-good {
  color: #bbf7d0;
  background: rgba(34, 197, 94, 0.15);
  border-color: rgba(74, 222, 128, 0.45);
}

.device-quality-indicator-degraded {
  color: #facc15;
  background: rgba(250, 204, 21, 0.18);
  border-color: rgba(250, 204, 21, 0.4);
}

.device-quality-indicator-bad {
  color: #fecaca;
  background: rgba(239, 68, 68, 0.18);
  border-color: rgba(239, 68, 68, 0.4);
}

.device-quality-indicator-unknown {
  color: #d1d5db;
  background: rgba(156, 163, 175, 0.15);
  border-color: rgba(156, 163, 175, 0.4);
}

.critical-toggle {
  position: relative;
  display: inline-flex;
  align-items: center;
  justify-content: space-between;
  width: 90px;
  height: 34px;
  padding: 0 12px;
  border: 1px solid transparent;
  border-radius: 9999px;
  font-size: 0.78rem;
  font-weight: 700;
  line-height: 1;
  cursor: pointer;
  transition: background-color 0.15s ease, border-color 0.15s ease, opacity 0.15s ease;
}

.critical-toggle:disabled {
  cursor: wait;
  opacity: 0.7;
}

.critical-toggle-on {
  background: rgba(239, 68, 68, 0.18);
  border-color: rgba(248, 113, 113, 0.55);
  color: rgb(254 202 202 / 1);
  flex-direction: row-reverse;
}

.critical-toggle-off {
  background: rgba(51, 65, 85, 0.8);
  border-color: rgba(100, 116, 139, 0.45);
  color: rgb(203 213 225 / 1);
}

.critical-toggle-knob {
  width: 18px;
  height: 18px;
  border-radius: 9999px;
  background: currentColor;
  flex-shrink: 0;
}

.critical-toggle-text {
  white-space: nowrap;
}

.notifications-toggle {
  position: relative;
  display: inline-flex;
  align-items: center;
  justify-content: space-between;
  width: 90px;
  height: 34px;
  padding: 0 12px;
  border: 1px solid transparent;
  border-radius: 9999px;
  font-size: 0.78rem;
  font-weight: 700;
  line-height: 1;
  cursor: pointer;
  transition: background-color 0.15s ease, border-color 0.15s ease, opacity 0.15s ease;
}

.notifications-toggle:disabled {
  cursor: wait;
  opacity: 0.7;
}

.notifications-toggle-on {
  background: rgba(34, 197, 94, 0.15);
  border-color: rgba(74, 222, 128, 0.5);
  color: rgb(187 247 208 / 1);
  flex-direction: row-reverse;
}

.notifications-toggle-muted {
  background: rgba(51, 65, 85, 0.8);
  border-color: rgba(100, 116, 139, 0.45);
  color: rgb(203 213 225 / 1);
}

.notifications-toggle-knob {
  width: 18px;
  height: 18px;
  border-radius: 9999px;
  background: currentColor;
  flex-shrink: 0;
}

.notifications-toggle-text {
  white-space: nowrap;
}

.critical-confirm-overlay {
  position: fixed;
  inset: 0;
  z-index: 80;
  display: flex;
  align-items: center;
  justify-content: center;
  background: rgba(15, 23, 42, 0.72);
}

.critical-confirm-dialog {
  width: min(420px, calc(100vw - 2rem));
  background: #16213e;
  border: 1px solid #334155;
  border-radius: 1.14rem;
  padding: 1.1rem;
  box-shadow: 0 24px 56px rgba(0, 0, 0, 0.32);
}

.critical-confirm-title {
  font-size: 1rem;
  font-weight: 800;
  color: #f8fafc;
  margin-bottom: 0.65rem;
}

.critical-confirm-text {
  font-size: 0.9rem;
  line-height: 1.6;
  color: #cbd5e1;
}

.critical-confirm-actions {
  display: flex;
  justify-content: flex-start;
  gap: 0.6rem;
  margin-top: 1rem;
}

.critical-confirm-btn {
  min-width: 5rem;
  padding: 0.45rem 0.9rem;
  border-radius: 0.81rem;
  border: 0;
  font-size: 0.9rem;
  font-weight: 700;
  cursor: pointer;
}

.critical-confirm-btn-no {
  background: #334155;
  color: #f8fafc;
}

.critical-confirm-btn-yes {
  background: #dc2626;
  color: #ffffff;
}

.critical-confirm-btn:disabled {
  opacity: 0.7;
  cursor: wait;
}

.behavior-summary-card {
  border: 1px solid rgb(55 65 81 / 1);
  border-right-width: 4px;
}

.behavior-summary-good {
  border-right-color: rgba(74, 222, 128, 0.75);
}

.behavior-summary-warn {
  border-right-color: rgba(250, 204, 21, 0.75);
}

.behavior-summary-bad {
  border-right-color: rgba(248, 113, 113, 0.8);
}

.behavior-summary-neutral {
  border-right-color: rgba(100, 116, 139, 0.6);
}

.behavior-summary-icon {
  font-size: 1.1rem;
  font-weight: 800;
  line-height: 1.6;
  flex-shrink: 0;
}

.behavior-summary-good .behavior-summary-icon {
  color: #86efac;
}

.behavior-summary-warn .behavior-summary-icon {
  color: #facc15;
}

.behavior-summary-bad .behavior-summary-icon {
  color: #fecaca;
}

.behavior-summary-neutral .behavior-summary-icon {
  color: #cbd5e1;
}

.behavior-summary-label {
  font-size: 0.8rem;
  font-weight: 600;
  color: rgb(156 163 175 / 1);
  margin-bottom: 0.2rem;
}

.behavior-summary-text {
  font-size: 1rem;
  line-height: 1.6;
  color: rgb(243 244 246 / 1);
}

.behavior-summary-loading {
  color: rgb(156 163 175 / 1);
}
</style>

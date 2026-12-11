<template>
  <div class="w-full px-4 py-6">
    <h1 class="text-2xl font-bold mb-6 text-dark-text">{{ $t('admin.title') }}</h1>

    <div v-if="loading" class="flex justify-center items-center h-64">
      <div class="animate-spin rounded-full h-12 w-12 border-b-2 border-blue-500"></div>
    </div>

    <div v-else-if="error" class="bg-red-900/30 border-r-4 border-red-500 text-red-300 p-4 rounded">
      <p>{{ error }}</p>
    </div>

    <div v-else class="space-y-4">
      <Transition
        enter-active-class="transition duration-300 ease-out"
        enter-from-class="opacity-0 -translate-y-2"
        enter-to-class="opacity-100 translate-y-0"
        leave-active-class="transition duration-200 ease-in"
        leave-from-class="opacity-100 translate-y-0"
        leave-to-class="opacity-0 -translate-y-2"
      >
        <div
          v-if="successMsg"
          class="flex items-center justify-between bg-green-900/30 border border-green-500/40 text-green-200 px-4 py-3 rounded-xl text-sm"
          role="status"
        >
          <span>{{ successMsg }}</span>
          <button class="text-green-400 hover:text-green-200 transition-colors mr-2 text-lg leading-none" @click="successMsg = ''">×</button>
        </div>
      </Transition>

      <section class="card overflow-hidden" data-testid="probe-scheduling-card">
        <div
          class="px-6 py-4 flex flex-wrap justify-between items-center gap-3"
          :class="{ 'border-b border-dark-border': probeSectionExpanded }"
        >
          <div>
            <div class="flex items-center gap-3">
              <h2 class="text-lg font-semibold text-dark-text">{{ $t('admin.probeScheduling') }}</h2>
              <span
                v-if="probeStatus"
                class="inline-flex rounded-full px-2.5 py-1 text-xs font-semibold"
                :class="probeStatus.enabled ? 'bg-green-500/20 text-green-300' : 'bg-slate-500/20 text-slate-300'"
              >
                {{ probeStatus.enabled ? $t('admin.adaptiveActive') : $t('admin.fixedMode') }}
              </span>
            </div>
            <p class="mt-1 text-sm text-dark-muted">{{ $t('admin.probeSchedulingHelp') }}</p>
          </div>
          <div class="flex items-center gap-2">
            <button
              v-if="probeSectionExpanded"
              class="btn-secondary"
              :disabled="probeLoading"
              @click="fetchProbeConfig"
            >
              {{ probeLoading ? $t('common.loading') : $t('common.refresh') }}
            </button>
            <button
              class="btn-secondary inline-flex items-center gap-2"
              type="button"
              data-testid="probe-section-toggle"
              :aria-expanded="probeSectionExpanded"
              aria-controls="probe-scheduling-content"
              @click="probeSectionExpanded = !probeSectionExpanded"
            >
              {{ probeSectionExpanded ? $t('admin.collapseSection') : $t('admin.expandSection') }}
              <span
                class="text-base transition-transform duration-200"
                :class="{ '-rotate-90': !probeSectionExpanded }"
                aria-hidden="true"
              >▾</span>
            </button>
          </div>
        </div>

        <div
          v-show="probeSectionExpanded"
          id="probe-scheduling-content"
          data-testid="probe-scheduling-content"
        >
          <div v-if="probeLoading && !probeStatus" class="px-6 py-10 text-center text-dark-muted">
            {{ $t('common.loading') }}
          </div>
          <div v-else-if="probeError && !probeStatus" class="px-6 py-6 text-red-300">
            {{ probeError }}
          </div>
          <div v-else-if="probeStatus" class="p-4 space-y-4">
          <div
            v-if="hasCapacityWarning"
            class="rounded-xl border border-red-500/40 bg-red-500/10 px-4 py-3 text-sm text-red-200"
            role="alert"
          >
            <div class="font-semibold">{{ $t('admin.capacityWarning') }}</div>
            <div class="mt-1">{{ $t('admin.capacityWarningHelp') }}</div>
          </div>

          <div class="rounded-xl border border-blue-500/30 bg-blue-500/10 px-4 py-3 text-sm text-blue-100">
            {{ adaptationSummary }}
          </div>

          <div class="grid grid-cols-1 sm:grid-cols-2 xl:grid-cols-4 gap-4">
            <div class="rounded-xl border border-dark-border bg-dark-surface/50 p-4">
              <div class="text-sm text-dark-muted">{{ $t('admin.monitoredTargets') }}</div>
              <div class="mt-2 text-3xl font-bold text-dark-text" data-testid="probe-target-count">
                {{ probeStatus.target_count }}
              </div>
              <div class="mt-2 flex flex-wrap gap-x-2 gap-y-1 text-xs">
                <span class="text-green-300" data-testid="probe-status-active">
                  {{ probeStatus.status_counts.up }} {{ $t('admin.activeStatus') }}
                </span>
                <span class="text-amber-300" data-testid="probe-status-unstable">
                  {{ probeStatus.status_counts.flickering }} {{ $t('admin.unstableStatus') }}
                </span>
                <span class="text-red-300" data-testid="probe-status-inactive">
                  {{ probeStatus.status_counts.down }} {{ $t('admin.inactiveStatus') }}
                </span>
              </div>
            </div>

            <div class="rounded-xl border border-dark-border bg-dark-surface/50 p-4">
              <div class="flex justify-between gap-3 text-sm">
                <span class="text-dark-muted">{{ $t('admin.estimatedWorkerLoad') }}</span>
                <span class="font-semibold" :class="workerLoadClass">{{ formatPercent(probeStatus.worker_load_ratio) }}</span>
              </div>
              <div class="mt-4 h-2.5 rounded-full bg-dark-border overflow-hidden">
                <div
                  class="h-full rounded-full transition-all duration-500"
                  :class="workerLoadBarClass"
                  :style="{ width: `${Math.min(100, probeStatus.worker_load_ratio * 100)}%` }"
                ></div>
              </div>
              <div class="mt-3 text-xs text-dark-muted">
                {{ formatNumber(probeStatus.estimated_busy_workers, 1) }} /
                {{ probeStatus.workers }} {{ $t('admin.workers') }}
              </div>
            </div>

            <div class="rounded-xl border border-dark-border bg-dark-surface/50 p-4">
              <div class="text-sm text-dark-muted">{{ $t('admin.workerSafetyBudget') }}</div>
              <div class="mt-2 text-2xl font-bold text-dark-text">
                {{ formatPercent(probeStatus.limits.target_busy_fraction) }}
              </div>
              <div class="mt-2 text-xs text-dark-muted">
                {{ formatNumber(probeStatus.worker_budget, 1) }} {{ $t('admin.workersReservedForProbes') }}
              </div>
            </div>

            <div class="rounded-xl border border-dark-border bg-dark-surface/50 p-4">
              <div class="text-sm text-dark-muted">{{ $t('admin.lastAdaptation') }}</div>
              <div class="mt-2 text-lg font-semibold text-dark-text">
                {{ probeStatus.last_recomputed_at ? formatDate(probeStatus.last_recomputed_at) : $t('admin.notYetAdapted') }}
              </div>
              <div class="mt-2 text-xs text-dark-muted">{{ $t('admin.adaptationTiming') }}</div>
            </div>
          </div>

          <div>
            <h3 class="text-sm font-semibold text-dark-text mb-3">{{ $t('admin.currentCheckIntervals') }}</h3>
            <div class="grid grid-cols-1 md:grid-cols-3 gap-4">
              <div
                v-for="interval in intervalCards"
                :key="interval.key"
                class="rounded-xl border border-dark-border bg-dark-surface/40 p-4"
                :data-testid="`probe-interval-${interval.key}`"
              >
                <div class="flex justify-between items-start gap-3">
                  <div>
                    <div class="font-semibold" :class="interval.titleClass">{{ interval.title }}</div>
                    <div class="mt-1 text-xs text-dark-muted">{{ interval.description }}</div>
                  </div>
                  <div class="text-2xl font-bold text-blue-300 whitespace-nowrap">{{ interval.value }}</div>
                </div>
                <div v-if="interval.changed" class="mt-3 text-xs text-green-300">
                  {{ $t('admin.adaptedFrom', { value: interval.configured }) }}
                </div>
                <div v-else class="mt-3 text-xs text-dark-muted">{{ $t('admin.matchesConfigured') }}</div>
              </div>
            </div>
          </div>

          <div
            v-if="probeStatus.retention?.enabled"
            class="rounded-xl border border-emerald-500/30 bg-emerald-500/5 p-4"
            data-testid="storage-protection"
          >
            <div class="flex flex-wrap items-start justify-between gap-3">
              <div>
                <h3 class="font-semibold text-emerald-200">{{ $t('admin.storageProtection') }}</h3>
                <p class="mt-1 text-xs text-dark-muted">{{ $t('admin.storageProtectionHelp') }}</p>
              </div>
              <span class="rounded-full bg-emerald-500/15 px-2.5 py-1 text-xs font-semibold text-emerald-300">
                {{ $t('admin.storageProtectionActive') }}
              </span>
            </div>

            <div
              v-if="probeStatus.retention.minimum_cannot_fit"
              class="mt-4 rounded-lg border border-red-500/40 bg-red-500/10 px-3 py-2 text-sm text-red-200"
              role="alert"
            >
              {{ $t('admin.storageMinimumCannotFit') }}
            </div>

            <div class="mt-4 grid grid-cols-1 sm:grid-cols-2 xl:grid-cols-4 gap-4">
              <div class="rounded-lg border border-dark-border bg-dark-surface/40 p-3">
                <div class="text-xs text-dark-muted">{{ $t('admin.currentRawHistory') }}</div>
                <div class="mt-1 text-xl font-bold text-dark-text">
                  {{ formatBytes(probeStatus.retention.ping_history_bytes) }}
                </div>
                <div class="mt-2 h-2 overflow-hidden rounded-full bg-dark-border">
                  <div
                    class="h-full rounded-full"
                    :class="storageUsageBarClass"
                    :style="{ width: `${Math.min(100, storageUsageRatio * 100)}%` }"
                  ></div>
                </div>
                <div class="mt-2 text-xs text-dark-muted">
                  {{ $t('admin.ofHistoryBudget', {
                    budget: formatBytes(probeStatus.retention.ping_history_budget_bytes),
                  }) }}
                </div>
              </div>

              <div class="rounded-lg border border-dark-border bg-dark-surface/40 p-3">
                <div class="text-xs text-dark-muted">{{ $t('admin.projectedAppData') }}</div>
                <div class="mt-1 text-xl font-bold" :class="projectedStorageClass">
                  {{ formatBytes(projectedAppDataDisplay) }}
                </div>
                <div class="mt-2 text-xs text-dark-muted">
                  {{ $t('admin.ofAppBudget', {
                    budget: formatBytes(probeStatus.retention.app_data_budget_bytes),
                  }) }}
                </div>
                <div
                  v-if="thinningActive && projectedSavingsBytes > 0"
                  class="mt-1 text-xs text-emerald-400"
                >
                  {{ $t('admin.thinningProjectedSavings', { saved: formatBytes(projectedSavingsBytes) }) }}
                </div>
              </div>

              <div class="rounded-lg border border-dark-border bg-dark-surface/40 p-3">
                <div class="text-xs text-dark-muted">{{ $t('admin.effectiveHistoryRetention') }}</div>
                <div
                  class="mt-1 text-xl font-bold"
                  :class="retentionWasShortened ? 'text-amber-300' : 'text-green-300'"
                  data-testid="effective-retention-days"
                >
                  {{ probeStatus.retention.effective_retention_days }} {{ $t('admin.days') }}
                </div>
                <div class="mt-2 text-xs text-dark-muted">
                  {{ retentionWasShortened
                    ? $t('admin.shortenedFromDays', { days: probeStatus.retention.configured_retention_days })
                    : $t('admin.retentionWithinBudget', { days: probeStatus.retention.configured_retention_days }) }}
                </div>
              </div>

              <div class="rounded-lg border border-dark-border bg-dark-surface/40 p-3">
                <div class="text-xs text-dark-muted">{{ $t('admin.projectedDailyGrowth') }}</div>
                <div class="mt-1 text-xl font-bold text-dark-text">
                  {{ formatBytes(probeStatus.retention.projected_daily_bytes) }}
                </div>
                <div class="mt-2 text-xs text-dark-muted">
                  {{ $t('admin.projectedRowsPerDay', {
                    rows: formatNumber(probeStatus.retention.projected_rows_per_day, 0),
                  }) }}
                </div>
              </div>
            </div>

            <div
              v-if="probeStatus.retention.thin_after_hours > 0 || probeStatus.retention.down_thin_after_hours > 0"
              class="mt-4 flex flex-wrap gap-3 text-xs text-dark-muted border-t border-dark-border/50 pt-3"
            >
              <span class="font-medium text-dark-text">{{ $t('admin.thinningPolicy') }}:</span>
              <span v-if="probeStatus.retention.down_thin_after_hours > 0" class="text-slate-300">
                {{ $t('admin.thinningDown', { hours: probeStatus.retention.down_thin_after_hours }) }}
              </span>
              <span v-if="probeStatus.retention.thin_after_hours > 0" class="text-slate-300">
                · {{ $t('admin.thinningAll', {
                  bucket: probeStatus.retention.thin_bucket_minutes,
                  days: Math.round(probeStatus.retention.thin_after_hours / 24),
                }) }}
              </span>
            </div>
          </div>

          <details class="rounded-xl border border-dark-border bg-dark-surface/30">
            <summary class="cursor-pointer px-4 py-3 font-medium text-dark-text">
              {{ $t('admin.adaptiveLimits') }}
            </summary>
            <div class="border-t border-dark-border px-4 py-4 grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-3 xl:grid-cols-5 gap-4 text-sm">
              <div>
                <div class="text-green-300">{{ $t('admin.healthyBounds') }}</div>
                <div class="mt-1 text-dark-text">{{ probeStatus.limits.up_min_seconds }}–{{ probeStatus.limits.up_max_seconds }} {{ $t('admin.seconds') }}</div>
              </div>
              <div>
                <div class="text-amber-300">{{ $t('admin.unstableMinimum') }}</div>
                <div class="mt-1 text-dark-text">{{ probeStatus.limits.flick_min_seconds }} {{ $t('admin.seconds') }}</div>
              </div>
              <div>
                <div class="text-red-300">{{ $t('admin.offlineBaseRange') }}</div>
                <div class="mt-1 text-dark-text">{{ probeStatus.limits.down_min_floor_seconds }}–{{ probeStatus.limits.down_max_floor_seconds }} {{ $t('admin.seconds') }}</div>
              </div>
              <div>
                <div class="text-red-300">{{ $t('admin.offlineBackoffCeiling') }}</div>
                <div class="mt-1 text-dark-text">{{ probeStatus.limits.down_max_ceiling_seconds }} {{ $t('admin.seconds') }}</div>
              </div>
              <div>
                <div class="text-dark-muted">{{ $t('admin.probeDetails') }}</div>
                <div class="mt-1 text-dark-text">
                  {{ $t('admin.probeDetailsValue', {
                    timeout: probeStatus.probe.timeout_ms,
                    burst: probeStatus.probe.burst,
                    downBurst: probeStatus.probe.burst_down,
                  }) }}
                </div>
              </div>
            </div>
          </details>

            <div v-if="probeError" class="text-xs text-amber-300">{{ probeError }}</div>
          </div>
        </div>
      </section>

      <div class="rounded-xl border border-amber-500/30 bg-amber-500/10 px-4 py-3 text-sm text-amber-100">
        {{ $t('admin.passwordSecurityNote') }}
      </div>

      <!-- Password Reset Requests -->
      <section class="card overflow-hidden">
        <div class="px-6 py-4 border-b border-dark-border flex justify-between items-center">
          <h2 class="text-lg font-semibold text-dark-text">
            {{ $t('admin.passwordResetRequests') }}
            <span v-if="resetRequests.length" class="ml-2 inline-flex items-center justify-center rounded-full bg-blue-500/20 text-blue-200 text-xs font-bold px-2 py-0.5">
              {{ resetRequests.length }}
            </span>
          </h2>
          <button class="btn-secondary" @click="fetchResetRequests">{{ $t('common.refresh') }}</button>
        </div>

        <div v-if="!resetRequests.length" class="px-6 py-10 text-center text-dark-muted">
          {{ $t('admin.noPasswordResetRequests') }}
        </div>

        <table v-else class="min-w-full divide-y divide-dark-border">
          <thead class="bg-dark-surface">
            <tr>
              <th class="px-6 py-3 text-right text-xs font-medium text-dark-muted uppercase tracking-wider">{{ $t('admin.id') }}</th>
              <th class="px-6 py-3 text-right text-xs font-medium text-dark-muted uppercase tracking-wider">{{ $t('admin.username') }}</th>
              <th class="px-6 py-3 text-right text-xs font-medium text-dark-muted uppercase tracking-wider">{{ $t('admin.requestedAt') }}</th>
              <th class="px-6 py-3 text-right text-xs font-medium text-dark-muted uppercase tracking-wider">הערה</th>
              <th class="px-6 py-3 text-right text-xs font-medium text-dark-muted uppercase tracking-wider">{{ $t('admin.actions') }}</th>
            </tr>
          </thead>
          <tbody class="bg-dark-card divide-y divide-dark-border">
            <tr v-for="req in resetRequests" :key="req.id" class="hover:bg-dark-surface/50 transition-colors">
              <td class="px-6 py-4 whitespace-nowrap text-right text-sm text-dark-muted">{{ req.id }}</td>
              <td class="px-6 py-4 whitespace-nowrap text-right text-sm font-medium text-dark-text">{{ req.username }}</td>
              <td class="px-6 py-4 whitespace-nowrap text-right text-sm text-dark-muted">{{ formatDate(req.requested_at) }}</td>
              <td class="px-6 py-4 text-right text-sm text-dark-muted max-w-xs">
                <span v-if="req.note" class="block whitespace-pre-wrap break-words italic">{{ req.note }}</span>
                <span v-else class="text-dark-muted/40">-</span>
              </td>
              <td class="px-6 py-4 text-right text-sm font-medium">
                <div v-if="approvingId === req.id" class="flex items-center gap-2 justify-end">
                  <input
                    type="password"
                    v-model="newPassword"
                    class="form-input text-right w-44"
                    :placeholder="$t('admin.newPassword')"
                    dir="rtl"
                    @keyup.enter="confirmApproveReset(req.id)"
                    @keyup.esc="cancelApprove"
                    autofocus
                  />
                  <button
                    class="text-green-400 hover:text-green-300 transition-colors disabled:text-dark-muted"
                    :disabled="processing"
                    @click="confirmApproveReset(req.id)"
                  >
                    {{ $t('common.confirm') }}
                  </button>
                  <button
                    class="text-dark-muted hover:text-dark-text transition-colors"
                    @click="cancelApprove"
                  >
                    {{ $t('common.cancel') }}
                  </button>
                </div>
                <div v-else class="flex gap-4 justify-end">
                  <button
                    class="text-green-400 hover:text-green-300 transition-colors disabled:text-dark-muted"
                    :disabled="processing"
                    @click="startApproveReset(req.id)"
                  >
                    {{ $t('admin.approveReset') }}
                  </button>
                  <button
                    class="text-red-400 hover:text-red-300 transition-colors disabled:text-dark-muted"
                    :disabled="processing"
                    @click="denyReset(req.id)"
                  >
                    {{ $t('admin.denyReset') }}
                  </button>
                </div>
              </td>
            </tr>
          </tbody>
        </table>
      </section>

      <section class="card overflow-hidden">
        <div class="px-6 py-4 border-b border-dark-border flex justify-between items-center">
          <h2 class="text-lg font-semibold text-dark-text">{{ $t('admin.pendingRegistrations') }}</h2>
          <button class="btn-secondary" @click="fetchUsers">{{ $t('common.refresh') }}</button>
        </div>

        <div v-if="!pendingUsers.length" class="px-6 py-10 text-center text-dark-muted">
          {{ $t('admin.noRegistrations') }}
        </div>

        <table v-else class="min-w-full divide-y divide-dark-border">
          <thead class="bg-dark-surface">
            <tr>
              <th class="px-6 py-3 text-right text-xs font-medium text-dark-muted uppercase tracking-wider">{{ $t('admin.id') }}</th>
              <th class="px-6 py-3 text-right text-xs font-medium text-dark-muted uppercase tracking-wider">{{ $t('admin.username') }}</th>
              <th class="px-6 py-3 text-right text-xs font-medium text-dark-muted uppercase tracking-wider">{{ $t('admin.created') }}</th>
              <th class="px-6 py-3 text-right text-xs font-medium text-dark-muted uppercase tracking-wider">הערה</th>
              <th class="px-6 py-3 text-right text-xs font-medium text-dark-muted uppercase tracking-wider">{{ $t('admin.actions') }}</th>
            </tr>
          </thead>
          <tbody class="bg-dark-card divide-y divide-dark-border">
            <tr v-for="user in pendingUsers" :key="user.id" class="hover:bg-dark-surface/50 transition-colors">
              <td class="px-6 py-4 whitespace-nowrap text-right text-sm text-dark-muted">{{ user.id }}</td>
              <td class="px-6 py-4 whitespace-nowrap text-right text-sm font-medium text-dark-text">{{ user.username }}</td>
              <td class="px-6 py-4 whitespace-nowrap text-right text-sm text-dark-muted">{{ formatDate(user.created_at) }}</td>
              <td class="px-6 py-4 text-right text-sm text-dark-muted max-w-xs">
                <span v-if="user.note" class="block whitespace-pre-wrap break-words italic">{{ user.note }}</span>
                <span v-else class="text-dark-muted/40">-</span>
              </td>
              <td class="px-6 py-4 whitespace-nowrap text-right text-sm font-medium">
                <button
                  class="text-green-400 hover:text-green-300 transition-colors ml-4 disabled:text-dark-muted"
                  :disabled="processing"
                  @click="approveRegistration(user.id)"
                >
                  {{ $t('admin.approve') }}
                </button>
                <button
                  class="text-red-400 hover:text-red-300 transition-colors disabled:text-dark-muted"
                  :disabled="processing"
                  @click="rejectRegistration(user.id)"
                >
                  {{ $t('admin.reject') }}
                </button>
              </td>
            </tr>
          </tbody>
        </table>
      </section>

      <!-- Registration History -->
      <section class="card overflow-hidden">
        <button
          class="w-full px-6 py-4 border-b border-dark-border flex justify-between items-center hover:bg-dark-surface/40 transition-colors"
          @click="toggleRegistrationHistory"
        >
          <h2 class="text-lg font-semibold text-dark-text">היסטוריית הרשמות</h2>
          <span class="text-dark-muted text-sm">{{ showRegistrationHistory ? '▲ הסתר' : '▼ הצג' }}</span>
        </button>

        <template v-if="showRegistrationHistory">
          <div v-if="registrationHistoryLoading" class="px-6 py-6 text-center text-dark-muted text-sm">
            טוען...
          </div>
          <div v-else-if="!registrationHistory.length" class="px-6 py-8 text-center text-dark-muted">
            אין היסטוריה
          </div>
          <table v-else class="min-w-full divide-y divide-dark-border">
            <thead class="bg-dark-surface">
              <tr>
                <th class="px-6 py-3 text-right text-xs font-medium text-dark-muted uppercase tracking-wider">משתמש</th>
                <th class="px-6 py-3 text-right text-xs font-medium text-dark-muted uppercase tracking-wider">תאריך הרשמה</th>
                <th class="px-6 py-3 text-right text-xs font-medium text-dark-muted uppercase tracking-wider">תאריך טיפול</th>
                <th class="px-6 py-3 text-right text-xs font-medium text-dark-muted uppercase tracking-wider">תוצאה</th>
                <th class="px-6 py-3 text-right text-xs font-medium text-dark-muted uppercase tracking-wider">הערה</th>
              </tr>
            </thead>
            <tbody class="bg-dark-card divide-y divide-dark-border">
              <tr v-for="item in registrationHistory" :key="item.status + item.id" class="hover:bg-dark-surface/50 transition-colors">
                <td class="px-6 py-3 whitespace-nowrap text-right text-sm font-medium text-dark-text">{{ item.username }}</td>
                <td class="px-6 py-3 whitespace-nowrap text-right text-sm text-dark-muted">{{ formatDate(item.registered_at) }}</td>
                <td class="px-6 py-3 whitespace-nowrap text-right text-sm text-dark-muted">{{ formatDate(item.resolved_at) }}</td>
                <td class="px-6 py-3 whitespace-nowrap text-right text-sm">
                  <span
                    class="inline-flex rounded-full px-2.5 py-0.5 text-xs font-semibold"
                    :class="item.status === 'approved' ? 'bg-green-500/20 text-green-300' : 'bg-red-500/20 text-red-300'"
                  >
                    {{ item.status === 'approved' ? 'אושר' : 'נדחה' }}
                  </span>
                </td>
                <td class="px-6 py-3 text-right text-sm text-dark-muted max-w-xs">{{ item.note || '-' }}</td>
              </tr>
            </tbody>
          </table>
        </template>
      </section>

      <!-- Password Reset History -->
      <section class="card overflow-hidden">
        <button
          class="w-full px-6 py-4 border-b border-dark-border flex justify-between items-center hover:bg-dark-surface/40 transition-colors"
          @click="togglePasswordResetHistory"
        >
          <h2 class="text-lg font-semibold text-dark-text">היסטוריית איפוס סיסמאות</h2>
          <span class="text-dark-muted text-sm">{{ showPasswordResetHistory ? '▲ הסתר' : '▼ הצג' }}</span>
        </button>

        <template v-if="showPasswordResetHistory">
          <div v-if="passwordResetHistoryLoading" class="px-6 py-6 text-center text-dark-muted text-sm">
            טוען...
          </div>
          <div v-else-if="!passwordResetHistory.length" class="px-6 py-8 text-center text-dark-muted">
            אין היסטוריה
          </div>
          <table v-else class="min-w-full divide-y divide-dark-border">
            <thead class="bg-dark-surface">
              <tr>
                <th class="px-6 py-3 text-right text-xs font-medium text-dark-muted uppercase tracking-wider">משתמש</th>
                <th class="px-6 py-3 text-right text-xs font-medium text-dark-muted uppercase tracking-wider">תאריך בקשה</th>
                <th class="px-6 py-3 text-right text-xs font-medium text-dark-muted uppercase tracking-wider">תאריך טיפול</th>
                <th class="px-6 py-3 text-right text-xs font-medium text-dark-muted uppercase tracking-wider">תוצאה</th>
                <th class="px-6 py-3 text-right text-xs font-medium text-dark-muted uppercase tracking-wider">הערה</th>
              </tr>
            </thead>
            <tbody class="bg-dark-card divide-y divide-dark-border">
              <tr v-for="req in passwordResetHistory" :key="req.id" class="hover:bg-dark-surface/50 transition-colors">
                <td class="px-6 py-3 whitespace-nowrap text-right text-sm font-medium text-dark-text">{{ req.username }}</td>
                <td class="px-6 py-3 whitespace-nowrap text-right text-sm text-dark-muted">{{ formatDate(req.requested_at) }}</td>
                <td class="px-6 py-3 whitespace-nowrap text-right text-sm text-dark-muted">{{ formatDate(req.resolved_at) }}</td>
                <td class="px-6 py-3 whitespace-nowrap text-right text-sm">
                  <span
                    class="inline-flex rounded-full px-2.5 py-0.5 text-xs font-semibold"
                    :class="req.status === 'approved' ? 'bg-green-500/20 text-green-300' : 'bg-red-500/20 text-red-300'"
                  >
                    {{ req.status === 'approved' ? 'אושר' : 'נדחה' }}
                  </span>
                </td>
                <td class="px-6 py-3 text-right text-sm text-dark-muted max-w-xs">{{ req.note || '-' }}</td>
              </tr>
            </tbody>
          </table>
        </template>
      </section>

      <section class="card overflow-hidden">
        <div class="px-6 py-4 border-b border-dark-border">
          <h2 class="text-lg font-semibold text-dark-text">{{ $t('admin.approvedUsers') }}</h2>
        </div>

        <div v-if="!approvedUsers.length" class="px-6 py-10 text-center text-dark-muted">
          {{ $t('admin.noUsers') }}
        </div>

        <table v-else class="min-w-full divide-y divide-dark-border">
          <thead class="bg-dark-surface">
            <tr>
              <th class="px-6 py-3 text-right text-xs font-medium text-dark-muted uppercase tracking-wider">{{ $t('admin.id') }}</th>
              <th class="px-6 py-3 text-right text-xs font-medium text-dark-muted uppercase tracking-wider">{{ $t('admin.username') }}</th>
              <th class="px-6 py-3 text-right text-xs font-medium text-dark-muted uppercase tracking-wider">{{ $t('admin.role') }}</th>
              <th class="px-6 py-3 text-right text-xs font-medium text-dark-muted uppercase tracking-wider">{{ $t('admin.created') }}</th>
              <th class="px-6 py-3 text-right text-xs font-medium text-dark-muted uppercase tracking-wider">{{ $t('admin.approved') }}</th>
              <th class="px-6 py-3 text-right text-xs font-medium text-dark-muted uppercase tracking-wider">{{ $t('admin.actions') }}</th>
            </tr>
          </thead>
          <tbody class="bg-dark-card divide-y divide-dark-border">
            <tr v-for="user in approvedUsers" :key="user.id" class="hover:bg-dark-surface/50 transition-colors">
              <td class="px-6 py-4 whitespace-nowrap text-right text-sm text-dark-muted">{{ user.id }}</td>
              <td class="px-6 py-4 whitespace-nowrap text-right text-sm font-medium text-dark-text">{{ user.username }}</td>
              <td class="px-6 py-4 whitespace-nowrap text-right text-sm">
                <span
                  class="inline-flex rounded-full px-3 py-1 text-xs font-semibold"
                  :class="user.role === 'admin' ? 'bg-blue-500/20 text-blue-200' : 'bg-dark-surface text-dark-muted'"
                >
                  {{ formatRole(user.role) }}
                </span>
              </td>
              <td class="px-6 py-4 whitespace-nowrap text-right text-sm text-dark-muted">{{ formatDate(user.created_at) }}</td>
              <td class="px-6 py-4 whitespace-nowrap text-right text-sm text-dark-muted">{{ formatDate(user.approved_at) }}</td>
              <td class="px-6 py-4 whitespace-nowrap text-right text-sm font-medium">
                <template v-if="user.role !== 'admin'">
                  <button
                    class="text-blue-400 hover:text-blue-300 transition-colors disabled:text-dark-muted"
                    :disabled="processing"
                    @click="openSensitiveDialog(user, 'promote')"
                  >
                    {{ $t('admin.promote') }}
                  </button>
                  <button
                    class="text-red-400 hover:text-red-300 transition-colors disabled:text-dark-muted mr-3"
                    :disabled="processing"
                    @click="openSensitiveDialog(user, 'delete')"
                  >
                    {{ $t('admin.deleteUser') }}
                  </button>
                </template>
                <span v-else class="text-dark-muted">-</span>
              </td>
            </tr>
          </tbody>
        </table>
      </section>

      <AlertNotificationsCard />
    </div>
  </div>

  <!-- Sensitive-action confirmation dialog -->
  <Teleport to="body">
    <div v-if="dialog.open" class="fixed inset-0 z-50 flex items-center justify-center p-4">
      <div class="absolute inset-0 bg-black/60 backdrop-blur-sm" @click="!dialog.processing && closeSensitiveDialog()"></div>
      <div class="relative bg-dark-card border border-dark-border rounded-xl w-full max-w-md p-4 space-y-4 shadow-2xl z-10" dir="rtl">
        <h3 class="text-lg font-semibold text-dark-text">
          {{ dialog.action === 'promote' ? $t('admin.sensitivePromoteTitle') : $t('admin.sensitiveDeleteTitle') }}
        </h3>
        <p class="text-sm text-dark-muted leading-relaxed">
          {{ dialog.action === 'promote' ? $t('admin.promoteWarning') : $t('admin.deleteUserWarning') }}
          <span class="font-semibold text-dark-text">{{ dialog.user?.username }}</span>
        </p>

        <div class="space-y-3">
          <div>
            <label class="block text-sm text-dark-muted mb-1">{{ $t('admin.currentPassword') }}</label>
            <input
              v-model="dialog.password"
              type="password"
              class="form-input w-full text-right"
              dir="rtl"
              :placeholder="$t('admin.currentPassword')"
              autocomplete="current-password"
              :disabled="dialog.processing"
              @keyup.esc="!dialog.processing && closeSensitiveDialog()"
            />
          </div>
          <div>
            <label class="block text-sm text-dark-muted mb-1">{{ $t('admin.currentPasswordRepeat') }}</label>
            <input
              v-model="dialog.passwordRepeat"
              type="password"
              class="form-input w-full text-right"
              dir="rtl"
              :placeholder="$t('admin.currentPasswordRepeat')"
              autocomplete="current-password"
              :disabled="dialog.processing"
              @keyup.enter="canSubmitDialog && submitSensitiveDialog()"
              @keyup.esc="!dialog.processing && closeSensitiveDialog()"
            />
          </div>
        </div>

        <div
          v-if="dialog.password && dialog.passwordRepeat && dialog.password !== dialog.passwordRepeat"
          class="text-red-400 text-sm text-right"
        >
          {{ $t('admin.passwordMismatch') }}
        </div>

        <div v-if="dialog.error" class="bg-red-900/30 border-r-4 border-red-500 text-red-300 p-3 rounded text-sm text-right">
          {{ dialog.error }}
        </div>

        <div class="flex justify-start gap-3 pt-1">
          <button
            class="px-4 py-2 rounded transition-colors text-sm font-medium disabled:opacity-50 disabled:cursor-not-allowed"
            :class="dialog.action === 'delete' ? 'bg-red-600 hover:bg-red-500 text-white' : 'bg-blue-600 hover:bg-blue-500 text-white'"
            :disabled="!canSubmitDialog || dialog.processing"
            @click="submitSensitiveDialog"
          >
            <span v-if="dialog.processing" class="opacity-60">{{ $t('common.loading') }}</span>
            <span v-else>{{ dialog.action === 'promote' ? $t('admin.promote') : $t('admin.deleteUser') }}</span>
          </button>
          <button
            class="btn-secondary"
            :disabled="dialog.processing"
            @click="closeSensitiveDialog"
          >
            {{ $t('common.cancel') }}
          </button>
        </div>
      </div>
    </div>
  </Teleport>

</template>

<script setup>
import { ref, reactive, computed, onMounted, onUnmounted } from 'vue'
import { useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { useAuthStore } from '../store/auth'
import { useAdminStore } from '../store/admin'
import AlertNotificationsCard from '../components/AlertNotificationsCard.vue'
import apiService from '../services/api'
import { formatDateTime24 } from '../utils/dateTime'
import { formatNumber, formatBytes } from '../utils/format'
import { createRequestAbortManager, isAbortError } from '../utils/requestAbort'
import { translateApiError } from '../utils/apiErrors'

const router = useRouter()
const { t } = useI18n()
const authStore = useAuthStore()
const adminStore = useAdminStore()

const pendingUsers = ref([])
const approvedUsers = ref([])
const resetRequests = ref([])
const loading = ref(true)
const processing = ref(false)
const error = ref(null)
const successMsg = ref('')
let successTimer = null
let probeTimer = null

function showSuccess(msg) {
  successMsg.value = msg
  clearTimeout(successTimer)
  successTimer = setTimeout(() => { successMsg.value = '' }, 3500)
}
const approvingId = ref(null)
const newPassword = ref('')
const requests = createRequestAbortManager()
const probeStatus = ref(null)
const probeLoading = ref(false)
const probeError = ref('')
const probeSectionExpanded = ref(false)

const hasCapacityWarning = computed(() =>
  Boolean(probeStatus.value && Object.values(probeStatus.value.ceilings || {}).some(Boolean))
)

const workerLoadClass = computed(() => {
  const value = probeStatus.value?.worker_load_ratio || 0
  if (value >= 0.8) return 'text-red-300'
  if (value >= 0.6) return 'text-amber-300'
  return 'text-green-300'
})

const workerLoadBarClass = computed(() => {
  const value = probeStatus.value?.worker_load_ratio || 0
  if (value >= 0.8) return 'bg-red-500'
  if (value >= 0.6) return 'bg-amber-500'
  return 'bg-green-500'
})

const storageUsageRatio = computed(() => {
  const retention = probeStatus.value?.retention
  if (!retention?.ping_history_budget_bytes) return 0
  return retention.ping_history_bytes / retention.ping_history_budget_bytes
})

const thinningActive = computed(() => {
  const r = probeStatus.value?.retention
  return Boolean(r && r.thin_after_hours > 0 && r.projected_ping_history_bytes_after_thinning > 0)
})

const projectedAppDataDisplay = computed(() => {
  const r = probeStatus.value?.retention
  if (!r) return 0
  return thinningActive.value
    ? (r.projected_app_data_bytes_after_thinning ?? r.projected_app_data_bytes)
    : r.projected_app_data_bytes
})

const projectedSavingsBytes = computed(() => {
  const r = probeStatus.value?.retention
  if (!r || !thinningActive.value) return 0
  return Math.max(0, r.projected_app_data_bytes - (r.projected_app_data_bytes_after_thinning ?? r.projected_app_data_bytes))
})

const projectedStorageRatio = computed(() => {
  const retention = probeStatus.value?.retention
  if (!retention?.app_data_budget_bytes) return 0
  const display = thinningActive.value
    ? (retention.projected_app_data_bytes_after_thinning ?? retention.projected_app_data_bytes)
    : retention.projected_app_data_bytes
  return display / retention.app_data_budget_bytes
})

const storageUsageBarClass = computed(() => {
  if (storageUsageRatio.value >= 0.9) return 'bg-red-500'
  if (storageUsageRatio.value >= 0.75) return 'bg-amber-500'
  return 'bg-emerald-500'
})

const projectedStorageClass = computed(() => {
  if (projectedStorageRatio.value >= 1) return 'text-red-300'
  if (projectedStorageRatio.value >= 0.85) return 'text-amber-300'
  return 'text-green-300'
})

const retentionWasShortened = computed(() => {
  const retention = probeStatus.value?.retention
  return Boolean(
    retention &&
    retention.effective_retention_days < retention.configured_retention_days
  )
})

const adaptationSummary = computed(() => {
  if (!probeStatus.value) return ''
  if (!probeStatus.value.enabled) {
    return t('admin.fixedSummary')
  }
  if (probeStatus.value.adapted) {
    return t('admin.adaptedSummary', {
      targets: probeStatus.value.target_count,
      workers: probeStatus.value.workers,
    })
  }
  return t('admin.noChangeSummary', { targets: probeStatus.value.target_count })
})

const intervalCards = computed(() => {
  if (!probeStatus.value) return []
  const effective = probeStatus.value.effective_intervals
  const configured = probeStatus.value.configured_intervals
  return [
    {
      key: 'healthy',
      title: t('admin.healthyDevices'),
      titleClass: 'text-green-300',
      description: t('admin.healthyDevicesHelp'),
      value: `${effective.up_seconds} ${t('admin.seconds')}`,
      configured: `${configured.up_seconds} ${t('admin.seconds')}`,
      changed: effective.up_seconds !== configured.up_seconds,
    },
    {
      key: 'unstable',
      title: t('admin.unstableDevices'),
      titleClass: 'text-amber-300',
      description: t('admin.unstableDevicesHelp'),
      value: `${effective.flickering_seconds} ${t('admin.seconds')}`,
      configured: `${configured.flickering_seconds} ${t('admin.seconds')}`,
      changed: effective.flickering_seconds !== configured.flickering_seconds,
    },
    {
      key: 'offline',
      title: t('admin.offlineDevices'),
      titleClass: 'text-red-300',
      description: t('admin.offlineDevicesHelp'),
      value: `${effective.down_min_seconds}–${effective.down_max_seconds} ${t('admin.seconds')}`,
      configured: `${configured.down_min_seconds}–${configured.down_max_seconds} ${t('admin.seconds')}`,
      changed: effective.down_min_seconds !== configured.down_min_seconds ||
        effective.down_max_seconds !== configured.down_max_seconds,
    },
  ]
})

const dialog = reactive({
  open: false,
  action: null,   // 'promote' | 'delete'
  user: null,
  password: '',
  passwordRepeat: '',
  error: null,
  processing: false,
})

const canSubmitDialog = computed(() =>
  dialog.password.length > 0 &&
  dialog.passwordRepeat.length > 0 &&
  dialog.password === dialog.passwordRepeat
)

function openSensitiveDialog(user, action) {
  dialog.open = true
  dialog.action = action
  dialog.user = user
  dialog.password = ''
  dialog.passwordRepeat = ''
  dialog.error = null
  dialog.processing = false
}

function closeSensitiveDialog() {
  dialog.open = false
  dialog.user = null
  dialog.password = ''
  dialog.passwordRepeat = ''
  dialog.error = null
}

async function submitSensitiveDialog() {
  if (!canSubmitDialog.value) return

  dialog.processing = true
  dialog.error = null

  const body = {
    current_password: dialog.password,
    password_confirmation: dialog.passwordRepeat,
  }

  try {
    const username = dialog.user.username
    const action = dialog.action
    if (action === 'promote') {
      await apiService.promoteUser(dialog.user.id, body)
    } else {
      await apiService.deleteAdminUser(dialog.user.id, body)
    }
    closeSensitiveDialog()
    await fetchUsers()
    showSuccess(action === 'promote'
      ? `${username} - ${t('admin.userPromoted')}`
      : `${username} - ${t('admin.userDeleted')}`
    )
  } catch (err) {
    const status = err?.response?.status
    const serverError = err?.response?.data?.error

    if (status === 400 && serverError === 'passwords do not match') {
      dialog.error = t('admin.passwordMismatch')
    } else if (status === 400 && serverError === 'password fields are required') {
      dialog.error = t('admin.passwordFieldsRequired')
    } else if (status === 401) {
      dialog.error = t('admin.incorrectPassword')
    } else if (status === 404) {
      dialog.error = t('admin.userNotFound') || 'משתמש לא נמצא'
      closeSensitiveDialog()
      await fetchUsers()
    } else if (status === 409 && dialog.action === 'promote') {
      dialog.error = t('admin.alreadyAdmin')
    } else if (status === 409 && dialog.action === 'delete') {
      dialog.error = t('admin.cannotDeleteAdmin')
    } else {
      dialog.error = translateApiError(err, 'שגיאת שרת')
    }
  } finally {
    dialog.processing = false
  }
}

// History panels (lazy-loaded on expand)
const showRegistrationHistory = ref(false)
const registrationHistory = ref([])
const registrationHistoryLoading = ref(false)
const showPasswordResetHistory = ref(false)
const passwordResetHistory = ref([])
const passwordResetHistoryLoading = ref(false)

async function toggleRegistrationHistory() {
  showRegistrationHistory.value = !showRegistrationHistory.value
  if (showRegistrationHistory.value && !registrationHistory.value.length) {
    registrationHistoryLoading.value = true
    try {
      const resp = await apiService.getRegistrationHistory()
      registrationHistory.value = Array.isArray(resp.data) ? resp.data : []
    } finally {
      registrationHistoryLoading.value = false
    }
  }
}

async function togglePasswordResetHistory() {
  showPasswordResetHistory.value = !showPasswordResetHistory.value
  if (showPasswordResetHistory.value && !passwordResetHistory.value.length) {
    passwordResetHistoryLoading.value = true
    try {
      const resp = await apiService.getPasswordResetHistory()
      passwordResetHistory.value = Array.isArray(resp.data) ? resp.data : []
    } finally {
      passwordResetHistoryLoading.value = false
    }
  }
}

async function fetchUsers() {
  const controller = requests.begin('load')
  try {
    loading.value = true
    error.value = null
    const [pendingResponse, approvedResponse, resetResponse] = await Promise.all([
      apiService.getPendingRegistrations({ signal: controller.signal }),
      apiService.getAdminUsers({ signal: controller.signal }),
      apiService.getPasswordResetRequests({ signal: controller.signal }),
    ])
    if (!requests.isCurrent('load', controller)) return
    pendingUsers.value = Array.isArray(pendingResponse.data) ? pendingResponse.data : []
    approvedUsers.value = Array.isArray(approvedResponse.data) ? approvedResponse.data : []
    resetRequests.value = Array.isArray(resetResponse.data) ? resetResponse.data : []
    adminStore.clearAllBadges()
    // Invalidate history caches
    registrationHistory.value = []
    passwordResetHistory.value = []
  } catch (err) {
    if (isAbortError(err) || !requests.isCurrent('load', controller)) return
    error.value = translateApiError(err, 'שגיאה בטעינת נתוני הניהול')
  } finally {
    if (requests.isCurrent('load', controller)) {
      loading.value = false
    }
    requests.clear('load', controller)
  }
}

async function fetchProbeConfig() {
  const controller = requests.begin('probe-config')
  probeLoading.value = true
  probeError.value = ''
  try {
    const response = await apiService.getAdminProbeConfig({ signal: controller.signal })
    if (!requests.isCurrent('probe-config', controller)) return
    probeStatus.value = response.data
  } catch (err) {
    if (isAbortError(err) || !requests.isCurrent('probe-config', controller)) return
    probeError.value = translateApiError(err, t('admin.probeConfigLoadError'))
  } finally {
    if (requests.isCurrent('probe-config', controller)) {
      probeLoading.value = false
    }
    requests.clear('probe-config', controller)
  }
}

async function fetchResetRequests() {
  const controller = requests.begin('reset')
  try {
    const response = await apiService.getPasswordResetRequests({ signal: controller.signal })
    if (!requests.isCurrent('reset', controller)) return
    resetRequests.value = Array.isArray(response.data) ? response.data : []
    adminStore.clearResetBadge()
    // Invalidate cached history so it reloads on next expand
    if (showPasswordResetHistory.value) {
      const resp = await apiService.getPasswordResetHistory()
      passwordResetHistory.value = Array.isArray(resp.data) ? resp.data : []
    } else {
      passwordResetHistory.value = []
    }
  } catch (err) {
    if (isAbortError(err) || !requests.isCurrent('reset', controller)) return
  } finally {
    requests.clear('reset', controller)
  }
}

function startApproveReset(id) {
  approvingId.value = id
  newPassword.value = ''
}

function cancelApprove() {
  approvingId.value = null
  newPassword.value = ''
}

async function confirmApproveReset(id) {
  if (!newPassword.value.trim()) {
    return
  }
  const controller = requests.begin('action')
  try {
    processing.value = true
    error.value = null
    await apiService.approvePasswordReset(id, { password: newPassword.value }, { signal: controller.signal })
    if (!requests.isCurrent('action', controller)) return
    approvingId.value = null
    newPassword.value = ''
    await fetchResetRequests()
  } catch (err) {
    if (isAbortError(err) || !requests.isCurrent('action', controller)) return
    error.value = translateApiError(err, 'שגיאה באישור בקשת האיפוס')
  } finally {
    if (requests.isCurrent('action', controller)) {
      processing.value = false
    }
    requests.clear('action', controller)
  }
}

async function denyReset(id) {
  const controller = requests.begin('action')
  try {
    processing.value = true
    error.value = null
    await apiService.denyPasswordReset(id, { signal: controller.signal })
    if (!requests.isCurrent('action', controller)) return
    await fetchResetRequests()
  } catch (err) {
    if (isAbortError(err) || !requests.isCurrent('action', controller)) return
    error.value = translateApiError(err, 'שגיאה בדחיית בקשת האיפוס')
  } finally {
    if (requests.isCurrent('action', controller)) {
      processing.value = false
    }
    requests.clear('action', controller)
  }
}

async function approveRegistration(id) {
  const controller = requests.begin('action')
  try {
    processing.value = true
    error.value = null
    await apiService.approveRegistration(id, { signal: controller.signal })
    if (!requests.isCurrent('action', controller)) return
    await fetchUsers()
  } catch (err) {
    if (isAbortError(err) || !requests.isCurrent('action', controller)) return
    error.value = translateApiError(err, 'שגיאה בעדכון המשתמש')
  } finally {
    if (requests.isCurrent('action', controller)) {
      processing.value = false
    }
    requests.clear('action', controller)
  }
}

async function rejectRegistration(id) {
  const controller = requests.begin('action')
  try {
    processing.value = true
    error.value = null
    await apiService.rejectRegistration(id, { signal: controller.signal })
    if (!requests.isCurrent('action', controller)) return
    await fetchUsers()
  } catch (err) {
    if (isAbortError(err) || !requests.isCurrent('action', controller)) return
    error.value = translateApiError(err, 'שגיאה בדחיית בקשת ההרשמה')
  } finally {
    if (requests.isCurrent('action', controller)) {
      processing.value = false
    }
    requests.clear('action', controller)
  }
}


function formatDate(dateString) {
  return formatDateTime24(dateString)
}

function formatRole(role) {
  if (!role) return '-'
  return role.charAt(0).toUpperCase() + role.slice(1)
}

function formatPercent(value) {
  return `${formatNumber((Number(value) || 0) * 100, 1)}%`
}

onMounted(async () => {
  if (!authStore.isAdmin) {
    router.push('/dashboard')
    return
  }

  await Promise.all([fetchUsers(), fetchProbeConfig()])
  probeTimer = setInterval(fetchProbeConfig, 30000)
})

onUnmounted(() => {
  requests.abortAll()
  clearTimeout(successTimer)
  clearInterval(probeTimer)
})
</script>

<template>
  <div class="w-full px-4 py-6">
    <div class="flex flex-col md:flex-row md:items-center md:justify-between gap-3 mb-6">
      <h1 class="text-2xl font-bold text-dark-text">היסטוריית שינויי סטטוס</h1>
      <div class="flex items-center gap-3">
        <div class="flex items-center gap-2 cursor-pointer select-none" @click="excludeMuted = !excludeMuted">
          <div class="relative w-9 h-5 rounded-full transition-colors duration-200"
               :class="excludeMuted ? 'bg-blue-500' : 'bg-slate-600'">
            <span class="absolute top-0.5 left-0.5 w-4 h-4 rounded-full bg-white shadow-sm transition-transform duration-200"
                  :class="excludeMuted ? 'translate-x-4' : 'translate-x-0'"></span>
          </div>
          <span class="text-sm" :class="excludeMuted ? 'text-dark-text' : 'text-dark-muted'">הסתר מושתקים</span>
        </div>
        <button class="btn-secondary" @click="$router.push('/summary')">סיכום רשת</button>
        <button class="btn-secondary" :disabled="loading" @click="fetchPage(0)">{{ $t('common.refresh') }}</button>
      </div>
    </div>

    <div class="flex flex-col gap-2 mb-6">
      <div class="card p-2 flex items-center gap-4">
        <div class="flex-shrink-0 text-center w-44">
          <div class="stat-lbl text-dark-muted">שינויי סטטוס היום</div>
          <div class="stat-num text-dark-text cursor-pointer hover:opacity-75 transition-opacity" @click="applyPeriodFilter('today')">{{ counters.today }}</div>
          <div v-if="counters.todayDevices !== counters.today" class="text-xs text-dark-muted mt-0.5">({{ counters.todayDevices }} התקנים)</div>
        </div>
        <div class="flex-1 min-w-0 space-y-0.5">
          <div v-if="counters.downToday.count > 0" class="counter-sentence text-base text-dark-muted" @click="navigateToDownDevices('today')">
            <span class="text-red-400 font-semibold">{{ counters.downToday.count }}</span><template v-if="counters.downToday.countCritical > 0"> (<span class="text-orange-400">{{ counters.downToday.countCritical }} קריטיים</span>)</template> התקנים שהפכו ללא פעילים, <span class="text-green-400 font-semibold">{{ counters.downToday.nowUp }}</span><template v-if="counters.downToday.nowUpCritical > 0"> (<span class="text-orange-400">{{ counters.downToday.nowUpCritical }} קריטיים</span>)</template> מתוך התקנים אלה חזרו לפעילות<template v-if="counters.downToday.nowFlickering > 0">, ו-<span class="text-yellow-300 font-semibold">{{ counters.downToday.nowFlickering }}</span><template v-if="counters.downToday.nowFlickeringCritical > 0"> (<span class="text-orange-400">{{ counters.downToday.nowFlickeringCritical }} קריטיים</span>)</template> מתוכם כרגע לא יציבים</template><template v-if="counters.downToday.nowDown > 0">, ו-<span class="text-red-400 font-semibold">{{ counters.downToday.nowDown }}</span><template v-if="counters.downToday.nowDownCritical > 0"> (<span class="text-orange-400">{{ counters.downToday.nowDownCritical }} קריטיים</span>)</template> מתוכם כרגע לא פעילים</template>
          </div>
          <div v-if="counters.flickeringToday.count > 0" class="counter-sentence text-base text-dark-muted" @click="navigateToDownDevices('today', 'flickering')">
            <span class="text-yellow-300 font-semibold">{{ counters.flickeringToday.count }}</span><template v-if="counters.flickeringToday.countCritical > 0"> (<span class="text-orange-400">{{ counters.flickeringToday.countCritical }} קריטיים</span>)</template> התקנים שהפכו ללא יציבים, <span class="text-green-400 font-semibold">{{ counters.flickeringToday.nowUp }}</span><template v-if="counters.flickeringToday.nowUpCritical > 0"> (<span class="text-orange-400">{{ counters.flickeringToday.nowUpCritical }} קריטיים</span>)</template> מתוך התקנים אלה חזרו לפעילות<template v-if="counters.flickeringToday.nowFlickering > 0">, ו-<span class="text-yellow-300 font-semibold">{{ counters.flickeringToday.nowFlickering }}</span><template v-if="counters.flickeringToday.nowFlickeringCritical > 0"> (<span class="text-orange-400">{{ counters.flickeringToday.nowFlickeringCritical }} קריטיים</span>)</template> כרגע לא יציבים</template><template v-if="counters.flickeringToday.nowDown > 0">, ו-<span class="text-red-400 font-semibold">{{ counters.flickeringToday.nowDown }}</span><template v-if="counters.flickeringToday.nowDownCritical > 0"> (<span class="text-orange-400">{{ counters.flickeringToday.nowDownCritical }} קריטיים</span>)</template> מתוכם כרגע לא פעילים</template>
          </div>
        </div>
      </div>
      <div class="card p-2 flex items-center gap-4">
        <div class="flex-shrink-0 text-center w-44">
          <div class="stat-lbl text-dark-muted">שינויי סטטוס מתחילת השבוע</div>
          <div class="stat-num text-dark-text cursor-pointer hover:opacity-75 transition-opacity" @click="applyPeriodFilter('sunday')">{{ counters.sinceSunday }}</div>
          <div v-if="counters.sinceSundayDevices !== counters.sinceSunday" class="text-xs text-dark-muted mt-0.5">({{ counters.sinceSundayDevices }} התקנים)</div>
        </div>
        <div class="flex-1 min-w-0 space-y-0.5">
          <div v-if="counters.downSinceSunday.count > 0" class="counter-sentence text-base text-dark-muted" @click="navigateToDownDevices('sunday')">
            <span class="text-red-400 font-semibold">{{ counters.downSinceSunday.count }}</span><template v-if="counters.downSinceSunday.countCritical > 0"> (<span class="text-orange-400">{{ counters.downSinceSunday.countCritical }} קריטיים</span>)</template> התקנים שהפכו ללא פעילים, <span class="text-green-400 font-semibold">{{ counters.downSinceSunday.nowUp }}</span><template v-if="counters.downSinceSunday.nowUpCritical > 0"> (<span class="text-orange-400">{{ counters.downSinceSunday.nowUpCritical }} קריטיים</span>)</template> מתוך התקנים אלה חזרו לפעילות<template v-if="counters.downSinceSunday.nowFlickering > 0">, ו-<span class="text-yellow-300 font-semibold">{{ counters.downSinceSunday.nowFlickering }}</span><template v-if="counters.downSinceSunday.nowFlickeringCritical > 0"> (<span class="text-orange-400">{{ counters.downSinceSunday.nowFlickeringCritical }} קריטיים</span>)</template> מתוכם כרגע לא יציבים</template><template v-if="counters.downSinceSunday.nowDown > 0">, ו-<span class="text-red-400 font-semibold">{{ counters.downSinceSunday.nowDown }}</span><template v-if="counters.downSinceSunday.nowDownCritical > 0"> (<span class="text-orange-400">{{ counters.downSinceSunday.nowDownCritical }} קריטיים</span>)</template> מתוכם כרגע לא פעילים</template>
          </div>
          <div v-if="counters.flickeringSinceSunday.count > 0" class="counter-sentence text-base text-dark-muted" @click="navigateToDownDevices('sunday', 'flickering')">
            <span class="text-yellow-300 font-semibold">{{ counters.flickeringSinceSunday.count }}</span><template v-if="counters.flickeringSinceSunday.countCritical > 0"> (<span class="text-orange-400">{{ counters.flickeringSinceSunday.countCritical }} קריטיים</span>)</template> התקנים שהפכו ללא יציבים, <span class="text-green-400 font-semibold">{{ counters.flickeringSinceSunday.nowUp }}</span><template v-if="counters.flickeringSinceSunday.nowUpCritical > 0"> (<span class="text-orange-400">{{ counters.flickeringSinceSunday.nowUpCritical }} קריטיים</span>)</template> מתוך התקנים אלה חזרו לפעילות<template v-if="counters.flickeringSinceSunday.nowFlickering > 0">, ו-<span class="text-yellow-300 font-semibold">{{ counters.flickeringSinceSunday.nowFlickering }}</span><template v-if="counters.flickeringSinceSunday.nowFlickeringCritical > 0"> (<span class="text-orange-400">{{ counters.flickeringSinceSunday.nowFlickeringCritical }} קריטיים</span>)</template> כרגע לא יציבים</template><template v-if="counters.flickeringSinceSunday.nowDown > 0">, ו-<span class="text-red-400 font-semibold">{{ counters.flickeringSinceSunday.nowDown }}</span><template v-if="counters.flickeringSinceSunday.nowDownCritical > 0"> (<span class="text-orange-400">{{ counters.flickeringSinceSunday.nowDownCritical }} קריטיים</span>)</template> מתוכם כרגע לא פעילים</template>
          </div>
        </div>
      </div>
      <div class="card p-2 flex items-center gap-4">
        <div class="flex-shrink-0 text-center w-44">
          <div class="stat-lbl text-dark-muted">שינויי סטטוס ב-7 ימים האחרונים</div>
          <div class="stat-num text-dark-text cursor-pointer hover:opacity-75 transition-opacity" @click="applyPeriodFilter('7days')">{{ counters.last7Days }}</div>
          <div v-if="counters.last7DaysDevices !== counters.last7Days" class="text-xs text-dark-muted mt-0.5">({{ counters.last7DaysDevices }} התקנים)</div>
        </div>
        <div class="flex-1 min-w-0 space-y-0.5">
          <div v-if="counters.down7Days.count > 0" class="counter-sentence text-base text-dark-muted" @click="navigateToDownDevices('7days')">
            <span class="text-red-400 font-semibold">{{ counters.down7Days.count }}</span><template v-if="counters.down7Days.countCritical > 0"> (<span class="text-orange-400">{{ counters.down7Days.countCritical }} קריטיים</span>)</template> התקנים שהפכו ללא פעילים, <span class="text-green-400 font-semibold">{{ counters.down7Days.nowUp }}</span><template v-if="counters.down7Days.nowUpCritical > 0"> (<span class="text-orange-400">{{ counters.down7Days.nowUpCritical }} קריטיים</span>)</template> מתוך התקנים אלה חזרו לפעילות<template v-if="counters.down7Days.nowFlickering > 0">, ו-<span class="text-yellow-300 font-semibold">{{ counters.down7Days.nowFlickering }}</span><template v-if="counters.down7Days.nowFlickeringCritical > 0"> (<span class="text-orange-400">{{ counters.down7Days.nowFlickeringCritical }} קריטיים</span>)</template> מתוכם כרגע לא יציבים</template><template v-if="counters.down7Days.nowDown > 0">, ו-<span class="text-red-400 font-semibold">{{ counters.down7Days.nowDown }}</span><template v-if="counters.down7Days.nowDownCritical > 0"> (<span class="text-orange-400">{{ counters.down7Days.nowDownCritical }} קריטיים</span>)</template> מתוכם כרגע לא פעילים</template>
          </div>
          <div v-if="counters.flickering7Days.count > 0" class="counter-sentence text-base text-dark-muted" @click="navigateToDownDevices('7days', 'flickering')">
            <span class="text-yellow-300 font-semibold">{{ counters.flickering7Days.count }}</span><template v-if="counters.flickering7Days.countCritical > 0"> (<span class="text-orange-400">{{ counters.flickering7Days.countCritical }} קריטיים</span>)</template> התקנים שהפכו ללא יציבים, <span class="text-green-400 font-semibold">{{ counters.flickering7Days.nowUp }}</span><template v-if="counters.flickering7Days.nowUpCritical > 0"> (<span class="text-orange-400">{{ counters.flickering7Days.nowUpCritical }} קריטיים</span>)</template> מתוך התקנים אלה חזרו לפעילות<template v-if="counters.flickering7Days.nowFlickering > 0">, ו-<span class="text-yellow-300 font-semibold">{{ counters.flickering7Days.nowFlickering }}</span><template v-if="counters.flickering7Days.nowFlickeringCritical > 0"> (<span class="text-orange-400">{{ counters.flickering7Days.nowFlickeringCritical }} קריטיים</span>)</template> כרגע לא יציבים</template><template v-if="counters.flickering7Days.nowDown > 0">, ו-<span class="text-red-400 font-semibold">{{ counters.flickering7Days.nowDown }}</span><template v-if="counters.flickering7Days.nowDownCritical > 0"> (<span class="text-orange-400">{{ counters.flickering7Days.nowDownCritical }} קריטיים</span>)</template> מתוכם כרגע לא פעילים</template>
          </div>
        </div>
      </div>
    </div>

    <button
      v-if="hasCorrelatedOutages"
      type="button"
      class="correlated-outage-banner"
      @click="goToCorrelatedOutages"
    >
      <span class="correlated-outage-banner-icon">⚠</span>
      <span>זוהתה תקלה משותפת בטווח הזמן והסינון שנבחרו - {{ correlatedOutages.length }} אירועים</span>
      <span class="correlated-outage-banner-arrow">←</span>
    </button>

    <div v-if="hostNetworkHistory.length > 0" class="card p-2 mb-6">
      <button
        type="button"
        class="w-full flex items-center justify-between gap-2 px-2 py-1 text-sm text-dark-muted hover:text-dark-text transition-colors"
        @click="hostNetworkHistoryOpen = !hostNetworkHistoryOpen"
      >
        <span>היסטוריית שער ברירת מחדל ודומיין (חיבור השרת המנטר עצמו)</span>
        <span class="flex items-center gap-2">
          <span class="text-xs">{{ hostNetworkHistory.length }} אירועים</span>
          <span :class="['transition-transform', hostNetworkHistoryOpen ? 'rotate-180' : '']">▾</span>
        </span>
      </button>
      <div v-if="hostNetworkHistoryOpen" class="mt-2 border-t border-dark-border pt-2">
        <table class="w-full text-sm">
          <thead>
            <tr class="text-dark-muted text-xs">
              <th class="text-right font-normal p-1">מקור</th>
              <th class="text-right font-normal p-1">כתובת</th>
              <th class="text-right font-normal p-1">שינוי</th>
              <th class="text-right font-normal p-1">זמן</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="row in hostNetworkHistory" :key="row.id" class="border-t border-dark-border/50">
              <td class="p-1">{{ hostNetworkKindLabel(row.kind) }}<span v-if="row.domain_name" class="text-dark-muted"> ({{ row.domain_name }})</span></td>
              <td class="p-1 font-mono text-xs" dir="ltr">{{ row.ip }}</td>
              <td class="p-1">
                <span :class="['status-pill', statusPillClass(row.old_status)]">{{ statusLabel(row.old_status) }}</span>
                <span class="text-dark-muted mx-1">←</span>
                <span :class="['status-pill', statusPillClass(row.new_status)]">{{ statusLabel(row.new_status) }}</span>
              </td>
              <td class="p-1 text-dark-muted">{{ formatDate(row.occurred_at) }}</td>
            </tr>
          </tbody>
        </table>
      </div>
    </div>

    <div class="card p-4 mb-6">
      <input
        v-model="filters.search"
        type="text"
        class="form-input w-full mb-3"
        placeholder="חיפוש לפי IP, שם התקן, פאנל, לוח, סטטוס..."
        autocomplete="off"
      >

      <div class="flex flex-wrap items-end gap-x-4 gap-y-2">
        <div>
          <label class="block text-sm text-dark-muted mb-1">מתאריך</label>
          <input v-model="filters.from" type="datetime-local" class="form-input text-sm" />
        </div>
        <div>
          <label class="block text-sm text-dark-muted mb-1">עד תאריך</label>
          <input v-model="filters.to" type="datetime-local" class="form-input text-sm" />
        </div>

        <!-- Dashboard multi-select -->
        <div class="relative" ref="dashboardDropdownRef">
          <label class="block text-sm text-dark-muted mb-1">לוחות</label>
          <button type="button" class="multiselect-trigger" @click="dashboardsOpen = !dashboardsOpen">
            <span>{{ filters.dashboards.length ? `${filters.dashboards.length} נבחרו` : 'כל הלוחות' }}</span>
            <span class="multiselect-arrow" :class="{ 'multiselect-arrow-open': dashboardsOpen }">▾</span>
          </button>
          <div v-if="dashboardsOpen" class="multiselect-dropdown">
            <template v-if="availableDashboards.length">
              <label class="multiselect-option multiselect-selectall">
                <input type="checkbox" class="h-3.5 w-3.5 flex-shrink-0"
                  :checked="filters.dashboards.length === availableDashboards.length"
                  :indeterminate="filters.dashboards.length > 0 && filters.dashboards.length < availableDashboards.length"
                  @change="toggleAllOptions(filters.dashboards, availableDashboards)">
                <span class="font-medium">בחר הכל</span>
              </label>
            </template>
            <label v-for="name in availableDashboards" :key="name" class="multiselect-option">
              <input type="checkbox" :value="name" v-model="filters.dashboards" class="h-3.5 w-3.5 flex-shrink-0">
              <span class="bidi-text truncate">{{ name }}</span>
            </label>
            <div v-if="!availableDashboards.length" class="px-3 py-2 text-sm text-dark-muted">אין נתונים</div>
          </div>
        </div>

        <!-- Panel multi-select -->
        <div class="relative" ref="panelDropdownRef">
          <label class="block text-sm text-dark-muted mb-1">פאנלים</label>
          <button type="button" class="multiselect-trigger" @click="panelsOpen = !panelsOpen">
            <span>{{ filters.panels.length ? `${filters.panels.length} נבחרו` : 'כל הפאנלים' }}</span>
            <span class="multiselect-arrow" :class="{ 'multiselect-arrow-open': panelsOpen }">▾</span>
          </button>
          <div v-if="panelsOpen" class="multiselect-dropdown">
            <template v-if="availablePanels.length">
              <label class="multiselect-option multiselect-selectall">
                <input type="checkbox" class="h-3.5 w-3.5 flex-shrink-0"
                  :checked="filters.panels.length === availablePanels.length"
                  :indeterminate="filters.panels.length > 0 && filters.panels.length < availablePanels.length"
                  @change="toggleAllOptions(filters.panels, availablePanels)">
                <span class="font-medium">בחר הכל</span>
              </label>
            </template>
            <label v-for="name in availablePanels" :key="name" class="multiselect-option">
              <input type="checkbox" :value="name" v-model="filters.panels" class="h-3.5 w-3.5 flex-shrink-0">
              <span class="bidi-text truncate">{{ name }}</span>
            </label>
            <div v-if="!availablePanels.length" class="px-3 py-2 text-sm text-dark-muted">
              {{ filters.dashboards.length ? 'אין פאנלים' : 'בחר לוח תחילה' }}
            </div>
          </div>
        </div>

        <!-- Transition multi-select -->
        <div class="relative" ref="transitionDropdownRef">
          <label class="block text-sm text-dark-muted mb-1">מעבר סטטוס</label>
          <button type="button" class="multiselect-trigger" @click="transitionsOpen = !transitionsOpen">
            <span>{{ filters.transitions.length ? `${filters.transitions.length} נבחרו` : 'כל המעברים' }}</span>
            <span class="multiselect-arrow" :class="{ 'multiselect-arrow-open': transitionsOpen }">▾</span>
          </button>
          <div v-if="transitionsOpen" class="multiselect-dropdown">
            <label class="multiselect-option multiselect-selectall">
              <input type="checkbox" class="h-3.5 w-3.5 flex-shrink-0"
                :checked="filters.transitions.length === ALL_TRANSITIONS.length"
                :indeterminate="filters.transitions.length > 0 && filters.transitions.length < ALL_TRANSITIONS.length"
                @change="toggleAllOptions(filters.transitions, ALL_TRANSITIONS)">
              <span class="font-medium">בחר הכל</span>
            </label>
            <label v-for="key in ALL_TRANSITIONS" :key="key" class="multiselect-option">
              <input type="checkbox" :value="key" v-model="filters.transitions" class="h-3.5 w-3.5 flex-shrink-0">
              <span dir="ltr" class="truncate">{{ transitionLabel(key) }}</span>
            </label>
          </div>
        </div>

        <!-- Quality transition multi-select -->
        <div class="relative" ref="qualityTransitionDropdownRef">
          <label class="block text-sm text-dark-muted mb-1">מעבר איכות</label>
          <button type="button" class="multiselect-trigger" @click="qualityTransitionsOpen = !qualityTransitionsOpen">
            <span>{{ filters.qualityTransitions.length ? `${filters.qualityTransitions.length} נבחרו` : 'כל המעברים' }}</span>
            <span class="multiselect-arrow" :class="{ 'multiselect-arrow-open': qualityTransitionsOpen }">▾</span>
          </button>
          <div v-if="qualityTransitionsOpen" class="multiselect-dropdown">
            <label class="multiselect-option multiselect-selectall">
              <input type="checkbox" class="h-3.5 w-3.5 flex-shrink-0"
                :checked="filters.qualityTransitions.length === ALL_QUALITY_TRANSITIONS.length"
                :indeterminate="filters.qualityTransitions.length > 0 && filters.qualityTransitions.length < ALL_QUALITY_TRANSITIONS.length"
                @change="toggleAllOptions(filters.qualityTransitions, ALL_QUALITY_TRANSITIONS)">
              <span class="font-medium">בחר הכל</span>
            </label>
            <label v-for="key in ALL_QUALITY_TRANSITIONS" :key="key" class="multiselect-option">
              <input type="checkbox" :value="key" v-model="filters.qualityTransitions" class="h-3.5 w-3.5 flex-shrink-0">
              <span dir="ltr" class="truncate">{{ qualityTransitionLabel(key) }}</span>
            </label>
          </div>
        </div>

        <label class="flex items-center gap-2 text-sm cursor-pointer">
          <input v-model="filters.criticalOnly" type="checkbox" class="h-4 w-4">
          <span class="text-dark-text">קריטיים בלבד</span>
        </label>
        <label class="flex items-center gap-2 text-sm cursor-pointer">
          <input v-model="filters.statusOnly" type="checkbox" class="h-4 w-4">
          <span class="text-dark-text">שינויי סטטוס בלבד</span>
        </label>
        <button type="button" class="btn-secondary text-sm py-1 px-3 mr-auto" :disabled="loading" @click="resetFilters">נקה</button>
      </div>

      <div v-if="!loading && !error && total > 0" class="mt-3 text-sm text-dark-muted">
        <template v-if="total > limit">
          מציג {{ offset + 1 }}–{{ Math.min(offset + limit, total) }} מתוך {{ total }}
        </template>
        <template v-else>
          {{ total }} רשומות
        </template>
        <template v-if="totalUniqueIPs !== total"> ({{ totalUniqueIPs }} כתובות)</template>
      </div>
    </div>

    <div v-if="loading" class="flex justify-center items-center h-32">
      <div class="animate-spin rounded-full h-10 w-10 border-b-2 border-blue-500"></div>
    </div>

    <div v-else-if="error" class="bg-red-900/30 border-r-4 border-red-500 text-red-300 p-4 rounded">
      <p>{{ error }}</p>
    </div>

    <div v-else-if="rows.length === 0" class="card p-6 text-center text-dark-muted">לא נמצאו שינויי סטטוס</div>

    <div v-else class="card overflow-x-auto">
      <table class="min-w-full divide-y divide-dark-border">
        <thead class="bg-dark-surface">
          <tr>
            <th class="px-4 py-3 text-right text-sm font-medium text-dark-muted uppercase tracking-wider">זמן</th>
            <th class="px-4 py-3 text-right text-sm font-medium text-dark-muted uppercase tracking-wider">יעד</th>
            <th class="px-4 py-3 text-right text-sm font-medium text-dark-muted uppercase tracking-wider">מעבר</th>
            <th class="px-4 py-3 text-right text-sm font-medium text-dark-muted uppercase tracking-wider">חומרה</th>
          </tr>
        </thead>
        <tbody class="bg-dark-card divide-y divide-dark-border">
          <tr
            v-for="entry in rows"
            :key="entry.id"
            :class="entry.hasCriticalDevice ? 'row-critical' : ''"
            class="hover:bg-dark-surface/50 transition-colors"
          >
            <td class="px-4 py-3 whitespace-nowrap text-sm text-dark-muted">{{ formatDate(entry.timestamp) }}</td>
            <td class="px-4 py-3 text-sm text-dark-text">
              <div class="bidi-text">{{ entry.ip ?? entry.targetId ?? '-' }}</div>
              <div v-if="entry.deviceNames.length" class="text-sm text-dark-muted mt-1">
                התקן:
                <template v-for="(name, i) in entry.deviceNames" :key="name">
                  <span v-if="i > 0">, </span>
                  <button class="name-link bidi-text" @click="navigateToDevice(entry.deviceIds[i])">{{ name }}</button>
                </template>
              </div>
              <div v-if="entry.panelNames.length" class="text-sm text-dark-muted mt-1">
                פאנל:
                <template v-for="(name, i) in entry.panelNames" :key="name">
                  <span v-if="i > 0">, </span>
                  <button class="name-link bidi-text" @click="navigateToDashboard(entry.panelDashboardIds[i])">{{ name }}</button>
                </template>
              </div>
              <div v-if="entry.dashboardNames.length" class="text-sm text-dark-muted mt-1">
                לוח:
                <template v-for="(name, i) in entry.dashboardNames" :key="name">
                  <span v-if="i > 0">, </span>
                  <button class="name-link bidi-text" @click="navigateToDashboard(entry.dashboardIds[i])">{{ name }}</button>
                </template>
              </div>
            </td>
            <td class="px-4 py-3 whitespace-nowrap text-sm text-dark-text">
              <div v-if="entry.statusChanged" class="flex items-center gap-1 flex-wrap">
                <span :class="['status-pill', statusPillClass(entry.previousStatus)]">{{ statusLabel(entry.previousStatus) }}</span>
                <span class="text-dark-muted">←</span>
                <span :class="['status-pill', statusPillClass(entry.newStatus)]">{{ statusLabel(entry.newStatus) }}</span>
              </div>
              <div v-if="entry.qualityChanged" class="flex items-center gap-1" :class="entry.statusChanged ? 'mt-1' : ''">
                <span :class="['quality-pill', qualityPillClass(entry.previousQuality)]">{{ qualityLabel(entry.previousQuality) }}</span>
                <span class="text-dark-muted text-sm">←</span>
                <span :class="['quality-pill', qualityPillClass(entry.newQuality)]">{{ qualityLabel(entry.newQuality) }}</span>
              </div>
            </td>
            <td class="px-4 py-3 whitespace-nowrap text-sm">
              <span :class="['severity-pill', severityClass(entry)]">{{ severityText(entry) }}</span>
            </td>
          </tr>
        </tbody>
      </table>
    </div>

    <!-- Pagination -->
    <div v-if="!loading && !error && total > limit" class="flex items-center justify-between mt-4">
      <div class="text-sm text-dark-muted">
        עמוד {{ Math.floor(offset / limit) + 1 }} מתוך {{ Math.ceil(total / limit) }}
      </div>
      <div class="flex gap-2">
        <button
          class="btn-secondary text-sm py-1 px-4"
          :disabled="offset === 0 || loading"
          @click="fetchPage(Math.max(0, offset - limit))"
        >הקודם</button>
        <button
          class="btn-secondary text-sm py-1 px-4"
          :disabled="offset + limit >= total || loading"
          @click="fetchPage(offset + limit)"
        >הבא</button>
      </div>
    </div>
  </div>
</template>

<script setup>
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import apiService from '../services/api'
import { formatDateTime24 } from '../utils/dateTime'
import { createRequestAbortManager, isAbortError } from '../utils/requestAbort'
import { translateApiError } from '../utils/apiErrors'

const { t } = useI18n()
const router = useRouter()
const route = useRoute()

// ── Pagination & data ─────────────────────────────────────────────────────────
const rows = ref([])
const loading = ref(true)
const error = ref(null)
const total = ref(0)
const totalUniqueIPs = ref(0)
const offset = ref(0)
const limit = 500

// ── Correlated outages (drill-down button) ─────────────────────────────────────
const correlatedOutages = ref([])
const hasCorrelatedOutages = computed(() => correlatedOutages.value.length > 0)

// ── Counters ──────────────────────────────────────────────────────────────────
const emptyBreakdown = () => ({ count: 0, nowUp: 0, nowFlickering: 0, nowDown: 0 })
const counters = ref({
  today: 0, todayDevices: 0, last7Days: 0, last7DaysDevices: 0, sinceSunday: 0, sinceSundayDevices: 0,
  downToday: emptyBreakdown(), down7Days: emptyBreakdown(), downSinceSunday: emptyBreakdown(),
  flickeringToday: emptyBreakdown(), flickering7Days: emptyBreakdown(), flickeringSinceSunday: emptyBreakdown(),
})

// ── Dashboard / panel options ─────────────────────────────────────────────────
const availableDashboardsData = ref([])  // full dashboard objects {id, name}
const availablePanels = ref([])          // panel names for currently selected dashboards
const availableDashboards = computed(() => availableDashboardsData.value.map(d => d.name))

// ── Transition options (hardcoded — all meaningful combinations) ───────────────
const ALL_TRANSITIONS = ['DOWN→UP', 'UP→DOWN', 'UP→FLICKERING', 'FLICKERING→UP', 'FLICKERING→DOWN', 'DOWN→FLICKERING']
const ALL_QUALITY_TRANSITIONS = ['GOOD→DEGRADED', 'GOOD→BAD', 'DEGRADED→GOOD', 'DEGRADED→BAD', 'BAD→GOOD', 'BAD→DEGRADED']

// ── Dropdown open state ───────────────────────────────────────────────────────
const dashboardsOpen = ref(false)
const panelsOpen = ref(false)
const transitionsOpen = ref(false)
const qualityTransitionsOpen = ref(false)
const dashboardDropdownRef = ref(null)
const panelDropdownRef = ref(null)
const transitionDropdownRef = ref(null)
const qualityTransitionDropdownRef = ref(null)

const excludeMuted = ref(true)

// ── Filters ───────────────────────────────────────────────────────────────────
const filters = ref({
  from: hoursAgoStr(24),
  to: todayStr(),
  criticalOnly: false,
  statusOnly: false,
  search: '',
  dashboards: [],
  panels: [],
  transitions: [],
  qualityTransitions: []
})

const requests = createRequestAbortManager()
let _panelLoadController = null
let _filterTimer = null

// ── Date helpers ──────────────────────────────────────────────────────────────
function localDateStr(d) {
  return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`
}
function localTimeStr(d) {
  return `${String(d.getHours()).padStart(2, '0')}:${String(d.getMinutes()).padStart(2, '0')}`
}
function todayStr() { return localDateStr(new Date()) + 'T23:59' }
function todayMidnightStr() { return localDateStr(new Date()) + 'T00:00' }
function sinceSundayStr() {
  const d = new Date()
  d.setDate(d.getDate() - d.getDay())
  return `${localDateStr(d)}T00:00`
}
function hoursAgoStr(n) {
  const d = new Date()
  d.setHours(d.getHours() - n)
  return `${localDateStr(d)}T${localTimeStr(d)}`
}
function toUTCParam(localStr) {
  if (!localStr) return ''
  const d = new Date(localStr)
  return isNaN(d.getTime()) ? '' : d.toISOString().slice(0, 16)
}

// ── Display helpers ───────────────────────────────────────────────────────────
function normalizeStatus(value) {
  const v = String(value || 'UNKNOWN').toUpperCase()
  return v === 'UP' || v === 'DOWN' || v === 'FLICKERING' ? v : 'UNKNOWN'
}
function normalizeQuality(value) {
  const v = String(value || 'UNKNOWN').toUpperCase()
  return v === 'GOOD' || v === 'DEGRADED' || v === 'BAD' || v === 'UNKNOWN' ? v : 'UNKNOWN'
}
function isCriticalStatus(status) {
  return status === 'DOWN' || status === 'FLICKERING'
}
function formatDate(value) { return formatDateTime24(value) }

function statusPillClass(status) {
  switch (status) {
    case 'UP':        return 'status-pill-up'
    case 'DOWN':      return 'status-pill-down'
    case 'FLICKERING': return 'status-pill-flickering'
    default:          return 'status-pill-unknown'
  }
}
function statusLabel(status) {
  const key = String(status || '').toLowerCase()
  if (key === 'up' || key === 'down' || key === 'flickering') return t(`common.status.${key}`)
  return t('common.status.unknown')
}
function qualityLabel(quality) {
  switch (String(quality || '').toUpperCase()) {
    case 'GOOD':     return t('device.qualityLevels.goodShort')
    case 'DEGRADED': return t('device.qualityLevels.degradedShort')
    case 'BAD':      return t('device.qualityLevels.badShort')
    case 'UNKNOWN':  return t('device.qualityLevels.unknownShort')
    default:         return quality
  }
}
// Ordinal rank of each concrete quality level (matches backend QualityToInt:
// BAD=0, DEGRADED=1, GOOD=2). UNKNOWN is intentionally excluded — it isn't
// "better" or "worse" than a concrete level, just a loss/gain of visibility.
const QUALITY_RANK = { BAD: 0, DEGRADED: 1, GOOD: 2 }

function severityText(entry) {
  // Status-based wording only applies when the status itself actually
  // changed — otherwise a quality-only event recorded while the device sits
  // at DOWN/FLICKERING (e.g. FLICKERING→FLICKERING, BAD→DEGRADED) would be
  // misread as a fresh status decline just because newStatus is DOWN/FLICKERING.
  if (entry.statusChanged) {
    if (entry.newStatus === 'DOWN') return 'קריטי: סטטוס ירד'
    if (entry.newStatus === 'FLICKERING') {
      return entry.previousStatus === 'DOWN' ? 'סטטוס השתפר' : 'אזהרה: סטטוס ירד'
    }
    return 'סטטוס השתפר'
  }
  if (entry.qualityChanged) {
    if (entry.previousQuality === 'UNKNOWN' || entry.newQuality === 'UNKNOWN') return 'איכות לא ידועה'
    if (QUALITY_RANK[entry.newQuality] > QUALITY_RANK[entry.previousQuality]) return 'איכות השתפרה'
    if (entry.newQuality === 'BAD') return 'איכות גרועה'
    return 'איכות ירדה'
  }
  return 'סטטוס השתפר'
}
function severityClass(entry) {
  if (entry.statusChanged) {
    if (entry.newStatus === 'DOWN') return 'severity-critical'
    if (entry.newStatus === 'FLICKERING') {
      return entry.previousStatus === 'DOWN' ? 'severity-info' : 'severity-warning'
    }
    return 'severity-info'
  }
  if (entry.qualityChanged) {
    if (entry.previousQuality === 'UNKNOWN' || entry.newQuality === 'UNKNOWN') return 'severity-info'
    if (QUALITY_RANK[entry.newQuality] > QUALITY_RANK[entry.previousQuality]) return 'severity-info'
    if (entry.newQuality === 'BAD') return 'severity-critical'
    return 'severity-warning'
  }
  return 'severity-info'
}
function qualityPillClass(quality) {
  switch (quality) {
    case 'GOOD':     return 'quality-pill-good'
    case 'DEGRADED': return 'quality-pill-degraded'
    case 'BAD':      return 'quality-pill-bad'
    case 'UNKNOWN':  return 'quality-pill-unknown'
    default:         return 'quality-pill-good'
  }
}
function toggleAllOptions(arr, allOptions) {
  if (arr.length === allOptions.length) {
    arr.splice(0)
  } else {
    arr.splice(0, arr.length, ...allOptions)
  }
}

function transitionLabel(key) {
  const [prev, next] = key.split('→')
  return `${statusLabel(prev)} ← ${statusLabel(next)}`
}

function qualityTransitionLabel(key) {
  const [prev, next] = key.split('→')
  const qLabel = q => {
    switch (q) {
      case 'GOOD':     return t('device.qualityLevels.goodShort')
      case 'DEGRADED': return t('device.qualityLevels.degradedShort')
      case 'BAD':      return t('device.qualityLevels.badShort')
      default:         return q
    }
  }
  return `${qLabel(prev)} ← ${qLabel(next)}`
}

// ── Map backend row → display row ────────────────────────────────────────────
function mapRow(r) {
  const prev = normalizeStatus(r.previous_status)
  const next = normalizeStatus(r.new_status)
  const prevQ = normalizeQuality(r.previous_quality)
  const nextQ = normalizeQuality(r.new_quality)
  return {
    id: r.id,
    timestamp: r.timestamp,
    targetId: r.target_id,
    ip: r.ip || null,
    previousStatus: prev,
    newStatus: next,
    previousQuality: prevQ,
    newQuality: nextQ,
    statusChanged: prev !== next,
    qualityChanged: prevQ !== nextQ,
    hasCriticalDevice: r.has_critical_device || false,
    deviceNames: r.device_names || [],
    deviceIds: r.device_ids || [],
    panelNames: r.panel_names || [],
    panelDashboardIds: r.panel_dashboard_ids || [],
    dashboardNames: r.dashboard_names || [],
    dashboardIds: r.dashboard_ids || [],
  }
}

// ── Build query params ────────────────────────────────────────────────────────
// Every filter except the date range (from/to) — shared between the row list
// and the summary counters above, so "הסתר מושתקים" and the rest always
// narrow both the same way. The counters have their own fixed periods
// (today/7 days/since Sunday), so a from/to range doesn't apply to them.
function buildNonDateFilterParams() {
  const p = {}
  if (filters.value.search) p.search = filters.value.search
  if (filters.value.criticalOnly) p.critical_only = 'true'
  if (filters.value.statusOnly) p.status_only = 'true'
  if (excludeMuted.value) p.exclude_muted = 'true'
  if (filters.value.transitions.length) p.transitions = filters.value.transitions
  if (filters.value.qualityTransitions.length) p.quality_transitions = filters.value.qualityTransitions
  if (filters.value.dashboards.length) p.dashboards = filters.value.dashboards
  if (filters.value.panels.length) p.panels = filters.value.panels
  return p
}

function buildParams(pageOffset) {
  const p = { ...buildNonDateFilterParams(), limit, offset: pageOffset }
  if (filters.value.from) p.from = toUTCParam(filters.value.from)
  if (filters.value.to) p.to = toUTCParam(filters.value.to)
  return p
}

// ── Data fetching ─────────────────────────────────────────────────────────────
async function fetchPage(newOffset = 0) {
  const controller = requests.begin('load')
  try {
    loading.value = true
    error.value = null

    // Independent requests — run in parallel instead of sequentially, since
    // the row list doesn't depend on the counters (or the correlated-outage
    // check, or vice versa).
    const [, response] = await Promise.all([
      fetchStatusCounters(controller),
      apiService.getStatusHistory(buildParams(newOffset), { signal: controller.signal }),
      fetchCorrelatedOutages(controller),
    ])
    if (!requests.isCurrent('load', controller)) return

    const data = response.data
    rows.value = (data.rows || []).map(mapRow)
    total.value = data.total || 0
    totalUniqueIPs.value = data.total_unique_ips || 0
    offset.value = data.offset ?? newOffset
  } catch (err) {
    if (isAbortError(err) || !requests.isCurrent('load', controller)) return
    error.value = translateApiError(err, 'שגיאה בטעינת היסטוריית הסטטוס')
  } finally {
    if (requests.isCurrent('load', controller)) loading.value = false
    requests.clear('load', controller)
  }
}

// Params shared by both the correlated-outages check here and the
// drill-down page it links to (goToCorrelatedOutages) — date range plus
// every non-date filter, so "relevant for the applied filters" always means
// exactly what's on screen.
function buildCorrelatedOutageParams() {
  const p = { ...buildNonDateFilterParams() }
  if (filters.value.from) p.from = toUTCParam(filters.value.from)
  if (filters.value.to) p.to = toUTCParam(filters.value.to)
  return p
}

async function fetchCorrelatedOutages(controller) {
  try {
    const response = await apiService.getCorrelatedOutages(buildCorrelatedOutageParams(), { signal: controller.signal })
    if (!requests.isCurrent('load', controller)) return
    correlatedOutages.value = response.data?.events || []
  } catch (e) {
    if (isAbortError(e) || !requests.isCurrent('load', controller)) throw e
    correlatedOutages.value = []
  }
}

function goToCorrelatedOutages() {
  router.push({ name: 'CorrelatedOutages', query: buildCorrelatedOutageParams() })
}

// now_up/now_flickering/now_down are a true current-status snapshot (from
// targets.last_status), not derived from other event counts: of the distinct
// targets that transitioned to DOWN in this period, how many are, right now,
// UP / FLICKERING / still DOWN.
function parseBreakdown(obj) {
  return {
    count: Number(obj?.count) || 0,
    countCritical: Number(obj?.count_critical) || 0,
    nowUp: Number(obj?.now_up) || 0,
    nowUpCritical: Number(obj?.now_up_critical) || 0,
    nowFlickering: Number(obj?.now_flickering) || 0,
    nowFlickeringCritical: Number(obj?.now_flickering_critical) || 0,
    nowDown: Number(obj?.now_down) || 0,
    nowDownCritical: Number(obj?.now_down_critical) || 0,
  }
}

// controller is the same request-tracking token fetchPage registered — used
// to discard this response if a newer fetchPage call has since superseded it
// (previously this assigned counters.value unconditionally, so a slow,
// stale response arriving after a newer one could silently overwrite
// current data with outdated counters).
async function fetchStatusCounters(controller) {
  try {
    const response = await apiService.getStatusChangeSummary(buildNonDateFilterParams(), { signal: controller.signal })
    if (!requests.isCurrent('load', controller)) return
    const d = response.data ?? {}
    counters.value = {
      today: Number(d.today) || 0,
      todayDevices: Number(d.today_devices) || 0,
      last7Days: Number(d.last_7_days) || 0,
      last7DaysDevices: Number(d.last_7_days_devices) || 0,
      sinceSunday: Number(d.since_sunday) || 0,
      sinceSundayDevices: Number(d.since_sunday_devices) || 0,
      downToday: parseBreakdown(d.down_today),
      down7Days: parseBreakdown(d.down_7_days),
      downSinceSunday: parseBreakdown(d.down_since_sunday),
      flickeringToday: parseBreakdown(d.flickering_today),
      flickering7Days: parseBreakdown(d.flickering_7_days),
      flickeringSinceSunday: parseBreakdown(d.flickering_since_sunday),
    }
  } catch (e) {
    if (isAbortError(e) || !requests.isCurrent('load', controller)) throw e
    counters.value = {
      today: 0, todayDevices: 0, last7Days: 0, last7DaysDevices: 0, sinceSunday: 0, sinceSundayDevices: 0,
      downToday: emptyBreakdown(), down7Days: emptyBreakdown(), downSinceSunday: emptyBreakdown(),
      flickeringToday: emptyBreakdown(), flickering7Days: emptyBreakdown(), flickeringSinceSunday: emptyBreakdown(),
    }
  }
}

async function loadDashboardOptions() {
  try {
    const response = await apiService.getDashboards()
    availableDashboardsData.value = Array.isArray(response.data) ? response.data : []
  } catch {
    availableDashboardsData.value = []
  }
}

// ── Dashboard selection → load matching panels ────────────────────────────────
watch(
  () => filters.value.dashboards.join('\x00'),
  async () => {
    if (_panelLoadController) { _panelLoadController.abort(); _panelLoadController = null }
    if (!filters.value.dashboards.length) {
      availablePanels.value = []
      filters.value.panels = []
      return
    }

    _panelLoadController = new AbortController()
    const { signal } = _panelLoadController
    try {
      const ids = filters.value.dashboards
        .map(name => availableDashboardsData.value.find(d => d.name === name)?.id)
        .filter(id => id != null)

      const details = await Promise.all(
        ids.map(id => apiService.getDashboard(id, { signal }).then(r => r.data).catch(() => null))
      )

      const panelSet = new Set()
      details.filter(Boolean).forEach(d => (d.panels || []).forEach(p => panelSet.add(p.name)))
      availablePanels.value = Array.from(panelSet).sort((a, b) => a.localeCompare(b, 'he'))

      const valid = new Set(availablePanels.value)
      filters.value.panels = filters.value.panels.filter(p => valid.has(p))
    } catch (e) {
      if (!isAbortError(e)) availablePanels.value = []
    }
  }
)

// ── Filter watchers → refetch ─────────────────────────────────────────────────
function refetch(delay = 0) {
  clearTimeout(_filterTimer)
  _filterTimer = setTimeout(() => fetchPage(0), delay)
}

watch(excludeMuted, () => fetchPage(0))
watch([() => filters.value.from, () => filters.value.to], () => refetch(500))
watch(() => filters.value.search, () => refetch(300))
watch(
  [
    () => filters.value.criticalOnly,
    () => filters.value.statusOnly,
    () => filters.value.transitions.join('\x00'),
    () => filters.value.qualityTransitions.join('\x00'),
    () => filters.value.dashboards.join('\x00'),
    () => filters.value.panels.join('\x00'),
  ],
  () => refetch(0)
)

// ── Name click handlers ───────────────────────────────────────────────────────
function navigateToDevice(id) {
  if (id) router.push('/device/' + id)
}
function navigateToDashboard(id) {
  if (id) router.push('/panel/' + id)
}

// Navigates to the dedicated device-list drill-down for a "went down"/"went
// unstable" counter, carrying over every active filter except the date range
// (the target page has its own fixed today/7-days/since-Sunday period), so
// the list there matches exactly what the clicked counter was counting.
// Every sub-counter for the same period+status (the total, and however many
// current-status breakdown numbers exist) points here too — they all
// describe the same underlying device list.
function navigateToDownDevices(period, status = 'down') {
  router.push({ name: 'DownDevices', query: { period, status, ...buildNonDateFilterParams() } })
}

// Clicking a card's big number applies that period as the date-range filter
// on this page's own row list below (today/7-days/since-Sunday), leaving
// every other filter untouched.
function applyPeriodFilter(period) {
  const fromMap = {
    today: todayMidnightStr(),
    '7days': hoursAgoStr(7 * 24),
    sunday: sinceSundayStr(),
  }
  filters.value = { ...filters.value, from: fromMap[period], to: todayStr() }
}

// ── Reset ─────────────────────────────────────────────────────────────────────
function resetFilters() {
  filters.value = {
    from: hoursAgoStr(24),
    to: todayStr(),
    criticalOnly: false,
    statusOnly: false,
    search: '',
    dashboards: [],
    panels: [],
    transitions: [],
    qualityTransitions: []
  }
  fetchPage(0)
}

// ── Click-outside: close dropdowns ────────────────────────────────────────────
function onDocClick(e) {
  if (dashboardDropdownRef.value && !dashboardDropdownRef.value.contains(e.target)) dashboardsOpen.value = false
  if (panelDropdownRef.value && !panelDropdownRef.value.contains(e.target)) panelsOpen.value = false
  if (transitionDropdownRef.value && !transitionDropdownRef.value.contains(e.target)) transitionsOpen.value = false
  if (qualityTransitionDropdownRef.value && !qualityTransitionDropdownRef.value.contains(e.target)) qualityTransitionsOpen.value = false
}

// ── Host network history (gateway/domain-controller transitions) ───────────
// Separate from the per-device status-history above — see
// migration 057_host_network_history.sql. Small, rare dataset: fetched once
// on mount, collapsed by default so it doesn't compete for attention with
// the device history that's the page's main purpose.
const hostNetworkHistory = ref([])
const hostNetworkHistoryOpen = ref(false)

function hostNetworkKindLabel(kind) {
  return kind === 'domain' ? 'בקר דומיין' : 'שער ברירת מחדל'
}

async function loadHostNetworkHistory() {
  try {
    const res = await apiService.getHostNetworkHistory({ limit: 100 })
    hostNetworkHistory.value = res.data?.rows || []
  } catch {
    // Non-fatal: panel just stays hidden
  }
}

onMounted(async () => {
  // Deep-link from a dashboard's toolbar ("שינויי סטטוס אחרונים"): pre-select
  // that dashboard as a filter. Needs loadDashboardOptions to resolve first
  // since the filter is stored by dashboard *name*, not id.
  const dashboardIdParam = route.query.dashboardId
  if (dashboardIdParam) {
    await loadDashboardOptions()
    const match = availableDashboardsData.value.find(d => String(d.id) === String(dashboardIdParam))
    if (match) filters.value.dashboards = [match.name]
    fetchPage(0)
  } else {
    loadDashboardOptions()
    fetchPage(0)
  }
  loadHostNetworkHistory()
  document.addEventListener('mousedown', onDocClick)
})

onUnmounted(() => {
  clearTimeout(_filterTimer)
  if (_panelLoadController) _panelLoadController.abort()
  requests.abortAll()
  document.removeEventListener('mousedown', onDocClick)
})
</script>

<style scoped>
.multiselect-trigger {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 0.5rem;
  width: 160px;
  padding: 0.375rem 0.75rem;
  font-size: 0.875rem;
  color: #e2e8f0;
  background: #334155;
  border: 1px solid #475569;
  border-radius: 0.5rem;
  cursor: pointer;
  transition: border-color 0.15s;
  white-space: nowrap;
}
.multiselect-trigger:hover { border-color: #60a5fa; }

.multiselect-arrow {
  font-size: 0.7rem;
  color: #94a3b8;
  transition: transform 0.15s;
  flex-shrink: 0;
}
.multiselect-arrow-open { transform: rotate(180deg); }

.multiselect-dropdown {
  position: absolute;
  top: calc(100% + 4px);
  right: 0;
  min-width: 200px;
  max-height: 220px;
  overflow-y: auto;
  background: #1e293b;
  border: 1px solid #334155;
  border-radius: 0.69rem;
  box-shadow: 0 8px 28px rgba(0, 0, 0, 0.28);
  z-index: 50;
  padding: 0.25rem;
}

.multiselect-option {
  display: flex;
  align-items: center;
  gap: 0.5rem;
  padding: 0.35rem 0.6rem;
  border-radius: 0.33rem;
  cursor: pointer;
  font-size: 0.82rem;
  color: #e2e8f0;
  user-select: none;
}
.multiselect-option:hover { background: rgba(96, 165, 250, 0.1); }
.multiselect-selectall {
  border-bottom: 1px solid #334155;
  margin-bottom: 0.25rem;
  padding-bottom: 0.45rem;
}

.row-critical > td:first-child { border-right: 4px solid #fb923c; }

.status-pill {
  display: inline-flex;
  align-items: center;
  border-radius: 9999px;
  padding: 2px 8px;
  font-size: 12px;
  font-weight: 700;
}
.status-pill-up        { background: rgba(16, 185, 129, 0.16); color: #34d399; }
.status-pill-down      { background: rgba(239, 68, 68, 0.16);  color: #f87171; }
.status-pill-flickering { background: rgba(250, 204, 21, 0.16); color: #facc15; }
.status-pill-unknown   { background: rgba(107, 114, 128, 0.2); color: #d1d5db; }

.severity-pill {
  display: inline-flex;
  align-items: center;
  border-radius: 9999px;
  padding: 2px 10px;
  font-size: 12px;
  font-weight: 700;
}
.severity-critical { background: rgba(239, 68, 68, 0.2);  color: #fca5a5; }
.severity-warning  { background: rgba(250, 204, 21, 0.2); color: #facc15; }
.severity-info     { background: rgba(59, 130, 246, 0.2); color: #93c5fd; }

.quality-pill {
  display: inline-flex;
  align-items: center;
  border-radius: 9999px;
  padding: 1px 6px;
  font-size: 11px;
  font-weight: 600;
}
.quality-pill-good     { background: rgba(16, 185, 129, 0.12); color: #6ee7b7; }
.quality-pill-degraded { background: rgba(250, 204, 21, 0.12); color: #facc15; }
.quality-pill-bad      { background: rgba(239, 68, 68, 0.12);  color: #fca5a5; }
.quality-pill-unknown  { background: rgba(156, 163, 175, 0.12); color: #d1d5db; }

.name-link {
  background: none;
  border: none;
  padding: 0;
  font: inherit;
  color: inherit;
  cursor: pointer;
  text-decoration: underline;
  text-underline-offset: 2px;
  text-decoration-color: rgba(148, 163, 184, 0.4);
}
.name-link:hover { text-decoration-color: rgba(203, 213, 225, 1); }

.correlated-outage-banner {
  display: flex;
  align-items: center;
  gap: 0.6rem;
  width: 100%;
  margin-bottom: 1.5rem;
  padding: 0.7rem 1rem;
  border-radius: 0.69rem;
  border: 1px solid rgba(251, 146, 60, 0.4);
  background: rgba(251, 146, 60, 0.1);
  color: #fdba74;
  font-size: 0.875rem;
  font-weight: 600;
  text-align: right;
  direction: rtl;
  cursor: pointer;
  transition: background 0.15s, border-color 0.15s;
}
.correlated-outage-banner:hover {
  background: rgba(251, 146, 60, 0.16);
  border-color: rgba(251, 146, 60, 0.6);
}
.correlated-outage-banner-icon {
  flex-shrink: 0;
  font-size: 1rem;
}
.correlated-outage-banner-arrow {
  margin-inline-start: auto;
  flex-shrink: 0;
}

.counter-sentence {
  cursor: pointer;
  border-radius: 0.42rem;
  margin: -0.15rem -0.3rem;
  padding: 0.15rem 0.3rem;
  transition: background 0.15s;
  white-space: nowrap;
  overflow-x: auto;
  /* overflow:auto boxes don't reliably inherit RTL content/scroll anchoring
     from an ancestor — without this, an RTL sentence narrower than its flex-1
     box floats at the far left with a dead gap instead of hugging the right
     edge next to the number. */
  direction: rtl;
  text-align: right;
  scrollbar-width: thin;
}
.counter-sentence::-webkit-scrollbar { height: 4px; }
.counter-sentence::-webkit-scrollbar-thumb { background: rgba(148, 163, 184, 0.4); border-radius: 4px; }
.counter-sentence:hover {
  background: rgba(148, 163, 184, 0.08);
}

.stat-num {
  font-size: 1.6rem;
  font-weight: 800;
  line-height: 1;
  font-variant-numeric: tabular-nums;
}
.stat-lbl {
  font-size: 0.75rem;
  font-weight: 500;
  text-align: center;
  margin-bottom: 0.15rem;
}
</style>

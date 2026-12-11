<template>
  <div class="w-full px-4 py-6">
    <!-- Header -->
    <div class="flex flex-col md:flex-row md:items-center md:justify-between gap-3 mb-6">
      <div>
        <h1 class="text-2xl font-bold text-dark-text">{{ windowTitle }}</h1>
        <p class="text-sm text-dark-muted mt-1">{{ windowLabel }}</p>
        <p v-if="!loading && !error" class="text-sm font-medium mt-1" :class="summaryParagraph.verdictCls">{{ summaryParagraph.verdict }}</p>
      </div>
      <div class="flex items-center gap-3">
        <button
          class="flex items-center gap-2 px-3 py-1.5 rounded-lg border border-dark-border bg-dark-surface text-sm font-medium transition-colors disabled:opacity-40 disabled:cursor-not-allowed"
          :class="isSaved ? 'text-amber-400' : 'text-dark-muted hover:text-dark-text'"
          :disabled="loading || savingSummary"
          @click="toggleSaved"
          :title="isSaved ? 'הסר משמורים' : 'שמור סיכום זה לצמיתות'"
        >
          <span>{{ isSaved ? '★' : '☆' }}</span>
          <span>שמור</span>
        </button>
        <button
          class="flex items-center gap-2 px-3 py-1.5 rounded-lg border border-dark-border bg-dark-surface text-sm font-medium text-dark-muted hover:text-dark-text transition-colors disabled:opacity-40 disabled:cursor-not-allowed"
          :disabled="loading || exporting"
          @click="downloadExcel"
          title="הורד סיכום כקובץ Excel"
        >
          <span>{{ exporting ? '⏳' : '⬇' }}</span>
          <span>Excel</span>
        </button>
        <button class="btn-secondary" @click="$router.back()">חזרה</button>
      </div>
    </div>

    <!-- Notes -->
    <div class="card mb-5 p-0 overflow-hidden">
      <div class="collapse-header w-full px-4 py-3"
           role="button" tabindex="0"
           @click="notesOpen = !notesOpen"
           @keydown.enter="notesOpen = !notesOpen">
        <div class="flex items-center gap-2">
          <span class="text-sm font-semibold text-dark-text">הערות למשמרת</span>
          <span v-if="noteContent && !notesOpen" class="text-xs text-dark-muted truncate max-w-xs">{{ noteContent.split('\n')[0] }}</span>
          <span v-if="noteSaved" class="text-xs text-green-400">✓ נשמר</span>
        </div>
        <span class="collapse-chevron" :class="{ collapsed: !notesOpen }">▾</span>
      </div>
      <div v-if="notesOpen" class="px-4 py-3">
        <textarea
          v-model="noteContent"
          rows="4"
          class="form-input w-full resize-y text-sm"
          placeholder="הוסף הערות למשמרת זו..."
          dir="rtl"
          @input="noteSaved = false"
        ></textarea>
        <div class="flex justify-end mt-2">
          <button
            class="btn-primary text-sm px-4 py-1.5"
            :disabled="noteSaving"
            @click="saveNote"
          >{{ noteSaving ? 'שומר...' : 'שמור הערה' }}</button>
        </div>
      </div>
    </div>

    <!-- Time range picker -->
    <div class="card mb-5 px-4 py-3 flex flex-wrap items-center gap-3">
      <span class="text-xs font-semibold text-dark-muted shrink-0">טווח זמן</span>
      <div class="flex items-center gap-2 flex-wrap">
        <label class="text-xs text-dark-muted">מ:</label>
        <input type="time" v-model="rangeFrom" class="range-input" />
        <span class="text-dark-muted text-xs">←</span>
        <label class="text-xs text-dark-muted">עד:</label>
        <input type="time" v-model="rangeTo" class="range-input" />
      </div>
      <button class="text-xs text-dark-muted hover:text-dark-text border border-dark-border/60 rounded px-2 py-1 transition-colors shrink-0"
              @click="resetRange">
        איפוס לברירת מחדל
      </button>
    </div>

    <!-- Filters -->
    <div class="card mb-5 px-4 py-3">
      <input
        v-model="filters.search"
        type="text"
        class="form-input w-full mb-3"
        placeholder="חיפוש לפי שם התקן, IP, פאנל, לוח בקרה..."
        autocomplete="off"
      />
      <div class="flex flex-wrap items-end gap-x-4 gap-y-2">

        <!-- Dashboard multi-select -->
        <div class="relative" ref="dashboardDropdownRef">
          <label class="block text-xs text-dark-muted mb-1">לוחות</label>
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
          <label class="block text-xs text-dark-muted mb-1">פאנלים</label>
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
          <label class="block text-xs text-dark-muted mb-1">מעבר סטטוס</label>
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
          <label class="block text-xs text-dark-muted mb-1">מעבר איכות</label>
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
          <input v-model="excludeMuted" type="checkbox" class="h-4 w-4">
          <span class="text-dark-text">לא מושתקים בלבד</span>
        </label>
        <button type="button" class="btn-secondary text-sm py-1 px-3 mr-auto" @click="resetFilters">נקה</button>
      </div>
    </div>

    <!-- Loading -->
    <div v-if="loading" class="flex justify-center items-center h-64">
      <div class="animate-spin rounded-full h-12 w-12 border-b-2 border-blue-500"></div>
    </div>

    <!-- Error -->
    <div v-else-if="error" class="bg-red-900/30 border-r-4 border-red-500 text-red-300 p-4 rounded mb-4">
      {{ error }}
    </div>

    <template v-else>
      <!-- Summary paragraph -->
      <div class="card mb-6 p-0 overflow-hidden">
        <!-- Overview -->
        <div class="px-4 py-3 border-b border-dark-border/50 space-y-2">
          <p class="text-sm text-dark-text leading-6" v-html="boldNumbers(summaryParagraph.overview)"></p>
          <div v-if="summaryParagraph.timeFrom" class="timeline" dir="ltr">
            <span class="timeline-time font-bold">{{ summaryParagraph.timeFrom }}</span>
            <div class="timeline-track">
              <div class="timeline-dot timeline-dot-start"></div>
              <div class="timeline-line"></div>
              <div class="timeline-arrow">▶</div>
            </div>
            <span class="timeline-time font-bold">{{ summaryParagraph.timeTo }}</span>
          </div>
        </div>

        <div class="grid grid-cols-1 md:grid-cols-2 divide-y md:divide-y-0 md:divide-x divide-dark-border/50 rtl:divide-x-reverse">
          <!-- Status column -->
          <div class="px-4 py-3 space-y-1.5">
            <div class="text-xs font-semibold text-dark-muted uppercase tracking-wider mb-2">מצב התקנים</div>
            <div v-for="(item, idx) in summaryParagraph.status" :key="idx"
                 class="summary-item text-sm" :class="item.cls">
              <span class="summary-dot">{{ item.dot }}</span>
              <template v-for="(seg, si) in (expandedSummaryKeys.has('s'+idx) && item.fullSegs ? item.fullSegs : item.segs)" :key="si">
                <button v-if="seg.t === 'dev'" class="dev-name" @click="navigateToDevice(seg.id)">{{ seg.name }}</button>
                <button v-else-if="seg.t === 'more' && item.fullSegs" class="more-btn" @click="toggleExpand('s'+idx)">{{ seg.text }}</button>
                <span v-else-if="seg.t === 'status'" :class="seg.cls">{{ seg.text }}</span>
                <span v-else v-html="boldNumbers(seg.text)"></span>
              </template>
            </div>
            <div v-if="!summaryParagraph.status.length" class="text-sm text-dark-muted">לא נרשמו שינויי סטטוס.</div>
          </div>

          <!-- Outcome + Quality column -->
          <div class="px-4 py-3 space-y-3">
            <div v-if="summaryParagraph.outcome.length">
              <div class="text-xs font-semibold text-dark-muted uppercase tracking-wider mb-2">מאזן תקופה</div>
              <div v-for="(item, idx) in summaryParagraph.outcome" :key="idx"
                   class="summary-item text-sm" :class="item.cls">
                <span class="summary-dot">{{ item.dot }}</span>
                <template v-for="(seg, si) in (expandedSummaryKeys.has('o'+idx) && item.fullSegs ? item.fullSegs : item.segs)" :key="si">
                  <button v-if="seg.t === 'dev'" class="dev-name" @click="navigateToDevice(seg.id)">{{ seg.name }}</button>
                  <button v-else-if="seg.t === 'more' && item.fullSegs" class="more-btn" @click="toggleExpand('o'+idx)">{{ seg.text }}</button>
                  <span v-else-if="seg.t === 'status'" :class="seg.cls">{{ seg.text }}</span>
                  <span v-else v-html="boldNumbers(seg.text)"></span>
                </template>
              </div>
            </div>
            <div v-if="summaryParagraph.quality.length">
              <div class="text-xs font-semibold text-dark-muted uppercase tracking-wider mb-2" :class="summaryParagraph.outcome.length ? 'mt-3 pt-3 border-t border-dark-border/40' : ''">איכות</div>
              <div v-for="(item, idx) in summaryParagraph.quality" :key="idx"
                   class="summary-item text-sm" :class="item.cls">
                <span class="summary-dot">{{ item.dot }}</span>
                <template v-for="(seg, si) in (expandedSummaryKeys.has('q'+idx) && item.fullSegs ? item.fullSegs : item.segs)" :key="si">
                  <button v-if="seg.t === 'dev'" class="dev-name" @click="navigateToDevice(seg.id)">{{ seg.name }}</button>
                  <button v-else-if="seg.t === 'more' && item.fullSegs" class="more-btn" @click="toggleExpand('q'+idx)">{{ seg.text }}</button>
                  <span v-else-if="seg.t === 'status'" :class="seg.cls">{{ seg.text }}</span>
                  <span v-else v-html="boldNumbers(seg.text)"></span>
                </template>
              </div>
            </div>
            <div v-if="!summaryParagraph.outcome.length && !summaryParagraph.quality.length"
                 class="text-sm text-dark-muted">אין נתונים נוספים.</div>
          </div>
        </div>

        <!-- Exceptional -->
        <div v-if="summaryParagraph.exceptional.length"
             class="border-t border-dark-border/50 px-4 py-3 space-y-1.5 bg-dark-surface/40">
          <div class="text-xs font-semibold text-dark-muted uppercase tracking-wider mb-2">ממצאים חריגים</div>
          <div v-for="(item, i) in summaryParagraph.exceptional" :key="i"
               class="summary-item text-sm" :class="item.cls">
            <span class="summary-dot">{{ item.dot }}</span>
            <template v-for="(seg, si) in (expandedSummaryKeys.has('e'+i) && item.fullSegs ? item.fullSegs : item.segs)" :key="si">
              <button v-if="seg.t === 'dev'" class="dev-name" @click="navigateToDevice(seg.id)">{{ seg.name }}</button>
              <button v-else-if="seg.t === 'more' && item.fullSegs && !expandedSummaryKeys.has('e'+i)" class="more-btn" @click="toggleExpand('e'+i)">{{ seg.text }}</button>
              <span v-else-if="seg.t === 'more'">{{ seg.text }}</span>
              <span v-else-if="seg.t === 'status'" :class="seg.cls">{{ seg.text }}</span>
              <span v-else v-html="boldNumbers(seg.text)"></span>
            </template>
          </div>
        </div>
      </div>

      <!-- Device changes -->
      <div class="card mb-6 p-0 overflow-hidden">
        <div class="collapse-header w-full px-4 py-3"
             role="button" tabindex="0"
             @click="deviceChangesOpen = !deviceChangesOpen"
             @keydown.enter="deviceChangesOpen = !deviceChangesOpen">
          <div class="flex items-center gap-2">
            <span class="text-sm font-semibold text-dark-text">שינויי התקנים בתקופה</span>
            <span v-if="deviceChangesLoading" class="text-xs text-dark-muted">טוען…</span>
            <span v-else-if="deviceChangesTotalCount" class="text-xs px-1.5 py-0.5 rounded bg-dark-border/60 text-dark-muted">{{ deviceChangesTotalCount }}</span>
            <span v-else class="text-xs text-dark-muted">אין שינויים</span>
          </div>
          <span class="collapse-chevron" :class="{ collapsed: !deviceChangesOpen }">▾</span>
        </div>

        <div v-if="deviceChangesOpen" class="divide-y divide-dark-border/30">
          <div v-if="!deviceChangesLoading && deviceChangesTotalCount === 0" class="px-4 py-4 text-sm text-dark-muted text-center">
            לא נרשמו שינויי תצורת התקנים בתקופה זו.
          </div>

          <div v-if="deviceChangeSections.created.length" class="px-4 py-3">
            <div class="dc-section-label text-green-400">התקנים שנוספו <span class="dc-count">{{ deviceChangeSections.created.length }}</span></div>
            <div v-for="(e, i) in deviceChangeSections.created" :key="i" class="device-change-row">
              <span class="dc-icon text-green-400">+</span>
              <span class="dc-name bidi-text">{{ e.name }}</span>
              <span class="dc-ip">{{ e.ip }}</span>
              <span v-if="e.panelName" class="dc-location bidi-text">{{ e.panelName }}<span class="dc-location-db"> · {{ e.dashboardName }}</span></span>
              <span class="dc-meta">{{ e.when }} · {{ e.by }}</span>
            </div>
          </div>

          <div v-if="deviceChangeSections.deleted.length" class="px-4 py-3">
            <div class="dc-section-label text-red-400">התקנים שהוסרו <span class="dc-count">{{ deviceChangeSections.deleted.length }}</span></div>
            <div v-for="(e, i) in deviceChangeSections.deleted" :key="i" class="device-change-row">
              <span class="dc-icon text-red-400">−</span>
              <span class="dc-name bidi-text">{{ e.name }}</span>
              <span class="dc-ip">{{ e.ip }}</span>
              <span v-if="e.panelName" class="dc-location bidi-text">{{ e.panelName }}<span class="dc-location-db"> · {{ e.dashboardName }}</span></span>
              <span class="dc-meta">{{ e.when }} · {{ e.by }}</span>
            </div>
          </div>

          <div v-if="deviceChangeSections.renamed.length" class="px-4 py-3">
            <div class="dc-section-label text-blue-400">שינוי שם <span class="dc-count">{{ deviceChangeSections.renamed.length }}</span></div>
            <div v-for="(e, i) in deviceChangeSections.renamed" :key="i" class="device-change-row">
              <span class="dc-icon text-blue-400">✎</span>
              <span class="dc-name bidi-text">{{ e.from }}</span>
              <span class="dc-arrow">←</span>
              <span class="dc-name bidi-text">{{ e.to }}</span>
              <span v-if="e.panelName" class="dc-location bidi-text">{{ e.panelName }}<span class="dc-location-db"> · {{ e.dashboardName }}</span></span>
              <span class="dc-meta">{{ e.when }} · {{ e.by }}</span>
            </div>
          </div>

          <div v-if="deviceChangeSections.ipChanged.length" class="px-4 py-3">
            <div class="dc-section-label text-yellow-400">שינוי כתובת IP <span class="dc-count">{{ deviceChangeSections.ipChanged.length }}</span></div>
            <div v-for="(e, i) in deviceChangeSections.ipChanged" :key="i" class="device-change-row">
              <span class="dc-icon text-yellow-400">@</span>
              <span class="dc-name bidi-text">{{ e.name }}</span>
              <span class="dc-ip">{{ e.from }}</span>
              <span class="dc-arrow">←</span>
              <span class="dc-ip">{{ e.to }}</span>
              <span v-if="e.panelName" class="dc-location bidi-text">{{ e.panelName }}<span class="dc-location-db"> · {{ e.dashboardName }}</span></span>
              <span class="dc-meta">{{ e.when }} · {{ e.by }}</span>
            </div>
          </div>

          <div v-if="deviceChangeSections.muteToggled.length" class="px-4 py-3">
            <div class="dc-section-label text-slate-400">שינוי השתקה <span class="dc-count">{{ deviceChangeSections.muteToggled.length }}</span></div>
            <div v-for="(e, i) in deviceChangeSections.muteToggled" :key="i" class="device-change-row">
              <span class="dc-icon" :class="e.muted ? 'text-slate-400' : 'text-green-400'">{{ e.muted ? '✕' : '✓' }}</span>
              <span class="dc-name bidi-text">{{ e.name }}</span>
              <span class="text-xs" :class="e.muted ? 'text-slate-400' : 'text-green-400'">{{ e.muted ? 'הושתק' : 'בוטלה השתקה' }}</span>
              <span v-if="e.panelName" class="dc-location bidi-text">{{ e.panelName }}<span class="dc-location-db"> · {{ e.dashboardName }}</span></span>
              <span class="dc-meta">{{ e.when }} · {{ e.by }}</span>
            </div>
          </div>

          <div v-if="deviceChangeSections.criticalToggled.length" class="px-4 py-3">
            <div class="dc-section-label text-orange-400">שינוי סיווג קריטי <span class="dc-count">{{ deviceChangeSections.criticalToggled.length }}</span></div>
            <div v-for="(e, i) in deviceChangeSections.criticalToggled" :key="i" class="device-change-row">
              <span class="dc-icon text-orange-400">!</span>
              <span class="dc-name bidi-text">{{ e.name }}</span>
              <span class="text-xs" :class="e.critical ? 'text-orange-400' : 'text-slate-400'">{{ e.critical ? 'סומן כקריטי' : 'הוסר מקריטי' }}</span>
              <span v-if="e.panelName" class="dc-location bidi-text">{{ e.panelName }}<span class="dc-location-db"> · {{ e.dashboardName }}</span></span>
              <span class="dc-meta">{{ e.when }} · {{ e.by }}</span>
            </div>
          </div>
        </div>
      </div>

      <!-- Host network events (gateway/DC — the monitoring host's own connectivity, not a device) -->
      <div v-if="summary.host_network_events && summary.host_network_events.length" class="card mb-6 p-0 overflow-hidden">
        <div class="collapse-header w-full px-4 py-3"
             role="button" tabindex="0"
             @click="hostNetworkEventsOpen = !hostNetworkEventsOpen"
             @keydown.enter="hostNetworkEventsOpen = !hostNetworkEventsOpen">
          <div class="flex items-center gap-2">
            <span class="text-sm font-semibold text-dark-text">אירועי שער ברירת מחדל ודומיין (חיבור השרת המנטר עצמו)</span>
            <span class="text-xs px-1.5 py-0.5 rounded bg-dark-border/60 text-dark-muted">{{ summary.host_network_events.length }}</span>
          </div>
          <span class="collapse-chevron" :class="{ collapsed: !hostNetworkEventsOpen }">▾</span>
        </div>
        <div v-if="hostNetworkEventsOpen" class="divide-y divide-dark-border/30">
          <div v-for="ev in summary.host_network_events" :key="ev.id" class="px-4 py-3 flex items-center gap-2 flex-wrap">
            <span class="text-sm text-dark-text">{{ hostNetworkKindLabel(ev.kind) }}<span v-if="ev.domain_name" class="text-dark-muted"> ({{ ev.domain_name }})</span></span>
            <span class="text-xs font-mono text-dark-muted" dir="ltr">{{ ev.ip }}</span>
            <span class="cr-badge" :class="statusClass(ev.old_status)">{{ statusLabel(ev.old_status) }}</span>
            <span class="text-dark-muted">←</span>
            <span class="cr-badge" :class="statusClass(ev.new_status)">{{ statusLabel(ev.new_status) }}</span>
            <span class="text-xs text-dark-muted mr-auto">{{ formatTime(ev.occurred_at) }}</span>
          </div>
        </div>
      </div>

      <!-- Count cards -->
      <div class="grid grid-cols-2 sm:grid-cols-3 lg:grid-cols-5 gap-3 mb-6">
        <div class="card p-4 text-center">
          <div class="stat-lbl text-dark-muted">סה"כ שינויים</div>
          <div class="stat-num text-dark-text">{{ filteredSummary.total_changes }}</div>
        </div>
        <div class="filter-card card p-4 text-center"
             :class="activeFilter === 'down' ? 'ring-2 ring-red-500' : ''"
             @click="toggleFilter('down')">
          <div class="stat-lbl text-dark-muted">התקנים שנפלו</div>
          <div class="stat-num text-red-400">{{ filteredSummary.devices_down }}</div>
        </div>
        <div class="filter-card card p-4 text-center"
             :class="activeFilter === 'flickering' ? 'ring-2 ring-yellow-300' : ''"
             @click="toggleFilter('flickering')">
          <div class="stat-lbl text-dark-muted">התקנים לא יציבים</div>
          <div class="stat-num text-yellow-300">{{ filteredSummary.devices_flickering }}</div>
        </div>
        <div class="filter-card card p-4 text-center"
             :class="activeFilter === 'recovered' ? 'ring-2 ring-green-500' : ''"
             @click="toggleFilter('recovered')">
          <div class="stat-lbl text-dark-muted">התקנים שהתאוששו</div>
          <div class="stat-num text-green-400">{{ filteredSummary.devices_recovered }}</div>
        </div>
        <div class="filter-card card p-4 text-center border-amber-500/30 bg-amber-500/5"
             :class="activeFilter === 'critical' ? 'ring-2 ring-orange-400' : ''"
             @click="toggleFilter('critical')">
          <div class="stat-lbl text-amber-400/80">קריטיים שהושפעו</div>
          <div class="stat-num text-orange-400">{{ filteredSummary.critical_affected }}</div>
        </div>
      </div>

      <!-- Empty state -->
      <div v-if="!filteredSummary.dashboards || filteredSummary.dashboards.length === 0"
           class="card p-12 text-center border border-dark-border">
        <template v-if="summary.dashboards && summary.dashboards.length > 0">
          <div class="text-4xl mb-3 text-dark-muted">∅</div>
          <p class="text-dark-muted text-lg">אין תוצאות התואמות את הסינון</p>
          <button class="mt-3 btn-secondary text-sm" @click="resetFilters">נקה סינון</button>
        </template>
        <template v-else>
          <div class="text-4xl mb-3 text-green-400">✓</div>
          <p class="text-dark-muted text-lg">אין שינויי סטטוס בטווח הזמן שנבחר</p>
          <p class="text-dark-muted text-sm mt-1">{{ windowLabel }}</p>
        </template>
      </div>

      <!-- Grouped tree: dashboard → panel → device → changes -->
      <div v-else class="space-y-4">
        <div class="flex justify-end gap-2">
          <button class="text-xs px-2.5 py-1 rounded border border-dark-border text-dark-muted hover:text-dark-text hover:border-dark-text/40 transition-colors"
                  @click="expandAll">הרחב הכל</button>
          <button class="text-xs px-2.5 py-1 rounded border border-dark-border text-dark-muted hover:text-dark-text hover:border-dark-text/40 transition-colors"
                  @click="collapseAll">כווץ הכל</button>
        </div>
        <div v-for="dashboard in filteredSummary.dashboards" :key="dashboard.name"
             class="card p-0 overflow-hidden transition-opacity duration-200"
             :class="activeFilter && !dashboard.panels.some(p => p.devices.some(d => matchingIPs.has(d.ip))) ? 'opacity-20' : ''"
             style="border: 2px solid rgba(59,130,246,0.6); border-right: 4px solid #3b82f6;">
          <!-- Dashboard header -->
          <div class="collapse-header w-full bg-blue-500/15 px-4 py-3" style="border-bottom: 2px solid rgba(59,130,246,0.5);"
               role="button" tabindex="0"
               @click="toggleCollapsed('db', dashboard.name)"
               @keydown.enter="toggleCollapsed('db', dashboard.name)">
            <div class="flex items-center gap-2">
              <span class="level-chip level-chip-db">לוח בקרה</span>
              <h2 class="text-[30px] font-bold text-dark-text bidi-text">{{ dashboard.name }}</h2>
              <button class="nav-link-btn" title="עבור ללוח הבקרה" @click.stop="router.push('/panel/' + dashboard.id)">
                <svg width="11" height="11" viewBox="0 0 10 10" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d="M1 9L9 1M9 1H4M9 1V6"/></svg>
              </button>
            </div>
            <span class="collapse-chevron" style="font-size: 24px;" :class="{ collapsed: isCollapsed('db', dashboard.name) }">▾</span>
          </div>

          <div v-if="!isCollapsed('db', dashboard.name)">
            <div v-for="panel in dashboard.panels" :key="panel.name"
                 class="transition-opacity duration-200"
                 :class="activeFilter && !panel.devices.some(d => matchingIPs.has(d.ip)) ? 'opacity-20' : ''"
                 style="border-top: 2px solid rgba(139,92,246,0.4);">
              <!-- Panel header -->
              <div class="collapse-header w-full bg-violet-500/10 px-4 py-2" style="border-bottom: 2px solid rgba(139,92,246,0.4); border-right: 4px solid #7c3aed;"
                   role="button" tabindex="0"
                   @click="toggleCollapsed('panel', dashboard.name + '\x00' + panel.name)"
                   @keydown.enter="toggleCollapsed('panel', dashboard.name + '\x00' + panel.name)">
                <div class="flex items-center gap-2">
                  <span class="level-chip level-chip-panel">פאנל</span>
                  <span class="text-[17px] font-semibold text-dark-text bidi-text">{{ panel.name }}</span>
                  <button class="nav-link-btn" title="עבור לפאנל" @click.stop="router.push('/panel/' + dashboard.id)">
                    <svg width="11" height="11" viewBox="0 0 10 10" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d="M1 9L9 1M9 1H4M9 1V6"/></svg>
                  </button>
                </div>
                <span class="collapse-chevron" style="font-size: 18px; margin-left: 1.5rem;" :class="{ collapsed: isCollapsed('panel', dashboard.name + '\x00' + panel.name) }">▾</span>
              </div>

              <!-- Devices -->
              <div v-if="!isCollapsed('panel', dashboard.name + '\x00' + panel.name)">
                <div v-for="device in panel.devices" :key="device.id"
                     :data-ip="device.ip"
                     :data-device-id="device.id"
                     class="transition-opacity duration-200 border-r-2"
                     style="border-top: 1px solid rgba(100,116,139,0.5);"
                     :class="[
                       device.is_critical ? 'bg-amber-500/5 border-r-orange-500' : 'border-r-slate-600/40',
                       activeFilter && !matchingIPs.has(device.ip) ? 'opacity-20' : ''
                     ]">
                  <!-- Device header -->
                  <div class="collapse-header w-full px-6 py-2"
                       role="button" tabindex="0"
                       @click="toggleDeviceExpanded(dashboard.name + '\x00' + panel.name + '\x00' + device.id)"
                       @keydown.enter="toggleDeviceExpanded(dashboard.name + '\x00' + panel.name + '\x00' + device.id)">
                    <div class="flex items-center gap-2">
                      <span class="level-chip" :class="device.is_critical ? 'level-chip-critical' : 'level-chip-device'">
                        {{ device.is_critical ? 'התקן קריטי' : 'התקן' }}
                      </span>
                      <span class="text-[14px] font-semibold text-dark-text bidi-text">{{ device.name }}</span>
                      <span class="text-[14px] text-dark-muted font-mono">{{ device.ip }}</span>
                      <span class="text-[14px] text-dark-muted">({{ device.changes.length }} שינויים)</span>
                      <button class="nav-link-btn" title="עבור להתקן" @click.stop="router.push('/device/' + device.id)">
                        <svg width="11" height="11" viewBox="0 0 10 10" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d="M1 9L9 1M9 1H4M9 1V6"/></svg>
                      </button>
                    </div>
                    <span class="collapse-chevron" style="font-size: 13px; margin-left: 3rem;" :class="{ collapsed: !isDeviceExpanded(dashboard.name + '\x00' + panel.name + '\x00' + device.id) }">▾</span>
                  </div>

                  <!-- Status change rows — only mounted when the device is expanded -->
                  <div v-if="isDeviceExpanded(dashboard.name + '\x00' + panel.name + '\x00' + device.id)"
                       class="space-y-1.5 px-6 pb-3 pt-1">
                    <p v-for="(change, idx) in device.changes" :key="idx"
                       class="change-row" :class="change._rowClass">
                      <span class="cr-time">{{ change._formattedTime }}</span><span v-if="change._delta" class="cr-delta">(כעבור {{ change._delta }})</span> -
                      היה: <span class="cr-badge" :class="change._prevStatusClass">{{ change._prevStatusLabel }}</span><template v-if="change._prevQuality"> <span class="cr-quality" :class="change._prevQuality.cls">(איכות חיבור {{ change._prevQuality.text }})</span></template>
                      ← הפך: <span class="cr-badge" :class="change._newStatusClass">{{ change._newStatusLabel }}</span><template v-if="change._newQuality"> <span class="cr-quality" :class="change._newQuality.cls">(איכות חיבור {{ change._newQuality.text }})</span></template>
                    </p>
                  </div>
                </div>
              </div>
            </div>
          </div>
        </div>
      </div>
    </template>
  </div>
</template>

<script setup>
import { ref, computed, nextTick, onMounted, onUnmounted, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import apiService from '../services/api'
import { createRequestAbortManager, isAbortError } from '../utils/requestAbort'
import { currentShiftWindow } from '../utils/summaryPeriods'

// ── Status helpers ─────────────────────────────────────────────────────────────

function statusLabel(status) {
  switch (status) {
    case 'DOWN':       return 'לא פעיל'
    case 'FLICKERING': return 'לא יציב'
    case 'UP':         return 'פעיל'
    default:           return status || '-'
  }
}

function statusClass(status) {
  switch (status) {
    case 'DOWN':       return 'badge-down'
    case 'FLICKERING': return 'badge-flickering'
    case 'UP':         return 'badge-up'
    default:           return 'badge-unknown'
  }
}

function qualityLabel(quality, status) {
  if (!quality || status === 'DOWN') return null
  switch (quality) {
    case 'BAD':      return { text: 'גרועה',  cls: 'quality-bad' }
    case 'DEGRADED': return { text: 'ירודה',  cls: 'quality-degraded' }
    default:         return null
  }
}

// ── Data pre-processing ────────────────────────────────────────────────────────
// Called once when data arrives; annotates every change with formatted strings
// so the template reads plain fields instead of calling functions during render.
function preprocessSummary(raw) {
  if (!raw?.dashboards) return raw
  return {
    ...raw,
    dashboards: raw.dashboards.map(db => ({
      ...db,
      panels: db.panels.map(panel => ({
        ...panel,
        devices: panel.devices.map(device => ({
          ...device,
          changes: device.changes.map((ch, idx, arr) => ({
            ...ch,
            _formattedTime:   formatTime(ch.timestamp),
            _delta:           idx > 0 ? formatDelta(arr[idx - 1].timestamp, ch.timestamp) : null,
            _prevStatusLabel: statusLabel(ch.previous_status),
            _newStatusLabel:  statusLabel(ch.new_status),
            _prevStatusClass: statusClass(ch.previous_status),
            _newStatusClass:  statusClass(ch.new_status),
            _prevQuality:     qualityLabel(ch.previous_quality, ch.previous_status),
            _newQuality:      qualityLabel(ch.new_quality, ch.new_status),
            _rowClass:        changeRowClass(ch.new_status),
          })),
        })),
      })),
    })),
  }
}

function severityRank(status) {
  switch (status) {
    case 'UP':         return 0
    case 'FLICKERING': return 1
    case 'DOWN':       return 2
    default:           return -1
  }
}

function qualityRank(quality) {
  switch (quality) {
    case 'GOOD':     return 0
    case 'DEGRADED': return 1
    case 'BAD':      return 2
    default:         return -1
  }
}

function changeRowClass(newStatus) {
  switch (newStatus) {
    case 'DOWN':       return 'row-down'
    case 'FLICKERING': return 'row-flickering'
    case 'UP':         return 'row-up'
    default:           return ''
  }
}

// ── Time window calculation ────────────────────────────────────────────────────

function calcWindow() {
  return currentShiftWindow()
}

function fmtDate(d) {
  const dd = d.getDate().toString().padStart(2, '0')
  const mm = (d.getMonth() + 1).toString().padStart(2, '0')
  return `${dd}/${mm}/${d.getFullYear()}`
}

function formatTime(ts) {
  return new Date(ts).toLocaleString('he-IL', {
    day: '2-digit', month: '2-digit', year: 'numeric',
    hour: '2-digit', minute: '2-digit', second: '2-digit'
  })
}

function toTimeOnly(date) {
  const pad = n => String(n).padStart(2, '0')
  return `${pad(date.getHours())}:${pad(date.getMinutes())}`
}
function datePart(date) {
  const pad = n => String(n).padStart(2, '0')
  return `${date.getFullYear()}-${pad(date.getMonth()+1)}-${pad(date.getDate())}`
}

function formatDelta(prevTs, currTs) {
  const sec = Math.round((new Date(currTs) - new Date(prevTs)) / 1000)
  const plural = (n, one, many) => n === 1 ? `${n} ${one}` : `${n} ${many}`
  if (sec < 60) return plural(sec, 'שנייה', 'שניות')
  const m = Math.floor(sec / 60), rs = sec % 60
  if (m < 60)   return rs > 0
    ? `${plural(m, 'דקה', 'דקות')} ו-${plural(rs, 'שנייה', 'שניות')}`
    : plural(m, 'דקה', 'דקות')
  const h = Math.floor(m / 60), rm = m % 60
  if (h < 24)   return rm > 0
    ? `${plural(h, 'שעה', 'שעות')} ו-${plural(rm, 'דקה', 'דקות')}`
    : plural(h, 'שעה', 'שעות')
  const d = Math.floor(h / 24), rh = h % 24
  return rh > 0
    ? `${plural(d, 'יום', 'ימים')} ו-${plural(rh, 'שעה', 'שעות')}`
    : plural(d, 'יום', 'ימים')
}

// ── Segment helpers ────────────────────────────────────────────────────────────
// Segments replace v-html + regex matching. Each item's text is an array of:
//   { t: 'text', text }  – plain text span
//   { t: 'dev',  id, name } – device button (navigates to device row)
//   { t: 'more', text }  – expand trigger button (only interactive when fullSegs present)

const _s = (text)      => ({ t: 'text', text })
const _d = (id, name)  => ({ t: 'dev',  id, name })
const _m = (text)      => ({ t: 'more', text })

// Wraps numbers and HH:MM time patterns in <strong> for display via v-html.
function boldNumbers(text) {
  return String(text).replace(/(\d{1,2}:\d{2}|\d+)/g, '<strong>$1</strong>')
}
const _st = (st) => ({
  t: 'status',
  text: st === 'DOWN' ? 'לא פעיל' : st === 'FLICKERING' ? 'לא יציב' : st === 'UP' ? 'פעיל' : st,
  cls:  st === 'DOWN' ? 'text-red-400' : st === 'FLICKERING' ? 'text-yellow-300' : st === 'UP' ? 'text-green-400' : '',
})

// Short name list: first n devices + expand trigger if truncated
function nameSegs(arr, n = 3) {
  const out = []
  arr.slice(0, n).forEach((d, i) => {
    if (i > 0) out.push(_s(', '))
    out.push(_d(d.id, d.name))
  })
  if (arr.length > n) out.push(_m(` ועוד ${arr.length - n}`))
  return out
}

// Full name list with no truncation
function nameSegsFull(arr) {
  return arr.flatMap((d, i) => i === 0 ? [_d(d.id, d.name)] : [_s(', '), _d(d.id, d.name)])
}

// ── Filters ───────────────────────────────────────────────────────────────────

const ALL_TRANSITIONS         = ['DOWN→UP', 'UP→DOWN', 'UP→FLICKERING', 'FLICKERING→UP', 'FLICKERING→DOWN', 'DOWN→FLICKERING']
const ALL_QUALITY_TRANSITIONS = ['GOOD→DEGRADED', 'GOOD→BAD', 'DEGRADED→GOOD', 'DEGRADED→BAD', 'BAD→GOOD', 'BAD→DEGRADED']

const filters = ref({ search: '', dashboards: [], panels: [], transitions: [], qualityTransitions: [], criticalOnly: false })

// Debounced copy of search so filtering doesn't run on every keystroke.
const debouncedSearch = ref('')
let _searchTimer = null
watch(() => filters.value.search, (val) => {
  clearTimeout(_searchTimer)
  _searchTimer = setTimeout(() => { debouncedSearch.value = val.trim().toLowerCase() }, 250)
}, { immediate: true })

const dashboardsOpen            = ref(false)
const panelsOpen                = ref(false)
const transitionsOpen           = ref(false)
const qualityTransitionsOpen    = ref(false)
const dashboardDropdownRef         = ref(null)
const panelDropdownRef             = ref(null)
const transitionDropdownRef        = ref(null)
const qualityTransitionDropdownRef = ref(null)

const availableDashboards = computed(() =>
  (summary.value.dashboards || []).map(d => d.name)
)

const availablePanels = computed(() => {
  const dashSet = new Set(filters.value.dashboards)
  const names = new Set()
  for (const db of (summary.value.dashboards || [])) {
    if (filters.value.dashboards.length && !dashSet.has(db.name)) continue
    for (const panel of (db.panels || [])) names.add(panel.name)
  }
  return Array.from(names).sort((a, b) => a.localeCompare(b, 'he'))
})

const filteredSummary = computed(() => {
  const s = summary.value
  if (!s || !s.dashboards) return s

  const searchQ  = debouncedSearch.value
  const dashSet  = new Set(filters.value.dashboards)
  const panelSet = new Set(filters.value.panels)
  const transSet  = new Set(filters.value.transitions)
  const qTransSet = new Set(filters.value.qualityTransitions)
  const noDash     = !filters.value.dashboards.length
  const noPanel    = !filters.value.panels.length
  const noTrans    = !filters.value.transitions.length
  const noQTrans   = !filters.value.qualityTransitions.length
  const noCritical = !filters.value.criticalOnly

  if (!searchQ && noDash && noPanel && noTrans && noQTrans && noCritical) return s

  let totalChanges = 0
  const devDown = new Set(), devFlick = new Set(), devRecov = new Set(), devCrit = new Set()
  const seenEvents = new Set() // deduplicate by device.id+timestamp, same as backend's seenLogs
  const filteredDashboards = []

  for (const db of s.dashboards) {
    if (!noDash && !dashSet.has(db.name)) continue
    const filteredPanels = []
    for (const panel of db.panels) {
      if (!noPanel && !panelSet.has(panel.name)) continue
      const filteredDevices = []
      for (const device of panel.devices) {
        if (!noCritical && !device.is_critical) continue
        if (searchQ && !(
          device.name.toLowerCase().includes(searchQ) ||
          device.ip.toLowerCase().includes(searchQ) ||
          panel.name.toLowerCase().includes(searchQ) ||
          db.name.toLowerCase().includes(searchQ)
        )) continue
        const rawFiltered = device.changes.filter(ch => {
          if (!noTrans  && !transSet.has(`${ch.previous_status}→${ch.new_status}`)) return false
          const pq = ch.previous_quality || 'GOOD', nq = ch.new_quality || 'GOOD'
          if (!noQTrans && !qTransSet.has(`${pq}→${nq}`)) return false
          return true
        })
        if (!rawFiltered.length) continue
        // Recompute _delta relative to the filtered list (predecessor may differ after filtering).
        const changes = rawFiltered.map((ch, idx) =>
          idx === 0 ? ch : { ...ch, _delta: formatDelta(rawFiltered[idx - 1].timestamp, ch.timestamp) }
        )
        for (const ch of changes) {
          const evKey = `${device.id}\x00${ch.timestamp}`
          if (!seenEvents.has(evKey)) {
            seenEvents.add(evKey)
            totalChanges++
            if (ch.new_status === 'DOWN') devDown.add(device.id)
            if (ch.new_status === 'FLICKERING') devFlick.add(device.id)
            if (ch.new_status === 'UP' && ch.previous_status !== 'UP' && ch.previous_status !== '') devRecov.add(device.id)
          }
        }
        if (device.is_critical) devCrit.add(device.id)
        filteredDevices.push({ ...device, changes })
      }
      if (filteredDevices.length) filteredPanels.push({ ...panel, devices: filteredDevices })
    }
    if (filteredPanels.length) filteredDashboards.push({ ...db, panels: filteredPanels })
  }

  return {
    ...s,
    total_changes:      totalChanges,
    devices_down:       devDown.size,
    devices_flickering: devFlick.size,
    devices_recovered:  devRecov.size,
    critical_affected:  devCrit.size,
    dashboards:         filteredDashboards,
  }
})

// ── Summary paragraph ──────────────────────────────────────────────────────────

const item = (dot, segs, cls, fullSegs = null) => ({ dot, segs, cls, fullSegs })

const summaryParagraph = computed(() => {
  const empty = { overview: 'לא נרשמו שינויי סטטוס בתקופה זו. הרשת פעלה בצורה תקינה לאורך כל החלון הזמני.', status: [], outcome: [], quality: [], exceptional: [] }
  const s = filteredSummary.value
  if (!s || s.total_changes === 0) return empty

  // Traverse tree to collect detailed facts
  let firstTs = null, lastTs = null
  const affectedDashboards = new Set()
  const affectedPanels = new Set()
  // per-device: track what statuses it moved through; keyed by device.id
  const deviceMap = new Map()

  for (const db of (s.dashboards || [])) {
    for (const panel of (db.panels || [])) {
      for (const device of (panel.devices || [])) {
        const mapKey = device.id
        if (!deviceMap.has(mapKey)) {
          deviceMap.set(mapKey, { id: device.id, name: device.name, ip: device.ip, isCritical: device.is_critical, wentDown: false, wentFlickering: false, recovered: false, lastStatus: null, changeCount: 0, downCount: 0, badQualityWhileUp: false, seenTs: new Set(), initialStatus: null, finalStatus: null, initialQuality: null, finalQuality: null, earliestTs: null, latestTs: null })
        }
        const info = deviceMap.get(mapKey)
        if (device.is_critical) info.isCritical = true
        for (const ch of (device.changes || [])) {
          if (info.seenTs.has(ch.timestamp)) continue
          info.seenTs.add(ch.timestamp)
          const t = new Date(ch.timestamp)
          if (!firstTs || t < firstTs) firstTs = t
          if (!lastTs  || t > lastTs)  lastTs  = t
          affectedDashboards.add(db.name)
          affectedPanels.add(db.name + '\x00' + panel.name)
          info.changeCount++
          if (ch.new_status === 'DOWN')       { info.wentDown = true; info.downCount++ }
          if (ch.new_status === 'FLICKERING') info.wentFlickering = true
          if (ch.new_status === 'UP' && (ch.previous_status === 'DOWN' || ch.previous_status === 'FLICKERING')) info.recovered = true
          if (ch.new_status === 'UP' && ch.new_quality === 'BAD') info.badQualityWhileUp = true
          info.lastStatus = ch.new_status
          if (!info.earliestTs || t < info.earliestTs) {
            info.earliestTs    = t
            info.initialStatus  = ch.previous_status
            info.initialQuality = ch.previous_quality
          }
          if (!info.latestTs || t > info.latestTs) {
            info.latestTs    = t
            info.finalStatus  = ch.new_status
            info.finalQuality = ch.new_quality
          }
          const pq = ch.previous_quality, nq = ch.new_quality
          if (nq === 'BAD'      && pq !== 'BAD')      info.wentBad      = true
          if (nq === 'DEGRADED' && pq === 'GOOD')     info.wentDegraded = true
          if (nq === 'GOOD'     && (pq === 'BAD' || pq === 'DEGRADED')) info.qualityRecovered = true
          if (nq && nq !== pq) info.lastQuality = nq
        }
      }
    }
  }

  // Collect all DOWN events for cascade detection (deduplicated by id+timestamp)
  const downEventsSeen = new Set()
  const downEvents = []   // { ts: Date, name: string, id: number }
  for (const db of (s.dashboards || [])) {
    for (const panel of (db.panels || [])) {
      for (const device of (panel.devices || [])) {
        for (const ch of (device.changes || [])) {
          if (ch.new_status !== 'DOWN') continue
          const key = device.id + '\x00' + ch.timestamp
          if (downEventsSeen.has(key)) continue
          downEventsSeen.add(key)
          downEvents.push({ ts: new Date(ch.timestamp), name: device.name, id: device.id })
        }
      }
    }
  }
  downEvents.sort((a, b) => a.ts - b.ts)

  // Find the busiest 5-minute window for cascade detection (>=3 distinct DOWN events)
  let cascadeCount = 0, cascadeTime = null
  for (let i = 0; i < downEvents.length; i++) {
    let count = 1
    for (let j = i + 1; j < downEvents.length; j++) {
      if (downEvents[j].ts - downEvents[i].ts <= 5 * 60 * 1000) count++
      else break
    }
    if (count > cascadeCount) { cascadeCount = count; cascadeTime = downEvents[i].ts }
  }

  const allDevices       = [...deviceMap.values()]
  const criticalDown     = allDevices.filter(d => d.isCritical && d.wentDown)
  const unrecoveredDown  = allDevices.filter(d => d.wentDown && d.lastStatus === 'DOWN')
  const unrecoveredFlick = allDevices.filter(d => d.wentFlickering && d.lastStatus === 'FLICKERING')
  const wentDownDevices  = allDevices.filter(d => d.wentDown)
  const wentFlickDevices = allDevices.filter(d => d.wentFlickering)
  const recoveredDevices = allDevices.filter(d => d.recovered)
  const wentBad          = allDevices.filter(d => d.wentBad)
  const wentDegraded     = allDevices.filter(d => d.wentDegraded && !d.wentBad)
  const qualityRecov     = allDevices.filter(d => d.qualityRecovered)
  const stillBad         = allDevices.filter(d => d.wentBad && d.lastQuality === 'BAD')
  const stillDegraded    = allDevices.filter(d => (d.wentDegraded || d.wentBad) && d.lastQuality === 'DEGRADED')

  const dn = d => d.name
  const sL  = st => st === 'DOWN' ? 'לא פעיל' : st === 'FLICKERING' ? 'לא יציב' : st === 'UP' ? 'פעיל' : st
  const sLQ = q  => q === 'GOOD' ? 'תקינה' : q === 'DEGRADED' ? 'ירודה' : q === 'BAD' ? 'גרועה' : q

  const netOutcome = d => {
    const sRankI = severityRank(d.initialStatus), sRankF = severityRank(d.finalStatus)
    const qRankI = qualityRank(d.initialQuality),  qRankF = qualityRank(d.finalQuality)
    const statusDelta  = sRankF - sRankI
    const qualityDelta = (qRankI >= 0 && qRankF >= 0) ? qRankF - qRankI : 0
    if (statusDelta !== 0) return statusDelta
    return qualityDelta
  }
  const netLabelSegs = d => {
    const sChanged = d.initialStatus !== d.finalStatus
    const qChanged = d.initialQuality && d.finalQuality && d.initialQuality !== d.finalQuality
    if (sChanged) return [_st(d.initialStatus), _s(' ← '), _st(d.finalStatus)]
    if (qChanged)  return [_s(`איכות ${sLQ(d.initialQuality)} ← ${sLQ(d.finalQuality)}`)]
    return []
  }
  const netWorse  = allDevices.filter(d => d.initialStatus && netOutcome(d) > 0)
  const netBetter = allDevices.filter(d => d.initialStatus && netOutcome(d) < 0)
  const netSame   = allDevices.filter(d => d.initialStatus && netOutcome(d) === 0 && d.changeCount > 0)

  const _DAYS_HE = ['ראשון', 'שני', 'שלישי', 'רביעי', 'חמישי', 'שישי', 'שבת']
  const _multiDay = Boolean(firstTs && lastTs && firstTs.toDateString() !== lastTs.toDateString())
  const fmt = _multiDay
    ? d => `${_DAYS_HE[d.getDay()]} ${String(d.getHours()).padStart(2,'0')}:${String(d.getMinutes()).padStart(2,'0')}`
    : d => `${String(d.getHours()).padStart(2,'0')}:${String(d.getMinutes()).padStart(2,'0')}`

  // Helper: name+label pairs for outcome items
  const pairSegs = (arr, n = 3) => {
    const short = arr.slice(0, n).flatMap((d, i) => {
      const lbl = netLabelSegs(d)
      return [...(i > 0 ? [_s(', ')] : []), _d(d.id, d.name), ...(lbl.length ? [_s(' ('), ...lbl, _s(')')] : [])]
    })
    if (arr.length > n) short.push(_m(` ועוד ${arr.length - n}`))
    return short
  }
  const pairSegsFull = arr => arr.flatMap((d, i) => {
    const lbl = netLabelSegs(d)
    return [...(i > 0 ? [_s(', ')] : []), _d(d.id, d.name), ...(lbl.length ? [_s(' ('), ...lbl, _s(')')] : [])]
  })

  // ── Overview line ────────────────────────────────────────────────────────
  const scopeParts = []
  if (affectedDashboards.size) scopeParts.push(`${affectedDashboards.size} לוחות בקרה`)
  if (affectedPanels.size)     scopeParts.push(`${affectedPanels.size} פאנלים`)
  let overview = `${s.total_changes} שינויי סטטוס ברחבי ${scopeParts.join(' ו-')}`
  if (firstTs && lastTs) {
    overview += fmt(firstTs) === fmt(lastTs)
      ? ` - כולם סביב ${_multiDay ? '' : 'השעה '}${fmt(firstTs)}`
      : ` - בין ${fmt(firstTs)} ל-${fmt(lastTs)}`
  }
  overview += '.'

  // ── Status items ─────────────────────────────────────────────────────────
  const status = []
  if (s.devices_down > 0) {
    let segs, fullSegs = null
    if (criticalDown.length) {
      segs = [_s(`${s.devices_down} התקנים הפכו ללא פעילים - מתוכם ${criticalDown.length} קריטיים (`), ...nameSegs(criticalDown), _s(').')]
      if (criticalDown.length > 3)
        fullSegs = [_s(`${s.devices_down} התקנים הפכו ללא פעילים - מתוכם ${criticalDown.length} קריטיים (`), ...nameSegsFull(criticalDown), _s(').')]
    } else {
      segs = [_m(`${s.devices_down}`), _s(` התקנים הפכו ללא פעילים.`)]
      if (wentDownDevices.length > 0)
        fullSegs = [_s(`${s.devices_down} התקנים הפכו ללא פעילים: `), ...nameSegsFull(wentDownDevices), _s('.')]
    }
    status.push(item('●', segs, 'text-red-400', fullSegs))
  }
  if (unrecoveredDown.length) {
    const base = `${unrecoveredDown.length} נותרו ללא פעילים בסיום התקופה: `
    const segs = [_s(base), ...nameSegs(unrecoveredDown), _s('.')]
    const fullSegs = unrecoveredDown.length > 3
      ? [_s(base), ...nameSegsFull(unrecoveredDown), _s('.')]
      : null
    status.push(item('●', segs, 'text-red-400', fullSegs))
  }
  if (s.devices_flickering > 0) {
    const segs = [_m(`${s.devices_flickering}`), _s(` התקנים נכנסו למצב `), _st('FLICKERING'), _s('.')]
    const fullSegs = wentFlickDevices.length > 0
      ? [_s(`${s.devices_flickering} התקנים נכנסו למצב `), _st('FLICKERING'), _s(': '), ...nameSegsFull(wentFlickDevices), _s('.')]
      : null
    status.push(item('●', segs, 'text-yellow-300', fullSegs))
  }
  if (unrecoveredFlick.length) {
    const segs = [_m(`${unrecoveredFlick.length}`), _s(` נותרו לא יציבים בסיום התקופה.`)]
    const fullSegs = [_s(`${unrecoveredFlick.length} נותרו לא יציבים בסיום התקופה: `), ...nameSegsFull(unrecoveredFlick), _s('.')]
    status.push(item('●', segs, 'text-yellow-300', fullSegs))
  }
  if (s.devices_recovered > 0) {
    const segs = [_m(`${s.devices_recovered}`), _s(` התקנים התאוששו וחזרו לפעילות.`)]
    const fullSegs = recoveredDevices.length > 0
      ? [_s(`${s.devices_recovered} התקנים התאוששו וחזרו לפעילות: `), ...nameSegsFull(recoveredDevices), _s('.')]
      : null
    status.push(item('●', segs, 'text-green-400', fullSegs))
  }

  // ── Outcome items ────────────────────────────────────────────────────────
  const outcome = []
  if (netWorse.length) {
    const base = `${netWorse.length} סיימו גרוע יותר: `
    const segs = [_s(base), ...pairSegs(netWorse), _s('.')]
    const fullSegs = netWorse.length > 3
      ? [_s(base), ...pairSegsFull(netWorse), _s('.')]
      : null
    outcome.push(item('●', segs, 'text-red-400', fullSegs))
  }
  if (netBetter.length) {
    const base = `${netBetter.length} סיימו טוב יותר: `
    const segs = [_s(base), ...pairSegs(netBetter), _s('.')]
    const fullSegs = netBetter.length > 3
      ? [_s(base), ...pairSegsFull(netBetter), _s('.')]
      : null
    outcome.push(item('●', segs, 'text-green-400', fullSegs))
  }
  if (netSame.length && (netWorse.length || netBetter.length)) {
    const segs = [_m(`${netSame.length}`), _s(` חוו שינויים אך חזרו לאותו מצב.`)]
    const fullSegs = [_s(`${netSame.length} חוו שינויים אך חזרו לאותו מצב: `), ...nameSegsFull(netSame), _s('.')]
    outcome.push(item('●', segs, 'text-dark-muted', fullSegs))
  }

  // ── Quality items ────────────────────────────────────────────────────────
  const quality = []
  if (wentBad.length) {
    const base = `${wentBad.length} הגיעו לאיכות גרועה: `
    quality.push(item('●', [_s(base), ...nameSegs(wentBad), _s('.')], 'text-red-400',
      wentBad.length > 3 ? [_s(base), ...nameSegsFull(wentBad), _s('.')] : null))
  }
  if (stillBad.length) {
    const base = `${stillBad.length} נותרו באיכות גרועה בסיום: `
    quality.push(item('●', [_s(base), ...nameSegs(stillBad), _s('.')], 'text-red-400',
      stillBad.length > 3 ? [_s(base), ...nameSegsFull(stillBad), _s('.')] : null))
  }
  if (wentDegraded.length) {
    quality.push(item('●',
      [_m(`${wentDegraded.length}`), _s(` ירדו לאיכות ירודה.`)], 'text-yellow-300',
      [_s(`${wentDegraded.length} ירדו לאיכות ירודה: `), ...nameSegsFull(wentDegraded), _s('.')]))
  }
  if (stillDegraded.length) {
    quality.push(item('●',
      [_m(`${stillDegraded.length}`), _s(` נותרו באיכות ירודה בסיום.`)], 'text-yellow-300',
      [_s(`${stillDegraded.length} נותרו באיכות ירודה בסיום: `), ...nameSegsFull(stillDegraded), _s('.')]))
  }
  if (qualityRecov.length) {
    quality.push(item('●',
      [_m(`${qualityRecov.length}`), _s(` חזרו לאיכות תקינה.`)], 'text-green-400',
      [_s(`${qualityRecov.length} חזרו לאיכות תקינה: `), ...nameSegsFull(qualityRecov), _s('.')]))
  }

  // ── Exceptional ──────────────────────────────────────────────────────────
  const exceptional = []
  if (cascadeCount >= 3 && cascadeTime) {
    const cascadeDevices = [...new Map(
      downEvents
        .filter(e => e.ts >= cascadeTime && e.ts - cascadeTime <= 5 * 60 * 1000)
        .map(e => [e.id, e])
    ).values()]
    const cascadeDetail = ` התקנים נפלו תוך 5 דקות סביב ${fmt(cascadeTime)}`
    const cascadeSuffix = ` - נפילה מאסיבית, ייתכן כשל תשתיתי.`
    exceptional.push(item('⚠',
      [_m(`${cascadeCount}`), _s(cascadeDetail + cascadeSuffix)],
      'text-yellow-300',
      [_s(`${cascadeCount}${cascadeDetail}: `), ...cascadeDevices.flatMap((e, i) => [...(i > 0 ? [_s(', ')] : []), _d(e.id, e.name)]), _s(cascadeSuffix)]
    ))
  }

  const flapping = allDevices.filter(d => d.downCount >= 3)
  if (flapping.length) {
    const segs = [_s('נפילות חוזרות: '),
      ...flapping.slice(0, 3).flatMap((d, i) => [...(i > 0 ? [_s(', ')] : []), _d(d.id, dn(d)), _s(` (${d.downCount}×)`)]),
      ...(flapping.length > 3 ? [_m(` ועוד ${flapping.length - 3}`)] : []),
      _s(' - מצריכים בדיקה.')]
    const fullSegs = flapping.length > 3
      ? [_s('נפילות חוזרות: '), ...flapping.flatMap((d, i) => [...(i > 0 ? [_s(', ')] : []), _d(d.id, dn(d)), _s(` (${d.downCount}×)`)]), _s(' - מצריכים בדיקה.')]
      : null
    exceptional.push(item('⚠', segs, 'text-yellow-300', fullSegs))
  }

  const maxChanges = Math.max(...allDevices.map(d => d.changeCount))
  if (maxChanges >= 6) {
    const churny = allDevices.filter(d => d.changeCount === maxChanges)
    exceptional.push(item('⚠',
      [...churny.flatMap((d, i) => [...(i > 0 ? [_s(', ')] : []), _d(d.id, dn(d))]), _s(` רשמו ${maxChanges} שינויים - ערך חריג.`)],
      'text-yellow-300'))
  }

  const critUnrecov = allDevices.filter(d => d.isCritical && d.wentDown && d.lastStatus === 'DOWN')
  if (critUnrecov.length) {
    exceptional.push(item('🔴',
      [_s('התקנים קריטיים שלא התאוששו: '), ...critUnrecov.flatMap((d, i) => [...(i > 0 ? [_s(', ')] : []), _d(d.id, dn(d))]), _s('.')],
      'text-red-400'))
  }

  const badWhileUp = allDevices.filter(d => d.badQualityWhileUp)
  if (badWhileUp.length) {
    const base = `${badWhileUp.length} התקנים דיווחו על איכות גרועה בזמן פעילות: `
    const suffix = ' - פעילות לא מהימנה.'
    exceptional.push(item('⚠',
      [_s(base), ...nameSegs(badWhileUp), _s(suffix)],
      'text-yellow-300',
      badWhileUp.length > 3 ? [_s(base), ...nameSegsFull(badWhileUp), _s(suffix)] : null))
  }

  const timeFrom = firstTs ? fmt(firstTs) : null
  const timeTo   = lastTs  ? fmt(lastTs)  : null

  // ── One-line verdict ──────────────────────────────────────────────────────
  const period = windowIsDay.value ? '☀️ יום' : '🌙 לילה'
  const critUnrecovCount = allDevices.filter(d => d.isCritical && d.wentDown && d.lastStatus === 'DOWN').length
  let verdict, verdictCls

  if (s.total_changes === 0) {
    verdict = `${period} שקט לחלוטין - לא נרשמו אירועים`; verdictCls = 'text-green-400'
  } else if (critUnrecovCount > 0 || cascadeCount >= 3) {
    verdict = `${period} קשה - נפילות חמורות שדורשות תשומת לב`; verdictCls = 'text-red-400'
  } else if (s.devices_down >= 5) {
    verdict = `${period} סוער עם נפילות נרחבות`; verdictCls = 'text-red-400'
  } else if (s.devices_down > 0 && unrecoveredDown.length === 0) {
    verdict = `${period} עם תקלות שהוסדרו במהלכו`; verdictCls = 'text-yellow-300'
  } else if (s.devices_down > 0) {
    verdict = `${period} עם נפילות חלקיות`; verdictCls = 'text-yellow-300'
  } else if (s.devices_flickering > 0 && s.devices_down === 0) {
    verdict = `${period} עם אי-יציבות קלה`; verdictCls = 'text-yellow-300'
  } else if (quality.length > 0 && s.devices_down === 0) {
    verdict = `${period} יציב עם ירידה באיכות`; verdictCls = 'text-yellow-300'
  } else {
    verdict = `${period} יציב ברובו`; verdictCls = 'text-green-400'
  }

  return { overview, status, outcome, quality, exceptional, timeFrom, timeTo, verdict, verdictCls }
})

// ── Card filter + scroll ──────────────────────────────────────────────────────

const activeFilter = ref(null)

const matchingIPs = computed(() => {
  if (!activeFilter.value) return new Set()
  const ips = new Set()
  for (const db of (filteredSummary.value.dashboards || [])) {
    for (const panel of (db.panels || [])) {
      for (const device of (panel.devices || [])) {
        let match = false
        switch (activeFilter.value) {
          case 'down':       match = device.changes.some(c => c.new_status === 'DOWN'); break
          case 'flickering': match = device.changes.some(c => c.new_status === 'FLICKERING'); break
          case 'recovered':  match = device.changes.some(c => c.new_status === 'UP' && (c.previous_status === 'DOWN' || c.previous_status === 'FLICKERING')); break
          case 'critical':   match = device.is_critical; break
        }
        if (match) ips.add(device.ip)
      }
    }
  }
  return ips
})

function toggleFilter(filter) {
  activeFilter.value = activeFilter.value === filter ? null : filter
  if (!activeFilter.value) return

  // matchingIPs is a computed — already updated synchronously now that activeFilter changed.
  const matchSet = matchingIPs.value
  if (!matchSet.size) return

  // Expand every dashboard/panel that contains at least one matching device;
  // collapse the rest so the view focuses on what matters.
  const newCollapsed = new Set()
  for (const db of (filteredSummary.value.dashboards || [])) {
    const dbHasMatch = db.panels.some(p => p.devices.some(d => matchSet.has(d.ip)))
    if (!dbHasMatch) {
      newCollapsed.add('db\x01' + db.name)
      continue
    }
    for (const panel of db.panels) {
      if (!panel.devices.some(d => matchSet.has(d.ip))) {
        newCollapsed.add('panel\x01' + db.name + '\x00' + panel.name)
      }
    }
  }
  collapsed.value = newCollapsed

  // Scroll after the DOM has expanded the relevant sections.
  nextTick(() => {
    const first = document.querySelector(`[data-ip="${[...matchSet][0]}"]`)
    if (first) first.scrollIntoView({ behavior: 'smooth', block: 'center' })
  })
}

// Dashboard and panel collapse (default: open — key present means collapsed)
const collapsed = ref(new Set())

function toggleCollapsed(type, key) {
  const k = type + '\x01' + key
  if (collapsed.value.has(k)) collapsed.value.delete(k)
  else collapsed.value.add(k)
  collapsed.value = new Set(collapsed.value)
}
function isCollapsed(type, key) {
  return collapsed.value.has(type + '\x01' + key)
}

// Device expansion (default: collapsed — key present means expanded)
const expandedDevices = ref(new Set())

function toggleDeviceExpanded(key) {
  const s = new Set(expandedDevices.value)
  if (s.has(key)) s.delete(key)
  else s.add(key)
  expandedDevices.value = s
}
function isDeviceExpanded(key) {
  return expandedDevices.value.has(key)
}

function expandAll() {
  collapsed.value = new Set()
  const es = new Set()
  for (const db of (filteredSummary.value.dashboards || [])) {
    for (const panel of (db.panels || [])) {
      for (const device of (panel.devices || [])) {
        es.add(db.name + '\x00' + panel.name + '\x00' + device.id)
      }
    }
  }
  expandedDevices.value = es
}

function collapseAll() {
  const c = new Set()
  for (const db of (filteredSummary.value.dashboards || [])) {
    c.add('db\x01' + db.name)
    for (const panel of db.panels) {
      c.add('panel\x01' + db.name + '\x00' + panel.name)
    }
  }
  collapsed.value = c
  expandedDevices.value = new Set()
}

const expandedSummaryKeys = ref(new Set())
function toggleExpand(key) {
  const s = new Set(expandedSummaryKeys.value)
  s.has(key) ? s.delete(key) : s.add(key)
  expandedSummaryKeys.value = s
}

// ── Device navigation ─────────────────────────────────────────────────────────

const deviceIdToContext = computed(() => {
  const map = new Map()
  for (const db of (filteredSummary.value.dashboards || []))
    for (const panel of (db.panels || []))
      for (const device of (panel.devices || []))
        if (!map.has(device.id))
          map.set(device.id, { db: db.name, panel: panel.name, id: device.id })
  return map
})

function navigateToDevice(id) {
  const ctx = deviceIdToContext.value.get(id)
  if (!ctx) return

  const s = new Set(collapsed.value)
  s.delete('db\x01' + ctx.db)
  s.delete('panel\x01' + ctx.db + '\x00' + ctx.panel)
  collapsed.value = s

  const devKey = ctx.db + '\x00' + ctx.panel + '\x00' + ctx.id
  if (!expandedDevices.value.has(devKey)) {
    const es = new Set(expandedDevices.value)
    es.add(devKey)
    expandedDevices.value = es
  }

  nextTick(() => {
    const el = document.querySelector(`[data-device-id="${id}"]`)
    if (!el) return
    el.scrollIntoView({ behavior: 'smooth', block: 'center' })
    el.classList.remove('dev-highlight')
    void el.offsetWidth
    el.classList.add('dev-highlight')
    setTimeout(() => el.classList.remove('dev-highlight'), 3200)
  })
}

// ── Filter helpers ────────────────────────────────────────────────────────────

function toggleAllOptions(arr, allOptions) {
  if (arr.length === allOptions.length) arr.splice(0)
  else arr.splice(0, arr.length, ...allOptions)
}

function transitionLabel(key) {
  const [prev, next] = key.split('→')
  return `${statusLabel(prev)} ← ${statusLabel(next)}`
}

function qualityTransitionLabel(key) {
  const [prev, next] = key.split('→')
  const qLabel = q => q === 'GOOD' ? 'תקין' : q === 'DEGRADED' ? 'ירוד' : q === 'BAD' ? 'גרוע' : q
  return `${qLabel(prev)} ← ${qLabel(next)}`
}

function resetFilters() {
  filters.value = { search: '', dashboards: [], panels: [], transitions: [], qualityTransitions: [], criticalOnly: false }
}

watch(
  () => filters.value.dashboards.join('\x00'),
  () => {
    const valid = new Set(availablePanels.value)
    filters.value.panels = filters.value.panels.filter(p => valid.has(p))
  }
)

function onDocClick(e) {
  if (dashboardDropdownRef.value && !dashboardDropdownRef.value.contains(e.target)) dashboardsOpen.value = false
  if (panelDropdownRef.value && !panelDropdownRef.value.contains(e.target)) panelsOpen.value = false
  if (transitionDropdownRef.value && !transitionDropdownRef.value.contains(e.target)) transitionsOpen.value = false
  if (qualityTransitionDropdownRef.value && !qualityTransitionDropdownRef.value.contains(e.target)) qualityTransitionsOpen.value = false
}

// ── Device audit section ───────────────────────────────────────────────────────
const deviceChanges        = ref([])
const deviceChangesLoading = ref(false)
const deviceChangesOpen    = ref(false)

// ── Host network events (gateway/DC) ────────────────────────────────────────────
const hostNetworkEventsOpen = ref(false)
function hostNetworkKindLabel(kind) {
  return kind === 'domain' ? 'בקר דומיין' : 'שער ברירת מחדל'
}

async function fetchDeviceChanges() {
  if (!currentFrom || !currentTo) return
  deviceChangesLoading.value = true
  try {
    const fromISO = new Date(currentFrom * 1000).toISOString().slice(0, 19)
    const toISO   = new Date(currentTo   * 1000).toISOString().slice(0, 19)
    const res = await apiService.getChangeHistory({ entity_type: 'device', from: fromISO, to: toISO })
    deviceChanges.value = res.data || []
  } catch {
    deviceChanges.value = []
  } finally {
    deviceChangesLoading.value = false
  }
}

const panelContextMap = computed(() => {
  const map = new Map()
  for (const db of (summary.value.dashboards || [])) {
    for (const panel of (db.panels || [])) {
      map.set(Number(panel.id), { panelName: panel.name, dashboardName: db.name })
    }
  }
  return map
})

const deviceChangeSections = computed(() => {
  const pMap = panelContextMap.value
  const loc = panelId => pMap.get(Number(panelId)) || null

  const created = [], deleted = [], renamed = [], ipChanged = [], muteToggled = [], criticalToggled = []
  for (const e of deviceChanges.value) {
    const prev = e.previous_value || {}
    const next = e.new_value || {}
    const when = formatTime(e.timestamp)
    const by   = e.performed_by || '?'
    if (e.action_type === 'create') {
      const l = loc(next.panel_id)
      created.push({ name: next.name || '?', ip: next.ip || '?', when, by, panelName: l?.panelName, dashboardName: l?.dashboardName })
    } else if (e.action_type === 'delete') {
      const l = loc(prev.panel_id)
      deleted.push({ name: prev.name || '?', ip: prev.ip || '?', when, by, panelName: l?.panelName, dashboardName: l?.dashboardName })
    } else if (e.action_type === 'update') {
      const l = loc(next.panel_id ?? prev.panel_id)
      const lp = l ? { panelName: l.panelName, dashboardName: l.dashboardName } : {}
      if (prev.name != null && next.name != null && prev.name !== next.name)
        renamed.push({ from: prev.name, to: next.name, ip: next.ip || prev.ip || '?', when, by, ...lp })
      if (prev.ip != null && next.ip != null && prev.ip !== next.ip)
        ipChanged.push({ name: next.name || prev.name || '?', from: prev.ip, to: next.ip, when, by, ...lp })
      if (prev.notifications_muted != null && next.notifications_muted != null && prev.notifications_muted !== next.notifications_muted)
        muteToggled.push({ name: next.name || prev.name || '?', muted: !!next.notifications_muted, when, by, ...lp })
      if (prev.is_critical != null && next.is_critical != null && prev.is_critical !== next.is_critical)
        criticalToggled.push({ name: next.name || prev.name || '?', critical: !!next.is_critical, when, by, ...lp })
    }
  }
  return { created, deleted, renamed, ipChanged, muteToggled, criticalToggled }
})

const deviceChangesTotalCount = computed(() => {
  const s = deviceChangeSections.value
  return s.created.length + s.deleted.length + s.renamed.length + s.ipChanged.length + s.muteToggled.length + s.criticalToggled.length
})

const router = useRouter()
const route = useRoute()

const loading      = ref(true)
const exporting    = ref(false)
const error        = ref(null)
const summary      = ref({ total_changes: 0, devices_down: 0, devices_flickering: 0, devices_recovered: 0, critical_affected: 0, dashboards: [], host_network_events: [] })

// Collapse everything when new data arrives (summary is now in scope).
watch(summary, (s) => {
  if (!s?.dashboards) return
  const c = new Set()
  for (const db of s.dashboards) {
    c.add('db\x01' + db.name)
    for (const panel of db.panels) {
      c.add('panel\x01' + db.name + '\x00' + panel.name)
    }
  }
  collapsed.value = c
  expandedDevices.value = new Set()
})
const windowLabel  = ref('')
const windowTitle  = ref('סיכום רשת')
const windowIsDay  = ref(true)
const excludeMuted = ref(false)

let currentFrom = 0, currentTo = 0

const requestMgr = createRequestAbortManager()

async function fetchSummary() {
  loading.value = true
  error.value   = null
  const controller = requestMgr.begin('summary')
  try {
    const res = await apiService.getNetworkSummary(currentFrom, currentTo, excludeMuted.value, { signal: controller.signal })
    if (!requestMgr.isCurrent('summary', controller)) return
    summary.value = preprocessSummary(res.data)
    fetchDeviceChanges()
    fetchNote()
    fetchSavedState()
  } catch (e) {
    if (isAbortError(e)) return
    if (requestMgr.isCurrent('summary', controller)) error.value = 'שגיאה בטעינת הנתונים'
  } finally {
    if (requestMgr.isCurrent('summary', controller)) {
      requestMgr.clear('summary', controller)
      loading.value = false
    }
  }
}

watch(excludeMuted, fetchSummary)

// ── Notes ─────────────────────────────────────────────────────────────────────

const notesOpen    = ref(false)
const noteContent  = ref('')
const noteSaving   = ref(false)
const noteSaved    = ref(false)

async function fetchNote() {
  if (!currentFrom || !currentTo) return
  try {
    const res = await apiService.getSummaryNote(currentFrom, currentTo)
    noteContent.value = res.data?.content ?? ''
    noteSaved.value = false
  } catch {
    noteContent.value = ''
  }
}

async function saveNote() {
  if (noteSaving.value) return
  noteSaving.value = true
  try {
    await apiService.upsertSummaryNote(currentFrom, currentTo, noteContent.value)
    noteSaved.value = true
  } catch {
    // silent — user can retry
  } finally {
    noteSaving.value = false
  }
}

// ── Saved summaries ──────────────────────────────────────────────────────────

const isSaved = ref(false)
const savingSummary = ref(false)

async function fetchSavedState() {
  if (!currentFrom || !currentTo) return
  try {
    const res = await apiService.listSavedSummaries()
    isSaved.value = (res.data || []).some(
      e => e.type === 'shift' && e.period_from === currentFrom && e.period_to === currentTo
    )
  } catch {
    isSaved.value = false
  }
}

async function toggleSaved() {
  if (savingSummary.value) return
  savingSummary.value = true
  try {
    if (isSaved.value) {
      await apiService.unsaveSummary(currentFrom, currentTo, 'shift')
      isSaved.value = false
    } else {
      await apiService.saveSummary(currentFrom, currentTo, 'shift')
      isSaved.value = true
    }
  } catch {
    // silent — user can retry
  } finally {
    savingSummary.value = false
  }
}

// ── time range picker ─────────────────────────────────────────────────────────
const _dw = calcWindow()
let _fromDateStr = datePart(_dw.from)
let _toDateStr   = datePart(_dw.to)
const rangeFrom  = ref(toTimeOnly(_dw.from))
const rangeTo    = ref(toTimeOnly(_dw.to))

let _rangeTimer = null
let _syncingRange = false
watch([rangeFrom, rangeTo], ([from, to]) => {
  clearTimeout(_rangeTimer)
  if (_syncingRange) return
  _rangeTimer = setTimeout(() => {
    if (!from || !to) return
    const f = Math.floor(new Date(`${_fromDateStr}T${from}`).getTime() / 1000)
    const t = Math.floor(new Date(`${_toDateStr}T${to}`).getTime()   / 1000)
    if (f >= t) return
    currentFrom = f
    currentTo   = t
    const fmtDate = s => s.slice(8,10)+'/'+s.slice(5,7)
    windowLabel.value = `${fmtDate(_fromDateStr)} ${from} ← ${fmtDate(_toDateStr)} ${to}`
    fetchSummary()
  }, 500)
})

function queryUnixSec(value) {
  const raw = Array.isArray(value) ? value[0] : value
  const n = Number(raw)
  return Number.isFinite(n) && n > 0 ? n : null
}

function routeWindow() {
  const fromSec = queryUnixSec(route.query.from)
  const toSec = queryUnixSec(route.query.to)
  if (!fromSec || !toSec || fromSec >= toSec) return null

  const from = new Date(fromSec * 1000)
  const to = new Date(toSec * 1000)
  if (!Number.isFinite(from.getTime()) || !Number.isFinite(to.getTime())) return null

  const fromTime = toTimeOnly(from)
  const toTime = toTimeOnly(to)
  const isTwelveHours = to.getTime() - from.getTime() === 12 * 60 * 60 * 1000
  const isDay = isTwelveHours && fromTime === '09:00' && toTime === '21:00'
    ? true
    : isTwelveHours && fromTime === '21:00' && toTime === '09:00'
      ? false
      : null

  let label
  if (isDay === true) label = `יום: ${fmtDate(from)} 09:00 ← 21:00`
  else if (isDay === false) label = `לילה: ${fmtDate(from)} 21:00 ← ${fmtDate(to)} 09:00`
  else label = `${fmtDate(from)} ${fromTime} ← ${fmtDate(to)} ${toTime}`

  return { from, to, label, isDay }
}

function syncWindowState({ from, to, label, isDay }) {
  _syncingRange = true
  _fromDateStr = datePart(from)
  _toDateStr = datePart(to)
  rangeFrom.value = toTimeOnly(from)
  rangeTo.value = toTimeOnly(to)
  currentFrom = Math.floor(from.getTime() / 1000)
  currentTo = Math.floor(to.getTime() / 1000)
  windowLabel.value = label
  windowTitle.value = isDay === false ? 'סיכום משמרת - לילה' : isDay === true ? 'סיכום משמרת - יום' : 'סיכום משמרת'
  windowIsDay.value = isDay !== false
  queueMicrotask(() => { _syncingRange = false })
}

function resetRange() {
  syncWindowState(calcWindow())
  fetchSummary()
}

// Mirrors filteredSummary's filter set so the exported workbook reflects
// exactly what's on screen, not the full unfiltered window.
function buildExportFilterParams() {
  const extra = {}
  if (filters.value.dashboards.length) extra.dashboards = filters.value.dashboards.join(',')
  if (filters.value.panels.length) extra.panels = filters.value.panels.join(',')
  if (filters.value.transitions.length) extra.transitions = filters.value.transitions.join(',')
  if (filters.value.qualityTransitions.length) extra.quality_transitions = filters.value.qualityTransitions.join(',')
  if (filters.value.criticalOnly) extra.critical_only = 'true'
  if (debouncedSearch.value) extra.search = debouncedSearch.value
  return extra
}

async function downloadExcel() {
  if (exporting.value) return
  exporting.value = true
  try {
    const res = await apiService.exportNetworkSummary(currentFrom, currentTo, excludeMuted.value, buildExportFilterParams())
    const url = URL.createObjectURL(new Blob([res.data], { type: 'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet' }))
    const a = document.createElement('a')
    a.href = url
    const shiftLabel = windowIsDay.value ? 'יום' : 'לילה'
    const fromStr = fmtDate(new Date(currentFrom * 1000)).replace(/\//g, '.')
    const toStr = fmtDate(new Date(currentTo * 1000)).replace(/\//g, '.')
    const datesLabel = fromStr === toStr ? fromStr : `${fromStr}-${toStr}`
    a.download = `סיכום משמרת ${shiftLabel} ${datesLabel}.xlsx`
    a.click()
    URL.revokeObjectURL(url)
  } catch {
    // silent - user can retry
  } finally {
    exporting.value = false
  }
}

onMounted(async () => {
  document.addEventListener('mousedown', onDocClick)
  syncWindowState(routeWindow() || calcWindow())
  await fetchSummary()
})

onUnmounted(() => {
  clearTimeout(_rangeTimer)
  clearTimeout(_searchTimer)
  requestMgr.abortAll()
  document.removeEventListener('mousedown', onDocClick)
})
</script>

<style scoped>
.timeline {
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 2px 0;
}
.timeline-time {
  font-size: 0.78rem;
  font-family: monospace;
  color: #94a3b8;
  white-space: nowrap;
  flex-shrink: 0;
}
.timeline-track {
  flex: 1;
  display: flex;
  align-items: center;
  position: relative;
  min-width: 60px;
}
.timeline-line {
  flex: 1;
  height: 2px;
  background: linear-gradient(to right, #3b82f6, #60a5fa);
  border-radius: 4px;
}
.timeline-dot-start {
  width: 7px;
  height: 7px;
  border-radius: 50%;
  background: #3b82f6;
  flex-shrink: 0;
  order: -1;
  margin-left: -1px;
}
.timeline-arrow {
  font-size: 0.6rem;
  color: #60a5fa;
  flex-shrink: 0;
  margin-right: -2px;
  line-height: 1;
}

.summary-item { display: flex; align-items: baseline; flex-wrap: wrap; gap: 6px; line-height: 1.6; }
.summary-dot  { flex-shrink: 0; font-size: 0.7rem; }

.dev-name {
  background: none;
  border: none;
  padding: 0;
  font: inherit;
  font-weight: 700;
  color: inherit;
  cursor: pointer;
  text-decoration: underline;
  text-underline-offset: 2px;
  text-decoration-color: rgba(148, 163, 184, 0.6);
}
.dev-name:hover { text-decoration-color: rgba(203, 213, 225, 1); }

.more-btn {
  background: none;
  border: none;
  padding: 0 2px;
  font: inherit;
  color: #60a5fa;
  cursor: pointer;
  text-decoration: underline;
  text-underline-offset: 2px;
}
.more-btn:hover { color: #93c5fd; }

.filter-card { cursor: pointer; user-select: none; }
.filter-card:hover { opacity: 0.85; }

.range-input {
  background: transparent;
  border: 1px solid rgba(71,85,105,0.5);
  border-radius: 8px;
  padding: 2px 8px;
  font-size: 0.8rem;
  color: #cbd5e1;
  color-scheme: dark;
  outline: none;
}
.range-input:focus { border-color: #60a5fa; }

.level-chip { font-size: 0.65rem; font-weight: 700; padding: 1px 6px; border-radius: 6px; letter-spacing: 0.03em; flex-shrink: 0; }
.level-chip-db       { background: rgba(59,130,246,0.2);  color: #93c5fd; }
.level-chip-panel    { background: rgba(167,139,250,0.2); color: #c4b5fd; }
.level-chip-device   { background: rgba(100,116,139,0.2); color: #94a3b8; }
.level-chip-critical { background: rgba(249,115,22,0.2);  color: #fb923c; }

.collapse-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  cursor: pointer;
  text-align: right;
  background: none;
  border: none;
  width: 100%;
}
.collapse-header:hover { background: rgba(255,255,255,0.03); }

.nav-link-btn {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  padding: 2px 5px;
  border-radius: 6px;
  border: 1px solid transparent;
  background: none;
  color: #94a3b8;
  cursor: pointer;
  opacity: 0;
  transition: opacity 0.15s, color 0.15s, border-color 0.15s;
  flex-shrink: 0;
}
.collapse-header:hover .nav-link-btn,
.collapse-header:focus-within .nav-link-btn {
  opacity: 1;
}
.nav-link-btn:hover {
  color: #e2e8f0;
  border-color: rgba(148,163,184,0.4);
  opacity: 1;
}

.collapse-chevron {
  color: #94a3b8;
  transition: transform 0.15s;
  flex-shrink: 0;
}
.collapse-chevron.collapsed { transform: rotate(-90deg); }

.change-row {
  font-size: 0.925rem;
  line-height: 1.8;
  padding: 2px 8px;
  border-radius: 6px;
  border-right: 2px solid transparent;
  margin: 0;
}
.row-down       { border-right-color: #ef4444; }
.row-flickering { border-right-color: #fde047; }
.row-up         { }

.cr-time         { font-family: monospace; color: #94a3b8; font-size: 0.875rem; }
.cr-delta        { font-family: monospace; font-size: 0.825rem; color: #cbd5e1; background: rgba(100,116,139,0.25); border-radius: 6px; padding: 1px 5px; margin-inline-start: 5px; }
.cr-quality      { font-size: 0.875rem; }
.quality-degraded { color: #fbbf24; }
.quality-bad      { color: #f87171; }

.cr-badge {
  display: inline;
  font-size: 0.875rem;
  font-weight: 700;
  padding: 1px 6px;
  border-radius: 6px;
}
.badge-down       { background: rgba(239,68,68,0.2);  color: #f87171; }
.badge-flickering { background: rgba(253,224,71,0.2);  color: #fde047; }
.badge-up         { background: rgba(16,185,129,0.2); color: #4ade80; }
.badge-unknown    { background: rgba(71,85,105,0.2);  color: #94a3b8; }

@keyframes dev-glow {
  0%   { box-shadow: 0 0 0 0   rgba(96,165,250,0);    background-color: rgba(96,165,250,0); }
  10%  { box-shadow: 0 0 10px 6px rgba(96,165,250,0.6); background-color: rgba(96,165,250,0.22); }
  40%  { box-shadow: 0 0 10px 6px rgba(96,165,250,0.45); background-color: rgba(96,165,250,0.16); }
  100% { box-shadow: 0 0 0 0   rgba(96,165,250,0);    background-color: rgba(96,165,250,0); }
}
.dev-highlight {
  animation: dev-glow 3.2s ease-out forwards;
  border-radius: 6px;
}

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

.stat-num {
  font-size: 2rem;
  font-weight: 800;
  line-height: 1;
  font-variant-numeric: tabular-nums;
}
.stat-lbl {
  font-size: 0.85rem;
  font-weight: 500;
  text-align: center;
  margin-bottom: 0.25rem;
}
.dc-section-label {
  font-size: 0.72rem;
  font-weight: 700;
  letter-spacing: 0.04em;
  text-transform: uppercase;
  margin-bottom: 0.4rem;
}
.dc-count {
  font-weight: 400;
  opacity: 0.7;
  margin-inline-start: 0.25rem;
}
.device-change-row {
  display: flex;
  align-items: center;
  gap: 8px;
  font-size: 0.85rem;
  padding: 3px 0;
  flex-wrap: wrap;
  line-height: 1.5;
}
.dc-icon { flex-shrink: 0; font-size: 0.9rem; width: 1.2rem; text-align: center; font-weight: 700; }
.dc-name { font-weight: 600; color: #e2e8f0; }
.dc-ip   { color: #94a3b8; font-family: monospace; font-size: 0.82rem; }
.dc-arrow { color: #475569; font-size: 0.75rem; }
.dc-meta { color: #64748b; font-size: 0.78rem; margin-inline-start: auto; white-space: nowrap; }
.dc-location { color: #60a5fa; font-size: 0.78rem; opacity: 0.85; white-space: nowrap; }
.dc-location-db { color: #94a3b8; }
</style>

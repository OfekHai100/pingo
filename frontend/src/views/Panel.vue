<template>
  <div class="panel-root">
    <!-- Toolbar: always visible. The title row is persistent; the edit actions and
         the search / timeline rows reveal on hover. -->
    <div
      class="panel-toolbar"
      @contextmenu.prevent="openDashboardContextMenu($event)"
    >
      <div class="panel-toolbar-row">
        <div class="panel-toolbar-left">
          <span class="panel-zoom-label" title="רמת זום - גלגלת העכבר לשינוי">
            <svg class="panel-zoom-icon" viewBox="0 0 20 20" fill="currentColor" aria-hidden="true">
              <path fill-rule="evenodd" clip-rule="evenodd" d="M9 3.5a5.5 5.5 0 100 11 5.5 5.5 0 000-11zM2 9a7 7 0 1112.452 4.391l3.329 3.328a1 1 0 01-1.414 1.415l-3.329-3.329A7 7 0 012 9z"/>
            </svg>
            {{ Math.round(zoomLevel * 100) }}%
          </span>
          <div class="panel-toolbar-main">
            <template v-if="isOwner">
              <button class="btn-primary panel-toolbar-btn" :disabled="working" @click="openCreatePanelDialog">{{ $t('panel.addPanel') }}</button>
              <button
                :class="['btn-secondary', 'panel-toolbar-btn', { 'panel-toolbar-btn-selecting': panelSelectionMode }]"
                :disabled="working || panelBulkWorking"
                @click="togglePanelSelectionMode"
              >{{ panelSelectionMode ? 'יציאה מבחירה' : 'בחירת פאנלים' }}</button>
              <button class="btn-secondary panel-toolbar-btn" :disabled="working" @click="openDashboardDialog">{{ $t('panel.editDashboard') }}</button>
            </template>
            <button class="btn-secondary panel-toolbar-btn" :disabled="working || timelineLoading" @click="refreshDashboard">{{ $t('common.refresh') }}</button>
            <button
              v-if="isOwner"
              class="btn-secondary panel-toolbar-btn"
              :disabled="working || !undoStack.length"
              :title="undoStack.length ? `בטל: ${undoStack[undoStack.length - 1].label}` : 'אין פעולה לביטול'"
              @click="performUndo"
            >בטל{{ undoStack.length ? ` (${undoStack.length})` : '' }}</button>
            <template v-if="isOwner">
              <button class="btn-danger panel-toolbar-btn" :disabled="working" @click="openDeleteDialog('dashboard', currentDashboard)">{{ $t('panel.deleteDashboard') }}</button>
            </template>
            <span v-if="!isOwner" class="panel-viewonly-badge">צפייה בלבד</span>
          </div>
        </div>

        <h1 class="panel-dashboard-title bidi-text flex items-center gap-1.5">
          {{ currentDashboard?.name || $t('panel.devices') }}
          <MutedIcon v-if="isDashboardMuted" size="lg" :title="devicesMuteTooltip(devices)" />
        </h1>

        <div class="panel-toolbar-meta">
          <div class="panel-status-stats">
            <div v-if="upDevices.length > 0" class="panel-stat-item"><span class="panel-stat-dot bg-status-up"></span>{{ $t('common.status.up') }}: {{ upDevices.length }}<template v-if="uniqueIpCount(upDevices) !== upDevices.length"> ({{ uniqueIpCount(upDevices) }} כתובות)</template></div>
            <div v-if="flickeringDevices.length > 0" class="panel-stat-item"><span class="panel-stat-dot bg-status-flickering"></span>{{ $t('common.status.flickering') }}: {{ flickeringDevices.length }}<template v-if="uniqueIpCount(flickeringDevices) !== flickeringDevices.length"> ({{ uniqueIpCount(flickeringDevices) }} כתובות)</template></div>
            <div v-if="downDevices.length > 0" class="panel-stat-item"><span class="panel-stat-dot bg-status-down"></span>{{ $t('common.status.down') }}: {{ downDevices.length }}<template v-if="uniqueIpCount(downDevices) !== downDevices.length"> ({{ uniqueIpCount(downDevices) }} כתובות)</template></div>
            <div v-if="unknownDevices.length > 0" class="panel-stat-item"><span class="panel-stat-dot bg-gray-500"></span>{{ $t('common.status.unknown') }}: {{ unknownDevices.length }}<template v-if="uniqueIpCount(unknownDevices) !== unknownDevices.length"> ({{ uniqueIpCount(unknownDevices) }} כתובות)</template></div>
            <div v-if="visibleDevices.length > 0" class="panel-stat-item panel-stat-item-hover-only"><span class="panel-stat-dot bg-blue-400"></span>סה"כ מכשירים: {{ visibleDevices.length }}<template v-if="uniqueIpCount(visibleDevices) !== visibleDevices.length"> ({{ uniqueIpCount(visibleDevices) }} כתובות)</template></div>
            <div v-if="panels.length > 0" class="panel-stat-item panel-stat-item-hover-only"><span class="panel-stat-dot bg-purple-400"></span>סה"כ פאנלים: {{ panels.length }}</div>
          </div>
          <div class="panel-last-updated">{{ $t('panel.lastUpdated') }}: {{ lastUpdated }}</div>
        </div>
      </div>
      <div v-if="panelSelectionMode" class="panel-bulk-toolbar">
        <label class="panel-bulk-select-all">
          <input
            type="checkbox"
            :checked="panels.length > 0 && panels.every(p => selectedPanelIds.has(p.id))"
            :indeterminate="panels.some(p => selectedPanelIds.has(p.id)) && !panels.every(p => selectedPanelIds.has(p.id))"
            @change="toggleSelectAllPanels"
          >
          <span>{{ selectedPanelIds.size > 0 ? `${selectedPanelIds.size} פאנלים נבחרו` : 'בחר הכל' }}</span>
        </label>
        <div class="panel-bulk-actions">
          <select v-model="panelBulkTargetDashboardId" class="panel-edit-select">
            <option value="">העתק ללוח...</option>
            <option v-for="d in panelBulkDashboards" :key="d.id" :value="String(d.id)">{{ d.name }}</option>
          </select>
          <button
            class="panel-edit-btn"
            :disabled="!panelBulkTargetDashboardId || selectedPanelIds.size === 0 || panelBulkWorking"
            @click="executeBulkMovePanels"
          >העבר</button>
          <button
            class="panel-edit-btn"
            :disabled="!panelBulkTargetDashboardId || selectedPanelIds.size === 0 || panelBulkWorking"
            @click="executeBulkCopyPanels"
          >העתק</button>
          <button
            class="panel-edit-btn panel-edit-btn-danger"
            :disabled="selectedPanelIds.size === 0 || panelBulkWorking"
            @click="executeBulkDeletePanels"
          >מחק נבחרים</button>
          <button class="panel-edit-btn panel-edit-btn-cancel" @click="exitPanelSelectionMode">ביטול</button>
        </div>
      </div>
      <div v-if="panels.length" class="panel-toolbar-search-row" :class="{ 'panel-filter-open': hideFilterDropdownOpen || panelOrderDropdownOpen }">
        <div class="panel-filter-wrap">
          <button
            class="panel-filter-btn"
            :class="{ 'panel-filter-btn-active': hiddenFilters.size > 0 }"
            type="button"
            @click.stop="hideFilterDropdownOpen = !hideFilterDropdownOpen"
          >
            הסתר
            <span v-if="hiddenFilters.size > 0" class="panel-filter-count">{{ hiddenFilters.size }}</span>
          </button>
          <div v-if="hideFilterDropdownOpen" class="panel-filter-dropdown" @click.stop>
            <div class="panel-filter-dropdown-title">הסתר מכשירים לפי:</div>
            <label
              v-for="opt in HIDE_FILTER_OPTIONS"
              :key="opt.key"
              class="panel-filter-option"
            >
              <input
                type="checkbox"
                :checked="hiddenFilters.has(opt.key)"
                @change="toggleHiddenFilter(opt.key)"
              >
              <span>{{ opt.label }}</span>
            </label>
            <button
              v-if="hiddenFilters.size > 0"
              class="panel-filter-clear"
              type="button"
              @click="clearHiddenFilters"
            >נקה הכל</button>
          </div>
        </div>
        <div class="panel-filter-wrap">
          <button
            class="panel-filter-btn"
            :class="{ 'panel-filter-btn-active': panelOrderMode !== 'default' }"
            type="button"
            @click.stop="panelOrderDropdownOpen = !panelOrderDropdownOpen"
          >
            סדר פאנלים
          </button>
          <div v-if="panelOrderDropdownOpen" class="panel-filter-dropdown" @click.stop>
            <div class="panel-filter-dropdown-title">סדר פאנלים לפי:</div>
            <label
              v-for="opt in PANEL_ORDER_OPTIONS"
              :key="opt.key"
              class="panel-filter-option"
            >
              <input
                type="radio"
                name="panel-order-mode"
                :checked="panelOrderMode === opt.key"
                @change="setPanelOrderMode(opt.key)"
              >
              <span>{{ opt.label }}</span>
            </label>
          </div>
        </div>
        <input
          v-model="searchQuery"
          class="panel-search-input"
          type="text"
          placeholder="חיפוש לפי שם פאנל, שם התקן או כתובת IP..."
          @contextmenu.stop
        >
        <button
          class="panel-toggle-btn"
          :class="{ 'panel-toggle-active': allPanelsMultiRow }"
          type="button"
          :title="allPanelsMultiRow ? 'ביטול פריסה רחבה לכל הפאנלים' : 'פריסה רחבה לכל הפאנלים (כמו לחיצה כפולה על כותרת פאנל)'"
          @click="toggleMultiRowAllPanels"
        >
          <span class="panel-toggle-track"><span class="panel-toggle-knob"></span></span>
          <span class="panel-toggle-label">פריסה רחבה לכולם</span>
        </button>
        <button
          class="panel-toggle-btn"
          :class="{ 'panel-toggle-active': allPanelsMinimized }"
          type="button"
          :title="allPanelsMinimized ? 'הרחב את כל הפאנלים' : 'מזער את כל הפאנלים'"
          @click="toggleMinimizedAllPanels"
        >
          <span class="panel-toggle-track"><span class="panel-toggle-knob"></span></span>
          <span class="panel-toggle-label">מזעור לכולם</span>
        </button>
        <button
          class="panel-toggle-btn"
          :class="{ 'panel-toggle-active': allPanelsExpandedInfo }"
          type="button"
          :title="allPanelsExpandedInfo ? 'הסתר IP והערה' : 'הצג IP והערה לכל המכשירים'"
          @click="toggleExpandedAllPanelsGlobal"
        >
          <span class="panel-toggle-track"><span class="panel-toggle-knob"></span></span>
          <span class="panel-toggle-label">הצגת IP והערה לכולם</span>
        </button>
      </div>
      <div
        v-if="currentDashboard"
        class="panel-toolbar-timeline-row"
        :class="{ 'panel-timeline-active': isHistoricalMode || timelineLoading }"
      >
        <router-link
          :to="{ name: 'StatusHistory', query: { dashboardId: dashboardId } }"
          class="panel-history-link"
        >שינויי סטטוס אחרונים</router-link>
        <router-link
          :to="{ name: 'History', query: { search: currentDashboard?.name || '' } }"
          class="panel-history-link"
        >שינויי תצוגה אחרונים</router-link>
        <button
          class="panel-live-btn"
          type="button"
          :disabled="timelineLive && !timelineLoading"
          @click="backToLive"
        >
          חזרה לזמן אמת
        </button>
        <div class="panel-timeline-shell">
          <div class="panel-timeline-labels">
            <span>{{ timelineStartLabel }}</span>
            <strong>{{ timelineSelectedLabel }}</strong>
            <span>{{ timelineEndLabel }}</span>
          </div>
          <input
            class="panel-time-slider"
            type="range"
            :min="timelineStartMs"
            :max="timelineEndMs"
            :step="TIMELINE_STEP_MS"
            :value="timelineSelectedMs"
            @input="onTimelineInput"
            @change="onTimelineCommit"
          >
        </div>
        <span v-if="timelineLoading" class="panel-timeline-loading">טוען...</span>
      </div>
    </div>

    <div v-if="error || actionError" class="px-3 pt-2">
      <div class="bg-red-900/30 border border-red-700 rounded p-3 text-red-200">{{ actionError || error }}</div>
    </div>

    <div v-if="loading" class="flex justify-center items-center h-56">
      <div class="animate-spin rounded-full h-10 w-10 border-b-2 border-blue-500"></div>
    </div>

    <div v-else-if="!panels.length" class="bg-dark-card p-6 mx-3 mt-3 rounded-lg text-center border border-dark-border" @contextmenu.prevent="openBoardContextMenu($event)">
      <p class="text-dark-muted mb-4">{{ $t('panel.noPanels') }}</p>
      <button v-if="isOwner" class="btn-primary" :disabled="working" @click="openCreatePanelDialog">{{ $t('panel.createFirst') }}</button>
    </div>

    <div v-else-if="!filteredPanels.length" class="bg-dark-card p-6 mx-3 mt-3 rounded-lg text-center border border-dark-border">
      <p class="text-dark-muted">לא נמצאו פאנלים או התקנים התואמים את החיפוש</p>
    </div>

    <!-- Zoomable board area -->
    <div
      v-else
      ref="boardRef"
      :class="['panel-board', { 'panel-board-dragging': isBoardDragging }]"
      @contextmenu.prevent="openBoardContextMenu($event)"
      @wheel.prevent="onWheel"
      @mousedown="onBoardMouseDown"
    >
      <div
        ref="gridRef"
        class="panel-grid"
        :style="gridStyle"
      >
        <section
          v-for="placement in panelPlacements"
          :key="placement.panel.id"
          :ref="panelRefFor(placement.panel.id)"
          :data-panel-id="placement.panel.id"
          :class="[
            'panel-column',
            {
              'panel-column-multirow': multiRowPanels.has(placement.panel.id),
              'panel-all-expanded': expandedAllPanels.has(placement.panel.id),
              'panel-column-dragging': panelDragState.draggedPanelId === placement.panel.id,
              'panel-column-drop-target': panelDragState.overPanelId === placement.panel.id && panelDragState.draggedPanelId !== placement.panel.id,
              'panel-column-device-drop-target': deviceDragState.overPanelId === placement.panel.id && !deviceDragState.overDeviceId && deviceDragState.draggedDeviceId,
              'panel-column-just-dropped': justDroppedPanelId === placement.panel.id,
              'panel-column-selecting': panelSelectionMode,
              'panel-column-selected': panelSelectionMode && selectedPanelIds.has(placement.panel.id),
            }
          ]"
          :style="panelPlacementStyle(placement)"
          @click.self="panelSelectionMode && togglePanelSelection(placement.panel.id)"
          @dblclick.self="!panelSelectionMode && toggleMultiRow(placement.panel.id)"
          @dragenter.prevent.stop="!panelSelectionMode && onPanelDragEnter($event, placement.panel)"
          @dragover.prevent.stop="!panelSelectionMode && onPanelDragOver($event, placement.panel)"
          @dragleave.stop="!panelSelectionMode && onPanelDragLeave($event, placement.panel)"
          @drop.prevent.stop="!panelSelectionMode && onPanelDrop(placement.panel)"
        >
          <header
            :class="[
              'panel-column-header',
              { 'panel-column-header-minimized': minimizedPanels.has(placement.panel.id) }
            ]"
            :draggable="!working && isOwner && !panelSelectionMode"
            :title="panelSelectionMode ? '' : 'גרור כדי לשנות את סדר הפאנלים'"
            @click.stop="panelSelectionMode && togglePanelSelection(placement.panel.id)"
            @contextmenu.prevent.stop="!panelSelectionMode && openPanelContextMenu($event, placement.panel)"
            @dblclick.stop="!panelSelectionMode && toggleMultiRow(placement.panel.id)"
            @dragstart.stop="onPanelDragStart($event, placement.panel)"
            @dragend.stop="onPanelDragEnd"
          >
            <div class="panel-header-main-row">
              <span v-if="panelSelectionMode" class="device-card-checkbox" :class="{ checked: selectedPanelIds.has(placement.panel.id) }" style="margin-left:4px;flex-shrink:0">
                <svg v-if="selectedPanelIds.has(placement.panel.id)" viewBox="0 0 16 16" fill="currentColor" class="w-3 h-3"><path d="M12.207 4.793a1 1 0 010 1.414l-5 5a1 1 0 01-1.414 0l-2-2a1 1 0 011.414-1.414L6.5 9.086l4.293-4.293a1 1 0 011.414 0z"/></svg>
              </span>
              <div class="panel-title-wrap">
                <h2
                  class="panel-title bidi-text flex items-center gap-1"
                  :style="panelNameStyle(placement.panel)"
                >
                  <MutedIcon v-if="areNotificationsMuted(placement.panel.devices)" size="lg" :title="devicesMuteTooltip(placement.panel.devices)" />
                  {{ placement.panel.name }}
                </h2>
                <div
                  v-if="minimizedPanels.has(placement.panel.id)"
                  class="panel-minimized-stats"
                >
                  <span
                    v-for="item in panelStatusSummary(placement.panel)"
                    :key="item.key"
                    class="panel-minimized-stat-item"
                  >
                    <span :class="['panel-stat-dot', item.dotClass]"></span>
                    {{ item.label }}: {{ item.count }}
                  </span>
                </div>
              </div>
              <span class="panel-count" title="מספר מכשירים">{{ (placement.panel.devices || []).length }}</span>
            <div class="header-actions">
              <button
                class="panel-btn panel-btn-secondary"
                :title="expandedAllPanels.has(placement.panel.id) ? 'הסתר IP והערה' : 'הצג IP והערה לכל המכשירים'"
                @click.stop="toggleExpandAll(placement.panel.id)"
              >
                <svg v-if="expandedAllPanels.has(placement.panel.id)" viewBox="0 0 20 20" fill="currentColor" aria-hidden="true"><path fill-rule="evenodd" d="M3.28 2.22a.75.75 0 00-1.06 1.06l14.5 14.5a.75.75 0 101.06-1.06l-1.745-1.745a10.029 10.029 0 003.3-4.38 1.651 1.651 0 000-1.185A10.004 10.004 0 009.999 3a9.956 9.956 0 00-4.744 1.194L3.28 2.22zM7.752 6.69l1.092 1.092a2.5 2.5 0 013.374 3.373l1.091 1.092a4 4 0 00-5.557-5.557z" clip-rule="evenodd"/><path d="M10.748 13.93l2.523 2.524a9.987 9.987 0 01-3.27.547c-4.258 0-7.894-2.66-9.337-6.41a1.651 1.651 0 010-1.186A10.007 10.007 0 012.839 6.02L6.07 9.252a4 4 0 004.678 4.678z"/></svg>
                <svg v-else viewBox="0 0 20 20" fill="currentColor" aria-hidden="true"><path d="M10 12a2 2 0 100-4 2 2 0 000 4z"/><path fill-rule="evenodd" d="M.458 10C1.732 5.943 5.522 3 10 3s8.268 2.943 9.542 7c-1.274 4.057-5.064 7-9.542 7S1.732 14.057.458 10zM14 10a4 4 0 11-8 0 4 4 0 018 0z" clip-rule="evenodd"/></svg>
              </button>
              <button
                class="panel-btn panel-btn-secondary panel-btn-toggle"
                :disabled="working"
                :title="minimizedPanels.has(placement.panel.id) ? 'הרחב פאנל' : 'מזער פאנל'"
                @click.stop="togglePanelMinimized(placement.panel.id)"
              >
                <svg v-if="minimizedPanels.has(placement.panel.id)" viewBox="0 0 20 20" fill="currentColor" aria-hidden="true"><path fill-rule="evenodd" clip-rule="evenodd" d="M4 4h12v12H4V4zm2 2v8h8V6H6z"/></svg>
                <svg v-else viewBox="0 0 20 20" fill="currentColor" aria-hidden="true"><path d="M5 9.25a.75.75 0 000 1.5h10a.75.75 0 000-1.5H5z"/></svg>
              </button>
              <template v-if="isOwner">
                <button class="panel-btn panel-btn-primary" :disabled="working" title="הוסף מכשיר" @click.stop="openCreateDeviceDialog(placement.panel)">
                  <svg viewBox="0 0 20 20" fill="currentColor" aria-hidden="true"><path d="M10 4.5a.75.75 0 01.75.75v4h4a.75.75 0 010 1.5h-4v4a.75.75 0 01-1.5 0v-4h-4a.75.75 0 010-1.5h4v-4A.75.75 0 0110 4.5z"/></svg>
                </button>
                <button v-if="editingPanelId === placement.panel.id" type="button" class="panel-btn panel-btn-primary panel-btn-editing" :disabled="working || bulkWorking" title="יציאה ממצב עריכה" @click.stop="exitPanelEditMode">
                  <svg viewBox="0 0 20 20" fill="currentColor" aria-hidden="true"><path d="M6.28 5.22a.75.75 0 00-1.06 1.06L8.94 10l-3.72 3.72a.75.75 0 101.06 1.06L10 11.06l3.72 3.72a.75.75 0 101.06-1.06L11.06 10l3.72-3.72a.75.75 0 00-1.06-1.06L10 8.94 6.28 5.22z"/></svg>
                </button>
                <span v-else class="panel-split-btn">
                  <button type="button" class="panel-split-half" :disabled="working" title="שנה שם פאנל" @click.stop="openPanelDialog(placement.panel)">
                    <svg viewBox="0 0 20 20" fill="currentColor" aria-hidden="true"><path d="M13.586 3.586a2 2 0 112.828 2.828l-8.5 8.5a1 1 0 01-.44.263l-3 .857a.5.5 0 01-.618-.618l.857-3a1 1 0 01.263-.44l8.5-8.5z"/></svg>
                  </button>
                  <span class="panel-split-divider"></span>
                  <button type="button" class="panel-split-half" :disabled="working || bulkWorking" title="בחירה מרובה" @click.stop="togglePanelEditMode(placement.panel.id)">
                    <svg viewBox="0 0 20 20" fill="currentColor" aria-hidden="true"><path fill-rule="evenodd" d="M16.704 4.153a.75.75 0 01.143 1.052l-8 10.5a.75.75 0 01-1.127.075l-4.5-4.5a.75.75 0 011.06-1.06l3.894 3.893 7.48-9.817a.75.75 0 011.05-.143z" clip-rule="evenodd"/></svg>
                  </button>
                </span>
                <button class="panel-btn panel-btn-danger" :disabled="working" title="מחק פאנל" @click.stop="openDeleteDialog('panel', placement.panel)">
                  <svg viewBox="0 0 20 20" fill="currentColor" aria-hidden="true"><path d="M6.28 5.22a.75.75 0 00-1.06 1.06L8.94 10l-3.72 3.72a.75.75 0 101.06 1.06L10 11.06l3.72 3.72a.75.75 0 101.06-1.06L11.06 10l3.72-3.72a.75.75 0 00-1.06-1.06L10 8.94 6.28 5.22z"/></svg>
                </button>
              </template>
            </div>
            </div><!-- end panel-header-main-row -->
            <p v-if="placement.panel.note && !minimizedPanels.has(placement.panel.id)" class="panel-note-row bidi-text">{{ placement.panel.note }}</p>
          </header>

          <div v-if="editingPanelId === placement.panel.id" class="panel-edit-toolbar" @click.stop>
            <label class="panel-edit-select-all">
              <input
                type="checkbox"
                :checked="sortedDevicesForPanel(placement.panel).length > 0 && sortedDevicesForPanel(placement.panel).every(d => selectedDeviceIds.has(d.id))"
                :indeterminate="sortedDevicesForPanel(placement.panel).some(d => selectedDeviceIds.has(d.id)) && !sortedDevicesForPanel(placement.panel).every(d => selectedDeviceIds.has(d.id))"
                @change="toggleSelectAll(sortedDevicesForPanel(placement.panel))"
              >
              <span>{{ selectedDeviceIds.size > 0 ? `${selectedDeviceIds.size} נבחרו` : 'בחר הכל' }}</span>
            </label>

            <div class="panel-edit-group">
              <span class="panel-edit-group-label">העברה לפאנל</span>
              <select v-model="bulkMoveDashboardId" class="panel-edit-select" @change="onBulkMoveDashboardChange">
                <option value="">בחר לוח בקרה...</option>
                <option v-for="d in bulkMoveDashboards()" :key="d.id" :value="d.id">{{ d.name }}</option>
              </select>
              <select v-model="bulkMoveTargetPanelId" class="panel-edit-select" :disabled="!bulkMoveDashboardId">
                <option value="">בחר פאנל...</option>
                <option v-for="p in bulkMovePanelsForDashboard(placement.panel.id)" :key="p.id" :value="String(p.id)">{{ p.name }}</option>
              </select>
              <button
                class="panel-edit-btn"
                :disabled="!bulkMoveTargetPanelId || selectedDeviceIds.size === 0 || bulkWorking"
                @click="executeBulkMove"
              >העבר</button>
            </div>

            <div class="panel-edit-group">
              <span class="panel-edit-group-label">שינוי סוג</span>
              <select v-model="bulkTypeValue" class="panel-edit-select">
                <option value="">בחר סוג...</option>
                <option v-for="option in deviceTypeOptions" :key="option.value" :value="option.value">
                  {{ $t(`device.types.${option.key}`) }}
                </option>
              </select>
              <button
                class="panel-edit-btn"
                :disabled="!bulkTypeValue || selectedDeviceIds.size === 0 || bulkWorking"
                @click="executeBulkType"
              >שנה לסוג</button>
            </div>

            <div class="panel-edit-actions-row">
              <button
                class="panel-edit-btn"
                :disabled="selectedDeviceIds.size === 0 || bulkWorking"
                @click="copySelectedDevices(placement.panel.id)"
              >העתק נבחרים</button>
              <button
                class="panel-edit-btn panel-edit-btn-danger"
                :disabled="selectedDeviceIds.size === 0 || bulkWorking"
                @click="executeBulkDelete"
              >מחק נבחרים</button>
              <button class="panel-edit-btn panel-edit-btn-cancel" @click="exitPanelEditMode">ביטול</button>
            </div>
          </div>

          <div
            :class="[
              'panel-devices',
              {
                'panel-devices-multirow': multiRowPanels.has(placement.panel.id),
                'panel-devices-scrollable': panelNeedsInternalScroll(placement.panel)
              }
            ]"
            v-show="!minimizedPanels.has(placement.panel.id)"
            :data-panel-id="placement.panel.id"
            @dragenter.prevent.stop="onPanelDeviceDragEnter($event, placement.panel)"
            @dragover.prevent.stop="onPanelDeviceDragOver($event, placement.panel)"
            @dragleave.stop="onPanelDeviceDragLeave($event, placement.panel)"
            @drop.prevent.stop="onPanelDeviceDrop(placement.panel)"
          >
          <template v-if="isPanelDeviceGridVisible(placement.panel.id)">
            <div v-if="!placement.panel.devices || placement.panel.devices.length === 0" class="text-dark-muted text-xs py-2 px-1">{{ $t('panel.noDevices') }}</div>
            <article
              v-for="(device, deviceIndex) in sortedDevicesForPanel(placement.panel)"
              :key="device.id"
              :class="[
                'device-card-compact',
                deviceCardClass(device),
                {
                  expanded: expandedDevice === device.id && editingPanelId !== placement.panel.id,
                  'device-card-critical': device.is_critical,
                  'device-card-dragging': deviceDragState.draggedDeviceId === device.id,
                  'device-card-drop-before': deviceDragState.overDeviceId === device.id && deviceDragState.insertMode === 'before',
                  'device-card-drop-after': deviceDragState.overDeviceId === device.id && deviceDragState.insertMode === 'after',
                  'device-card-just-dropped': justDroppedDeviceId === device.id,
                  'device-card-edit-mode': editingPanelId === placement.panel.id,
                  'device-card-selected': editingPanelId === placement.panel.id && selectedDeviceIds.has(device.id),
                }
              ]"
              :data-device-id="device.id"
              :draggable="!working && isOwner && editingPanelId !== placement.panel.id"
              :style="deviceCardStyle(placement.panel, device, deviceIndex)"
              @click="editingPanelId === placement.panel.id ? toggleDeviceSelection(device.id) : toggleExpand(device.id)"
              @dblclick.stop="editingPanelId !== placement.panel.id && viewDeviceDetails(device.id)"
              @contextmenu.prevent.stop="editingPanelId !== placement.panel.id && openDeviceContextMenu($event, placement.panel, device)"
              @dragstart.stop="editingPanelId !== placement.panel.id && onDeviceDragStart($event, placement.panel, device)"
              @dragenter.prevent.stop="editingPanelId !== placement.panel.id && onDeviceDragEnter($event, placement.panel, device)"
              @dragover.prevent.stop="editingPanelId !== placement.panel.id && onDeviceDragOver($event, placement.panel, device)"
              @dragleave.stop="editingPanelId !== placement.panel.id && onDeviceDragLeave($event, device)"
              @drop.prevent.stop="editingPanelId !== placement.panel.id && onDeviceDrop(placement.panel, device)"
              @dragend.stop="onDeviceDragEnd"
            >
              <div class="device-card-summary flex items-center justify-between gap-1 w-full">
                <span v-if="editingPanelId === placement.panel.id" class="device-card-checkbox" :class="{ checked: selectedDeviceIds.has(device.id) }">
                  <svg v-if="selectedDeviceIds.has(device.id)" viewBox="0 0 16 16" fill="currentColor" class="w-3 h-3"><path d="M12.207 4.793a1 1 0 010 1.414l-5 5a1 1 0 01-1.414 0l-2-2a1 1 0 011.414-1.414L6.5 9.086l4.293-4.293a1 1 0 011.414 0z"/></svg>
                </span>
                <span class="device-name">
                  <span class="name-text bidi-text" :style="deviceNameStyle(device)">{{ device.name }}</span>
                  <span class="device-ip-row">
                    <span class="ip-text" :style="ipTextStyle(device)" @dblclick.stop @contextmenu.stop>{{ device.ip || device.name }}</span>
                    <span v-if="device.note" class="device-note-hover">{{ device.note }}</span>
                  </span>
                </span>
                <span
                  v-if="showQualityBadge(device)"
                  :class="['device-quality-badge', qualityBadgeClass(device)]"
                  :title="`${$t('device.quality')}: ${qualityText(device)}\n\n${qualityExplanation(device)}`"
                >
                  {{ qualityBadgeText(device) }}
                </span>
                <span :class="['device-latency', { 'device-latency-down': device.status === 'DOWN' }]">{{ device.status === 'DOWN' ? deviceDownDurationText(device) : device.latency_ms > 0 ? device.latency_ms + 'ms' : '' }}</span>
                <span v-if="device.notifications_muted" class="device-mute-slot">
                  <MutedIcon :title="deviceMuteTooltip(device)" />
                </span>
              </div>
              <div v-if="expandedDevice === device.id && editingPanelId !== placement.panel.id" class="device-card-details" @click.stop @dblclick.stop>
                <div class="device-detail-status">
                  <span :class="['device-detail-status-dot', statusDotClass(device)]"></span>
                  <span :class="['device-detail-status-text', statusTextClass(device)]">{{ statusText(device) }}</span>
                  <span
                    v-if="showQualityBadge(device)"
                    :class="['device-quality-badge', qualityBadgeClass(device)]"
                    :title="qualityExplanation(device)"
                  >{{ qualityBadgeText(device) }}</span>
                  <span v-if="device.is_critical" class="device-detail-chip device-detail-chip-critical">{{ $t('device.critical') }}</span>
                  <span v-if="device.notifications_muted" class="device-detail-chip device-detail-chip-muted" :title="deviceMuteTooltip(device)"><MutedIcon size="sm" />מושתק</span>
                </div>

                <div class="device-detail-meta">
                  <span class="device-detail-meta-ip font-mono" @contextmenu.stop>{{ device.ip || '-' }}</span>
                  <span class="device-detail-meta-sep">·</span>
                  <span class="device-detail-meta-type">{{ deviceTypeText(device) }}</span>
                </div>

                <div v-if="normalizeStatus(device) !== 'DOWN'" class="device-detail-grid">
                  <div class="device-detail-cell">
                    <span class="device-detail-label">{{ $t('device.latency') }}</span>
                    <span class="device-detail-value">{{ device.latency_ms > 0 ? device.latency_ms + 'ms' : '-' }}</span>
                  </div>
                  <div class="device-detail-cell">
                    <span class="device-detail-label">{{ $t('device.jitter') }}</span>
                    <span class="device-detail-value">{{ device.jitter_ms != null ? device.jitter_ms + 'ms' : '-' }}</span>
                  </div>
                  <div class="device-detail-cell">
                    <span class="device-detail-label">{{ $t('device.packetLoss') }}</span>
                    <span class="device-detail-value">{{ device.packet_loss_pct != null ? Number(device.packet_loss_pct).toFixed(1) + '%' : '-' }}</span>
                  </div>
                  <div class="device-detail-cell" :title="qualityExplanation(device)">
                    <span class="device-detail-label">{{ $t('device.quality') }}</span>
                    <span class="device-detail-value">{{ qualityText(device) }}</span>
                  </div>
                </div>

                <div v-if="normalizeStatus(device) === 'UP'" class="device-detail-history">
                  <span class="device-detail-history-group">
                    <span class="device-detail-history-label device-detail-history-label-down">לא פעיל לאחרונה</span>
                    <span class="device-detail-history-value">{{ lastInactiveText(device) }}</span>
                    <span v-if="lastInactiveElapsedText(device)" class="device-detail-history-elapsed">לפני {{ lastInactiveElapsedText(device) }}</span>
                  </span>
                  <span class="device-detail-history-group">
                    <span class="device-detail-history-label device-detail-history-label-flickering">לא יציב לאחרונה</span>
                    <span class="device-detail-history-value">{{ lastFlickeringText(device) }}</span>
                    <span v-if="lastFlickeringElapsedText(device)" class="device-detail-history-elapsed">לפני {{ lastFlickeringElapsedText(device) }}</span>
                  </span>
                </div>
                <div v-if="normalizeStatus(device) === 'FLICKERING'" class="device-detail-history">
                  <span class="device-detail-history-group">
                    <span class="device-detail-history-label device-detail-history-label-up">פעיל לאחרונה</span>
                    <span class="device-detail-history-value">{{ lastActiveText(device) }}</span>
                    <span v-if="lastActiveElapsedText(device)" class="device-detail-history-elapsed">לפני {{ lastActiveElapsedText(device) }}</span>
                  </span>
                  <span class="device-detail-history-group">
                    <span class="device-detail-history-label device-detail-history-label-down">לא פעיל לאחרונה</span>
                    <span class="device-detail-history-value">{{ lastInactiveText(device) }}</span>
                    <span v-if="lastInactiveElapsedText(device)" class="device-detail-history-elapsed">לפני {{ lastInactiveElapsedText(device) }}</span>
                  </span>
                </div>
                <div v-if="normalizeStatus(device) === 'DOWN'" class="device-detail-history">
                  <span class="device-detail-history-group">
                    <span class="device-detail-history-label device-detail-history-label-up">פעיל לאחרונה</span>
                    <span class="device-detail-history-value">{{ lastActiveText(device) }}</span>
                    <span v-if="lastActiveElapsedText(device)" class="device-detail-history-elapsed">לפני {{ lastActiveElapsedText(device) }}</span>
                  </span>
                  <span class="device-detail-history-group">
                    <span class="device-detail-history-label device-detail-history-label-flickering">לא יציב לאחרונה</span>
                    <span class="device-detail-history-value">{{ lastFlickeringText(device) }}</span>
                    <span v-if="lastFlickeringElapsedText(device)" class="device-detail-history-elapsed">לפני {{ lastFlickeringElapsedText(device) }}</span>
                  </span>
                </div>

                <div v-if="device.note" class="device-detail-note bidi-text">{{ device.note }}</div>

                <div class="device-detail-actions">
                  <button class="device-detail-action" @click.stop="viewDeviceDetails(device.id)">{{ $t('panel.viewDetails') }}</button>
                  <template v-if="isOwner">
                    <button class="device-detail-action" :disabled="working" @click.stop="openEditDeviceDialog(device)">{{ $t('common.edit') }}</button>
                    <button class="device-detail-action device-detail-action-danger" :disabled="working" @click.stop="openDeleteDialog('device', device)">{{ $t('common.delete') }}</button>
                  </template>
                </div>
              </div>
            </article>
          </template>
          </div>
        </section>
      </div>
    </div>

    <div
      v-if="panelContextMenu.visible"
      class="panel-context-menu"
      :style="panelContextMenuStyle"
      @click.stop
      @contextmenu.prevent.stop
    >
      <!-- Rename panel -->
      <button
        v-if="isOwner && panelContextMenu.kind === 'panel' && panelContextMenu.panelId"
        type="button"
        class="panel-context-menu-item"
        :disabled="working"
        @click="openPanelDialog({ id: panelContextMenu.panelId, name: panelContextMenu.panelName }); panelContextMenu.visible = false"
      >
        שנה שם פאנל
      </button>
      <div v-if="isOwner && panelContextMenu.kind === 'panel' && panelContextMenu.panelId" class="panel-context-menu-divider" />
      <!-- Sort options (panel only) -->
      <button
        v-if="panelContextMenu.kind === 'panel' && panelContextMenu.panelId"
        type="button"
        :class="['panel-context-menu-item', panelSortModes.get(panelContextMenu.panelId) === 'status' ? 'panel-context-menu-item-active' : '']"
        :disabled="working"
        @click="togglePanelSortMode(panelContextMenu.panelId, 'status')"
      >
        {{ panelSortModes.get(panelContextMenu.panelId) === 'status' ? '✓ מיון לפי סטטוס' : 'מיין לפי סטטוס' }}
      </button>
      <button
        v-if="panelContextMenu.kind === 'panel' && panelContextMenu.panelId"
        type="button"
        :class="['panel-context-menu-item', panelSortModes.get(panelContextMenu.panelId) === 'name' ? 'panel-context-menu-item-active' : '']"
        :disabled="working"
        @click="togglePanelSortMode(panelContextMenu.panelId, 'name')"
      >
        {{ panelSortModes.get(panelContextMenu.panelId) === 'name' ? '✓ מיון לפי שם' : 'מיין לפי שם' }}
      </button>
      <button
        v-if="panelContextMenu.kind === 'panel' && panelContextMenu.panelId"
        type="button"
        :class="['panel-context-menu-item', panelSortModes.get(panelContextMenu.panelId) === 'critical' ? 'panel-context-menu-item-active' : '']"
        :disabled="working"
        @click="togglePanelSortMode(panelContextMenu.panelId, 'critical')"
      >
        {{ panelSortModes.get(panelContextMenu.panelId) === 'critical' ? '✓ מיון לפי קריטיות' : 'מיין לפי קריטיות' }}
      </button>
      <button
        v-if="panelContextMenu.kind === 'panel' && panelContextMenu.panelId"
        type="button"
        :class="['panel-context-menu-item', panelSortModes.get(panelContextMenu.panelId) === 'dateAdded' ? 'panel-context-menu-item-active' : '']"
        :disabled="working"
        @click="togglePanelSortMode(panelContextMenu.panelId, 'dateAdded')"
      >
        {{ panelSortModes.get(panelContextMenu.panelId) === 'dateAdded' ? '✓ מיין לפי זמן הוספה' : 'מיין לפי זמן הוספה' }}
      </button>
      <!-- Divider after sort group -->
      <div v-if="panelContextMenu.kind === 'panel' && panelContextMenu.panelId" class="panel-context-menu-divider" />
      <!-- Copy / paste -->
      <button
        v-if="panelContextMenu.kind === 'panel' && panelContextMenu.panelId"
        type="button"
        class="panel-context-menu-item"
        :disabled="working"
        @click="copyPanelFromContextMenu"
      >
        העתק פאנל
      </button>
      <button
        v-if="panelContextMenu.kind === 'device' && panelContextMenu.deviceId"
        type="button"
        class="panel-context-menu-item"
        :disabled="working"
        @click="copyDeviceFromContextMenu"
      >
        העתק מכשיר
      </button>
      <button
        v-if="isOwner && (panelContextMenu.kind === 'board' || panelContextMenu.kind === 'dashboard')"
        type="button"
        class="panel-context-menu-item"
        :disabled="working"
        @click="openCreatePanelDialog(); panelContextMenu.visible = false"
      >
        הוסף פאנל
      </button>
      <button
        v-if="panelContextMenu.kind === 'board' || panelContextMenu.kind === 'dashboard'"
        type="button"
        class="panel-context-menu-item"
        :disabled="working || !panelClipboard"
        @click="requestPanelPaste"
      >
        הדבק פאנל ללוח הזה
      </button>
      <!-- Hide devices / panel order submenus (board & dashboard background) -->
      <div
        v-if="panelContextMenu.kind === 'board' || panelContextMenu.kind === 'dashboard'"
        class="panel-context-menu-submenu-wrap"
      >
        <button
          type="button"
          class="panel-context-menu-item panel-context-menu-item-submenu"
          :class="{ 'panel-context-menu-item-active': hiddenFilters.size > 0 }"
          @click.stop="contextMenuHideOpen = !contextMenuHideOpen; contextMenuOrderOpen = false"
        >
          <span class="panel-context-menu-submenu-label">הסתר</span>
          <span v-if="hiddenFilters.size > 0" class="panel-filter-count">{{ hiddenFilters.size }}</span>
          <span class="panel-context-menu-submenu-arrow">‹</span>
        </button>
        <div v-if="contextMenuHideOpen" class="panel-filter-dropdown panel-context-menu-submenu" @click.stop>
          <div class="panel-filter-dropdown-title">הסתר מכשירים לפי:</div>
          <label
            v-for="opt in HIDE_FILTER_OPTIONS"
            :key="opt.key"
            class="panel-filter-option"
          >
            <input
              type="checkbox"
              :checked="hiddenFilters.has(opt.key)"
              @change="toggleHiddenFilter(opt.key)"
            >
            <span>{{ opt.label }}</span>
          </label>
          <button
            v-if="hiddenFilters.size > 0"
            class="panel-filter-clear"
            type="button"
            @click="clearHiddenFilters"
          >נקה הכל</button>
        </div>
      </div>
      <div
        v-if="panelContextMenu.kind === 'board' || panelContextMenu.kind === 'dashboard'"
        class="panel-context-menu-submenu-wrap"
      >
        <button
          type="button"
          class="panel-context-menu-item panel-context-menu-item-submenu"
          :class="{ 'panel-context-menu-item-active': panelOrderMode !== 'default' }"
          @click.stop="contextMenuOrderOpen = !contextMenuOrderOpen; contextMenuHideOpen = false"
        >
          <span class="panel-context-menu-submenu-label">סדר פאנלים</span>
          <span class="panel-context-menu-submenu-arrow">‹</span>
        </button>
        <div v-if="contextMenuOrderOpen" class="panel-filter-dropdown panel-context-menu-submenu" @click.stop>
          <div class="panel-filter-dropdown-title">סדר פאנלים לפי:</div>
          <label
            v-for="opt in PANEL_ORDER_OPTIONS"
            :key="opt.key"
            class="panel-filter-option"
          >
            <input
              type="radio"
              name="context-panel-order-mode"
              :checked="panelOrderMode === opt.key"
              @change="setPanelOrderMode(opt.key)"
            >
            <span>{{ opt.label }}</span>
          </label>
        </div>
      </div>
      <div
        v-if="panelContextMenu.kind === 'board' || panelContextMenu.kind === 'dashboard'"
        class="panel-context-menu-divider"
      />
      <button
        v-if="isOwner && panelContextMenu.kind === 'panel' && panelContextMenu.panelId"
        type="button"
        class="panel-context-menu-item"
        :disabled="working"
        @click="addDeviceFromContextMenu"
      >
        הוסף מכשיר לפאנל זה
      </button>
      <button
        v-if="panelContextMenu.kind === 'panel' && panelContextMenu.panelId"
        type="button"
        class="panel-context-menu-item"
        :disabled="working || !hasDeviceClipboard"
        @click="requestDevicePaste"
      >
        הדבק מכשיר לפאנל הזה
      </button>
      <button
        v-if="panelContextMenu.kind === 'panel' && panelContextMenu.panelId"
        type="button"
        class="panel-context-menu-item"
        :disabled="working || bulkWorking || !hasMultiDeviceClipboard"
        @click="pasteMultiDeviceClipboard(panelContextMenu.panelId); panelContextMenu.visible = false"
      >
        הדבק {{ hasMultiDeviceClipboard ? multiDeviceClipboard.length : '' }} מכשירים לפאנל הזה
      </button>
      <!-- Share -->
      <button
        v-if="isOwner && panelContextMenu.kind === 'dashboard' && currentDashboard"
        type="button"
        class="panel-context-menu-item"
        :disabled="working"
        @click="openShareDialog('dashboard', currentDashboard.id)"
      >
        שתף לוח בקרה
      </button>
      <button
        v-if="isOwner && panelContextMenu.kind === 'panel' && panelContextMenu.panelId"
        type="button"
        class="panel-context-menu-item"
        :disabled="working"
        @click="openShareDialog('panel', panelContextMenu.panelId)"
      >
        שתף פאנל
      </button>
      <!-- Divider before critical / notifications -->
      <div v-if="panelContextMenu.kind === 'panel' && panelContextMenu.panelId" class="panel-context-menu-divider" />
      <!-- Critical / notifications -->
      <button
        v-if="isOwner && panelContextMenu.kind === 'panel' && panelContextMenu.panelId"
        type="button"
        class="panel-context-menu-item"
        :disabled="working || panelContextMenu.deviceCount === 0"
        @click="toggleCriticalFromContextMenu"
      >
        {{ panelContextMenu.allCritical ? 'הסר קריטי מכל המכשירים' : 'הגדר כל המכשירים כקריטיים' }}
      </button>
      <button
        v-if="panelContextMenu.kind === 'dashboard' || panelContextMenu.kind === 'panel' || panelContextMenu.kind === 'device'"
        type="button"
        class="panel-context-menu-item"
        :disabled="working || panelContextMenu.deviceCount === 0"
        @click="toggleNotificationsFromContextMenu"
      >
        {{ panelContextMenu.notificationsMuted ? 'הפעל התראות' : 'כבה התראות' }}
      </button>
      <div
        v-if="panelClipboard && (panelContextMenu.kind === 'board' || panelContextMenu.kind === 'dashboard')"
        class="panel-context-menu-meta"
      >
        פאנל מועתק: <span class="bidi-text">{{ panelClipboard.panelName }}</span>
      </div>
      <div
        v-if="hasDeviceClipboard && panelContextMenu.kind === 'panel'"
        class="panel-context-menu-meta"
      >
        מכשיר מועתק: <span class="bidi-text">{{ deviceClipboard.deviceName }}</span>
      </div>
      <div
        v-if="hasMultiDeviceClipboard && panelContextMenu.kind === 'panel'"
        class="panel-context-menu-meta"
      >
        {{ multiDeviceClipboard.length }} מכשירים מועתקים
      </div>
    </div>

    <NotificationSnoozeDialog
      :show="Boolean(notificationPromptState)"
      :subject-name="notificationPromptState?.name || ''"
      @close="closeNotificationPrompt"
      @select="confirmNotificationSnooze"
    />

    <AppDialog
      :show="Boolean(dashboardFormState)"
      :title="$t('panel.editDashboard')"
      @close="closeDashboardDialog"
    >
      <form class="space-y-4" @submit.prevent="submitDashboardDialog">
        <div class="space-y-2">
          <label class="block text-sm font-semibold text-dark-text" for="panel-dashboard-name">{{ $t('device.name') }}</label>
          <input
            id="panel-dashboard-name"
            v-model="dashboardFormState.name"
            class="form-input text-right"
            type="text"
            maxlength="255"
            required
          >
        </div>

        <div v-if="actionError" class="rounded-lg border border-red-700 bg-red-900/30 px-3 py-2 text-sm text-red-200">
          {{ actionError }}
        </div>
      </form>

      <template #actions>
        <button class="btn-secondary" :disabled="working" @click="closeDashboardDialog">{{ $t('common.cancel') }}</button>
        <button class="btn-primary" :disabled="working || !dashboardFormState?.name?.trim()" @click="submitDashboardDialog">{{ $t('common.save') }}</button>
      </template>
    </AppDialog>

    <AppDialog
      :show="Boolean(panelFormState)"
      :title="panelFormState?.mode === 'create' ? $t('panel.addPanel') : $t('panel.editPanel')"
      @close="closePanelDialog"
    >
      <form class="space-y-4" @submit.prevent="submitPanelDialog">
        <template v-if="panelFormState?.mode === 'create'">
          <div v-for="(_, idx) in panelFormState.names" :key="idx" class="flex items-center gap-2">
            <input
              v-model="panelFormState.names[idx]"
              class="form-input text-right flex-1"
              type="text"
              maxlength="255"
              :placeholder="$t('device.name')"
              :autofocus="idx === 0"
            >
            <button
              v-if="panelFormState.names.length > 1"
              type="button"
              class="btn-danger px-2 py-1 text-sm"
              :disabled="working"
              @click="removePanelName(idx)"
            >✕</button>
          </div>
          <button
            type="button"
            class="btn-secondary text-sm w-full"
            :disabled="working"
            @click="addPanelName"
          >+ הוסף פאנל</button>
        </template>
        <template v-else>
          <div class="space-y-2">
            <label class="block text-sm font-semibold text-dark-text" for="panel-name-input">{{ $t('device.name') }}</label>
            <input
              id="panel-name-input"
              v-model="panelFormState.name"
              class="form-input text-right"
              type="text"
              maxlength="255"
              required
            >
          </div>
          <div class="space-y-2">
            <label class="block text-sm font-semibold text-dark-text" for="panel-note-input">הערה</label>
            <textarea
              id="panel-note-input"
              v-model="panelFormState.note"
              class="form-input text-right resize-none"
              rows="3"
              maxlength="1000"
              placeholder="הוסף הערה..."
            ></textarea>
          </div>
        </template>

        <div v-if="actionError" class="rounded-lg border border-red-700 bg-red-900/30 px-3 py-2 text-sm text-red-200">
          {{ actionError }}
        </div>
      </form>

      <template #actions>
        <button class="btn-secondary" :disabled="working" @click="closePanelDialog">{{ $t('common.cancel') }}</button>
        <button
          class="btn-primary"
          :disabled="working || (panelFormState?.mode === 'create' ? !panelFormState?.names?.some(n => n?.trim()) : !panelFormState?.name?.trim())"
          @click="submitPanelDialog"
        >{{ $t('common.save') }}</button>
      </template>
    </AppDialog>

    <AppDialog
      :show="Boolean(deviceFormState)"
      :title="deviceFormState?.mode === 'create' ? $t('panel.addDevice') : $t('common.edit')"
      width="min(520px, calc(100vw - 2rem))"
      @close="closeDeviceDialog"
    >
      <form class="space-y-4" @submit.prevent="submitDeviceDialog">
        <template v-if="deviceFormState?.mode === 'create'">
          <div
            v-for="(dev, idx) in deviceFormState.devices"
            :key="idx"
            class="rounded-lg border border-dark-border p-3 space-y-3"
          >
            <div class="flex items-center justify-between">
              <span class="text-sm font-semibold text-dark-text">מכשיר {{ idx + 1 }}</span>
              <div class="flex items-center gap-1">
                <button
                  type="button"
                  class="btn-secondary px-2 py-1 text-xs"
                  :disabled="working"
                  @click="duplicateDevice(idx)"
                >שכפל</button>
                <button
                  v-if="deviceFormState.devices.length > 1"
                  type="button"
                  class="btn-danger px-2 py-1 text-xs"
                  :disabled="working"
                  @click="removeDevice(idx)"
                >הסר</button>
              </div>
            </div>
            <div class="grid gap-3 md:grid-cols-2">
              <div class="space-y-2 md:col-span-2">
                <label class="block text-sm font-semibold text-dark-text">{{ $t('device.name') }}</label>
                <input
                  v-model="dev.name"
                  class="form-input text-right"
                  type="text"
                  maxlength="255"
                >
              </div>
              <div class="space-y-2">
                <label class="block text-sm font-semibold text-dark-text">{{ $t('device.ip') }}</label>
                <input
                  v-model="dev.ip"
                  class="form-input text-left font-mono"
                  type="text"
                  maxlength="64"
                  @input="dev.ip = dev.ip.replace(/[^0-9.:]/g, '')"
                >
              </div>
              <div class="space-y-2">
                <label class="block text-sm font-semibold text-dark-text">{{ $t('device.type') }}</label>
                <select v-model="dev.type" class="form-input text-right">
                  <option v-for="option in deviceTypeOptions" :key="option.value" :value="option.value">
                    {{ $t(`device.types.${option.key}`) }}
                  </option>
                </select>
              </div>
            </div>
            <label class="flex items-center justify-between gap-3 rounded-lg border border-dark-border bg-dark-surface px-3 py-3 text-sm text-dark-text">
              <span>{{ $t('device.critical') }}</span>
              <input v-model="dev.isCritical" class="h-4 w-4" type="checkbox">
            </label>
          </div>
          <button
            type="button"
            class="btn-secondary text-sm w-full"
            :disabled="working"
            @click="addDevice"
          >+ הוסף מכשיר</button>
        </template>
        <template v-else>
          <div class="grid gap-4 md:grid-cols-2">
            <div class="space-y-2 md:col-span-2">
              <label class="block text-sm font-semibold text-dark-text" for="device-name-input">{{ $t('device.name') }}</label>
              <input
                id="device-name-input"
                v-model="deviceFormState.name"
                class="form-input text-right"
                type="text"
                maxlength="255"
                required
              >
            </div>

            <div class="space-y-2">
              <label class="block text-sm font-semibold text-dark-text" for="device-ip-input">{{ $t('device.ip') }}</label>
              <input
                id="device-ip-input"
                v-model="deviceFormState.ip"
                class="form-input text-left font-mono"
                type="text"
                maxlength="2048"
                :placeholder="$t('device.addressHint')"
                required
              >
            </div>

            <div class="space-y-2">
              <label class="block text-sm font-semibold text-dark-text" for="device-type-input">{{ $t('device.type') }}</label>
              <select
                id="device-type-input"
                v-model="deviceFormState.type"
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
          </div>

          <label class="flex items-center justify-between gap-3 rounded-lg border border-dark-border bg-dark-surface px-3 py-3 text-sm text-dark-text">
            <span>{{ $t('device.critical') }}</span>
            <input
              v-model="deviceFormState.isCritical"
              class="h-4 w-4"
              type="checkbox"
            >
          </label>
          <div class="space-y-2">
            <label class="block text-sm font-semibold text-dark-text" for="device-note-input">הערה</label>
            <textarea
              id="device-note-input"
              v-model="deviceFormState.note"
              class="form-input text-right resize-none"
              rows="3"
              maxlength="1000"
              placeholder="הוסף הערה..."
            ></textarea>
          </div>
        </template>

        <div v-if="actionError" class="rounded-lg border border-red-700 bg-red-900/30 px-3 py-2 text-sm text-red-200">
          {{ actionError }}
        </div>
      </form>

      <template #actions>
        <button class="btn-secondary" :disabled="working" @click="closeDeviceDialog">{{ $t('common.cancel') }}</button>
        <button
          class="btn-primary"
          :disabled="working || (deviceFormState?.mode === 'create' ? !deviceFormState?.devices?.some(d => d?.name?.trim() && d?.ip?.trim()) : !deviceFormState?.name?.trim() || !deviceFormState?.ip?.trim())"
          @click="submitDeviceDialog"
        >
          {{ $t('common.save') }}
        </button>
      </template>
    </AppDialog>

    <AppDialog
      :show="Boolean(deleteDialogState)"
      :title="deleteDialogTitle"
      @close="closeDeleteDialog"
    >
      <p class="text-sm leading-6 text-dark-muted">
        {{ $t('common.delete') }} "<span class="bidi-text text-dark-text">{{ deleteDialogState?.name }}</span>"?
      </p>

      <div v-if="actionError" class="mt-4 rounded-lg border border-red-700 bg-red-900/30 px-3 py-2 text-sm text-red-200">
        {{ actionError }}
      </div>

      <template #actions>
        <button class="btn-secondary" :disabled="working" @click="closeDeleteDialog">{{ $t('common.cancel') }}</button>
        <button class="btn-danger" :disabled="working" @click="confirmDeleteDialog">{{ $t('common.delete') }}</button>
      </template>
    </AppDialog>

    <div v-if="pendingPanelReorder" class="reorder-confirm-overlay" @click.self="cancelPanelReorder">
      <div class="reorder-confirm-dialog" dir="rtl" role="dialog" aria-modal="true" aria-labelledby="reorder-dialog-title">
        <h2 id="reorder-dialog-title" class="reorder-confirm-title">אישור שינוי סדר הפאנלים</h2>
        <p class="reorder-confirm-text">
          האם אתה בטוח שברצונך לשנות את סדר הפאנלים ולמקם את
          "<span class="bidi-text">{{ pendingPanelReorder.draggedName }}</span>"
          {{ pendingPanelReorder.insertMode === 'before' ? 'לפני' : 'אחרי' }}
          "<span class="bidi-text">{{ pendingPanelReorder.targetName }}</span>"?
        </p>
        <div class="reorder-confirm-actions">
          <button class="reorder-confirm-btn reorder-confirm-btn-no" :disabled="working" @click="cancelPanelReorder">לא</button>
          <button class="reorder-confirm-btn reorder-confirm-btn-yes" :disabled="working" @click="confirmPanelReorder">כן</button>
        </div>
      </div>
    </div>

    <div v-if="pendingDeviceMove" class="reorder-confirm-overlay" @click.self="cancelDeviceMove">
      <div class="reorder-confirm-dialog" dir="rtl" role="dialog" aria-modal="true" aria-labelledby="device-reorder-dialog-title">
        <h2 id="device-reorder-dialog-title" class="reorder-confirm-title">
          {{ pendingDeviceMove.samePanel ? 'אישור שינוי סדר המכשירים' : 'אישור העברת מכשיר' }}
        </h2>
        <p class="reorder-confirm-text">
          <template v-if="pendingDeviceMove.samePanel && pendingDeviceMove.appendToEnd">
            האם אתה בטוח שברצונך לשנות את סדר המכשירים ולמקם את
            "<span class="bidi-text">{{ pendingDeviceMove.deviceName }}</span>"
            בסוף הרשימה בפאנל "<span class="bidi-text">{{ pendingDeviceMove.sourcePanelName }}</span>"?
          </template>
          <template v-else-if="pendingDeviceMove.samePanel">
            האם אתה בטוח שברצונך לשנות את סדר המכשירים ולמקם את
            "<span class="bidi-text">{{ pendingDeviceMove.deviceName }}</span>"
            {{ pendingDeviceMove.insertMode === 'before' ? 'לפני' : 'אחרי' }}
            "<span class="bidi-text">{{ pendingDeviceMove.targetDeviceName }}</span>"?
          </template>
          <template v-else>
            האם אתה בטוח שברצונך להעביר את המכשיר
            "<span class="bidi-text">{{ pendingDeviceMove.deviceName }}</span>"
            מהפאנל "<span class="bidi-text">{{ pendingDeviceMove.sourcePanelName }}</span>"
            אל הפאנל "<span class="bidi-text">{{ pendingDeviceMove.targetPanelName }}</span>"?
          </template>
        </p>
        <div class="reorder-confirm-actions">
          <button class="reorder-confirm-btn reorder-confirm-btn-no" :disabled="working" @click="cancelDeviceMove">לא</button>
          <button class="reorder-confirm-btn reorder-confirm-btn-yes" :disabled="working" @click="confirmDeviceMove">כן</button>
        </div>
      </div>
    </div>

    <div v-if="pendingPanelCopy" class="reorder-confirm-overlay" @click.self="cancelPanelCopy">
      <div class="reorder-confirm-dialog" dir="rtl" role="dialog" aria-modal="true" aria-labelledby="copy-panel-dialog-title">
        <h2 id="copy-panel-dialog-title" class="reorder-confirm-title">אישור העתקת פאנל</h2>
        <p class="reorder-confirm-text">
          האם אתה בטוח שברצונך להעתיק את הפאנל
          "<span class="bidi-text">{{ pendingPanelCopy.panelName }}</span>"
          מהלוח "<span class="bidi-text">{{ pendingPanelCopy.sourceDashboardName }}</span>"
          אל הלוח "<span class="bidi-text">{{ pendingPanelCopy.targetDashboardName }}</span>"?
        </p>
        <div class="reorder-confirm-actions">
          <button class="reorder-confirm-btn reorder-confirm-btn-no" :disabled="working" @click="cancelPanelCopy">לא</button>
          <button class="reorder-confirm-btn reorder-confirm-btn-yes" :disabled="working" @click="confirmPanelCopy">כן</button>
        </div>
      </div>
    </div>

    <ShareDialog
      :show="Boolean(shareDialogState)"
      :entity-type="shareDialogState?.entityType || 'dashboard'"
      :entity-id="shareDialogState?.entityId || null"
      @close="closeShareDialog"
    />

    <div v-if="pendingDevicePaste" class="reorder-confirm-overlay" @click.self="cancelDevicePaste">
      <div class="reorder-confirm-dialog" dir="rtl" role="dialog" aria-modal="true" aria-labelledby="copy-device-dialog-title">
        <h2 id="copy-device-dialog-title" class="reorder-confirm-title">אישור העתקת מכשיר</h2>
        <p class="reorder-confirm-text">
          האם אתה בטוח שברצונך להעתיק את המכשיר
          "<span class="bidi-text">{{ pendingDevicePaste.sourceDeviceName }}</span>"
          מהפאנל "<span class="bidi-text">{{ pendingDevicePaste.sourcePanelName }}</span>"
          בלוח "<span class="bidi-text">{{ pendingDevicePaste.sourceDashboardName }}</span>"
          אל הפאנל "<span class="bidi-text">{{ pendingDevicePaste.targetPanelName }}</span>"
          בלוח "<span class="bidi-text">{{ pendingDevicePaste.targetDashboardName }}</span>"?
        </p>
        <div class="reorder-confirm-actions">
          <button class="reorder-confirm-btn reorder-confirm-btn-no" :disabled="working" @click="cancelDevicePaste">לא</button>
          <button class="reorder-confirm-btn reorder-confirm-btn-yes" :disabled="working" @click="confirmDevicePaste">כן</button>
        </div>
      </div>
    </div>
  </div>
</template>

<script setup>
import { ref, computed, reactive, onMounted, onUnmounted, nextTick, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { useDashboardStore } from '../store/dashboard'
import { useAuthStore } from '../store/auth'
import { storeToRefs } from 'pinia'
import websocketService from '../services/websocket'
import apiService from '../services/api'
import { formatDateTime24, formatTime24 } from '../utils/dateTime'
import { createRequestAbortManager, isAbortError } from '../utils/requestAbort'
import AppDialog from '../components/AppDialog.vue'
import ShareDialog from '../components/ShareDialog.vue'
import NotificationSnoozeDialog from '../components/NotificationSnoozeDialog.vue'
import { buildNotificationMutePayload } from '../utils/notificationMute'
import MutedIcon from '../components/MutedIcon.vue'
import { DEVICE_TYPE_OPTIONS } from '../constants/deviceTypes'

const { t } = useI18n()
const route = useRoute()
const router = useRouter()
const dashboardStore = useDashboardStore()
const authStore = useAuthStore()
const { currentDashboard, loading, error } = storeToRefs(dashboardStore)


const TIMELINE_RANGE_MS = 24 * 60 * 60 * 1000
const TIMELINE_STEP_MS = 60 * 1000
const TIMELINE_DEBOUNCE_MS = 250

function floorToMinuteMs(value = Date.now()) {
  return Math.floor(value / TIMELINE_STEP_MS) * TIMELINE_STEP_MS
}

const timelineEndMs = ref(floorToMinuteMs())
const timelineStartMs = ref(timelineEndMs.value - TIMELINE_RANGE_MS)
const timelineSelectedMs = ref(timelineEndMs.value)
const timelineLive = ref(true)
const timelineLoading = ref(false)
let timelineDebounceTimer = null

const isHistoricalMode = computed(() => !timelineLive.value)
const timelineStartLabel = computed(() => formatDateTime24(new Date(timelineStartMs.value)))
const timelineEndLabel = computed(() => formatDateTime24(new Date(timelineEndMs.value)))
const timelineSelectedLabel = computed(() =>
  timelineLive.value ? 'זמן אמת' : formatDateTime24(new Date(Number(timelineSelectedMs.value)))
)

const isOwner = computed(() =>
  !isHistoricalMode.value &&
  currentDashboard.value != null &&
  currentDashboard.value.user_id === authStore.user?.id
)

const lastUpdated = ref(formatTime24(new Date()))
const reconcileInterval = ref(null)
const actionError = ref(null)
const working = ref(false)
const requests = createRequestAbortManager()
const expandedDevice = ref(null)
const searchQuery = ref('')
const boardRef = ref(null)
const gridRef = ref(null)
const zoomLevel = ref(1)
const isBoardDragging = ref(false)
const dragState = ref({
  startX: 0,
  startY: 0,
  startScrollLeft: 0,
  startScrollTop: 0
})
const PANEL_CLIPBOARD_STORAGE_KEY = 'dashboard-panel-copy-clipboard'
const DEVICE_CLIPBOARD_STORAGE_KEY = 'dashboard-device-copy-clipboard'
const MULTI_DEVICE_CLIPBOARD_STORAGE_KEY = 'dashboard-multi-device-clipboard'
const PANEL_SORT_STORAGE_KEY_PREFIX = 'pingo:v2:panel-sort:'
const multiRowPanels = ref(new Set())
const minimizedPanels = ref(new Set())
const expandedAllPanels = ref(new Set())
const panelSortModes = ref(new Map())
const HIDE_FILTER_OPTIONS = [
  { key: 'DOWN',         label: 'מכשירים מנותקים' },
  { key: 'FLICKERING',   label: 'מכשירים לא יציבים' },
  { key: 'UP',           label: 'מכשירים פעילים' },
  { key: 'critical',     label: 'מכשירים קריטיים' },
  { key: 'non-critical', label: 'מכשירים לא קריטיים' },
  { key: 'muted',        label: 'מכשירים מושתקים' },
  { key: 'non-muted',    label: 'מכשירים לא מושתקים' },
]
const VALID_HIDE_FILTER_KEYS = new Set(HIDE_FILTER_OPTIONS.map(o => o.key))
const HIDE_FILTERS_STORAGE_KEY_PREFIX = 'pingo:v2:hide-filters:'
const hideFilterDropdownOpen = ref(false)
const hiddenFilters = ref(new Set())
const PANEL_ORDER_OPTIONS = [
  { key: 'default',        label: 'ברירת מחדל' },
  { key: 'name',           label: 'לפי שם' },
  { key: 'deviceCount',    label: 'לפי מספר מכשירים' },
  { key: 'activeDevices',  label: 'לפי מספר מכשירים פעילים' },
  { key: 'dateAdded',      label: 'לפי זמן הוספה' },
]
const VALID_PANEL_ORDER_MODES = new Set(PANEL_ORDER_OPTIONS.map(o => o.key))
const PANEL_ORDER_STORAGE_KEY_PREFIX = 'pingo:v2:panel-order-mode:'
const panelOrderDropdownOpen = ref(false)
const panelOrderMode = ref('default')
const undoStack = ref([])

function pushUndo(label, undoFn) {
  undoStack.value = [...undoStack.value.slice(-19), { label, undo: undoFn }]
}

async function performUndo() {
  if (!undoStack.value.length || working.value) return
  const entry = undoStack.value[undoStack.value.length - 1]
  undoStack.value = undoStack.value.slice(0, -1)
  working.value = true
  actionError.value = null
  try {
    await entry.undo()
    await refreshDashboard()
  } catch {
    actionError.value = `שגיאה בביטול: ${entry.label}`
  } finally {
    working.value = false
  }
}

const panelSelectionMode = ref(false)
const selectedPanelIds = ref(new Set())
const panelBulkWorking = ref(false)
const panelBulkDashboards = ref([])
const panelBulkTargetDashboardId = ref('')

const editingPanelId = ref(null)
const selectedDeviceIds = ref(new Set())
const bulkMoveDashboardId = ref('')
const bulkMoveTargetPanelId = ref('')
const bulkTypeValue = ref('')
const bulkWorking = ref(false)
const allPanels = ref([])

const panelContextMenu = reactive({
  visible: false,
  kind: 'board',
  panelId: null,
  panelName: '',
  deviceId: null,
  deviceName: '',
  entityId: null,
  notificationsMuted: false,
  allCritical: false,
  deviceCount: 0,
  x: 0,
  y: 0,
})
const contextMenuHideOpen = ref(false)
const contextMenuOrderOpen = ref(false)
const panelClipboard = ref(loadPanelClipboard())
const deviceClipboard = ref(loadDeviceClipboard())
const multiDeviceClipboard = ref(loadMultiDeviceClipboard())
const boardViewportHeight = ref(720)
const panelDragState = reactive({
  draggedPanelId: null,
  overPanelId: null,
  insertMode: 'before',
})
const pendingPanelReorder = ref(null)
const deviceDragState = reactive({
  draggedDeviceId: null,
  sourcePanelId: null,
  overDeviceId: null,
  overPanelId: null,
  insertMode: 'after',
})
const pendingDeviceMove = ref(null)
const pendingPanelCopy = ref(null)
const pendingDevicePaste = ref(null)
const dashboardFormState = ref(null)
const panelFormState = ref(null)
const deviceFormState = ref(null)
const deleteDialogState = ref(null)
const notificationPromptState = ref(null)
const shareDialogState = ref(null) // { entityType, entityId }
const justDroppedPanelId = ref(null)
const justDroppedDeviceId = ref(null)
let panelDragGhost = null
let deviceDragGhost = null
let isViewActive = true

// Fixed layout constants (px) — must match CSS values.
// All elements use box-sizing: border-box, so min-height includes borders.
const PANEL_HEADER_H = 30   // header min-height 30px (border-box, includes 1px border)
const DEVICE_CARD_H  = 30   // card min-height 30px (border-box, includes 1px border)
const EXPANDED_ALL_CARD_EXTRA_H = 16 // extra px per card when expand-all is active (second IP/note row)
const PANEL_COLUMN_W = 200
const PANEL_COLUMN_GAP = 4
const BOARD_VERTICAL_PADDING = 16
const PANEL_MINIMIZED_HEADER_H = 48
const PANEL_MINIMIZED_HEADER_H_WRAPPED = 66
const MULTIROW_PANEL_COLUMNS = 2
const MULTIROW_PANEL_VISIBLE_ROWS = 17
const MULTIROW_PANEL_MIN_TALL_DEVICES = 27
const PANEL_NAME_MAX_FONT_PX = 18
const PANEL_NAME_MIN_FONT_PX = 5
const PANEL_NAME_HEADER_PADDING_PX = 12
const PANEL_NAME_COUNT_GAP_PX = 8
const PANEL_NAME_WIDTH_SAFETY_PX = 8
const PANEL_COUNT_FONT_PX = 15
const DEVICE_NAME_MAX_FONT_PX = 15
const DEVICE_NAME_MIN_FONT_PX = 9
const DEVICE_NAME_CARD_HORIZONTAL_PADDING_PX = 14
const DEVICE_NAME_SUMMARY_GAP_PX = 4
const DEVICE_QUALITY_BADGE_WIDTH_PX = 46
const DEVICE_QUALITY_BADGE_FONT_PX = 10
const DEVICE_QUALITY_BADGE_CHROME_PX = 10 // horizontal padding (8px) + border (2px)
const DEVICE_NAME_WIDTH_SAFETY_PX = 10
const DEVICE_LATENCY_DOWN_FONT_PX = 11
const DEVICE_NAME_FONT_FAMILY = '"Segoe UI", Arial, sans-serif'
const PANEL_CONTEXT_MENU_WIDTH = 228
const PANEL_CONTEXT_MENU_MARGIN = 8
const PANEL_CONTEXT_MENU_BASE_HEIGHT = 16
const PANEL_CONTEXT_MENU_ITEM_HEIGHT = 42
const PANEL_CONTEXT_MENU_META_HEIGHT = 24
const TEXT_MEASURE_CACHE_LIMIT = 2500
const FITTED_TEXT_STYLE_CACHE_LIMIT = 1000
const DASHBOARD_REFRESH_INTERVAL_MS = 30000
const textMeasureCanvas = document.createElement('canvas')
const textMeasureContext = textMeasureCanvas.getContext('2d')
const textWidthCache = new Map()
const fittedTextFontCache = new Map()
const fittedTextStyleCache = new Map()
const deviceTypeOptions = DEVICE_TYPE_OPTIONS

if (document.fonts?.ready) {
  document.fonts.ready.then(clearTextMeasurementCaches).catch(() => {})
}

const MIN_EXPANDED_EXTRA_H = 110 // fallback extra px when a device card is open
const EXPANDED_CARD_SAFETY_PX = 2
const expandedExtraHeight = ref(MIN_EXPANDED_EXTRA_H)

function syncBoardViewportHeight() {
  boardViewportHeight.value = boardRef.value?.clientHeight || boardViewportHeight.value || 720
}

// The board's height changes when the chrome spacer pushes it down/up without any
// window resize firing, so observe the board box directly and re-fit the panels to
// the new height — keeps it fit-to-viewport instead of flashing a scrollbar. No
// feedback loop: the board is overflow:auto, so panel/grid size never feeds back
// into its own box height.
let boardResizeObserver = null
watch(boardRef, el => {
  boardResizeObserver?.disconnect()
  boardResizeObserver = null
  if (el && typeof ResizeObserver !== 'undefined') {
    boardResizeObserver = new ResizeObserver(() => syncBoardViewportHeight())
    boardResizeObserver.observe(el)
  }
}, { flush: 'post' })

// ── Panel-level virtualization ───────────────────────────────────────────────
// A dashboard can have dozens of panels (one seeded dev dashboard has 28
// panels / ~950 devices) — every panel's device grid, with its drag/hover
// listeners, was mounted unconditionally even when scrolled far off-screen.
// The panel wrapper's height/width (panelStyle) are already explicit and
// content-independent, so hiding a panel's device grid never affects the
// board's scroll geometry or any other panel's absolute position.
//
// The observed element is each panel's outer <section> (panel-column), not
// the inner .panel-devices div — .panel-devices has no explicit height for
// single-row panels, so it collapses to ~0px once its device cards are
// hidden, which would make IntersectionObserver measure the wrong box. The
// <section>'s height/width come from panelStyle() and are set independent of
// whether its content is rendered, so its bounding box stays stable either way.
//
// visiblePanelDeviceGridIds starts empty and registerPanelEl eagerly adds a
// panel's id the moment its <section> mounts, so nothing is ever hidden on
// first paint (or when a panel is newly created) — the IntersectionObserver
// below only *removes* ids once it confirms a panel is well outside a
// generous margin, and re-adds them if scrolled back into range. If
// IntersectionObserver isn't available, ids just accumulate and nothing is
// ever virtualized — a safe no-op fallback to today's behavior.
const visiblePanelDeviceGridIds = ref(new Set())
const panelDeviceGridEls = new Map()
let panelVisibilityObserver = null

function isPanelDeviceGridVisible(panelId) {
  return visiblePanelDeviceGridIds.value.has(panelId)
}

function registerPanelEl(el, panelId) {
  if (!el) {
    const prevEl = panelDeviceGridEls.get(panelId)
    if (prevEl) panelVisibilityObserver?.unobserve(prevEl)
    panelDeviceGridEls.delete(panelId)
    return
  }
  // Guards against redundant work if this ever fires again for an element
  // it's already tracking (see panelRefFor below for why it normally won't).
  if (panelDeviceGridEls.get(panelId) === el) return
  panelDeviceGridEls.set(panelId, el)
  if (!visiblePanelDeviceGridIds.value.has(panelId)) {
    const next = new Set(visiblePanelDeviceGridIds.value)
    next.add(panelId)
    visiblePanelDeviceGridIds.value = next
  }
  panelVisibilityObserver?.observe(el)
}

// Vue calls a `:ref` binding on every re-render (not just mount/unmount) when
// it's bound to a function, because it compares ref identity — an inline
// arrow function (`:ref="el => registerPanelEl(el, id)"`) gets a new identity
// on every single render, so Vue would call it with `null` then the element
// again on every re-render, not just true mount/unmount. Since registerPanelEl
// mutates a reactive ref (visiblePanelDeviceGridIds) as a side effect, that
// churn was firing on every render of the whole component (any reactive
// change anywhere, not just scroll/visibility), for every panel — a real bug,
// not just wasted work. Memoizing one stable callback per panel id keeps the
// same function identity across re-renders, so Vue only invokes it on actual
// mount/unmount.
const panelRefCallbacks = new Map()
function panelRefFor(panelId) {
  let cb = panelRefCallbacks.get(panelId)
  if (!cb) {
    cb = (el) => registerPanelEl(el, panelId)
    panelRefCallbacks.set(panelId, cb)
  }
  return cb
}

watch(boardRef, el => {
  panelVisibilityObserver?.disconnect()
  panelVisibilityObserver = null
  if (!el || typeof IntersectionObserver === 'undefined') return

  panelVisibilityObserver = new IntersectionObserver((entries) => {
    let next = null
    for (const entry of entries) {
      const panelId = Number(entry.target?.dataset?.panelId)
      if (Number.isNaN(panelId)) continue
      const isVisible = visiblePanelDeviceGridIds.value.has(panelId)
      if (entry.isIntersecting === isVisible) continue
      if (!next) next = new Set(visiblePanelDeviceGridIds.value)
      if (entry.isIntersecting) next.add(panelId)
      else next.delete(panelId)
    }
    if (next) visiblePanelDeviceGridIds.value = next
  }, { root: el, rootMargin: '75% 0px', threshold: 0 })

  for (const panelEl of panelDeviceGridEls.values()) {
    panelVisibilityObserver.observe(panelEl)
  }
}, { flush: 'post' })

onUnmounted(() => {
  panelVisibilityObserver?.disconnect()
  panelVisibilityObserver = null
})

function panelStackMaxHeightPx() {
  const zoom = Math.max(zoomLevel.value || 1, 0.2)
  return Math.max(PANEL_HEADER_H + DEVICE_CARD_H, Math.floor(panelBaseViewportHeightPx() / zoom))
}

function panelBaseViewportHeightPx() {
  return Math.max(
    PANEL_HEADER_H + DEVICE_CARD_H,
    Math.floor(boardViewportHeight.value - BOARD_VERTICAL_PADDING)
  )
}

function useTallMultiRowPanel(panel) {
  return multiRowPanels.value.has(panel.id) &&
    filteredDevicesForPanel(panel).length >= MULTIROW_PANEL_MIN_TALL_DEVICES
}

function panelColumnCount(panel) {
  if (!multiRowPanels.value.has(panel.id)) return 1
  return MULTIROW_PANEL_COLUMNS
}

function multiRowPanelRowHeightPx() {
  return Math.max(
    DEVICE_CARD_H,
    Math.floor((panelBaseViewportHeightPx() - PANEL_HEADER_H) / MULTIROW_PANEL_VISIBLE_ROWS)
  )
}

function multiRowPanelVisibleRowsAtCurrentZoom() {
  return Math.max(
    MULTIROW_PANEL_VISIBLE_ROWS,
    Math.floor((panelStackMaxHeightPx() - PANEL_HEADER_H) / multiRowPanelRowHeightPx())
  )
}

function multiRowPanelContentRows(panel) {
  return Math.max(1, Math.ceil(filteredDevicesForPanel(panel).length / MULTIROW_PANEL_COLUMNS))
}

function panelHasExpandedDevice(panel) {
  return filteredDevicesForPanel(panel).some(d => d.id === expandedDevice.value)
}

function panelExpandedExtraPx(panel) {
  return panelHasExpandedDevice(panel) ? expandedExtraHeight.value : 0
}

function panelNeedsInternalScroll(panel) {
  if (!useTallMultiRowPanel(panel)) return false

  const contentHeight = PANEL_HEADER_H +
    multiRowPanelContentRows(panel) * multiRowPanelRowHeightPx() +
    panelExpandedExtraPx(panel)

  return contentHeight > panelStackMaxHeightPx()
}

function multiRowPanelHeightPx(panel) {
  const contentHeight = PANEL_HEADER_H +
    multiRowPanelContentRows(panel) * multiRowPanelRowHeightPx() +
    panelExpandedExtraPx(panel)
  return Math.min(contentHeight, panelStackMaxHeightPx())
}

function panelHeightPx(panel) {
  if (minimizedPanels.value.has(panel.id)) {
    return minimizedPanelHeaderHeightPx(panel)
  }

  if (useTallMultiRowPanel(panel)) {
    return multiRowPanelHeightPx(panel)
  }

  const deviceCount = filteredDevicesForPanel(panel).length
  const isMultiRow = multiRowPanels.value.has(panel.id)
  const rowCount = isMultiRow
    ? Math.max(1, Math.ceil(deviceCount / MULTIROW_PANEL_COLUMNS))
    : deviceCount
  const base = PANEL_HEADER_H + rowCount * DEVICE_CARD_H
  const expandAllExtra = (!isMultiRow && expandedAllPanels.value.has(panel.id))
    ? deviceCount * EXPANDED_ALL_CARD_EXTRA_H
    : 0
  return base + panelExpandedExtraPx(panel) + expandAllExtra
}

function panelWidthPx(panel) {
  const columnCount = panelColumnCount(panel)
  return (columnCount * PANEL_COLUMN_W) + ((columnCount - 1) * PANEL_COLUMN_GAP)
}

function panelStyle(panel) {
  const columnCount = panelColumnCount(panel)
  return {
    height: `${panelHeightPx(panel)}px`,
    width: `${panelWidthPx(panel)}px`,
    '--panel-column-count': columnCount,
    '--panel-minimized-header-height': `${minimizedPanelHeaderHeightPx(panel)}px`,
    '--panel-device-row-height': `${useTallMultiRowPanel(panel) ? multiRowPanelRowHeightPx() : DEVICE_CARD_H}px`
  }
}

function panelPlacementStyle(placement) {
  return {
    ...panelStyle(placement.panel),
    top: `${placement.top}px`,
    right: `${placement.right}px`,
  }
}

function multiRowDeviceRowHeightPx(panel) {
  return useTallMultiRowPanel(panel)
    ? multiRowPanelRowHeightPx()
    : DEVICE_CARD_H
}

function expandedDeviceGridSpanPx() {
  return Math.max(DEVICE_CARD_H, Math.ceil(DEVICE_CARD_H + expandedExtraHeight.value))
}

function deviceCardStyle(panel, device, deviceIndex) {
  if (!multiRowPanels.value.has(panel.id)) {
    return {}
  }

  const rowHeight = multiRowDeviceRowHeightPx(panel)
  const column = (deviceIndex % MULTIROW_PANEL_COLUMNS) + 1
  const baseRowIndex = Math.floor(deviceIndex / MULTIROW_PANEL_COLUMNS)
  const panelDevices = panel.devices || []
  const expandedIndex = panelDevices.findIndex(item => item.id === expandedDevice.value)
  const expandedColumn = expandedIndex >= 0
    ? (expandedIndex % MULTIROW_PANEL_COLUMNS) + 1
    : null
  const expandedBaseRowIndex = expandedIndex >= 0
    ? Math.floor(expandedIndex / MULTIROW_PANEL_COLUMNS)
    : null
  const rowOffset = expandedIndex >= 0 &&
    expandedDevice.value !== device.id &&
    column === expandedColumn &&
    baseRowIndex > expandedBaseRowIndex
    ? expandedDeviceGridSpanPx() - rowHeight
    : 0
  const gridRowStart = 1 + (baseRowIndex * rowHeight) + rowOffset
  const gridRowSpan = expandedDevice.value === device.id
    ? expandedDeviceGridSpanPx()
    : rowHeight

  return {
    gridColumn: `${column}`,
    gridRow: `${gridRowStart} / span ${gridRowSpan}`,
  }
}

function qualityBadgeWidthPx(device) {
  const textWidth = measureTextWidth(qualityBadgeText(device), DEVICE_QUALITY_BADGE_FONT_PX, 700)
  return Math.max(DEVICE_QUALITY_BADGE_WIDTH_PX, textWidth + DEVICE_QUALITY_BADGE_CHROME_PX)
}

function deviceNameStyle(device) {
  const deviceName = String(device?.name || '').trim()
  if (!deviceName || !textMeasureContext) {
    return { fontSize: `${DEVICE_NAME_MAX_FONT_PX}px` }
  }

  const isDown = device?.status === 'DOWN'
  const latencyText = isDown ? deviceDownDurationText(device) : device?.latency_ms > 0 ? `${device.latency_ms}ms` : ''
  const latencyFontPx = isDown ? DEVICE_LATENCY_DOWN_FONT_PX : DEVICE_NAME_MAX_FONT_PX
  const latencyWidth = latencyText
    ? measureTextWidth(latencyText, latencyFontPx) + DEVICE_NAME_SUMMARY_GAP_PX
    : 0
  const qualityWidth = showQualityBadge(device)
    ? qualityBadgeWidthPx(device) + DEVICE_NAME_SUMMARY_GAP_PX
    : 0
  const muteIconWidth = device.notifications_muted
    ? 11 + DEVICE_NAME_SUMMARY_GAP_PX
    : 0
  const availableWidth = PANEL_COLUMN_W -
    DEVICE_NAME_CARD_HORIZONTAL_PADDING_PX -
    latencyWidth -
    qualityWidth -
    muteIconWidth -
    DEVICE_NAME_WIDTH_SAFETY_PX

  return fittedTextStyle(
    'device',
    deviceName,
    availableWidth,
    DEVICE_NAME_MIN_FONT_PX,
    DEVICE_NAME_MAX_FONT_PX,
    500
  )
}

function ipTextStyle(device) {
  const ipText = String(device?.ip || device?.name || '').trim()
  if (!ipText || !textMeasureContext) {
    return { fontSize: `${DEVICE_NAME_MAX_FONT_PX}px` }
  }

  // Latency is hidden on hover so we don't subtract it here.
  const qualityWidth = showQualityBadge(device)
    ? qualityBadgeWidthPx(device) + DEVICE_NAME_SUMMARY_GAP_PX
    : 0
  const muteIconWidth = device.notifications_muted
    ? 11 + DEVICE_NAME_SUMMARY_GAP_PX
    : 0
  const availableWidth = PANEL_COLUMN_W -
    DEVICE_NAME_CARD_HORIZONTAL_PADDING_PX -
    qualityWidth -
    muteIconWidth -
    DEVICE_NAME_WIDTH_SAFETY_PX

  return fittedTextStyle(
    'ip',
    ipText,
    availableWidth,
    DEVICE_NAME_MIN_FONT_PX,
    DEVICE_NAME_MAX_FONT_PX,
    500
  )
}

function panelNameStyle(panel) {
  const panelName = String(panel?.name || '').trim()
  if (!panelName || !textMeasureContext) {
    return { fontSize: `${PANEL_NAME_MAX_FONT_PX}px` }
  }

  const deviceCountText = String((panel?.devices || []).length)
  const panelCountWidth = measureTextWidth(deviceCountText, PANEL_COUNT_FONT_PX, 700)
  const availableWidth = Math.max(
    24,
    panelWidthPx(panel) -
      PANEL_NAME_HEADER_PADDING_PX -
      PANEL_NAME_COUNT_GAP_PX -
      PANEL_NAME_WIDTH_SAFETY_PX -
      panelCountWidth
  )

  return fittedTextStyle(
    'panel',
    panelName,
    availableWidth,
    PANEL_NAME_MIN_FONT_PX,
    PANEL_NAME_MAX_FONT_PX,
    700
  )
}

function measureTextWidth(text, fontSizePx, fontWeight = 500) {
  if (!textMeasureContext) return 0
  const cacheKey = `${fontWeight}|${fontSizePx}|${text}`
  const cached = textWidthCache.get(cacheKey)
  if (cached != null) {
    return cached
  }

  textMeasureContext.font = `${fontWeight} ${fontSizePx}px ${DEVICE_NAME_FONT_FAMILY}`
  const width = Math.ceil(textMeasureContext.measureText(text).width)
  setLimitedCacheValue(textWidthCache, cacheKey, width, TEXT_MEASURE_CACHE_LIMIT)
  return width
}

function fittedTextStyle(scope, text, availableWidth, minFontPx, maxFontPx, fontWeight = 500) {
  const fontSize = fittedTextFontSize(scope, text, availableWidth, minFontPx, maxFontPx, fontWeight)
  const styleKey = `${scope}|${fontSize}`
  let style = fittedTextStyleCache.get(styleKey)
  if (!style) {
    style = { fontSize: `${fontSize}px` }
    setLimitedCacheValue(fittedTextStyleCache, styleKey, style, FITTED_TEXT_STYLE_CACHE_LIMIT)
  }
  return style
}

function fittedTextFontSize(scope, text, availableWidth, minFontPx, maxFontPx, fontWeight = 500) {
  if (!textMeasureContext) return maxFontPx

  const normalizedWidth = Math.max(0, Math.floor(availableWidth))
  const cacheKey = `${scope}|${fontWeight}|${minFontPx}|${maxFontPx}|${normalizedWidth}|${text}`
  const cached = fittedTextFontCache.get(cacheKey)
  if (cached != null) {
    return cached
  }

  let fontSize = maxFontPx
  while (fontSize > minFontPx) {
    if (measureTextWidth(text, fontSize, fontWeight) <= normalizedWidth) {
      break
    }
    fontSize -= 1
  }

  setLimitedCacheValue(fittedTextFontCache, cacheKey, fontSize, FITTED_TEXT_STYLE_CACHE_LIMIT)
  return fontSize
}

function setLimitedCacheValue(cache, key, value, limit) {
  if (cache.size >= limit) {
    const oldestKey = cache.keys().next().value
    if (oldestKey !== undefined) {
      cache.delete(oldestKey)
    }
  }
  cache.set(key, value)
}

function clearTextMeasurementCaches() {
  textWidthCache.clear()
  fittedTextFontCache.clear()
  fittedTextStyleCache.clear()
}

function panelOverlapsLaneInterval(top, panelHeight, interval) {
  const panelBottom = top + panelHeight
  return top < interval.bottom + PANEL_COLUMN_GAP &&
    panelBottom > interval.top - PANEL_COLUMN_GAP
}

function findPanelTopForLane(laneOccupancies, lane, panelSpan, panelHeight, maxStackHeight) {
  let candidateTop = 0

  while (candidateTop + panelHeight <= maxStackHeight) {
    let shiftedTop = candidateTop

    for (let offset = 0; offset < panelSpan; offset += 1) {
      const intervals = laneOccupancies[lane + offset] || []
      const overlappingInterval = intervals.find(interval =>
        panelOverlapsLaneInterval(candidateTop, panelHeight, interval)
      )

      if (overlappingInterval) {
        shiftedTop = Math.max(shiftedTop, overlappingInterval.bottom + PANEL_COLUMN_GAP)
      }
    }

    if (shiftedTop === candidateTop) {
      return candidateTop
    }

    candidateTop = shiftedTop
  }

  return null
}

function normalizeDashboardIdParam(idParam) {
  const rawId = Array.isArray(idParam) ? idParam[0] : idParam
  const parsedId = Number(rawId)
  return Number.isFinite(parsedId) ? parsedId : NaN
}

const dashboardId = computed(() => normalizeDashboardIdParam(route.params.id))
const panels = computed(() => currentDashboard.value?.panels || [])
const filteredPanels = computed(() => {
  const q = searchQuery.value.trim().toLowerCase()
  if (!q) return panels.value
  return panels.value
    .map(panel => {
      if (panel.name?.toLowerCase().includes(q)) return panel
      const matchingDevices = (panel.devices || []).filter(d =>
        d.name?.toLowerCase().includes(q) || d.ip?.toLowerCase().includes(q)
      )
      if (matchingDevices.length > 0) return { ...panel, devices: matchingDevices }
      return null
    })
    .filter(Boolean)
})
// Optional board-wide panel ordering (separate from panelSortModes, which
// only sorts devices *within* a panel). 'default' keeps the dashboard's own
// panel order (sort_order/id, same as the live view); the other modes
// re-sort the whole panel list by name or device count. Applied before
// boardLayout's masonry packing, so it changes each panel's lane/position,
// not just a cosmetic label.
const orderedPanels = computed(() => {
  const mode = panelOrderMode.value
  if (mode === 'default') return filteredPanels.value
  const list = [...filteredPanels.value]
  if (mode === 'name') {
    list.sort((a, b) => (a.name || '').localeCompare(b.name || '', 'he', { sensitivity: 'base' }))
  } else if (mode === 'activeDevices') {
    list.sort((a, b) => activeDeviceCountForPanel(b) - activeDeviceCountForPanel(a))
  } else if (mode === 'deviceCount') {
    list.sort((a, b) => (b.devices?.length || 0) - (a.devices?.length || 0))
  } else if (mode === 'dateAdded') {
    // No panel creation timestamp is exposed by the API, but panel ids are
    // assigned sequentially at creation (Postgres BIGSERIAL), so ascending id
    // order is equivalent to oldest-added-first — same approach used for the
    // per-panel "sort devices by time added" mode.
    list.sort((a, b) => (a.id ?? 0) - (b.id ?? 0))
  }
  return list
})
const boardLayout = computed(() => {
  const maxStackHeight = panelStackMaxHeightPx()
  const laneOccupancies = []
  const placements = []
  let firstAllowedLane = 0

  for (const panel of orderedPanels.value) {
    const panelSpan = panelColumnCount(panel)
    const panelHeight = panelHeightPx(panel)
    let chosenLane = laneOccupancies.length
    let chosenTop = 0

    for (let lane = firstAllowedLane; lane <= laneOccupancies.length; lane += 1) {
      const candidateTop = findPanelTopForLane(
        laneOccupancies,
        lane,
        panelSpan,
        panelHeight,
        maxStackHeight
      )

      if (candidateTop != null) {
        chosenLane = lane
        chosenTop = candidateTop
        break
      }
    }

    while (laneOccupancies.length < chosenLane + panelSpan) {
      laneOccupancies.push([])
    }

    const panelBottom = chosenTop + panelHeight
    for (let offset = 0; offset < panelSpan; offset += 1) {
      laneOccupancies[chosenLane + offset].push({
        top: chosenTop,
        bottom: panelBottom,
      })
      laneOccupancies[chosenLane + offset].sort((a, b) => a.top - b.top)
    }

    placements.push({
      panel,
      top: chosenTop,
      right: chosenLane * (PANEL_COLUMN_W + PANEL_COLUMN_GAP),
    })

    firstAllowedLane = chosenLane
  }

  const totalLanes = Math.max(1, laneOccupancies.length)
  const width = (totalLanes * PANEL_COLUMN_W) + ((totalLanes - 1) * PANEL_COLUMN_GAP)
  const occupiedBottoms = laneOccupancies.flatMap(intervals => intervals.map(interval => interval.bottom))
  const height = Math.max(maxStackHeight, ...occupiedBottoms, PANEL_HEADER_H + DEVICE_CARD_H)

  return { placements, width, height }
})
const panelPlacements = computed(() => boardLayout.value.placements)
const gridStyle = computed(() => ({
  width: `${boardLayout.value.width}px`,
  height: `${boardLayout.value.height}px`,
  transform: `scale(${zoomLevel.value})`,
  transformOrigin: 'top right',
}))
const panelContextMenuStyle = computed(() => ({
  left: `${panelContextMenu.x}px`,
  top: `${panelContextMenu.y}px`,
}))
const devices = computed(() => panels.value.flatMap(p => p.devices || []))
// Respects the "הסתר מכשירים לפי" filter, unlike `devices` above — used only
// for the header stat counts, which should reflect what's actually visible.
// `devices` itself stays unfiltered since it also backs the dashboard mute
// icon and bulk context-menu actions, which must apply to every device
// regardless of the current display filter.
const visibleDevices = computed(() => devices.value.filter(deviceIsVisible))
const hasDeviceClipboard = computed(() => Boolean(deviceClipboard.value?.ip))
const hasMultiDeviceClipboard = computed(() => (multiDeviceClipboard.value?.length ?? 0) > 0)
const isDashboardMuted = computed(() => areNotificationsMuted(devices.value))
const upDevices = computed(() => visibleDevices.value.filter(d => d.status === 'UP'))
const flickeringDevices = computed(() => visibleDevices.value.filter(d => d.status === 'FLICKERING'))
const downDevices = computed(() => visibleDevices.value.filter(d => d.status === 'DOWN'))
const unknownDevices = computed(() => visibleDevices.value.filter(d => normalizeStatus(d) === 'UNKNOWN'))

function uniqueIpCount(deviceList) {
  return new Set((deviceList || []).map(d => d.ip).filter(Boolean)).size
}

function areNotificationsMuted(deviceList) {
  return Array.isArray(deviceList) && deviceList.length > 0 && deviceList.every(device => device.notifications_muted === true)
}

const preferenceScope = computed(
  () => `${authStore.user?.id ?? 'anonymous'}:${dashboardId.value}`
)
const minimizedPanelsStorageKey = computed(
  () => `pingo:v2:minimized-panels:${preferenceScope.value}`
)
const multiRowPanelsStorageKey = computed(
  () => `pingo:v2:wide-panels:${preferenceScope.value}`
)
const expandedAllPanelsStorageKey = computed(
  () => `pingo:v2:expanded-all-panels:${preferenceScope.value}`
)
const panelSortStorageKey = computed(
  () => `${PANEL_SORT_STORAGE_KEY_PREFIX}${preferenceScope.value}`
)
const hideFiltersStorageKey = computed(
  () => `${HIDE_FILTERS_STORAGE_KEY_PREFIX}${preferenceScope.value}`
)
const panelOrderStorageKey = computed(
  () => `${PANEL_ORDER_STORAGE_KEY_PREFIX}${preferenceScope.value}`
)
const deleteDialogTitle = computed(() => {
  switch (deleteDialogState.value?.kind) {
    case 'dashboard':
      return t('panel.deleteDashboard')
    case 'panel':
      return t('panel.deletePanel')
    case 'device':
      return t('common.delete')
    default:
      return t('common.delete')
  }
})

async function toggleExpand(id) {
  expandedDevice.value = expandedDevice.value === id ? null : id
  if (!expandedDevice.value) {
    expandedExtraHeight.value = MIN_EXPANDED_EXTRA_H
    return
  }

  await nextTick()
  syncExpandedCardHeight()
}

function syncExpandedCardHeight() {
  if (!boardRef.value || !expandedDevice.value) return

  const expandedCard = boardRef.value.querySelector(
    `.device-card-compact[data-device-id="${expandedDevice.value}"]`
  )
  if (!expandedCard) return

  const summarySection = expandedCard.querySelector('.device-card-summary')
  const detailsSection = expandedCard.querySelector('.device-card-details')
  if (!summarySection || !detailsSection) return

  const cardStyles = window.getComputedStyle(expandedCard)
  const detailsStyles = window.getComputedStyle(detailsSection)
  const expandedCardHeight = Math.ceil(
    summarySection.offsetHeight +
    detailsSection.offsetHeight +
    parseFloat(cardStyles.paddingTop || '0') +
    parseFloat(cardStyles.paddingBottom || '0') +
    parseFloat(detailsStyles.marginTop || '0')
  )

  expandedExtraHeight.value = Math.max(
    MIN_EXPANDED_EXTRA_H,
    expandedCardHeight - DEVICE_CARD_H + EXPANDED_CARD_SAFETY_PX
  )
}

async function onWheel(e) {
  closePanelContextMenu()
  const board = boardRef.value
  const grid = gridRef.value
  const oldZoom = zoomLevel.value
  const delta = e.deltaY > 0 ? -0.05 : 0.05
  const nextZoom = Math.min(3, Math.max(0.2, oldZoom + delta))
  if (nextZoom === oldZoom) return

  if (!board || !grid) {
    zoomLevel.value = nextZoom
    return
  }

  const gridRectBefore = grid.getBoundingClientRect()
  const anchorX = (e.clientX - gridRectBefore.left) / oldZoom
  const anchorY = (e.clientY - gridRectBefore.top) / oldZoom

  zoomLevel.value = nextZoom
  await nextTick()

  const gridRectAfter = grid.getBoundingClientRect()
  const anchorScreenX = gridRectAfter.left + anchorX * nextZoom
  const anchorScreenY = gridRectAfter.top + anchorY * nextZoom
  const shiftX = anchorScreenX - e.clientX
  const shiftY = anchorScreenY - e.clientY

  board.scrollTop += shiftY

  const prevScrollLeft = board.scrollLeft
  const baseError = Math.abs(shiftX)
  board.scrollLeft = prevScrollLeft + shiftX

  const adjustedRect = grid.getBoundingClientRect()
  const adjustedAnchorScreenX = adjustedRect.left + anchorX * nextZoom
  const adjustedError = Math.abs(adjustedAnchorScreenX - e.clientX)

  if (adjustedError > baseError + 0.5) {
    board.scrollLeft = prevScrollLeft - shiftX
  }
}

async function toggleMultiRow(panelId) {
  if (minimizedPanels.value.has(panelId)) {
    const nextMinimizedPanels = new Set(minimizedPanels.value)
    nextMinimizedPanels.delete(panelId)
    minimizedPanels.value = nextMinimizedPanels
    saveMinimizedPanelsState()
  }

  const nextMultiRowPanels = new Set(multiRowPanels.value)
  if (nextMultiRowPanels.has(panelId)) {
    nextMultiRowPanels.delete(panelId)
  } else {
    nextMultiRowPanels.add(panelId)
  }
  multiRowPanels.value = nextMultiRowPanels

  await nextTick()
  syncBoardViewportHeight()
  syncExpandedCardHeight()
  saveMultiRowPanelsState()
  if (!isHistoricalMode.value) {
    persistPreferencesToBackend(dashboardId.value)
  }
}

async function togglePanelMinimized(panelId) {
  const nextMinimizedPanels = new Set(minimizedPanels.value)
  const nextMultiRowPanels = new Set(multiRowPanels.value)

  if (nextMinimizedPanels.has(panelId)) {
    nextMinimizedPanels.delete(panelId)
  } else {
    nextMinimizedPanels.add(panelId)
    nextMultiRowPanels.delete(panelId)
    const minimizedPanel = panels.value.find(panel => panel.id === panelId)
    if ((minimizedPanel?.devices || []).some(device => device.id === expandedDevice.value)) {
      expandedDevice.value = null
      expandedExtraHeight.value = MIN_EXPANDED_EXTRA_H
    }
  }

  minimizedPanels.value = nextMinimizedPanels
  multiRowPanels.value = nextMultiRowPanels

  await nextTick()
  syncBoardViewportHeight()
  syncExpandedCardHeight()
  saveMinimizedPanelsState()
  saveMultiRowPanelsState()
  if (!isHistoricalMode.value) {
    persistPreferencesToBackend(dashboardId.value)
  }
}

async function toggleExpandAll(panelId) {
  const next = new Set(expandedAllPanels.value)
  if (next.has(panelId)) {
    next.delete(panelId)
  } else {
    next.add(panelId)
  }
  expandedAllPanels.value = next
  saveExpandedAllPanelsState()
  await nextTick()
  syncBoardViewportHeight()
}

// ── Board-wide toggle-all controls ────────────────────────────────────────
// Bulk equivalents of the per-panel toggleMultiRow / togglePanelMinimized /
// toggleExpandAll above. Each is a simple on/off flip based on whether every
// panel is already in the target state (same "select all" convention used
// elsewhere in this file) — click once to apply to every panel, click again
// to undo. Operates on every panel (panels.value), not just search-filtered
// ones, matching the existing "select all panels" checkbox convention.
const allPanelsMultiRow = computed(() =>
  panels.value.length > 0 && panels.value.every(p => multiRowPanels.value.has(p.id))
)
const allPanelsMinimized = computed(() =>
  panels.value.length > 0 && panels.value.every(p => minimizedPanels.value.has(p.id))
)
const allPanelsExpandedInfo = computed(() =>
  panels.value.length > 0 && panels.value.every(p => expandedAllPanels.value.has(p.id))
)

async function toggleMultiRowAllPanels() {
  const ids = panels.value.map(p => p.id)
  if (!ids.length) return

  if (allPanelsMultiRow.value) {
    multiRowPanels.value = new Set()
  } else {
    // Mirrors toggleMultiRow: a panel can't be both minimized and multi-row.
    multiRowPanels.value = new Set(ids)
    minimizedPanels.value = new Set()
  }

  await nextTick()
  syncBoardViewportHeight()
  syncExpandedCardHeight()
  saveMultiRowPanelsState()
  saveMinimizedPanelsState()
  if (!isHistoricalMode.value) {
    persistPreferencesToBackend(dashboardId.value)
  }
}

async function toggleMinimizedAllPanels() {
  const ids = panels.value.map(p => p.id)
  if (!ids.length) return

  if (allPanelsMinimized.value) {
    minimizedPanels.value = new Set()
  } else {
    // Mirrors togglePanelMinimized: minimizing clears multi-row and closes
    // any expanded device card, since minimized panels hide their devices.
    minimizedPanels.value = new Set(ids)
    multiRowPanels.value = new Set()
    if (expandedDevice.value) {
      expandedDevice.value = null
      expandedExtraHeight.value = MIN_EXPANDED_EXTRA_H
    }
  }

  await nextTick()
  syncBoardViewportHeight()
  syncExpandedCardHeight()
  saveMinimizedPanelsState()
  saveMultiRowPanelsState()
  if (!isHistoricalMode.value) {
    persistPreferencesToBackend(dashboardId.value)
  }
}

async function toggleExpandedAllPanelsGlobal() {
  const ids = panels.value.map(p => p.id)
  if (!ids.length) return
  expandedAllPanels.value = allPanelsExpandedInfo.value ? new Set() : new Set(ids)
  saveExpandedAllPanelsState()
  await nextTick()
  syncBoardViewportHeight()
}

function onBoardMouseDown(e) {
  closePanelContextMenu()
  if (e.button !== 0) return
  if (!boardRef.value) return
  if (e.target?.closest?.('.panel-column')) return

  isBoardDragging.value = true
  dragState.value = {
    startX: e.clientX,
    startY: e.clientY,
    startScrollLeft: boardRef.value.scrollLeft,
    startScrollTop: boardRef.value.scrollTop
  }
}

function onBoardMouseMove(e) {
  if (!isBoardDragging.value || !boardRef.value) return

  const deltaX = e.clientX - dragState.value.startX
  const deltaY = e.clientY - dragState.value.startY

  boardRef.value.scrollLeft = dragState.value.startScrollLeft - deltaX
  boardRef.value.scrollTop = dragState.value.startScrollTop - deltaY
}

function stopBoardDrag() {
  isBoardDragging.value = false
}

function resetPanelDragState() {
  panelDragState.draggedPanelId = null
  panelDragState.overPanelId = null
  panelDragState.insertMode = 'before'
}

function onPanelDragStart(event, panel) {
  if (working.value || !isOwner.value || deviceDragState.draggedDeviceId || event.target?.closest?.('.header-actions')) {
    event.preventDefault()
    return
  }

  closePanelContextMenu()
  stopBoardDrag()
  expandedDevice.value = null
  expandedExtraHeight.value = MIN_EXPANDED_EXTRA_H
  panelDragState.draggedPanelId = panel.id
  panelDragState.overPanelId = panel.id
  panelDragState.insertMode = 'before'

  if (event.dataTransfer) {
    event.dataTransfer.effectAllowed = 'move'
    event.dataTransfer.setData('text/plain', String(panel.id))
  }

  const sectionEl = event.currentTarget.closest?.('.panel-column') || event.currentTarget
  const ghost = sectionEl.cloneNode(true)
  const ghostH = Math.min(sectionEl.offsetHeight, 130)
  Object.assign(ghost.style, {
    width: `${sectionEl.offsetWidth}px`,
    height: `${ghostH}px`,
    overflow: 'hidden',
    position: 'fixed',
    top: '-9999px',
    left: '-9999px',
    opacity: '0.88',
    transform: 'rotate(1.5deg) scale(1.03)',
    border: '1.5px solid rgba(59,130,246,0.8)',
    boxShadow: '0 20px 50px rgba(0,0,0,0.6), 0 0 0 2px rgba(59,130,246,0.2)',
    pointerEvents: 'none',
    background: 'rgb(15,23,42)',
    borderRadius: '6px',
  })
  document.body.appendChild(ghost)
  panelDragGhost = ghost
  event.dataTransfer.setDragImage(ghost, sectionEl.offsetWidth / 2, 15)
}

function onPanelDragEnter(event, panel) {
  if (deviceDragState.draggedDeviceId) {
    deviceDragState.overPanelId = panel.id
    deviceDragState.overDeviceId = null
    deviceDragState.insertMode = 'after'
    return
  }
  if (!panelDragState.draggedPanelId || panelDragState.draggedPanelId === panel.id) return
  panelDragState.overPanelId = panel.id
  const sectionForRect = event.currentTarget?.closest?.('.panel-column') ?? event.currentTarget
  const rect = sectionForRect?.getBoundingClientRect?.()
  if (!rect) return
  const isRightHalf = event.clientX >= rect.left + (rect.width / 2)
  panelDragState.insertMode = isRightHalf ? 'before' : 'after'
}

function onPanelDragOver(event, panel) {
  if (deviceDragState.draggedDeviceId) {
    if (event.dataTransfer) {
      event.dataTransfer.dropEffect = 'move'
    }
    deviceDragState.overPanelId = panel.id
    deviceDragState.overDeviceId = null
    deviceDragState.insertMode = 'after'
    return
  }
  if (!panelDragState.draggedPanelId || panelDragState.draggedPanelId === panel.id) return
  if (event.dataTransfer) {
    event.dataTransfer.dropEffect = 'move'
  }
  panelDragState.overPanelId = panel.id
  const sectionForRect = event.currentTarget?.closest?.('.panel-column') ?? event.currentTarget
  const rect = sectionForRect?.getBoundingClientRect?.()
  if (!rect) return
  const isRightHalf = event.clientX >= rect.left + (rect.width / 2)
  panelDragState.insertMode = isRightHalf ? 'before' : 'after'
}

function onPanelDragLeave(event, panel) {
  if (deviceDragState.draggedDeviceId) {
    if (deviceDragState.overPanelId !== panel.id) return
    if (event.currentTarget?.contains?.(event.relatedTarget)) return
    deviceDragState.overPanelId = null
    deviceDragState.overDeviceId = null
    return
  }
  if (panelDragState.overPanelId !== panel.id) return
  if (event.currentTarget?.contains?.(event.relatedTarget)) return
  panelDragState.overPanelId = null
}

function buildPanelOrder(panelIds, draggedPanelId, targetPanelId, insertMode) {
  const nextOrder = panelIds.filter(panelId => panelId !== draggedPanelId)
  const targetIndex = nextOrder.indexOf(targetPanelId)
  if (targetIndex === -1) return panelIds

  const insertIndex = insertMode === 'after' ? targetIndex + 1 : targetIndex
  nextOrder.splice(insertIndex, 0, draggedPanelId)
  return nextOrder
}

function onPanelDrop(targetPanel) {
  if (!isOwner.value) {
    resetPanelDragState()
    resetDeviceDragState()
    return
  }
  if (deviceDragState.draggedDeviceId) {
    queueDeviceMove(targetPanel, null, 'after')
    return
  }
  if (!panelDragState.draggedPanelId || panelDragState.draggedPanelId === targetPanel.id) {
    resetPanelDragState()
    return
  }

  const panelIds = panels.value.map(panel => panel.id)
  const nextOrder = buildPanelOrder(
    panelIds,
    panelDragState.draggedPanelId,
    targetPanel.id,
    panelDragState.insertMode
  )

  if (nextOrder.join(',') === panelIds.join(',')) {
    resetPanelDragState()
    return
  }

  const draggedPanel = panels.value.find(panel => panel.id === panelDragState.draggedPanelId)
  pendingPanelReorder.value = {
    panelIds: nextOrder,
    draggedPanelId: panelDragState.draggedPanelId,
    draggedName: draggedPanel?.name || '',
    targetName: targetPanel.name,
    insertMode: panelDragState.insertMode,
  }
  resetPanelDragState()
}

function onPanelDragEnd() {
  resetPanelDragState()
  if (panelDragGhost) {
    try { document.body.removeChild(panelDragGhost) } catch {}
    panelDragGhost = null
  }
}

function cancelPanelReorder() {
  if (working.value) return
  pendingPanelReorder.value = null
}

async function confirmPanelReorder() {
  if (!pendingPanelReorder.value) return
  const droppedPanelId = pendingPanelReorder.value.draggedPanelId
  const ok = await runMutation(async (signal) => {
    await apiService.reorderDashboardPanels(dashboardId.value, {
      panel_ids: pendingPanelReorder.value.panelIds,
    }, { signal })
  })
  if (!ok) return
  pendingPanelReorder.value = null
  justDroppedPanelId.value = droppedPanelId
  setTimeout(() => { justDroppedPanelId.value = null }, 600)
  await refreshDashboard()
}

async function runMutation(task) {
  if (isHistoricalMode.value) return false

  const controller = requests.begin('action')
  try {
    working.value = true
    actionError.value = null
    await task(controller.signal)
    return requests.isCurrent('action', controller)
  } catch (err) {
    if (!isAbortError(err) && requests.isCurrent('action', controller)) {
      actionError.value = extractError(err, t('common.error'))
    }
    return false
  } finally {
    if (requests.isCurrent('action', controller)) {
      working.value = false
    }
    requests.clear('action', controller)
  }
}

function resetDeviceDragState() {
  deviceDragState.draggedDeviceId = null
  deviceDragState.sourcePanelId = null
  deviceDragState.overDeviceId = null
  deviceDragState.overPanelId = null
  deviceDragState.insertMode = 'after'
}

function getDeviceInsertMode(event) {
  const rect = event.currentTarget?.getBoundingClientRect?.()
  if (!rect) return 'after'
  const isTopHalf = event.clientY <= rect.top + (rect.height / 2)
  return isTopHalf ? 'before' : 'after'
}

function onDeviceDragStart(event, panel, device) {
  if (working.value || !isOwner.value || panelDragState.draggedPanelId || event.target?.closest?.('.device-card-details')) {
    event.preventDefault()
    return
  }

  closePanelContextMenu()
  stopBoardDrag()
  resetPanelDragState()
  expandedDevice.value = null
  expandedExtraHeight.value = MIN_EXPANDED_EXTRA_H
  deviceDragState.draggedDeviceId = device.id
  deviceDragState.sourcePanelId = panel.id
  deviceDragState.overDeviceId = null
  deviceDragState.overPanelId = panel.id
  deviceDragState.insertMode = 'after'

  if (event.dataTransfer) {
    event.dataTransfer.effectAllowed = 'move'
    event.dataTransfer.setData('text/plain', String(device.id))
  }

  const el = event.currentTarget
  const ghost = el.cloneNode(true)
  Object.assign(ghost.style, {
    width: `${el.offsetWidth}px`,
    position: 'fixed',
    top: '-9999px',
    left: '-9999px',
    opacity: '0.9',
    transform: 'rotate(1.5deg) scale(1.06)',
    border: '1.5px solid rgba(59,130,246,0.75)',
    boxShadow: '0 12px 30px rgba(0,0,0,0.55), 0 0 0 2px rgba(59,130,246,0.2)',
    pointerEvents: 'none',
    background: 'rgb(15,23,42)',
    borderRadius: '4px',
  })
  document.body.appendChild(ghost)
  deviceDragGhost = ghost
  event.dataTransfer.setDragImage(ghost, el.offsetWidth / 2, el.offsetHeight / 2)
}

function onDeviceDragEnter(event, panel, device) {
  if (panelDragState.draggedPanelId) { onPanelDragEnter(event, panel); return }
  if (!deviceDragState.draggedDeviceId || deviceDragState.draggedDeviceId === device.id) return
  deviceDragState.overPanelId = panel.id
  deviceDragState.overDeviceId = device.id
  deviceDragState.insertMode = getDeviceInsertMode(event)
}

function onDeviceDragOver(event, panel, device) {
  if (panelDragState.draggedPanelId) { onPanelDragOver(event, panel); return }
  if (!deviceDragState.draggedDeviceId || deviceDragState.draggedDeviceId === device.id) return
  if (event.dataTransfer) {
    event.dataTransfer.dropEffect = 'move'
  }
  deviceDragState.overPanelId = panel.id
  deviceDragState.overDeviceId = device.id
  deviceDragState.insertMode = getDeviceInsertMode(event)
}

function onDeviceDragLeave(event, device) {
  if (panelDragState.draggedPanelId) return
  if (deviceDragState.overDeviceId !== device.id) return
  if (event.currentTarget?.contains?.(event.relatedTarget)) return
  deviceDragState.overDeviceId = null
}

function onPanelDeviceDragEnter(event, panel) {
  if (panelDragState.draggedPanelId) { onPanelDragEnter(event, panel); return }
  if (!deviceDragState.draggedDeviceId) return
  deviceDragState.overPanelId = panel.id
  deviceDragState.overDeviceId = null
  deviceDragState.insertMode = 'after'
}

function onPanelDeviceDragOver(event, panel) {
  if (panelDragState.draggedPanelId) { onPanelDragOver(event, panel); return }
  if (!deviceDragState.draggedDeviceId) return
  if (event.dataTransfer) {
    event.dataTransfer.dropEffect = 'move'
  }
  deviceDragState.overPanelId = panel.id
  if (!event.target?.closest?.('.device-card-compact')) {
    deviceDragState.overDeviceId = null
    deviceDragState.insertMode = 'after'
  }
}

function onPanelDeviceDragLeave(event, panel) {
  if (panelDragState.draggedPanelId) return
  if (!deviceDragState.draggedDeviceId || deviceDragState.overPanelId !== panel.id) return
  if (event.currentTarget?.contains?.(event.relatedTarget)) return
  deviceDragState.overPanelId = null
  deviceDragState.overDeviceId = null
}

function findPanel(panelId) {
  return panels.value.find(panel => panel.id === panelId)
}

function findDevice(panelId, deviceId) {
  const panel = findPanel(panelId)
  if (!panel) return null
  return (panel.devices || []).find(device => device.id === deviceId) || null
}

function buildDeviceDropPayload(targetPanel, targetDevice, insertMode) {
  const sourcePanel = findPanel(deviceDragState.sourcePanelId)
  if (!sourcePanel || !targetPanel || !deviceDragState.draggedDeviceId) return null

  const draggedDeviceId = deviceDragState.draggedDeviceId
  const sourceDevices = [...(sourcePanel.devices || [])]
  const targetDevices = sourcePanel.id === targetPanel.id
    ? sourceDevices
    : [...(targetPanel.devices || [])]
  const draggedDevice = sourceDevices.find(device => device.id === draggedDeviceId)
  if (!draggedDevice) return null

  const sourceDeviceIds = sourceDevices
    .map(device => device.id)
    .filter(deviceId => deviceId !== draggedDeviceId)

  let targetDeviceIds = targetDevices
    .map(device => device.id)
    .filter(deviceId => deviceId !== draggedDeviceId)

  if (targetDevice && targetDevice.id !== draggedDeviceId) {
    const targetIndex = targetDeviceIds.indexOf(targetDevice.id)
    const insertIndex = targetIndex === -1
      ? targetDeviceIds.length
      : targetIndex + (insertMode === 'after' ? 1 : 0)
    targetDeviceIds.splice(insertIndex, 0, draggedDeviceId)
  } else {
    targetDeviceIds.push(draggedDeviceId)
  }

  const nextSourceDeviceIds = sourcePanel.id === targetPanel.id
    ? [...targetDeviceIds]
    : sourceDeviceIds
  const currentSourceIds = (sourcePanel.devices || []).map(device => device.id)
  const currentTargetIds = (targetPanel.devices || []).map(device => device.id)

  if (sourcePanel.id === targetPanel.id &&
      nextSourceDeviceIds.join(',') === currentSourceIds.join(',')) {
    return null
  }

  if (sourcePanel.id !== targetPanel.id &&
      nextSourceDeviceIds.join(',') === currentSourceIds.join(',') &&
      targetDeviceIds.join(',') === currentTargetIds.join(',')) {
    return null
  }

  return {
    sourcePanel,
    targetPanel,
    draggedDevice,
    targetDevice,
    insertMode,
    sourceDeviceIds: nextSourceDeviceIds,
    targetDeviceIds,
    samePanel: sourcePanel.id === targetPanel.id,
  }
}

function queueDeviceMove(targetPanel, targetDevice = null, insertMode = 'after') {
  if (!isOwner.value) {
    resetDeviceDragState()
    return
  }

  const movePlan = buildDeviceDropPayload(targetPanel, targetDevice, insertMode)
  if (!movePlan) {
    resetDeviceDragState()
    return
  }

  if (!movePlan.samePanel) {
    const targetSiblings = (movePlan.targetPanel.devices || [])
      .filter(d => d.id !== movePlan.draggedDevice.id)
    const nameKey = normalizeDeviceNameKey(movePlan.draggedDevice.name)
    if (targetSiblings.some(d => normalizeDeviceNameKey(d.name) === nameKey)) {
      actionError.value = `כבר קיים מכשיר בשם "${movePlan.draggedDevice.name}" בפאנל "${movePlan.targetPanel.name}"`
      resetDeviceDragState()
      return
    }
    const ipKey = normalizeDeviceIPKey(movePlan.draggedDevice.ip)
    if (targetSiblings.some(d => normalizeDeviceIPKey(d.ip) === ipKey)) {
      actionError.value = `כבר קיים מכשיר עם כתובת IP "${movePlan.draggedDevice.ip}" בפאנל "${movePlan.targetPanel.name}"`
      resetDeviceDragState()
      return
    }
  }

  pendingDeviceMove.value = {
    sourcePanelId: movePlan.sourcePanel.id,
    targetPanelId: movePlan.targetPanel.id,
    movedDeviceId: movePlan.draggedDevice.id,
    sourceDeviceIds: movePlan.sourceDeviceIds,
    targetDeviceIds: movePlan.targetDeviceIds,
    deviceName: movePlan.draggedDevice.name,
    sourcePanelName: movePlan.sourcePanel.name,
    targetPanelName: movePlan.targetPanel.name,
    targetDeviceName: movePlan.targetDevice?.name || '',
    insertMode: movePlan.insertMode,
    samePanel: movePlan.samePanel,
    appendToEnd: movePlan.samePanel && !movePlan.targetDevice,
  }
  resetDeviceDragState()
}

function onDeviceDrop(targetPanel, targetDevice) {
  if (panelDragState.draggedPanelId) { onPanelDrop(targetPanel); return }
  if (!deviceDragState.draggedDeviceId) return
  if (targetDevice?.id === deviceDragState.draggedDeviceId) {
    resetDeviceDragState()
    return
  }
  queueDeviceMove(targetPanel, targetDevice, deviceDragState.insertMode)
}

function onPanelDeviceDrop(targetPanel) {
  if (panelDragState.draggedPanelId) { onPanelDrop(targetPanel); return }
  if (!deviceDragState.draggedDeviceId) return
  queueDeviceMove(targetPanel, null, 'after')
}

function onDeviceDragEnd() {
  resetDeviceDragState()
  if (deviceDragGhost) {
    try { document.body.removeChild(deviceDragGhost) } catch {}
    deviceDragGhost = null
  }
}

function cancelDeviceMove() {
  if (working.value) return
  pendingDeviceMove.value = null
}

async function confirmDeviceMove() {
  if (!pendingDeviceMove.value) return
  const droppedDeviceId = pendingDeviceMove.value.movedDeviceId
  const ok = await runMutation(async (signal) => {
    await apiService.reorderPanelDevices({
      source_panel_id: pendingDeviceMove.value.sourcePanelId,
      target_panel_id: pendingDeviceMove.value.targetPanelId,
      moved_device_id: pendingDeviceMove.value.movedDeviceId,
      source_device_ids: pendingDeviceMove.value.sourceDeviceIds,
      target_device_ids: pendingDeviceMove.value.targetDeviceIds,
    }, { signal })
  })
  if (!ok) return
  pendingDeviceMove.value = null
  justDroppedDeviceId.value = droppedDeviceId
  setTimeout(() => { justDroppedDeviceId.value = null }, 550)
  await refreshDashboard()
}

function statusDotClass(device) {
  switch (device.status) {
    case 'UP': return 'bg-status-up'
    case 'DOWN': return 'bg-status-down'
    case 'FLICKERING': return 'bg-status-flickering'
    default: return 'bg-gray-500'
  }
}

function statusTextClass(device) {
  switch (device.status) {
    case 'UP': return 'text-status-up'
    case 'DOWN': return 'text-status-down'
    case 'FLICKERING': return 'text-status-flickering'
    default: return 'text-dark-muted'
  }
}

function deviceCardClass(device) {
  switch (device.status) {
    case 'UP': return 'device-card-up'
    case 'DOWN': return 'device-card-down'
    case 'FLICKERING': return 'device-card-flickering'
    default: return 'device-card-unknown'
  }
}

function statusText(device) {
  const status = normalizeStatus(device)
  const key = status === 'UNKNOWN' ? 'unknown' : status.toLowerCase()
  return t(`common.status.${key}`)
}

function elapsedDurationSince(ts) {
  if (!ts) return ''
  const ms = new Date(ts).getTime()
  if (!Number.isFinite(ms)) return ''

  const totalSeconds = Math.max(0, Math.round((Date.now() - ms) / 1000))
  if (totalSeconds < 60) return `${totalSeconds} שנ׳`

  const days = Math.floor(totalSeconds / 86400)
  const hours = Math.floor((totalSeconds % 86400) / 3600)
  const minutes = Math.floor((totalSeconds % 3600) / 60)
  const parts = []
  if (days) parts.push(`${days} ימים`)
  if (hours) parts.push(`${hours} ש׳`)
  if (minutes) parts.push(`${minutes} דק׳`)
  return parts.slice(0, 2).join(' ')
}

function remainingDurationUntil(ts) {
  if (!ts) return ''
  const ms = new Date(ts).getTime()
  if (!Number.isFinite(ms)) return ''

  const totalSeconds = Math.max(0, Math.round((ms - Date.now()) / 1000))
  if (totalSeconds < 60) return `${totalSeconds} שנ׳`

  const days = Math.floor(totalSeconds / 86400)
  const hours = Math.floor((totalSeconds % 86400) / 3600)
  const minutes = Math.floor((totalSeconds % 3600) / 60)
  const parts = []
  if (days) parts.push(`${days} ימים`)
  if (hours) parts.push(`${hours} ש׳`)
  if (minutes) parts.push(`${minutes} דק׳`)
  return parts.slice(0, 2).join(' ')
}

function muteUntilTooltip(untilTs) {
  if (!untilTs) return 'מושתק לתמיד'
  const remaining = remainingDurationUntil(untilTs)
  const untilText = formatDateTime24(untilTs, '')
  return remaining ? `מושתק עד ${untilText} (עוד ${remaining})` : `מושתק עד ${untilText}`
}

function deviceMuteTooltip(device) {
  if (!device) return ''
  if (device.notifications_muted_always) return 'מושתק לתמיד'
  return muteUntilTooltip(device.notifications_muted_until)
}

function devicesMuteTooltip(deviceList) {
  const muted = (deviceList || []).filter(d => d.notifications_muted === true)
  if (!muted.length) return ''
  if (muted.every(d => d.notifications_muted_always)) return 'מושתק לתמיד'

  const untilMsList = muted
    .filter(d => !d.notifications_muted_always && d.notifications_muted_until)
    .map(d => new Date(d.notifications_muted_until).getTime())
    .filter(ms => Number.isFinite(ms))
  if (!untilMsList.length) return 'מושתק לתמיד'

  return muteUntilTooltip(Math.min(...untilMsList))
}

function deviceDownDurationText(device) {
  return elapsedDurationSince(device?.last_up_at) || 'מאז ומתמיד'
}

function lastInactiveTimestamp(device) {
  if (normalizeStatus(device) !== 'UP') {
    return device?.last_down_at || null
  }
  return device?.last_degraded_at || device?.last_down_at || null
}

function lastInactiveText(device) {
  return formatDateTime24(lastInactiveTimestamp(device), 'אף פעם')
}

function lastInactiveElapsedText(device) {
  return elapsedDurationSince(lastInactiveTimestamp(device))
}

function lastActiveText(device) {
  return formatDateTime24(device?.last_up_at, 'אף פעם')
}

function lastActiveElapsedText(device) {
  return elapsedDurationSince(device?.last_up_at)
}

function lastFlickeringText(device) {
  return formatDateTime24(device?.last_flickering_at, 'אף פעם')
}

function lastFlickeringElapsedText(device) {
  return elapsedDurationSince(device?.last_flickering_at)
}

function normalizeQuality(device) {
  const quality = String(device?.quality || 'UNKNOWN').toUpperCase()
  if (quality === 'GOOD' || quality === 'DEGRADED' || quality === 'BAD' || quality === 'UNKNOWN') return quality
  return 'UNKNOWN'
}

function showQualityBadge(device) {
  const quality = normalizeQuality(device)
  return normalizeStatus(device) !== 'DOWN' && (quality === 'DEGRADED' || quality === 'BAD')
}

function qualityBadgeClass(device) {
  switch (normalizeQuality(device)) {
    case 'BAD': return 'device-quality-badge-bad'
    case 'DEGRADED': return 'device-quality-badge-degraded'
    default: return 'device-quality-badge-good'
  }
}

function qualityText(device) {
  const key = normalizeQuality(device).toLowerCase()
  return t(`device.qualityLevels.${key}`)
}

function qualityBadgeText(device) {
  return qualityText(device)
}

// Real backend thresholds (config.yaml: loss_pct/bad_loss_pct, jitter_ms/bad_jitter_ms).
// Latency has no fixed-ms threshold server-side (it's judged by drift % against a
// rolling window average), so we only surface it as context, not a pass/fail cutoff.
const QUALITY_LOSS_DEGRADED_PCT = 20
const QUALITY_LOSS_BAD_PCT = 50
const QUALITY_JITTER_DEGRADED_MS = 100
const QUALITY_JITTER_BAD_MS = 250

function qualityExplanation(device) {
  if (!device) return ''
  const status = normalizeStatus(device)
  if (status === 'DOWN') {
    return 'המכשיר מנותק - לכן האיכות תמיד מוצגת כ"גרועה", ללא קשר למדדים.'
  }

  const lines = []
  if (status === 'FLICKERING') {
    lines.push('המכשיר לא יציב - לכן האיכות המוצגת מוגבלת ל"ירודה" לכל היותר, גם אם המדדים תקינים.')
  }

  const loss = device.packet_loss_pct
  if (loss != null) {
    const lossNum = Number(loss)
    if (lossNum >= QUALITY_LOSS_BAD_PCT) lines.push(`אובדן חבילות ${lossNum.toFixed(1)}% - מעל סף ${QUALITY_LOSS_BAD_PCT}% (גורם ל"גרועה")`)
    else if (lossNum >= QUALITY_LOSS_DEGRADED_PCT) lines.push(`אובדן חבילות ${lossNum.toFixed(1)}% - מעל סף ${QUALITY_LOSS_DEGRADED_PCT}% (גורם ל"ירודה")`)
    else lines.push(`אובדן חבילות ${lossNum.toFixed(1)}% - תקין (מתחת ל-${QUALITY_LOSS_DEGRADED_PCT}%)`)
  }

  const jitter = device.jitter_ms
  if (jitter != null) {
    if (jitter >= QUALITY_JITTER_BAD_MS) lines.push(`ג'יטר ${jitter}ms - מעל סף ${QUALITY_JITTER_BAD_MS}ms (גורם ל"גרועה")`)
    else if (jitter >= QUALITY_JITTER_DEGRADED_MS) lines.push(`ג'יטר ${jitter}ms - מעל סף ${QUALITY_JITTER_DEGRADED_MS}ms (גורם ל"ירודה")`)
    else lines.push(`ג'יטר ${jitter}ms - תקין (מתחת ל-${QUALITY_JITTER_DEGRADED_MS}ms)`)
  }

  const latency = device.latency_ms
  if (latency != null) {
    lines.push(`זמן הלוך-חזור נוכחי: ${latency}ms`)
  }

  lines.push('* האיכות מחושבת לפי ממוצע ומגמה על פני מספר הבדיקות האחרונות, לא רק לפי הרגע הנוכחי.')
  return lines.join('\n')
}

function panelStatusSummary(panel) {
  const counts = {
    UP: 0,
    FLICKERING: 0,
    DOWN: 0,
    UNKNOWN: 0,
  }

  for (const device of panel?.devices || []) {
    const status = normalizeStatus(device)
    if (status === 'UP' || status === 'FLICKERING' || status === 'DOWN') {
      counts[status] += 1
    } else {
      counts.UNKNOWN += 1
    }
  }

  return [
    { key: 'UP', count: counts.UP, label: t('common.status.up'), dotClass: 'bg-status-up' },
    { key: 'FLICKERING', count: counts.FLICKERING, label: t('common.status.flickering'), dotClass: 'bg-status-flickering' },
    { key: 'DOWN', count: counts.DOWN, label: t('common.status.down'), dotClass: 'bg-status-down' },
    { key: 'UNKNOWN', count: counts.UNKNOWN, label: t('common.status.unknown'), dotClass: 'bg-gray-500' },
  ].filter(item => item.count > 0)
}

function minimizedPanelHeaderHeightPx(panel) {
  const visibleStatusCount = panelStatusSummary(panel).length
  if (!visibleStatusCount) return PANEL_HEADER_H
  return visibleStatusCount >= 3 ? PANEL_MINIMIZED_HEADER_H_WRAPPED : PANEL_MINIMIZED_HEADER_H
}

function normalizeStatus(device) {
  const status = String(device?.status || '').toUpperCase()
  return status === 'UP' || status === 'FLICKERING' || status === 'DOWN' ? status : 'UNKNOWN'
}

function loadPanelClipboard() {
  if (typeof window === 'undefined') return null

  try {
    const parsed = JSON.parse(
      window.localStorage.getItem(PANEL_CLIPBOARD_STORAGE_KEY) || 'null'
    )
    if (!parsed || !Number(parsed.panelId) || !String(parsed.panelName || '').trim()) {
      return null
    }
    return {
      panelId: Number(parsed.panelId),
      panelName: String(parsed.panelName || '').trim(),
      dashboardId: Number(parsed.dashboardId) || null,
      dashboardName: String(parsed.dashboardName || '').trim(),
    }
  } catch {
    return null
  }
}

function loadDeviceClipboard() {
  if (typeof window === 'undefined') return null

  try {
    const parsed = JSON.parse(
      window.localStorage.getItem(DEVICE_CLIPBOARD_STORAGE_KEY) || 'null'
    )
    const ip = String(parsed?.ip || '').trim()
    const deviceName = String(parsed?.deviceName || parsed?.ip || '').trim()
    if (!ip) {
      return null
    }
    return {
      deviceId: Number(parsed.deviceId) || null,
      deviceName,
      ip,
      type: normalizeDeviceType(parsed.type),
      isCritical: parsed.isCritical === true,
      notificationsMuted: parsed.notificationsMuted === true,
      notificationsMutedAlways: parsed.notificationsMutedAlways === true,
      notificationsMutedUntil: typeof parsed.notificationsMutedUntil === 'string'
        ? parsed.notificationsMutedUntil
        : '',
      panelId: Number(parsed.panelId) || null,
      panelName: String(parsed.panelName || '').trim(),
      dashboardId: Number(parsed.dashboardId) || null,
      dashboardName: String(parsed.dashboardName || '').trim(),
    }
  } catch {
    return null
  }
}

function savePanelClipboard() {
  if (typeof window === 'undefined') return

  if (!panelClipboard.value) {
    window.localStorage.removeItem(PANEL_CLIPBOARD_STORAGE_KEY)
    return
  }

  window.localStorage.setItem(
    PANEL_CLIPBOARD_STORAGE_KEY,
    JSON.stringify(panelClipboard.value)
  )
}

function saveDeviceClipboard() {
  if (typeof window === 'undefined') return

  if (!deviceClipboard.value) {
    window.localStorage.removeItem(DEVICE_CLIPBOARD_STORAGE_KEY)
    return
  }

  window.localStorage.setItem(
    DEVICE_CLIPBOARD_STORAGE_KEY,
    JSON.stringify(deviceClipboard.value)
  )
}

function loadMultiDeviceClipboard() {
  if (typeof window === 'undefined') return null
  try {
    const parsed = JSON.parse(window.localStorage.getItem(MULTI_DEVICE_CLIPBOARD_STORAGE_KEY) || 'null')
    if (!Array.isArray(parsed) || parsed.length === 0) return null
    return parsed.filter(item => String(item?.ip || '').trim())
  } catch {
    return null
  }
}

function saveMultiDeviceClipboard() {
  if (typeof window === 'undefined') return
  if (!multiDeviceClipboard.value?.length) {
    window.localStorage.removeItem(MULTI_DEVICE_CLIPBOARD_STORAGE_KEY)
    return
  }
  window.localStorage.setItem(MULTI_DEVICE_CLIPBOARD_STORAGE_KEY, JSON.stringify(multiDeviceClipboard.value))
}

function syncClipboardsFromStorage() {
  panelClipboard.value = loadPanelClipboard()
  deviceClipboard.value = loadDeviceClipboard()
  multiDeviceClipboard.value = loadMultiDeviceClipboard()
}

function panelContextMenuHeight(kind) {
  let itemCount = 0
  let metaCount = 0

  if (kind === 'panel') {
    itemCount += 3
  }
  if (kind === 'device') {
    itemCount += 1
  }
  if (kind === 'board' || kind === 'dashboard') {
    itemCount += 2
    if (isOwner.value) {
      itemCount += 1
    }
  }
  if (kind !== 'device' && panelClipboard.value) {
    itemCount += 1
    metaCount += 1
  }
  if (kind === 'panel' && hasDeviceClipboard.value) {
    itemCount += 1
    metaCount += 1
  }
  if (kind === 'dashboard' || kind === 'panel' || kind === 'device') {
    itemCount += 1
  }

  return PANEL_CONTEXT_MENU_BASE_HEIGHT +
    (itemCount * PANEL_CONTEXT_MENU_ITEM_HEIGHT) +
    (metaCount * PANEL_CONTEXT_MENU_META_HEIGHT)
}

function closePanelContextMenu() {
  panelContextMenu.visible = false
  hideFilterDropdownOpen.value = false
  panelOrderDropdownOpen.value = false
  contextMenuHideOpen.value = false
  contextMenuOrderOpen.value = false

  panelContextMenu.kind = 'board'
  panelContextMenu.panelId = null
  panelContextMenu.panelName = ''
  panelContextMenu.deviceId = null
  panelContextMenu.deviceName = ''
  panelContextMenu.entityId = null
  panelContextMenu.notificationsMuted = false
  panelContextMenu.deviceCount = 0
}

function closeNotificationPrompt() {
  if (working.value) return
  notificationPromptState.value = null
}

function openBoardContextMenu(event) {
  if (working.value) return
  if (event.target?.closest?.('button, input, textarea, select, a')) return

  syncClipboardsFromStorage()
  stopBoardDrag()
  resetPanelDragState()
  resetDeviceDragState()

  const menuHeight = panelContextMenuHeight('board')
  const maxX = Math.max(
    PANEL_CONTEXT_MENU_MARGIN,
    window.innerWidth - PANEL_CONTEXT_MENU_WIDTH - PANEL_CONTEXT_MENU_MARGIN
  )
  const maxY = Math.max(
    PANEL_CONTEXT_MENU_MARGIN,
    window.innerHeight - menuHeight - PANEL_CONTEXT_MENU_MARGIN
  )

  panelContextMenu.kind = 'board'
  panelContextMenu.x = Math.min(Math.max(event.clientX, PANEL_CONTEXT_MENU_MARGIN), maxX)
  panelContextMenu.y = Math.min(Math.max(event.clientY, PANEL_CONTEXT_MENU_MARGIN), maxY)
  panelContextMenu.visible = true
}

function openDashboardContextMenu(event) {
  if (working.value || !currentDashboard.value) return
  if (event.target?.closest?.('button, input, textarea, select, a')) return

  syncClipboardsFromStorage()
  stopBoardDrag()
  resetPanelDragState()
  resetDeviceDragState()

  const menuHeight = panelContextMenuHeight('dashboard')
  const maxX = Math.max(
    PANEL_CONTEXT_MENU_MARGIN,
    window.innerWidth - PANEL_CONTEXT_MENU_WIDTH - PANEL_CONTEXT_MENU_MARGIN
  )
  const maxY = Math.max(
    PANEL_CONTEXT_MENU_MARGIN,
    window.innerHeight - menuHeight - PANEL_CONTEXT_MENU_MARGIN
  )

  panelContextMenu.kind = 'dashboard'
  panelContextMenu.entityId = currentDashboard.value.id
  panelContextMenu.panelId = null
  panelContextMenu.panelName = ''
  panelContextMenu.deviceId = null
  panelContextMenu.deviceName = ''
  panelContextMenu.notificationsMuted = areNotificationsMuted(devices.value)
  panelContextMenu.deviceCount = devices.value.length
  panelContextMenu.x = Math.min(Math.max(event.clientX, PANEL_CONTEXT_MENU_MARGIN), maxX)
  panelContextMenu.y = Math.min(Math.max(event.clientY, PANEL_CONTEXT_MENU_MARGIN), maxY)
  panelContextMenu.visible = true
}

function openPanelContextMenu(event, panel = null) {
  if (working.value || !panel) return
  if (event.target?.closest?.('button, input, textarea, select, a')) return

  syncClipboardsFromStorage()
  stopBoardDrag()
  resetPanelDragState()
  resetDeviceDragState()

  const menuHeight = panelContextMenuHeight('panel')
  const maxX = Math.max(
    PANEL_CONTEXT_MENU_MARGIN,
    window.innerWidth - PANEL_CONTEXT_MENU_WIDTH - PANEL_CONTEXT_MENU_MARGIN
  )
  const maxY = Math.max(
    PANEL_CONTEXT_MENU_MARGIN,
    window.innerHeight - menuHeight - PANEL_CONTEXT_MENU_MARGIN
  )

  panelContextMenu.kind = 'panel'
  panelContextMenu.entityId = panel.id
  panelContextMenu.panelId = panel?.id || null
  panelContextMenu.panelName = panel?.name || ''
  panelContextMenu.deviceId = null
  panelContextMenu.deviceName = ''
  panelContextMenu.notificationsMuted = areNotificationsMuted(panel?.devices || [])
  panelContextMenu.allCritical = Array.isArray(panel?.devices) && panel.devices.length > 0 && panel.devices.every(d => d.is_critical === true)
  panelContextMenu.deviceCount = Array.isArray(panel?.devices) ? panel.devices.length : 0
  panelContextMenu.x = Math.min(Math.max(event.clientX, PANEL_CONTEXT_MENU_MARGIN), maxX)
  panelContextMenu.y = Math.min(Math.max(event.clientY, PANEL_CONTEXT_MENU_MARGIN), maxY)
  panelContextMenu.visible = true
}

function openDeviceContextMenu(event, panel, device) {
  if (working.value || !device) return
  if (event.target?.closest?.('button, input, textarea, select, a')) return

  syncClipboardsFromStorage()
  stopBoardDrag()
  resetPanelDragState()
  resetDeviceDragState()

  const menuHeight = panelContextMenuHeight('device')
  const maxX = Math.max(
    PANEL_CONTEXT_MENU_MARGIN,
    window.innerWidth - PANEL_CONTEXT_MENU_WIDTH - PANEL_CONTEXT_MENU_MARGIN
  )
  const maxY = Math.max(
    PANEL_CONTEXT_MENU_MARGIN,
    window.innerHeight - menuHeight - PANEL_CONTEXT_MENU_MARGIN
  )

  panelContextMenu.kind = 'device'
  panelContextMenu.entityId = device.id
  panelContextMenu.panelId = panel?.id || null
  panelContextMenu.panelName = panel?.name || ''
  panelContextMenu.deviceId = device.id
  panelContextMenu.deviceName = device.name || ''
  panelContextMenu.notificationsMuted = device.notifications_muted === true
  panelContextMenu.deviceCount = 1
  panelContextMenu.x = Math.min(Math.max(event.clientX, PANEL_CONTEXT_MENU_MARGIN), maxX)
  panelContextMenu.y = Math.min(Math.max(event.clientY, PANEL_CONTEXT_MENU_MARGIN), maxY)
  panelContextMenu.visible = true
}

function copyPanelFromContextMenu() {
  if (!panelContextMenu.panelId || !currentDashboard.value) {
    closePanelContextMenu()
    return
  }

  panelClipboard.value = {
    panelId: panelContextMenu.panelId,
    panelName: panelContextMenu.panelName,
    dashboardId: dashboardId.value,
    dashboardName: currentDashboard.value.name,
  }
  savePanelClipboard()
  closePanelContextMenu()
}

function copyDeviceFromContextMenu() {
  if (!panelContextMenu.panelId || !panelContextMenu.deviceId || !currentDashboard.value) {
    closePanelContextMenu()
    return
  }

  const device = findDevice(panelContextMenu.panelId, panelContextMenu.deviceId)
  if (!device?.ip) {
    actionError.value = 'לא ניתן להעתיק מכשיר ללא כתובת IP.'
    closePanelContextMenu()
    return
  }

  deviceClipboard.value = {
    deviceId: device.id,
    deviceName: String(device.name || device.ip || '').trim(),
    ip: String(device.ip || '').trim(),
    type: normalizeDeviceType(device.type),
    isCritical: Boolean(device.is_critical),
    notificationsMuted: device.notifications_muted === true,
    notificationsMutedAlways: device.notifications_muted_always === true,
    notificationsMutedUntil: typeof device.notifications_muted_until === 'string'
      ? device.notifications_muted_until
      : '',
    panelId: panelContextMenu.panelId,
    panelName: panelContextMenu.panelName,
    dashboardId: dashboardId.value,
    dashboardName: currentDashboard.value.name,
  }
  saveDeviceClipboard()
  closePanelContextMenu()
}

function requestPanelPaste() {
  if (!panelClipboard.value || !currentDashboard.value) {
    closePanelContextMenu()
    return
  }

  pendingPanelCopy.value = {
    sourcePanelId: panelClipboard.value.panelId,
    panelName: panelClipboard.value.panelName,
    sourceDashboardId: panelClipboard.value.dashboardId,
    sourceDashboardName: panelClipboard.value.dashboardName || '',
    targetDashboardId: dashboardId.value,
    targetDashboardName: currentDashboard.value.name,
  }
  closePanelContextMenu()
}

function requestDevicePaste() {
  syncClipboardsFromStorage()
  if (!hasDeviceClipboard.value || !panelContextMenu.panelId || !currentDashboard.value) {
    closePanelContextMenu()
    return
  }

  pendingDevicePaste.value = {
    panelId: panelContextMenu.panelId,
    targetPanelName: panelContextMenu.panelName,
    targetDashboardName: currentDashboard.value.name,
    sourceDeviceName: deviceClipboard.value.deviceName,
    sourcePanelName: deviceClipboard.value.panelName || '',
    sourceDashboardName: deviceClipboard.value.dashboardName || '',
  }
  closePanelContextMenu()
}

async function toggleNotificationsFromContextMenu() {
  const kind = panelContextMenu.kind
  const entityId = panelContextMenu.entityId
  const isMuted = panelContextMenu.notificationsMuted
  const deviceCount = panelContextMenu.deviceCount
  const subjectName = kind === 'dashboard'
    ? (currentDashboard.value?.name || '')
    : kind === 'panel'
      ? panelContextMenu.panelName
      : panelContextMenu.deviceName
  if (!entityId || deviceCount === 0) return

  closePanelContextMenu()

  if (!isMuted) {
    notificationPromptState.value = {
      kind,
      entityId,
      name: subjectName,
    }
    return
  }

  const ok = await updateNotificationsForEntity(kind, entityId, {
    notifications_muted: false,
  })
  if (!ok) return
  await refreshDashboard()
}

async function toggleCriticalFromContextMenu() {
  const panelId = panelContextMenu.panelId
  const isCritical = !panelContextMenu.allCritical
  if (!panelId || panelContextMenu.deviceCount === 0) return
  closePanelContextMenu()
  const ok = await runMutation((signal) =>
    apiService.updatePanelCritical(panelId, { is_critical: isCritical }, { signal })
  )
  if (!ok) return
  await refreshDashboard()
}

async function confirmNotificationSnooze(mode) {
  const prompt = notificationPromptState.value
  if (!prompt) return

  const ok = await updateNotificationsForEntity(
    prompt.kind,
    prompt.entityId,
    buildNotificationMutePayload(mode)
  )
  if (!ok) return

  notificationPromptState.value = null
  await refreshDashboard()
}

function updateNotificationsForEntity(kind, entityId, payload) {
  switch (kind) {
    case 'dashboard':
      return runMutation((signal) => apiService.updateDashboardNotifications(entityId, payload, { signal }))
    case 'panel':
      return runMutation((signal) => apiService.updatePanelNotifications(entityId, payload, { signal }))
    case 'device':
      return runMutation((signal) => apiService.updateDeviceNotifications(entityId, payload, { signal }))
    default:
      return Promise.resolve(false)
  }
}

function cancelPanelCopy() {
  if (working.value) return
  pendingPanelCopy.value = null
}

function cancelDevicePaste() {
  if (working.value) return
  pendingDevicePaste.value = null
}

async function confirmPanelCopy() {
  if (!pendingPanelCopy.value) return

  const copyRef = pendingPanelCopy.value
  let copiedPanelId = null
  const ok = await runMutation(async (signal) => {
    const resp = await apiService.copyPanel(copyRef.sourcePanelId, { target_dashboard_id: copyRef.targetDashboardId }, { signal })
    copiedPanelId = resp.data?.id ?? null
  })
  if (!ok) return
  pendingPanelCopy.value = null
  if (copiedPanelId) pushUndo(`העתקת פאנל "${copyRef.panelName}"`, () => apiService.deletePanel(copiedPanelId))
  await refreshDashboard()
}

function copiedDeviceNotificationsPayload(clipboard) {
  if (!clipboard?.notificationsMuted) return null

  if (clipboard.notificationsMutedAlways) {
    return { notifications_muted: true }
  }

  const mutedUntil = String(clipboard.notificationsMutedUntil || '').trim()
  if (mutedUntil) {
    const mutedUntilDate = new Date(mutedUntil)
    if (!Number.isNaN(mutedUntilDate.getTime()) && mutedUntilDate.getTime() > Date.now()) {
      return {
        notifications_muted: true,
        notifications_muted_until: mutedUntilDate.toISOString(),
      }
    }
  }

  return { notifications_muted: true }
}

async function confirmDevicePaste() {
  if (!pendingDevicePaste.value || !deviceClipboard.value) return

  const clipboard = deviceClipboard.value
  const notificationsPayload = copiedDeviceNotificationsPayload(clipboard)

  let pastedDeviceId = null
  const ok = await runMutation(async (signal) => {
    const createResponse = await apiService.createDevice({
      panel_id: pendingDevicePaste.value.panelId,
      name: clipboard.deviceName,
      ip: clipboard.ip,
      type: normalizeDeviceType(clipboard.type),
      is_critical: Boolean(clipboard.isCritical),
      ...(clipboard.panelId != null ? {
        copied_from_device_id: clipboard.deviceId || undefined,
        copied_from_panel_id: clipboard.panelId,
        copied_from_panel_name: clipboard.panelName || '',
        copied_from_dashboard_id: clipboard.dashboardId || undefined,
        copied_from_dashboard_name: clipboard.dashboardName || '',
      } : {}),
    }, { signal })

    pastedDeviceId = createResponse.data?.id ?? null
    if (notificationsPayload && pastedDeviceId) {
      await apiService.updateDeviceNotifications(pastedDeviceId, notificationsPayload, { signal })
    }
  })
  if (!ok) return

  pendingDevicePaste.value = null
  if (pastedDeviceId) pushUndo(`הדבקת מכשיר "${clipboard.deviceName}"`, () => apiService.deleteDevice(pastedDeviceId))
  await refreshDashboard()
}

function showLastUpInfo(device) {
  const status = normalizeStatus(device)
  return status === 'DOWN' || status === 'FLICKERING'
}

function showLastDownInfo(device) {
  const status = normalizeStatus(device)
  return status === 'UP' || status === 'FLICKERING'
}

function showLastTransitionInfo(device) {
  return showLastUpInfo(device) || showLastDownInfo(device)
}

function extractError(err, fallback) {
  return err?.response?.data?.error || err?.response?.data?.message || fallback
}

function snapshotBoardScrollState() {
  const board = boardRef.value
  if (!board) {
    return {
      boardLeft: 0,
      boardTop: 0,
      panelScrollTops: {},
    }
  }

  const panelScrollTops = {}
  board.querySelectorAll('.panel-devices-scrollable[data-panel-id]').forEach((panelDevicesEl) => {
    const panelId = panelDevicesEl.dataset.panelId
    if (panelId) {
      panelScrollTops[panelId] = panelDevicesEl.scrollTop
    }
  })

  return {
    boardLeft: board.scrollLeft,
    boardTop: board.scrollTop,
    panelScrollTops,
  }
}

function restoreBoardScrollState(scrollState) {
  const board = boardRef.value
  if (!board || !scrollState) return

  board.scrollLeft = scrollState.boardLeft
  board.scrollTop = scrollState.boardTop

  Object.entries(scrollState.panelScrollTops || {}).forEach(([panelId, scrollTop]) => {
    const panelDevicesEl = board.querySelector(`.panel-devices-scrollable[data-panel-id="${panelId}"]`)
    if (panelDevicesEl) {
      panelDevicesEl.scrollTop = scrollTop
    }
  })
}

function _applyMinimizedPanels(panelIds) {
  const existingPanelIds = new Set((panels.value || []).map(panel => panel.id))
  const nextMinimizedPanels = new Set()
  for (const panelId of panelIds) {
    if (existingPanelIds.has(panelId)) nextMinimizedPanels.add(panelId)
  }
  minimizedPanels.value = nextMinimizedPanels
}

function _applyMultiRowPanels(panelIds) {
  const existingPanelIds = new Set((panels.value || []).map(panel => panel.id))
  const nextMultiRowPanels = new Set()
  for (const panelId of panelIds) {
    if (existingPanelIds.has(panelId) && !minimizedPanels.value.has(panelId)) {
      nextMultiRowPanels.add(panelId)
    }
  }
  multiRowPanels.value = nextMultiRowPanels
}

function loadMinimizedPanelsState() {
  if (typeof window === 'undefined') return
  let stored = []
  try {
    stored = JSON.parse(window.localStorage.getItem(minimizedPanelsStorageKey.value) || '[]')
  } catch { stored = [] }
  _applyMinimizedPanels(stored)
  saveMinimizedPanelsState()
}

function saveMinimizedPanelsState() {
  if (typeof window === 'undefined') return
  // Never persist while viewing history — the on-screen set is reconciled
  // against the historical panels and would corrupt the live preference.
  if (isHistoricalMode.value) return
  window.localStorage.setItem(
    minimizedPanelsStorageKey.value,
    JSON.stringify(Array.from(minimizedPanels.value))
  )
}

function loadMultiRowPanelsState() {
  if (typeof window === 'undefined') return
  let stored = []
  try {
    stored = JSON.parse(window.localStorage.getItem(multiRowPanelsStorageKey.value) || '[]')
  } catch { stored = [] }
  _applyMultiRowPanels(stored)
  saveMultiRowPanelsState()
}

function saveMultiRowPanelsState() {
  if (typeof window === 'undefined') return
  // Never persist while viewing history — see saveMinimizedPanelsState().
  if (isHistoricalMode.value) return
  window.localStorage.setItem(
    multiRowPanelsStorageKey.value,
    JSON.stringify(Array.from(multiRowPanels.value))
  )
}

function loadExpandedAllPanelsState() {
  if (typeof window === 'undefined') return
  let stored = []
  try {
    stored = JSON.parse(window.localStorage.getItem(expandedAllPanelsStorageKey.value) || '[]')
  } catch { stored = [] }
  const existingPanelIds = new Set((panels.value || []).map(p => p.id))
  const next = new Set()
  for (const panelId of stored) {
    if (existingPanelIds.has(panelId)) next.add(panelId)
  }
  expandedAllPanels.value = next
  saveExpandedAllPanelsState()
}

function saveExpandedAllPanelsState() {
  if (typeof window === 'undefined') return
  if (isHistoricalMode.value) return
  window.localStorage.setItem(
    expandedAllPanelsStorageKey.value,
    JSON.stringify(Array.from(expandedAllPanels.value))
  )
}

function loadPanelSortModes() {
  if (typeof window === 'undefined') return
  try {
    const stored = JSON.parse(window.localStorage.getItem(panelSortStorageKey.value) || '{}')
    const map = new Map()
    for (const [key, value] of Object.entries(stored)) {
      const panelId = Number(key)
      if (Number.isFinite(panelId) && (value === 'status' || value === 'name' || value === 'critical' || value === 'dateAdded')) {
        map.set(panelId, value)
      }
    }
    panelSortModes.value = map
  } catch {
    panelSortModes.value = new Map()
  }
}

function savePanelSortModes() {
  if (typeof window === 'undefined') return
  const obj = {}
  for (const [key, value] of panelSortModes.value.entries()) {
    obj[key] = value
  }
  window.localStorage.setItem(panelSortStorageKey.value, JSON.stringify(obj))
}

function loadHiddenFiltersState() {
  if (typeof window === 'undefined') return
  let stored = []
  try {
    stored = JSON.parse(window.localStorage.getItem(hideFiltersStorageKey.value) || '[]')
  } catch { stored = [] }
  hiddenFilters.value = new Set(
    Array.isArray(stored) ? stored.filter(k => VALID_HIDE_FILTER_KEYS.has(k)) : []
  )
}

function saveHiddenFiltersState() {
  if (typeof window === 'undefined') return
  window.localStorage.setItem(
    hideFiltersStorageKey.value,
    JSON.stringify(Array.from(hiddenFilters.value))
  )
}

function toggleHiddenFilter(key) {
  const next = new Set(hiddenFilters.value)
  if (next.has(key)) {
    next.delete(key)
  } else {
    next.add(key)
  }
  hiddenFilters.value = next
  saveHiddenFiltersState()
}

function clearHiddenFilters() {
  hiddenFilters.value = new Set()
  saveHiddenFiltersState()
}

function loadPanelOrderModeState() {
  if (typeof window === 'undefined') return
  const stored = window.localStorage.getItem(panelOrderStorageKey.value)
  panelOrderMode.value = VALID_PANEL_ORDER_MODES.has(stored) ? stored : 'default'
}

function savePanelOrderModeState() {
  if (typeof window === 'undefined') return
  window.localStorage.setItem(panelOrderStorageKey.value, panelOrderMode.value)
}

function setPanelOrderMode(mode) {
  if (!VALID_PANEL_ORDER_MODES.has(mode)) return
  panelOrderMode.value = mode
  savePanelOrderModeState()
}

function activeDeviceCountForPanel(panel) {
  return (panel.devices || []).filter(d => normalizeStatus(d) === 'UP').length
}

const STATUS_SORT_ORDER = { UP: 0, FLICKERING: 1, UNKNOWN: 2, DOWN: 3 }

function deviceIsVisible(device) {
  const f = hiddenFilters.value
  if (!f.size) return true
  const status = normalizeStatus(device)
  if (f.has(status)) return false
  if (f.has('critical') && device.is_critical) return false
  if (f.has('non-critical') && !device.is_critical) return false
  if (f.has('muted') && device.notifications_muted) return false
  if (f.has('non-muted') && !device.notifications_muted) return false
  return true
}

function filteredDevicesForPanel(panel) {
  const devs = panel.devices || []
  if (!hiddenFilters.value.size) return devs
  return devs.filter(deviceIsVisible)
}

function computeSortedDevicesForPanel(panel) {
  const devs = filteredDevicesForPanel(panel)
  const mode = panelSortModes.value.get(panel.id) || 'default'
  if (mode === 'default') return devs
  const sorted = [...devs]
  if (mode === 'status') {
    sorted.sort((a, b) =>
      (STATUS_SORT_ORDER[normalizeStatus(a)] ?? 2) - (STATUS_SORT_ORDER[normalizeStatus(b)] ?? 2)
    )
  } else if (mode === 'name') {
    sorted.sort((a, b) => (a.name || '').localeCompare(b.name || '', 'he', { sensitivity: 'base' }))
  } else if (mode === 'critical') {
    sorted.sort((a, b) => (b.is_critical ? 1 : 0) - (a.is_critical ? 1 : 0))
  } else if (mode === 'dateAdded') {
    // The API doesn't expose a device creation timestamp, but device ids are
    // assigned sequentially at creation (Postgres BIGSERIAL), so ascending id
    // order is equivalent to oldest-added-first.
    sorted.sort((a, b) => (a.id ?? 0) - (b.id ?? 0))
  }
  return sorted
}

// sortedDevicesForPanel is read up to 3x per panel per render (device list +
// select-all checked/indeterminate state), each re-filtering and re-sorting
// that panel's devices from scratch. Cache the per-panel result in a computed
// so it's Vue-tracked (recomputes only when a panel's devices, hiddenFilters,
// or panelSortModes actually change) instead of redone on every render.
const sortedDevicesByPanelId = computed(() => {
  const map = new Map()
  for (const { panel } of panelPlacements.value) {
    map.set(panel.id, computeSortedDevicesForPanel(panel))
  }
  return map
})

function sortedDevicesForPanel(panel) {
  return sortedDevicesByPanelId.value.get(panel.id) || computeSortedDevicesForPanel(panel)
}

function togglePanelSortMode(panelId, mode) {
  const nextMap = new Map(panelSortModes.value)
  if (nextMap.get(panelId) === mode) {
    nextMap.delete(panelId)
  } else {
    nextMap.set(panelId, mode)
  }
  panelSortModes.value = nextMap
  savePanelSortModes()
  closePanelContextMenu()
}

// Fetch stored preferences from the backend and merge them with the current
// localStorage state.  Runs once after the dashboard loads.  Failures are
// silent — localStorage is the fallback for shared/anonymous viewers.
async function fetchAndApplyBackendPreferences(dashId) {
  try {
    const resp = await apiService.getPanelPreferences(dashId)
    const serverPrefs = resp.data?.panel_preferences
    if (!Array.isArray(serverPrefs) || serverPrefs.length === 0) return

    const minimizedIds = serverPrefs.filter(p => p.minimized).map(p => p.panel_id)
    const multiRowIds  = serverPrefs.filter(p => p.multi_row).map(p => p.panel_id)

    _applyMinimizedPanels(minimizedIds)
    _applyMultiRowPanels(multiRowIds)

    // Sync the reconciled state back to localStorage so next load is fast.
    saveMinimizedPanelsState()
    saveMultiRowPanelsState()
  } catch {
    // Network unavailable or user has no backend preferences; localStorage takes over.
  }
}

// Persist the current panel state to the backend after a toggle.
// Fire-and-forget: failures are swallowed — the localStorage copy is authoritative.
function persistPreferencesToBackend(dashId) {
  const currentPanels = panels.value || []
  const prefs = currentPanels.map(panel => ({
    panel_id: panel.id,
    minimized: minimizedPanels.value.has(panel.id),
    multi_row: multiRowPanels.value.has(panel.id),
  }))
  apiService.setPanelPreferences(dashId, { panel_preferences: prefs }).catch(() => {})
}

function clearTimelineDebounce() {
  if (!timelineDebounceTimer) return
  clearTimeout(timelineDebounceTimer)
  timelineDebounceTimer = null
}

function syncTimelineToLiveNow() {
  const nextEnd = floorToMinuteMs()
  timelineEndMs.value = nextEnd
  timelineStartMs.value = nextEnd - TIMELINE_RANGE_MS
  if (timelineLive.value) {
    timelineSelectedMs.value = nextEnd
  } else {
    timelineSelectedMs.value = Math.min(Math.max(timelineSelectedMs.value, timelineStartMs.value), timelineEndMs.value)
  }
}

function enterHistoricalMode() {
  if (!timelineLive.value) return
  timelineLive.value = false
  stopDashboardRefreshInterval()
  requests.abort('load')
  websocketService.unsubscribeFromDashboard(dashboardId.value)
}

function stopDashboardRefreshInterval() {
  if (!reconcileInterval.value) return
  clearInterval(reconcileInterval.value)
  reconcileInterval.value = null
}

function startDashboardRefreshInterval(targetDashboardId = dashboardId.value) {
  stopDashboardRefreshInterval()
  if (isHistoricalMode.value) return
  if (!Number.isFinite(targetDashboardId)) return

  reconcileInterval.value = setInterval(() => {
    refreshDashboard(targetDashboardId)
  }, DASHBOARD_REFRESH_INTERVAL_MS)
}

async function fetchHistoricalSnapshot(selectedMs = timelineSelectedMs.value) {
  const targetDashboardId = dashboardId.value
  const snapshotMs = Number(selectedMs)
  if (!Number.isFinite(targetDashboardId) || !Number.isFinite(snapshotMs)) return
  if (snapshotMs >= timelineEndMs.value) {
    await backToLive()
    return
  }

  clearTimelineDebounce()
  enterHistoricalMode()
  timelineSelectedMs.value = Math.min(Math.max(snapshotMs, timelineStartMs.value), timelineEndMs.value)
  const controller = requests.begin('snapshot')
  closePanelContextMenu()
  actionError.value = null
  timelineLoading.value = true
  const scrollState = snapshotBoardScrollState()

  try {
    await dashboardStore.fetchDashboardSnapshotById(
      targetDashboardId,
      new Date(timelineSelectedMs.value).toISOString(),
      { silent: Boolean(currentDashboard.value), signal: controller.signal }
    )
    if (!requests.isCurrent('snapshot', controller) || dashboardId.value !== targetDashboardId) return
    // Historical mode keeps the user's *current* collapse / multi-row view: the
    // in-memory sets already hold the live state, and rendering only tests
    // membership for the panels actually present, so leave them untouched. Do NOT
    // call loadMinimized/MultiRowPanelsState() here — they read localStorage,
    // reconcile against the historical panel set, and persist the pruned result,
    // permanently corrupting the live preferences while scrubbing. (Re-deriving
    // from the reactive set would also degrade it across successive scrubs.)
    // Sort mode, hidden filters, and panel order are read-only loads, so they stay.
    loadPanelSortModes()
    loadHiddenFiltersState()
    loadPanelOrderModeState()
    await nextTick()
    if (!requests.isCurrent('snapshot', controller) || dashboardId.value !== targetDashboardId) return
    syncBoardViewportHeight()
    syncExpandedCardHeight()
    restoreBoardScrollState(scrollState)
    lastUpdated.value = formatTime24(new Date(timelineSelectedMs.value))
  } catch (err) {
    if (isAbortError(err)) return
    if (err?.response?.status === 404) {
      router.push('/dashboard')
      return
    }
    if (requests.isCurrent('snapshot', controller)) {
      actionError.value = extractError(err, 'שגיאה בטעינת תמונת לוח הבקרה')
    }
  } finally {
    if (requests.isCurrent('snapshot', controller)) {
      timelineLoading.value = false
    }
    requests.clear('snapshot', controller)
  }
}

function scheduleHistoricalSnapshot(selectedMs) {
  clearTimelineDebounce()
  requests.abort('snapshot')
  timelineLoading.value = false
  timelineDebounceTimer = setTimeout(() => {
    timelineDebounceTimer = null
    fetchHistoricalSnapshot(selectedMs)
  }, TIMELINE_DEBOUNCE_MS)
}

function onTimelineInput(event) {
  const nextMs = Number(event?.target?.value)
  if (!Number.isFinite(nextMs)) return
  timelineSelectedMs.value = nextMs
  if (nextMs >= timelineEndMs.value) {
    backToLive()
    return
  }
  enterHistoricalMode()
  scheduleHistoricalSnapshot(nextMs)
}

function onTimelineCommit() {
  if (timelineLive.value) return
  // Only act if the debounce is still pending. If it already fired, a fetch is
  // already in-progress (or completed) — let it finish rather than aborting it.
  if (timelineDebounceTimer === null) return
  clearTimelineDebounce()
  fetchHistoricalSnapshot(timelineSelectedMs.value)
}

async function backToLive() {
  if (timelineLive.value && !timelineLoading.value) return
  const targetDashboardId = dashboardId.value
  clearTimelineDebounce()
  timelineLive.value = true
  timelineLoading.value = false
  syncTimelineToLiveNow()
  requests.abort('snapshot')
  await refreshDashboard(targetDashboardId)
  if (!isViewActive || dashboardId.value !== targetDashboardId) return
  startDashboardRefreshInterval(targetDashboardId)
}

async function refreshDashboard(targetDashboardId = dashboardId.value) {
  if (!Number.isFinite(targetDashboardId)) return
  if (isHistoricalMode.value) {
    await fetchHistoricalSnapshot(timelineSelectedMs.value)
    return
  }

  requests.abort('snapshot')
  syncTimelineToLiveNow()
  const controller = requests.begin('load')
  closePanelContextMenu()
  actionError.value = null
  const scrollState = snapshotBoardScrollState()
  const silentRefresh = Boolean(currentDashboard.value)
  try {
    await dashboardStore.fetchDashboardById(targetDashboardId, { silent: silentRefresh, signal: controller.signal })
    if (!requests.isCurrent('load', controller) || dashboardId.value !== targetDashboardId) return
    loadMinimizedPanelsState()
    loadMultiRowPanelsState()
    loadExpandedAllPanelsState()
    loadPanelSortModes()
    loadHiddenFiltersState()
    loadPanelOrderModeState()
    fetchAndApplyBackendPreferences(targetDashboardId)
    websocketService.subscribeToDashboard(targetDashboardId)
    await nextTick()
    if (!requests.isCurrent('load', controller) || dashboardId.value !== targetDashboardId) return
    syncBoardViewportHeight()
    syncExpandedCardHeight()
    restoreBoardScrollState(scrollState)
    syncTimelineToLiveNow()
    lastUpdated.value = formatTime24(new Date())
  } catch (err) {
    if (err?.response?.status === 404) {
      router.push('/dashboard')
    }
  } finally {
    requests.clear('load', controller)
  }
}

function viewDeviceDetails(deviceId) {
  router.push(`/device/${deviceId}`)
}

function openShareDialog(entityType, entityId) {
  closePanelContextMenu()
  shareDialogState.value = { entityType, entityId }
}

function closeShareDialog() {
  shareDialogState.value = null
}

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

function deviceTypeText(device) {
  const compact = String(device?.type || 'Router').trim().toLowerCase().replace(/\s+/g, '')
  const key = compact === 'enddevice' ? 'endDevice' : compact
  return t(`device.types.${key}`)
}

function openDashboardDialog() {
  if (!currentDashboard.value) return
  actionError.value = null
  dashboardFormState.value = {
    id: currentDashboard.value.id,
    originalName: currentDashboard.value.name,
    name: currentDashboard.value.name,
  }
}

function closeDashboardDialog() {
  if (working.value) return
  actionError.value = null
  dashboardFormState.value = null
}

async function submitDashboardDialog() {
  const state = dashboardFormState.value
  if (!state) return
  const trimmedName = state.name?.trim()
  if (!trimmedName) return
  if (trimmedName === state.originalName) {
    closeDashboardDialog()
    return
  }

  const { id: dashId, originalName } = state
  const ok = await runMutation((signal) => apiService.updateDashboard(dashId, { name: trimmedName }, { signal }))
  if (!ok) return
  dashboardFormState.value = null
  pushUndo(`שינוי שם לוח "${trimmedName}"`, () => apiService.updateDashboard(dashId, { name: originalName }))
  await refreshDashboard()
}

function openCreatePanelDialog() {
  actionError.value = null
  panelFormState.value = {
    mode: 'create',
    dashboardId: dashboardId.value,
    names: [''],
  }
}

function openPanelDialog(panel) {
  actionError.value = null
  panelFormState.value = {
    mode: 'edit',
    id: panel.id,
    originalName: panel.name,
    name: panel.name,
    originalNote: panel.note || '',
    note: panel.note || '',
  }
}

function closePanelDialog() {
  if (working.value) return
  actionError.value = null
  panelFormState.value = null
}

function addPanelName() {
  panelFormState.value?.names?.push('')
}

// ── Panel selection mode (multi-panel bulk actions) ──────────────────────────

async function togglePanelSelectionMode() {
  if (panelSelectionMode.value) {
    exitPanelSelectionMode()
  } else {
    panelSelectionMode.value = true
    selectedPanelIds.value = new Set()
    panelBulkTargetDashboardId.value = ''
    try {
      const resp = await apiService.getDashboards()
      panelBulkDashboards.value = Array.isArray(resp.data) ? resp.data : []
    } catch {
      panelBulkDashboards.value = []
    }
  }
}

function exitPanelSelectionMode() {
  panelSelectionMode.value = false
  selectedPanelIds.value = new Set()
  panelBulkTargetDashboardId.value = ''
  panelBulkDashboards.value = []
}

function togglePanelSelection(panelId) {
  const next = new Set(selectedPanelIds.value)
  if (next.has(panelId)) next.delete(panelId)
  else next.add(panelId)
  selectedPanelIds.value = next
}

function toggleSelectAllPanels() {
  const ids = panels.value.map(p => p.id)
  const allSelected = ids.every(id => selectedPanelIds.value.has(id))
  const next = new Set(selectedPanelIds.value)
  if (allSelected) ids.forEach(id => next.delete(id))
  else ids.forEach(id => next.add(id))
  selectedPanelIds.value = next
}

async function executeBulkDeletePanels() {
  if (selectedPanelIds.value.size === 0 || panelBulkWorking.value) return
  const panelSnapshots = panels.value
    .filter(p => selectedPanelIds.value.has(p.id))
    .map(p => ({ name: p.name, dashboardId: dashboardId.value, devices: (p.devices || []).map(d => ({ name: d.name, ip: d.ip, type: d.type, is_critical: d.is_critical })) }))
  panelBulkWorking.value = true
  actionError.value = null
  try {
    await apiService.bulkDeletePanels([...selectedPanelIds.value])
    exitPanelSelectionMode()
    pushUndo(`מחיקת ${panelSnapshots.length} פאנלים`, async () => {
      for (const panel of panelSnapshots) {
        const resp = await apiService.createPanel({ dashboard_id: panel.dashboardId, name: panel.name })
        const newId = resp.data?.id
        if (newId) for (const d of panel.devices) await apiService.createDevice({ panel_id: newId, ...d })
      }
    })
    await refreshDashboard()
  } catch {
    actionError.value = 'שגיאה במחיקת הפאנלים הנבחרים'
  } finally {
    panelBulkWorking.value = false
  }
}

async function executeBulkMovePanels() {
  if (!panelBulkTargetDashboardId.value || selectedPanelIds.value.size === 0 || panelBulkWorking.value) return
  const movedPanelIds = [...selectedPanelIds.value]
  const fromDashId = dashboardId.value
  const toDashId = Number(panelBulkTargetDashboardId.value)
  panelBulkWorking.value = true
  actionError.value = null
  try {
    await apiService.bulkMovePanels(movedPanelIds, toDashId)
    exitPanelSelectionMode()
    pushUndo(`העברת ${movedPanelIds.length} פאנלים`, () => apiService.bulkMovePanels(movedPanelIds, fromDashId))
    await refreshDashboard()
  } catch {
    actionError.value = 'שגיאה בהעברת הפאנלים הנבחרים'
  } finally {
    panelBulkWorking.value = false
  }
}

async function executeBulkCopyPanels() {
  if (!panelBulkTargetDashboardId.value || selectedPanelIds.value.size === 0 || panelBulkWorking.value) return
  panelBulkWorking.value = true
  actionError.value = null
  const targetId = Number(panelBulkTargetDashboardId.value)
  try {
    const newPanelIds = []
    for (const panelId of selectedPanelIds.value) {
      const resp = await apiService.copyPanel(panelId, { target_dashboard_id: targetId })
      if (resp.data?.id) newPanelIds.push(resp.data.id)
    }
    exitPanelSelectionMode()
    if (newPanelIds.length) pushUndo(`העתקת ${newPanelIds.length} פאנלים`, () => apiService.bulkDeletePanels(newPanelIds))
    await refreshDashboard()
  } catch {
    actionError.value = 'שגיאה בהעתקת הפאנלים הנבחרים'
  } finally {
    panelBulkWorking.value = false
  }
}

// ── Panel edit mode (bulk multi-select) ──────────────────────────────────────

async function togglePanelEditMode(panelId) {
  if (editingPanelId.value === panelId) {
    exitPanelEditMode()
  } else {
    editingPanelId.value = panelId
    selectedDeviceIds.value = new Set()
    bulkMoveDashboardId.value = String(dashboardId.value ?? '')
    bulkMoveTargetPanelId.value = ''
    bulkTypeValue.value = ''
    try {
      const resp = await apiService.getPanels()
      allPanels.value = Array.isArray(resp.data) ? resp.data : []
    } catch {
      allPanels.value = []
    }
  }
}

function exitPanelEditMode() {
  editingPanelId.value = null
  selectedDeviceIds.value = new Set()
  bulkMoveDashboardId.value = ''
  bulkMoveTargetPanelId.value = ''
  bulkTypeValue.value = ''
  allPanels.value = []
}

function onBulkMoveDashboardChange() {
  bulkMoveTargetPanelId.value = ''
}


function toggleDeviceSelection(deviceId) {
  const next = new Set(selectedDeviceIds.value)
  if (next.has(deviceId)) {
    next.delete(deviceId)
  } else {
    next.add(deviceId)
  }
  selectedDeviceIds.value = next
}

function toggleSelectAll(panelDevices) {
  const ids = panelDevices.map(d => d.id)
  const allSelected = ids.every(id => selectedDeviceIds.value.has(id))
  const next = new Set(selectedDeviceIds.value)
  if (allSelected) {
    ids.forEach(id => next.delete(id))
  } else {
    ids.forEach(id => next.add(id))
  }
  selectedDeviceIds.value = next
}

function allPanelsFallback() {
  return allPanels.value.length > 0
    ? allPanels.value
    : panels.value.map(p => ({ id: p.id, name: p.name, dashboard_id: currentDashboard.value?.id, dashboard_name: currentDashboard.value?.name || '' }))
}

function bulkMoveDashboards() {
  const seen = new Map()
  for (const p of allPanelsFallback()) {
    if (!seen.has(p.dashboard_id)) {
      seen.set(p.dashboard_id, p.dashboard_name)
    }
  }
  return [...seen.entries()].map(([id, name]) => ({ id: String(id), name }))
}

function bulkMovePanelsForDashboard(excludePanelId) {
  return allPanelsFallback().filter(
    p => String(p.dashboard_id) === bulkMoveDashboardId.value && p.id !== excludePanelId
  )
}

async function executeBulkDelete() {
  if (selectedDeviceIds.value.size === 0 || bulkWorking.value) return
  const deviceSnapshots = []
  for (const p of panels.value) {
    for (const d of (p.devices || [])) {
      if (selectedDeviceIds.value.has(d.id)) {
        deviceSnapshots.push({ name: d.name, ip: d.ip, type: d.type, is_critical: d.is_critical, panel_id: p.id })
      }
    }
  }
  bulkWorking.value = true
  actionError.value = null
  try {
    await apiService.bulkDeleteDevices([...selectedDeviceIds.value])
    exitPanelEditMode()
    pushUndo(`מחיקת ${deviceSnapshots.length} מכשירים`, async () => {
      for (const d of deviceSnapshots) await apiService.createDevice({ panel_id: d.panel_id, name: d.name, ip: d.ip, type: d.type, is_critical: d.is_critical })
    })
    await refreshDashboard()
  } catch {
    actionError.value = 'שגיאה במחיקת המכשירים הנבחרים'
  } finally {
    bulkWorking.value = false
  }
}

function copySelectedDevices(panelId) {
  if (selectedDeviceIds.value.size === 0) return
  const panel = findPanel(panelId)
  if (!panel) return

  const entries = []
  for (const device of (panel.devices || [])) {
    if (!selectedDeviceIds.value.has(device.id)) continue
    if (!String(device.ip || '').trim()) continue
    entries.push({
      deviceId: device.id,
      deviceName: String(device.name || device.ip || '').trim(),
      ip: String(device.ip || '').trim(),
      type: normalizeDeviceType(device.type),
      isCritical: Boolean(device.is_critical),
      notificationsMuted: device.notifications_muted === true,
      notificationsMutedAlways: device.notifications_muted_always === true,
      notificationsMutedUntil: typeof device.notifications_muted_until === 'string'
        ? device.notifications_muted_until
        : '',
      panelId,
      panelName: panel.name,
      dashboardId: dashboardId.value,
      dashboardName: currentDashboard.value?.name || '',
    })
  }

  if (entries.length === 0) {
    actionError.value = 'לא ניתן להעתיק מכשירים ללא כתובת IP.'
    return
  }

  multiDeviceClipboard.value = entries
  saveMultiDeviceClipboard()
  exitPanelEditMode()
}

async function pasteMultiDeviceClipboard(targetPanelId) {
  syncClipboardsFromStorage()
  if (!hasMultiDeviceClipboard.value || !targetPanelId) return
  const entries = multiDeviceClipboard.value

  bulkWorking.value = true
  actionError.value = null
  try {
    for (const clipboard of entries) {
      const notificationsPayload = copiedDeviceNotificationsPayload(clipboard)
      const createResponse = await apiService.createDevice({
        panel_id: targetPanelId,
        name: clipboard.deviceName,
        ip: clipboard.ip,
        type: normalizeDeviceType(clipboard.type),
        is_critical: Boolean(clipboard.isCritical),
        ...(clipboard.panelId != null ? {
          copied_from_device_id: clipboard.deviceId || undefined,
          copied_from_panel_id: clipboard.panelId,
          copied_from_panel_name: clipboard.panelName || '',
          copied_from_dashboard_id: clipboard.dashboardId || undefined,
          copied_from_dashboard_name: clipboard.dashboardName || '',
        } : {}),
      })
      const createdDeviceId = createResponse.data?.id
      if (notificationsPayload && createdDeviceId) {
        await apiService.updateDeviceNotifications(createdDeviceId, notificationsPayload)
      }
    }
    await refreshDashboard()
  } catch {
    actionError.value = 'שגיאה בהדבקת המכשירים'
  } finally {
    bulkWorking.value = false
  }
}

async function executeBulkMove() {
  if (!bulkMoveTargetPanelId.value || selectedDeviceIds.value.size === 0 || bulkWorking.value) return
  const movedIds = [...selectedDeviceIds.value]
  const fromPanelId = editingPanelId.value
  const targetPanelId = Number(bulkMoveTargetPanelId.value)
  bulkWorking.value = true
  actionError.value = null
  try {
    await apiService.bulkMoveDevices(movedIds, targetPanelId)
    exitPanelEditMode()
    pushUndo(`העברת ${movedIds.length} מכשירים`, () => apiService.bulkMoveDevices(movedIds, fromPanelId))
    await refreshDashboard()
  } catch {
    actionError.value = 'שגיאה בהעברת המכשירים הנבחרים'
  } finally {
    bulkWorking.value = false
  }
}

async function executeBulkType() {
  if (!bulkTypeValue.value || selectedDeviceIds.value.size === 0 || bulkWorking.value) return
  const changedIds = [...selectedDeviceIds.value]
  const newType = bulkTypeValue.value
  const previousDevices = []
  for (const p of panels.value) {
    for (const d of (p.devices || [])) {
      if (selectedDeviceIds.value.has(d.id)) {
        previousDevices.push({ id: d.id, name: d.name, ip: d.ip, type: d.type, is_critical: d.is_critical })
      }
    }
  }
  bulkWorking.value = true
  actionError.value = null
  try {
    await apiService.bulkUpdateDeviceType(changedIds, newType)
    exitPanelEditMode()
    pushUndo(`שינוי סוג ל-${changedIds.length} מכשירים`, async () => {
      for (const d of previousDevices) {
        await apiService.updateDevice(d.id, { name: d.name, ip: d.ip, type: d.type, is_critical: d.is_critical })
      }
    })
    await refreshDashboard()
  } catch {
    actionError.value = 'שגיאה בשינוי סוג המכשירים הנבחרים'
  } finally {
    bulkWorking.value = false
  }
}

function removePanelName(idx) {
  panelFormState.value?.names?.splice(idx, 1)
}

async function submitPanelDialog() {
  const state = panelFormState.value
  if (!state) return

  if (state.mode === 'create') {
    const names = (state.names || []).map(n => n?.trim()).filter(Boolean)
    if (!names.length) return
    const createdIds = []
    for (const name of names) {
      let newId = null
      const ok = await runMutation(async (signal) => {
        const resp = await apiService.createPanel({ dashboard_id: state.dashboardId, name }, { signal })
        newId = resp.data?.id ?? null
      })
      if (!ok) return
      if (newId) createdIds.push({ id: newId, name })
    }
    panelFormState.value = null
    if (createdIds.length === 1) {
      pushUndo(`הוספת פאנל "${createdIds[0].name}"`, () => apiService.deletePanel(createdIds[0].id))
    } else if (createdIds.length > 1) {
      pushUndo(`הוספת ${createdIds.length} פאנלים`, () => apiService.bulkDeletePanels(createdIds.map(d => d.id)))
    }
    await refreshDashboard()
    return
  }

  const trimmedName = state.name?.trim()
  if (!trimmedName) return
  const trimmedNote = state.note ?? ''
  const nameChanged = trimmedName !== state.originalName
  const noteChanged = trimmedNote !== state.originalNote
  if (!nameChanged && !noteChanged) {
    closePanelDialog()
    return
  }
  const { id: panelId, originalName: origPanelName } = state
  if (nameChanged) {
    const ok = await runMutation((signal) => apiService.updatePanel(panelId, { name: trimmedName }, { signal }))
    if (!ok) return
  }
  if (noteChanged) {
    const ok = await runMutation((signal) => apiService.updatePanelNote(panelId, { note: trimmedNote }, { signal }))
    if (!ok) return
  }
  panelFormState.value = null
  if (nameChanged) {
    pushUndo(`שינוי שם פאנל "${trimmedName}"`, () => apiService.updatePanel(panelId, { name: origPanelName }))
  }
  await refreshDashboard()
}

function openCreateDeviceDialog(panel) {
  actionError.value = null
  deviceFormState.value = {
    mode: 'create',
    panelId: panel.id,
    devices: [{ name: '', ip: '', type: 'Router', isCritical: false }],
  }
}

function openEditDeviceDialog(device) {
  actionError.value = null
  deviceFormState.value = {
    mode: 'edit',
    id: device.id,
    panelId: device.panel_id,
    name: device.name || '',
    ip: device.ip || '',
    type: normalizeDeviceType(device.type),
    isCritical: Boolean(device.is_critical),
    originalNote: device.note || '',
    note: device.note || '',
  }
}

function closeDeviceDialog() {
  if (working.value) return
  actionError.value = null
  deviceFormState.value = null
}

function addDevice() {
  deviceFormState.value?.devices?.push({ name: '', ip: '', type: 'Router', isCritical: false })
}

function removeDevice(idx) {
  deviceFormState.value?.devices?.splice(idx, 1)
}

function duplicateDevice(idx) {
  const devices = deviceFormState.value?.devices
  if (!devices) return
  const src = devices[idx]
  devices.splice(idx + 1, 0, { name: src.name, ip: src.ip, type: src.type, isCritical: src.isCritical })
}

function addDeviceFromContextMenu() {
  const panelId = panelContextMenu.panelId
  closePanelContextMenu()
  openCreateDeviceDialog({ id: panelId })
}

function normalizeDeviceNameKey(name) {
  return String(name || '').trim().toLowerCase()
}

function normalizeDeviceIPKey(ip) {
  return String(ip || '').trim().toLowerCase()
}

async function submitDeviceDialog() {
  const state = deviceFormState.value
  if (!state) return

  if (state.mode === 'create') {
    const devices = (state.devices || [])
      .map(d => ({
        name: d.name?.trim(),
        ip: d.ip?.trim(),
        type: normalizeDeviceType(d.type),
        is_critical: Boolean(d.isCritical),
      }))
      .filter(d => d.name && d.ip)
    if (!devices.length) return

    const panelDevices = findPanel(state.panelId)?.devices || []
    const existingNames = new Set(panelDevices.map(d => normalizeDeviceNameKey(d.name)))
    const existingIPs = new Set(panelDevices.map(d => normalizeDeviceIPKey(d.ip)))
    const seenNames = new Set()
    const seenIPs = new Set()
    for (const device of devices) {
      const nameKey = normalizeDeviceNameKey(device.name)
      if (existingNames.has(nameKey) || seenNames.has(nameKey)) {
        actionError.value = `כבר קיים מכשיר בשם "${device.name}" בפאנל זה`
        return
      }
      const ipKey = normalizeDeviceIPKey(device.ip)
      if (existingIPs.has(ipKey) || seenIPs.has(ipKey)) {
        actionError.value = `כבר קיים מכשיר עם כתובת IP "${device.ip}" בפאנל זה`
        return
      }
      seenNames.add(nameKey)
      seenIPs.add(ipKey)
    }

    const createdIds = []
    for (const device of devices) {
      let newId = null
      const ok = await runMutation(async (signal) => {
        const resp = await apiService.createDevice({ panel_id: state.panelId, ...device }, { signal })
        newId = resp.data?.id ?? null
      })
      if (!ok) return
      if (newId) createdIds.push({ id: newId, name: device.name })
    }
    deviceFormState.value = null
    if (createdIds.length === 1) {
      pushUndo(`הוספת מכשיר "${createdIds[0].name}"`, () => apiService.deleteDevice(createdIds[0].id))
    } else if (createdIds.length > 1) {
      pushUndo(`הוספת ${createdIds.length} מכשירים`, () => apiService.bulkDeleteDevices(createdIds.map(d => d.id)))
    }
    await refreshDashboard()
    return
  }

  const payload = {
    name: state.name?.trim(),
    ip: state.ip?.trim(),
    type: normalizeDeviceType(state.type),
    is_critical: Boolean(state.isCritical),
  }
  if (!payload.name || !payload.ip) return

  const panelSiblings = (findPanel(state.panelId)?.devices || []).filter(d => d.id !== state.id)
  const nameKey = normalizeDeviceNameKey(payload.name)
  if (panelSiblings.some(d => normalizeDeviceNameKey(d.name) === nameKey)) {
    actionError.value = `כבר קיים מכשיר בשם "${payload.name}" בפאנל זה`
    return
  }
  const ipKey = normalizeDeviceIPKey(payload.ip)
  if (panelSiblings.some(d => normalizeDeviceIPKey(d.ip) === ipKey)) {
    actionError.value = `כבר קיים מכשיר עם כתובת IP "${payload.ip}" בפאנל זה`
    return
  }
  const origDeviceState = { id: state.id, name: state.name, ip: state.ip, type: state.type, isCritical: state.isCritical }
  const ok = await runMutation((signal) => apiService.updateDevice(state.id, payload, { signal }))
  if (!ok) return
  const trimmedNote = state.note ?? ''
  if (trimmedNote !== state.originalNote) {
    const noteOk = await runMutation((signal) => apiService.updateDeviceNote(state.id, { note: trimmedNote }, { signal }))
    if (!noteOk) return
  }
  deviceFormState.value = null
  pushUndo(`עריכת מכשיר "${payload.name}"`, () => apiService.updateDevice(origDeviceState.id, { name: origDeviceState.name, ip: origDeviceState.ip, type: normalizeDeviceType(origDeviceState.type), is_critical: Boolean(origDeviceState.isCritical) }))
  await refreshDashboard()
}

function openDeleteDialog(kind, entity) {
  if (!entity?.id) return
  actionError.value = null
  deleteDialogState.value = {
    kind,
    id: entity.id,
    name: entity.name || '',
  }
}

function closeDeleteDialog() {
  if (working.value) return
  actionError.value = null
  deleteDialogState.value = null
}

async function confirmDeleteDialog() {
  const state = deleteDialogState.value
  if (!state) return

  let ok = false
  switch (state.kind) {
    case 'dashboard':
      ok = await runMutation((signal) => apiService.deleteDashboard(state.id, { signal }))
      if (!ok) return
      deleteDialogState.value = null
      websocketService.unsubscribeFromDashboard(dashboardId.value)
      router.push('/dashboard')
      return
    case 'panel': {
      const panelSnap = panels.value.find(p => p.id === state.id)
      const panelUndoData = panelSnap ? {
        name: panelSnap.name,
        dashboardId: dashboardId.value,
        devices: (panelSnap.devices || []).map(d => ({ name: d.name, ip: d.ip, type: d.type, is_critical: d.is_critical })),
      } : null
      ok = await runMutation((signal) => apiService.deletePanel(state.id, { signal }))
      if (ok && panelUndoData) {
        pushUndo(`מחיקת פאנל "${panelUndoData.name}"`, async () => {
          const resp = await apiService.createPanel({ dashboard_id: panelUndoData.dashboardId, name: panelUndoData.name })
          const newId = resp.data?.id
          if (newId) for (const d of panelUndoData.devices) await apiService.createDevice({ panel_id: newId, ...d })
        })
      }
      break
    }
    case 'device': {
      let deviceUndoData = null
      for (const p of panels.value) {
        const d = (p.devices || []).find(d => d.id === state.id)
        if (d) { deviceUndoData = { name: d.name, ip: d.ip, type: d.type, is_critical: d.is_critical, panel_id: p.id }; break }
      }
      ok = await runMutation((signal) => apiService.deleteDevice(state.id, { signal }))
      if (ok && deviceUndoData) {
        pushUndo(`מחיקת מכשיר "${deviceUndoData.name}"`, () => apiService.createDevice({ panel_id: deviceUndoData.panel_id, name: deviceUndoData.name, ip: deviceUndoData.ip, type: deviceUndoData.type, is_critical: deviceUndoData.is_critical }))
      }
      break
    }
    default:
      return
  }

  if (!ok) return
  deleteDialogState.value = null
  await refreshDashboard()
}

watch(
  () => route.params.id,
  async (nextIdParam, previousIdParam) => {
    const nextDashboardId = normalizeDashboardIdParam(nextIdParam)
    const previousDashboardId = normalizeDashboardIdParam(previousIdParam)

    if (nextDashboardId === previousDashboardId) return

    stopDashboardRefreshInterval()
    clearTimelineDebounce()
    requests.abort('load')
    requests.abort('snapshot')
    timelineLive.value = true
    timelineLoading.value = false
    syncTimelineToLiveNow()
    closePanelContextMenu()
    expandedDevice.value = null
    expandedExtraHeight.value = MIN_EXPANDED_EXTRA_H

    if (Number.isFinite(previousDashboardId)) {
      websocketService.unsubscribeFromDashboard(previousDashboardId)
    }

    await refreshDashboard(nextDashboardId)
    if (!isViewActive || dashboardId.value !== nextDashboardId) return

    startDashboardRefreshInterval(nextDashboardId)
  }
)

onMounted(async () => {
  const initialDashboardId = dashboardId.value
  syncTimelineToLiveNow()
  await refreshDashboard(initialDashboardId)
  if (!isViewActive || dashboardId.value !== initialDashboardId) return
  startDashboardRefreshInterval(initialDashboardId)
  window.addEventListener('resize', syncBoardViewportHeight)
  window.addEventListener('mousemove', onBoardMouseMove)
  window.addEventListener('mouseup', stopBoardDrag)
  window.addEventListener('click', closePanelContextMenu)
})

onUnmounted(() => {
  isViewActive = false
  clearTimelineDebounce()
  requests.abortAll()
  websocketService.unsubscribeFromDashboard(dashboardId.value)
  stopDashboardRefreshInterval()
  window.removeEventListener('resize', syncBoardViewportHeight)
  window.removeEventListener('mousemove', onBoardMouseMove)
  window.removeEventListener('mouseup', stopBoardDrag)
  window.removeEventListener('click', closePanelContextMenu)
  boardResizeObserver?.disconnect()
  boardResizeObserver = null
})
</script>

<style scoped>
.panel-root {
  display: flex;
  flex-direction: column;
  height: 100%;
  overflow: hidden;
}

.panel-toolbar {
  flex-shrink: 0;
  padding: 0.25rem 0.75rem;
  border-bottom: 1px solid #334155;
  background: #1e293b;
}


.panel-toolbar-row {
  display: grid;
  grid-template-columns: minmax(0, 1fr) auto minmax(0, 1fr);
  align-items: center;
  gap: 0.75rem;
  min-height: 34px;
}

.panel-toolbar-left {
  display: flex;
  align-items: center;
  gap: 0.45rem;
  min-width: 0;
}

.panel-toolbar-main {
  display: flex;
  align-items: center;
  gap: 0.45rem;
  min-width: 0;
  flex-shrink: 0;
  opacity: 0;
  pointer-events: none;
  transition: opacity 0.2s ease;
}
.panel-toolbar:hover .panel-toolbar-main {
  opacity: 1;
  pointer-events: auto;
}

.panel-dashboard-title {
  justify-self: center;
  font-size: 1.125rem;
  line-height: 1.2;
  font-weight: 700;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
  max-width: min(32rem, 40vw);
  text-align: center;
}

.panel-toolbar-btn {
  padding: 0.3rem 0.7rem;
  font-size: 0.8rem;
  line-height: 1.1;
}

.panel-zoom-label {
  display: inline-flex;
  align-items: center;
  gap: 0.22rem;
  margin-inline-start: 0.35rem;
  font-size: 0.72rem;
  color: rgb(148 163 184 / 1);
  white-space: nowrap;
  font-variant-numeric: tabular-nums;
}

.panel-zoom-icon {
  width: 12px;
  height: 12px;
  flex-shrink: 0;
  opacity: 0.75;
}

.panel-viewonly-badge {
  display: inline-flex;
  align-items: center;
  padding: 0.14rem 0.55rem;
  font-size: 0.72rem;
  font-weight: 600;
  color: rgb(148 163 184 / 1);
  border: 1px solid rgba(71, 85, 105, 0.6);
  border-radius: 999px;
  white-space: nowrap;
}

.panel-toolbar-meta {
  justify-self: end;
  display: flex;
  align-items: center;
  justify-content: flex-end;
  gap: 0.55rem;
  min-width: 0;
  flex: 1;
  overflow: hidden;
}

.panel-status-stats {
  display: flex;
  align-items: center;
  gap: 0.5rem;
  font-size: 0.72rem;
  white-space: nowrap;
  min-width: 0;
  overflow: hidden;
}

.panel-stat-item {
  display: flex;
  align-items: center;
}

.panel-stat-dot {
  width: 0.45rem;
  height: 0.45rem;
  border-radius: 9999px;
  margin-left: 0.22rem;
  flex-shrink: 0;
}

.panel-stat-item-hover-only {
  display: none;
}

.panel-toolbar:hover .panel-stat-item-hover-only {
  display: flex;
}

.panel-last-updated {
  font-size: 0.72rem;
  color: rgb(148 163 184 / 1);
  white-space: nowrap;
}

.panel-toolbar-search-row {
  display: flex;
  align-items: center;
  gap: 0.5rem;
  overflow: hidden;
  max-height: 0;
  opacity: 0;
  padding-top: 0;
  pointer-events: none;
  transition: max-height 0.25s ease, opacity 0.2s ease, padding-top 0.2s ease;
}
.panel-toolbar:hover .panel-toolbar-search-row,
.panel-toolbar-search-row.panel-filter-open {
  max-height: 80px;
  opacity: 1;
  padding-top: 0.35rem;
  overflow: visible;
  pointer-events: auto;
}

.panel-toolbar-timeline-row {
  display: flex;
  align-items: center;
  gap: 0.65rem;
  direction: ltr;
  overflow: hidden;
  max-height: 0;
  opacity: 0;
  padding-top: 0;
  pointer-events: none;
  transition: max-height 0.25s ease, opacity 0.2s ease, padding-top 0.2s ease;
}

.panel-toolbar:hover .panel-toolbar-timeline-row,
.panel-toolbar-timeline-row.panel-timeline-active {
  max-height: 76px;
  opacity: 1;
  padding-top: 0.35rem;
  overflow: visible;
  pointer-events: auto;
}

.panel-live-btn {
  flex: 0 0 auto;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  min-height: 30px;
  padding: 0.25rem 0.75rem;
  border: 1px solid rgb(96 165 250 / 0.45);
  border-radius: 0.54rem;
  background: rgb(37 99 235 / 0.18);
  color: rgb(191 219 254);
  font-size: 0.78rem;
  font-weight: 700;
  white-space: nowrap;
  cursor: pointer;
}

.panel-live-btn:hover:not(:disabled) {
  border-color: rgb(96 165 250 / 0.8);
  background: rgb(37 99 235 / 0.28);
  color: rgb(219 234 254);
}

.panel-live-btn:disabled {
  cursor: default;
  opacity: 0.5;
}

.panel-history-link {
  flex: 0 0 auto;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  min-height: 30px;
  padding: 0.25rem 0.65rem;
  border: 1px solid var(--color-dark-border, #2d2d2d);
  border-radius: 0.54rem;
  background: var(--color-dark-surface, #0f172a);
  color: var(--color-dark-muted, #94a3b8);
  font-size: 0.75rem;
  font-weight: 600;
  white-space: nowrap;
  text-decoration: none;
  cursor: pointer;
  transition: border-color 0.15s, color 0.15s;
}

.panel-history-link:hover {
  border-color: rgb(96 165 250 / 0.5);
  color: var(--color-dark-text, #e2e8f0);
}

.panel-timeline-shell {
  flex: 1 1 auto;
  min-width: 180px;
}

.panel-timeline-labels {
  display: flex;
  justify-content: space-between;
  gap: 0.6rem;
  margin-bottom: 0.25rem;
  color: rgb(203 213 225);
  font-size: 0.8rem;
  line-height: 1.35;
  white-space: nowrap;
}

.panel-timeline-labels strong {
  color: rgb(239 246 255);
  font-family: inherit;
  font-size: 0.95rem;
  font-weight: 700;
  text-shadow: 0 0 10px rgb(96 165 250 / 0.25);
}

.panel-time-slider {
  width: 100%;
  min-width: 0;
  height: 18px;
  margin: 0;
  accent-color: rgb(96 165 250);
  cursor: pointer;
}

.panel-timeline-loading {
  flex: 0 0 auto;
  color: rgb(96 165 250);
  font-size: 0.72rem;
  font-weight: 600;
  white-space: nowrap;
}

.panel-search-input {
  flex: 1 1 0;
  min-width: 0;
  padding: 0.3rem 0.7rem;
  font-size: 0.8rem;
  line-height: 1.4;
  background: var(--color-dark-surface, #0f172a);
  color: var(--color-dark-text, #e2e8f0);
  border: 1px solid var(--color-dark-border, #2d2d2d);
  border-radius: 0.54rem;
  outline: none;
  text-align: right;
  direction: rtl;
}

.panel-search-input:focus {
  border-color: rgb(96 165 250 / 0.6);
}

.panel-search-input::placeholder {
  color: rgb(148 163 184 / 0.5);
}

.panel-filter-wrap {
  position: relative;
  flex-shrink: 0;
}

.panel-filter-btn {
  display: inline-flex;
  align-items: center;
  gap: 0.35rem;
  padding: 0.28rem 0.65rem;
  font-size: 0.78rem;
  font-weight: 600;
  background: var(--color-dark-surface, #0f172a);
  color: var(--color-dark-muted, #94a3b8);
  border: 1px solid var(--color-dark-border, #2d2d2d);
  border-radius: 0.54rem;
  white-space: nowrap;
  cursor: pointer;
  transition: border-color 0.15s, color 0.15s;
}

.panel-filter-btn:hover {
  border-color: rgb(96 165 250 / 0.5);
  color: var(--color-dark-text, #e2e8f0);
}

.panel-filter-btn-active {
  border-color: rgb(96 165 250 / 0.7);
  color: rgb(96 165 250);
}

.panel-filter-count {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  min-width: 16px;
  height: 16px;
  padding: 0 4px;
  font-size: 0.68rem;
  font-weight: 700;
  background: rgb(96 165 250 / 0.18);
  color: rgb(96 165 250);
  border-radius: 64px;
}

.panel-filter-dropdown {
  position: absolute;
  top: calc(100% + 4px);
  right: 0;
  z-index: 200;
  min-width: 200px;
  padding: 0.5rem 0;
  background: var(--color-dark-card, #172033);
  border: 1px solid var(--color-dark-border, #334155);
  border-radius: 0.81rem;
  box-shadow: 0 12px 36px rgba(0, 0, 0, 0.35);
  direction: rtl;
}

.panel-filter-dropdown-title {
  padding: 0.25rem 0.75rem 0.4rem;
  font-size: 0.72rem;
  font-weight: 700;
  color: var(--color-dark-muted, #94a3b8);
  text-transform: uppercase;
  letter-spacing: 0.05em;
}

.panel-filter-option {
  display: flex;
  align-items: center;
  gap: 0.55rem;
  padding: 0.35rem 0.75rem;
  font-size: 0.82rem;
  color: var(--color-dark-text, #e2e8f0);
  cursor: pointer;
  transition: background 0.11s;
  user-select: none;
}

.panel-filter-option:hover {
  background: rgba(96, 165, 250, 0.08);
}

.panel-filter-option input[type="checkbox"],
.panel-filter-option input[type="radio"] {
  accent-color: rgb(96 165 250);
  width: 14px;
  height: 14px;
  flex-shrink: 0;
  cursor: pointer;
}

.panel-filter-clear {
  display: block;
  width: calc(100% - 1.5rem);
  margin: 0.4rem 0.75rem 0.15rem;
  padding: 0.28rem 0.5rem;
  font-size: 0.75rem;
  font-weight: 600;
  color: rgb(248 113 113);
  background: rgb(248 113 113 / 0.08);
  border: 1px solid rgb(248 113 113 / 0.25);
  border-radius: 0.48rem;
  cursor: pointer;
  text-align: center;
  transition: background 0.12s;
}

.panel-filter-clear:hover {
  background: rgb(248 113 113 / 0.15);
}

.panel-toggle-btn {
  display: inline-flex;
  align-items: center;
  gap: 0.45rem;
  padding: 0.28rem 0.6rem;
  font-size: 0.78rem;
  font-weight: 600;
  color: var(--color-dark-muted, #94a3b8);
  background: var(--color-dark-surface, #0f172a);
  border: 1px solid var(--color-dark-border, #2d2d2d);
  border-radius: 0.54rem;
  cursor: pointer;
  white-space: nowrap;
  transition: border-color 0.15s, color 0.15s;
}

.panel-toggle-btn:hover {
  border-color: rgb(96 165 250 / 0.5);
  color: var(--color-dark-text, #e2e8f0);
}

.panel-toggle-btn.panel-toggle-active {
  border-color: rgb(96 165 250 / 0.7);
  color: rgb(96 165 250);
}

.panel-toggle-track {
  position: relative;
  display: inline-block;
  width: 28px;
  height: 16px;
  flex-shrink: 0;
  border-radius: 9999px;
  background: rgb(100 116 139 / 0.4);
  direction: ltr;
  transition: background 0.15s;
}

.panel-toggle-active .panel-toggle-track {
  background: rgb(96 165 250 / 0.9);
}

.panel-toggle-knob {
  position: absolute;
  top: 2px;
  left: 2px;
  width: 12px;
  height: 12px;
  border-radius: 9999px;
  background: #fff;
  transition: transform 0.15s;
}

.panel-toggle-active .panel-toggle-knob {
  transform: translateX(12px);
}

@media (max-width: 1279px) {
  .panel-toolbar-row {
    display: flex;
    flex-wrap: wrap;
    justify-content: space-between;
  }

  .panel-toolbar-main {
    flex-wrap: wrap;
  }

  .panel-dashboard-title {
    order: -1;
    width: 100%;
    max-width: 100%;
  }

  .panel-toolbar-meta {
    justify-content: space-between;
    width: 100%;
  }

  .panel-status-stats {
    flex-wrap: wrap;
    gap: 0.55rem 0.9rem;
    white-space: normal;
  }

  .panel-toolbar-timeline-row {
    flex-wrap: wrap;
  }

  .panel-timeline-shell {
    flex-basis: 100%;
    order: 2;
  }

  .panel-toolbar:hover .panel-toolbar-timeline-row,
  .panel-toolbar-timeline-row.panel-timeline-active {
    max-height: 104px;
  }
}

.panel-board {
  flex: 1;
  overflow: auto;
  padding: 0.5rem;
  cursor: grab;
}

.panel-board-dragging {
  cursor: grabbing;
  user-select: none;
}

.panel-grid {
  position: relative;
  min-width: min-content;
}

/* ── Panel column ─────────────────────────────────── */
.panel-column {
  position: absolute;
  width: 200px;
  background: var(--color-dark-surface, #16213e);
  border: 1px solid var(--color-dark-border, #2d2d2d);
  border-radius: 8px;
  display: flex;
  flex-direction: column;
  user-select: none;
  overflow: hidden;
  transition: top 0.32s cubic-bezier(0.25, 0.46, 0.45, 0.94),
              right 0.32s cubic-bezier(0.25, 0.46, 0.45, 0.94);
}

/* Panel being dragged — "empty slot" */
.panel-column-dragging {
  opacity: 0.25;
  border-color: rgba(59, 130, 246, 0.6) !important;
  box-shadow: 0 0 0 2px rgba(59, 130, 246, 0.12);
  transition: opacity 0.12s ease !important;
}

/* Panel being hovered over as a drop target */
.panel-column-drop-target {
  outline: 2px solid rgba(59, 130, 246, 0.85);
  outline-offset: 2px;
  box-shadow: 0 0 0 4px rgba(59, 130, 246, 0.15), 0 10px 30px rgba(0, 0, 0, 0.28);
  animation: pc-target-pulse 0.75s ease-in-out infinite alternate;
}

@keyframes pc-target-pulse {
  from { outline-color: rgba(59, 130, 246, 0.55); box-shadow: 0 0 0 2px rgba(59, 130, 246, 0.08); }
  to   { outline-color: rgba(59, 130, 246, 1.00); box-shadow: 0 0 0 5px rgba(59, 130, 246, 0.22); }
}

/* Device drop target within panel */
.panel-column-device-drop-target {
  outline: 2px dashed rgba(52, 211, 153, 0.75);
  outline-offset: 2px;
  box-shadow: 0 0 0 4px rgba(52, 211, 153, 0.1);
}

/* Spring-bounce after a panel is placed */
@keyframes panel-col-bounce {
  0%   { transform: scale(0.95) rotate(0.6deg); }
  45%  { transform: scale(1.03) rotate(-0.2deg); }
  72%  { transform: scale(0.99); }
  100% { transform: scale(1); }
}

.panel-column-just-dropped {
  animation: panel-col-bounce 0.45s cubic-bezier(0.34, 1.56, 0.64, 1);
}

.panel-column-multirow {
  width: calc(400px + 4px); /* 2 × 200px + gap */
}

/* ── Header ───────────────────────────────────────── */
.panel-column-header {
  display: flex;
  flex-direction: column;
  gap: 0;
  padding: 4px 6px;
  border-bottom: 1px solid var(--color-dark-border, #2d2d2d);
  background: rgba(255,255,255,0.04);
  border-radius: 6px 6px 0 0;
  cursor: pointer;
  min-height: 30px;
  box-sizing: border-box;
}

.panel-header-main-row {
  display: flex;
  align-items: center;
  gap: 4px;
  width: 100%;
}

.panel-column-header-minimized {
  min-height: var(--panel-minimized-header-height, 48px);
}

.panel-note-row {
  font-size: 12px;
  color: var(--color-dark-muted, #9ca3af);
  width: 100%;
  text-align: right;
  direction: rtl;
  padding: 3px 2px 1px;
  line-height: 1.4;
  word-break: break-word;
  white-space: pre-wrap;
  border-top: 1px solid rgba(255,255,255,0.05);
  margin-top: 2px;
}

.panel-title-wrap {
  flex: 1;
  min-width: 0;
  display: flex;
  flex-direction: column;
}

/* Name takes all available space */
.panel-title {
  min-width: 0;
  font-size: 13px;
  font-weight: 700;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
  line-height: 1.2;
  direction: rtl;
}

.panel-minimized-stats {
  display: flex;
  flex-wrap: wrap;
  width: 100%;
  gap: 2px 10px;
  margin-top: 3px;
  font-size: 12px;
  line-height: 1.1;
  color: rgb(203 213 225 / 1);
}

.panel-minimized-stat-item {
  display: inline-flex;
  align-items: center;
  white-space: nowrap;
}

.panel-minimized-stat-item .panel-stat-dot {
  width: 0.7rem;
  height: 0.7rem;
  margin-left: 0.25rem;
}

.panel-count {
  font-size: 15px;
  font-weight: 700;
  color: var(--color-dark-muted, #6b7280);
  flex-shrink: 0;
}

/* Device note: hidden by default, shown beside IP on hover */
.device-note-hover {
  display: none;
}
.device-card-compact:hover .device-note-hover {
  display: inline-block;
  font-size: 11px;
  color: var(--color-dark-muted, #9ca3af);
  overflow: hidden;
  text-overflow: ellipsis;
  max-width: 80px;
  white-space: nowrap;
  vertical-align: middle;
  opacity: 0.85;
  border-left: 1px solid rgba(255,255,255,0.2);
  padding-left: 8px;
  margin-left: 8px;
}

/* Buttons hidden until hover */
.header-actions {
  display: none;
  gap: 2px;
  flex-shrink: 0;
}
.panel-column:hover .header-actions {
  display: flex;
}

/* ── Devices ──────────────────────────────────────── */
.panel-devices {
  display: flex;
  flex-direction: column;
  overflow: hidden;
}

.panel-column-multirow .panel-devices {
  display: grid;
  grid-template-columns: repeat(var(--panel-column-count, 2), minmax(0, 1fr));
  grid-auto-rows: 1px;
  flex: 1;
  align-content: start;
}

.panel-column-multirow .panel-devices-scrollable {
  overflow-y: auto;
  overflow-x: hidden;
}

.panel-column-multirow .device-card-compact {
  min-height: var(--panel-device-row-height, 30px);
}

.panel-column-multirow .device-card-compact.expanded {
  width: 100%;
}

/* ── Device card ──────────────────────────────────── */
.device-card-compact {
  /* DEVICE_CARD_H = 30px content + 1px border = 31px. Keep in sync with JS */
  min-height: 30px;
  box-sizing: border-box;
  padding: 5px 7px;
  cursor: pointer;
  transition: filter 0.11s;
  border-bottom: 1px solid rgba(255,255,255,0.06);
  display: flex;
  align-items: center;
}
.device-card-compact:hover {
  filter: brightness(1.15);
}

.device-card-critical {
  box-shadow: inset 0 0 8px 1px rgba(245, 158, 11, 0.45);
}

/* Device being dragged — "empty slot" */
.device-card-dragging {
  opacity: 0.22;
  outline: 1px solid rgba(59, 130, 246, 0.5);
  transition: opacity 0.11s ease !important;
}

/* Drop-position indicators — animated bright lines */
.device-card-drop-before {
  animation: drop-line-pulse-top 0.6s ease-in-out infinite alternate !important;
}

.device-card-drop-after {
  animation: drop-line-pulse-bottom 0.6s ease-in-out infinite alternate !important;
}

@keyframes drop-line-pulse-top {
  from { box-shadow: inset 0  3px 0 0 rgba(96, 165, 250, 0.65), 0 -3px 8px rgba(59,130,246,0.25); }
  to   { box-shadow: inset 0  3px 0 0 rgba(147,197,253, 1.00), 0 -5px 12px rgba(59,130,246,0.45); }
}

@keyframes drop-line-pulse-bottom {
  from { box-shadow: inset 0 -3px 0 0 rgba(96, 165, 250, 0.65), 0  3px 8px rgba(59,130,246,0.25); }
  to   { box-shadow: inset 0 -3px 0 0 rgba(147,197,253, 1.00), 0  5px 12px rgba(59,130,246,0.45); }
}

/* Spring-bounce after a device is placed */
@keyframes device-card-bounce {
  0%   { transform: scaleY(0.88); }
  50%  { transform: scaleY(1.05); }
  78%  { transform: scaleY(0.98); }
  100% { transform: scaleY(1); }
}

.device-card-just-dropped {
  animation: device-card-bounce 0.38s cubic-bezier(0.34, 1.56, 0.64, 1);
  transform-origin: top;
}

/* expanded card grows — JS adds EXPANDED_EXTRA_H to panel height */
.device-card-compact.expanded {
  align-items: flex-start;
  flex-direction: column;
  min-height: unset;
}

/* ── Device text ──────────────────────────────────── */
.device-name {
  font-weight: 500;
  line-height: 1.2;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
  text-align: center;
  unicode-bidi: plaintext;
  flex: 1;
  min-width: 0;
}

/* device-ip-row: transparent wrapper by default so hover selectors work unchanged */
.device-ip-row { display: contents; }

/* Hover: show IP instead of name; hide latency to give IP room */
.ip-text {
  display: none;
  user-select: text;
  -webkit-user-drag: none;
  cursor: text;
}
.device-card-compact:hover .name-text { display: none; }
.device-card-compact:hover .ip-text { display: inline; }
.device-card-compact:hover .device-latency { display: none; }

/* Expand-all: two-row layout — name on line 1, IP + note on line 2 */
.panel-all-expanded .device-card-compact { align-items: flex-start; }
.panel-all-expanded .device-card-compact .device-name {
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  gap: 2px;
}
.panel-all-expanded .device-card-compact .device-ip-row {
  display: flex;
  align-items: center;
}
.panel-all-expanded .device-card-compact .ip-text {
  display: inline;
  font-size: 11px;
  color: var(--color-dark-muted, #9ca3af);
}
.panel-all-expanded .device-card-compact .device-note-hover {
  display: inline-block;
  font-size: 11px;
  color: var(--color-dark-muted, #9ca3af);
  overflow: hidden;
  text-overflow: ellipsis;
  max-width: 80px;
  white-space: nowrap;
  border-left: none;
  padding-left: 0;
  margin-left: 0;
}
.panel-all-expanded .device-card-compact .device-note-hover::before {
  content: "·";
  color: var(--color-dark-muted, #9ca3af);
  margin: 0 4px;
  flex-shrink: 0;
}
/* Hover inside expand-all: only glow, never hide the name or latency */
.panel-all-expanded .device-card-compact:hover .name-text { display: inline; }
.panel-all-expanded .device-card-compact:hover .device-latency { display: inline; }

/* Mute icon column — only present in DOM when the device is muted */
.device-mute-slot {
  flex-shrink: 0;
  display: flex;
  align-items: center;
  justify-content: center;
}


/* Latency: only shown when non-zero and meaningful */
.device-latency {
  font-size: 15px;
  color: var(--color-dark-muted, #6b7280);
  white-space: nowrap;
  padding-right: 2px;
  flex-shrink: 0;
}

.device-latency-down {
  font-size: 11px;
}

.device-quality-badge {
  min-width: 46px;
  padding: 1px 4px;
  border-radius: 999px;
  font-size: 10px;
  font-weight: 700;
  line-height: 1.2;
  text-align: center;
  white-space: nowrap;
  flex-shrink: 0;
}

.device-quality-badge-good {
  color: #86efac;
  background: rgba(34,197,94,0.16);
  border: 1px solid rgba(34,197,94,0.35);
}

.device-quality-badge-degraded {
  color: #facc15;
  background: rgba(250,204,21,0.18);
  border: 1px solid rgba(250,204,21,0.4);
}

.device-quality-badge-bad {
  color: #fecaca;
  background: rgba(239,68,68,0.18);
  border: 1px solid rgba(239,68,68,0.4);
}

/* ── Device expansion (details) ──────────────────────────────────── */
.device-card-details {
  width: 100%;
  margin-top: 8px;
  padding-top: 8px;
  border-top: 1px solid var(--color-dark-border, #475569);
  font-size: 12px;
}

.device-detail-status {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 6px;
  margin-bottom: 8px;
}

.device-detail-status-dot {
  width: 7px;
  height: 7px;
  border-radius: 999px;
  flex-shrink: 0;
}

.device-detail-status-text {
  font-size: 13px;
  font-weight: 700;
}

.device-detail-chip {
  display: inline-flex;
  align-items: center;
  gap: 3px;
  padding: 1px 7px;
  border-radius: 999px;
  font-size: 10px;
  font-weight: 700;
  white-space: nowrap;
}

.device-detail-chip-critical {
  color: #fbbf24;
  background: rgba(245,158,11,0.16);
  border: 1px solid rgba(245,158,11,0.35);
}

.device-detail-chip-muted {
  color: #94a3b8;
  background: rgba(148,163,184,0.12);
  border: 1px solid rgba(148,163,184,0.3);
}

.device-detail-meta {
  display: flex;
  flex-wrap: wrap;
  align-items: baseline;
  gap: 5px;
  margin-bottom: 8px;
  font-size: 12px;
}

.device-detail-meta-ip {
  color: var(--color-dark-text, #e2e8f0);
  word-break: break-all;
  user-select: text;
  -webkit-user-drag: none;
  cursor: text;
}

.device-detail-meta-sep {
  color: var(--color-dark-muted, #94a3b8);
}

.device-detail-meta-type {
  color: var(--color-dark-muted, #94a3b8);
}

.device-detail-grid {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: 7px 12px;
}

.device-detail-cell {
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: 1px;
}

.device-detail-label {
  font-size: 10px;
  color: var(--color-dark-muted, #94a3b8);
}

.device-detail-value {
  font-size: 13px;
  font-weight: 600;
  color: var(--color-dark-text, #e2e8f0);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.device-detail-history {
  display: flex;
  flex-wrap: wrap;
  align-items: baseline;
  column-gap: 14px;
  row-gap: 4px;
  margin-top: 9px;
  padding-top: 8px;
  border-top: 1px solid rgba(255,255,255,0.07);
  font-size: 11px;
  color: var(--color-dark-muted, #94a3b8);
}

.device-detail-history-group {
  display: inline-flex;
  flex-wrap: wrap;
  align-items: baseline;
  gap: 5px;
}

.device-detail-history-label {
  font-weight: 600;
  flex-basis: 100%;
}

.device-detail-history-label-up {
  color: #4ade80;
}

.device-detail-history-label-down {
  color: var(--color-status-down, #ef4444);
}

.device-detail-history-label-flickering {
  color: var(--color-status-flickering, #facc15);
}

.device-detail-history-value {
  color: var(--color-dark-text, #e2e8f0);
}

.device-detail-history-elapsed {
  color: var(--color-dark-muted, #94a3b8);
}

.device-detail-note {
  margin-top: 9px;
  padding: 6px 8px;
  border-right: 2px solid var(--color-dark-border, #475569);
  background: rgba(255,255,255,0.03);
  border-radius: 6px;
  font-size: 12px;
  line-height: 1.4;
  color: var(--color-dark-text, #e2e8f0);
  text-align: right;
}

.device-detail-actions {
  display: flex;
  gap: 6px;
  margin-top: 9px;
  padding-top: 8px;
  border-top: 1px solid rgba(255,255,255,0.07);
}

.device-detail-action {
  flex: 1;
  padding: 4px 6px;
  font-size: 11px;
  font-weight: 700;
  color: #93c5fd;
  background: rgba(96,165,250,0.08);
  border: 1px solid rgba(96,165,250,0.22);
  border-radius: 8px;
  text-align: center;
  transition: background 0.12s, border-color 0.12s;
}

.device-detail-action:hover:enabled {
  background: rgba(96,165,250,0.18);
  border-color: rgba(96,165,250,0.4);
}

.device-detail-action:disabled {
  opacity: 0.5;
  cursor: not-allowed;
}

.device-detail-action-danger {
  color: #fca5a5;
  background: rgba(239,68,68,0.08);
  border-color: rgba(239,68,68,0.25);
}

.device-detail-action-danger:hover:enabled {
  background: rgba(239,68,68,0.18);
  border-color: rgba(239,68,68,0.45);
}

/* ── Header buttons ───────────────────────────────── */
.panel-btn {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  font-size: 10px;
  line-height: 1;
  padding: 3px;
  border-radius: 4px;
  cursor: pointer;
  border: none;
}
.panel-btn svg {
  width: 13px;
  height: 13px;
  display: block;
}
.panel-btn-primary  { background: #2563eb; color: #fff; }
.panel-btn-primary:hover  { background: #1d4ed8; }
.panel-btn-secondary { background: rgba(255,255,255,0.1); color: #ccc; }
.panel-btn-secondary:hover { background: rgba(255,255,255,0.2); }
.panel-btn-danger   { background: transparent; color: #f87171; border: 1px solid #7f1d1d; }
.panel-btn-danger:hover   { background: rgba(127,29,29,0.3); }

.panel-btn-toggle {
  min-width: 16px;
  font-size: 11px;
}

.panel-context-menu {
  position: fixed;
  z-index: 70;
  width: 228px;
  padding: 0.35rem;
  border: 1px solid #334155;
  border-radius: 0.93rem;
  background: #0f172a;
  box-shadow: 0 18px 46px rgba(0, 0, 0, 0.35);
}

.panel-context-menu-item {
  display: block;
  width: 100%;
  padding: 0.55rem 0.75rem;
  border: 0;
  border-radius: 0.69rem;
  background: transparent;
  color: #e5e7eb;
  font-size: 0.82rem;
  text-align: right;
  line-height: 1.2;
  cursor: pointer;
}

.panel-context-menu-item:hover:enabled {
  background: rgba(96, 165, 250, 0.14);
  color: #f8fafc;
}

.panel-context-menu-item:disabled {
  opacity: 0.45;
  cursor: not-allowed;
}

.panel-context-menu-item-active {
  color: #93c5fd;
  background: rgba(96, 165, 250, 0.1);
}

.panel-context-menu-divider {
  margin: 0.25rem 0.5rem;
  border-top: 1px solid rgba(148, 163, 184, 0.2);
}

.panel-context-menu-submenu-wrap {
  position: relative;
}

.panel-context-menu-item-submenu {
  display: flex;
  align-items: center;
  gap: 0.4rem;
}

.panel-context-menu-submenu-label {
  flex: 1;
}

.panel-context-menu-submenu-arrow {
  color: #64748b;
  font-size: 0.7rem;
}

.panel-context-menu-submenu {
  position: absolute;
  top: 0;
  right: calc(100% + 6px);
  z-index: 210;
}

.panel-context-menu-meta {
  margin-top: 0.25rem;
  padding: 0.35rem 0.75rem 0.25rem;
  border-top: 1px solid rgba(148, 163, 184, 0.2);
  color: #94a3b8;
  font-size: 0.72rem;
  text-align: right;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.reorder-confirm-overlay {
  position: fixed;
  inset: 0;
  z-index: 80;
  display: flex;
  align-items: center;
  justify-content: center;
  background: rgba(15, 23, 42, 0.72);
}

.reorder-confirm-dialog {
  width: min(420px, calc(100vw - 2rem));
  background: #16213e;
  border: 1px solid #334155;
  border-radius: 1.14rem;
  padding: 1.1rem;
  box-shadow: 0 24px 56px rgba(0, 0, 0, 0.32);
}

.reorder-confirm-title {
  font-size: 1rem;
  font-weight: 800;
  color: #f8fafc;
  margin-bottom: 0.65rem;
}

.reorder-confirm-text {
  font-size: 0.9rem;
  line-height: 1.6;
  color: #cbd5e1;
}

.reorder-confirm-actions {
  display: flex;
  justify-content: flex-start;
  gap: 0.6rem;
  margin-top: 1rem;
}

.reorder-confirm-btn {
  min-width: 5rem;
  padding: 0.45rem 0.9rem;
  border-radius: 0.81rem;
  font-size: 0.9rem;
  font-weight: 700;
}

.reorder-confirm-btn-no {
  background: rgba(148, 163, 184, 0.14);
  color: #e2e8f0;
  border: 1px solid rgba(148, 163, 184, 0.24);
}

.reorder-confirm-btn-yes {
  background: #2563eb;
  color: #ffffff;
}

.reorder-confirm-btn:disabled {
  opacity: 0.65;
  cursor: not-allowed;
}

/* ── Panel selection mode ─────────────────────────────────────────────────── */

.panel-bulk-toolbar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 0.75rem;
  padding: 0.45rem 1rem;
  background: rgba(96, 165, 250, 0.07);
  border-bottom: 1px solid rgba(96, 165, 250, 0.2);
  direction: rtl;
  flex-wrap: wrap;
}

.panel-bulk-select-all {
  display: flex;
  align-items: center;
  gap: 0.4rem;
  font-size: 0.82rem;
  color: #94a3b8;
  cursor: pointer;
  user-select: none;
  white-space: nowrap;
}

.panel-bulk-actions {
  display: flex;
  align-items: center;
  gap: 0.5rem;
  flex-wrap: wrap;
}

.panel-column-selecting {
  cursor: pointer;
}

.panel-column-selected {
  outline: 2px solid rgba(96, 165, 250, 0.5);
  outline-offset: -2px;
  background: rgba(96, 165, 250, 0.06);
}

.panel-toolbar-btn-selecting {
  background: rgba(96, 165, 250, 0.15) !important;
  color: #93c5fd !important;
  border-color: rgba(96, 165, 250, 0.4) !important;
}

/* ── Panel edit mode ──────────────────────────────────────────────────────── */

.panel-split-btn {
  display: inline-flex;
  align-items: center;
  border-radius: 4px;
  overflow: hidden;
  border: none;
  background: rgba(255,255,255,0.1);
}

.panel-split-half {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  padding: 3px;
  background: transparent;
  border: none;
  cursor: pointer;
  color: #ccc;
  line-height: 1;
}

.panel-split-half svg {
  width: 13px;
  height: 13px;
  display: block;
}

.panel-split-half:hover:not(:disabled) {
  background: rgba(255,255,255,0.15);
  color: #fff;
}

.panel-split-half:disabled {
  opacity: 0.4;
  cursor: not-allowed;
}

.panel-split-divider {
  width: 1px;
  height: 10px;
  background: rgba(255,255,255,0.2);
  flex-shrink: 0;
}

.panel-btn-editing {
  background: rgba(96, 165, 250, 0.2);
  color: #93c5fd;
  border-color: rgba(96, 165, 250, 0.4);
}

.panel-edit-toolbar {
  display: flex;
  flex-direction: column;
  align-items: stretch;
  gap: 0.5rem;
  padding: 0.5rem 0.75rem;
  background: rgba(96, 165, 250, 0.06);
  border-bottom: 1px solid rgba(96, 165, 250, 0.2);
  direction: rtl;
}

.panel-edit-select-all {
  display: flex;
  align-items: center;
  gap: 0.4rem;
  font-size: 0.8rem;
  color: #94a3b8;
  cursor: pointer;
  user-select: none;
  white-space: nowrap;
}

.panel-edit-group {
  display: flex;
  align-items: center;
  gap: 0.5rem;
  flex-wrap: wrap;
}

.panel-edit-group-label {
  font-size: 0.75rem;
  color: #64748b;
  white-space: nowrap;
  min-width: 5.5rem;
}

.panel-edit-actions-row {
  display: flex;
  align-items: center;
  gap: 0.5rem;
  flex-wrap: wrap;
  padding-top: 0.4rem;
  margin-top: 0.1rem;
  border-top: 1px solid rgba(148, 163, 184, 0.15);
}

.panel-edit-select {
  padding: 0.25rem 0.5rem;
  font-size: 0.8rem;
  background: rgba(30, 41, 59, 0.9);
  border: 1px solid rgba(71, 85, 105, 0.7);
  border-radius: 0.54rem;
  color: #e2e8f0;
  direction: rtl;
  cursor: pointer;
  max-width: 160px;
}

.panel-edit-btn {
  padding: 0.25rem 0.65rem;
  font-size: 0.8rem;
  font-weight: 600;
  border-radius: 0.54rem;
  border: 1px solid rgba(71, 85, 105, 0.6);
  background: rgba(30, 41, 59, 0.9);
  color: #e2e8f0;
  cursor: pointer;
  transition: background 0.15s, color 0.15s;
  white-space: nowrap;
}

.panel-edit-btn:hover:not(:disabled) {
  background: rgba(71, 85, 105, 0.5);
}

.panel-edit-btn:disabled {
  opacity: 0.4;
  cursor: not-allowed;
}

.panel-edit-btn-danger {
  border-color: rgba(239, 68, 68, 0.4);
  color: #fca5a5;
}

.panel-edit-btn-danger:hover:not(:disabled) {
  background: rgba(239, 68, 68, 0.15);
  color: #f87171;
}

.panel-edit-btn-cancel {
  color: #94a3b8;
}

.device-card-edit-mode {
  cursor: pointer;
  user-select: none;
}

.device-card-selected {
  background: rgba(96, 165, 250, 0.12) !important;
  border-color: rgba(96, 165, 250, 0.5) !important;
  outline: 1px solid rgba(96, 165, 250, 0.3);
}

.device-card-checkbox {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 1rem;
  height: 1rem;
  border-radius: 0.33rem;
  border: 1.5px solid rgba(148, 163, 184, 0.5);
  background: rgba(30, 41, 59, 0.8);
  flex-shrink: 0;
  transition: border-color 0.15s, background 0.15s;
}

.device-card-checkbox.checked {
  background: #3b82f6;
  border-color: #3b82f6;
  color: #fff;
}

</style>

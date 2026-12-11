<template>
  <div class="w-full px-4 py-6 h-full flex flex-col">
    <div class="flex justify-between items-center mb-4 gap-3">
      <div class="flex items-center gap-2 min-w-0">
        <button class="btn-secondary shrink-0" @click="router.push('/topologies')">{{ $t('topology.back') }}</button>
        <h1 class="bidi-text text-2xl font-bold truncate">{{ topology?.name }}</h1>
        <button v-if="topology" class="text-blue-400 hover:text-blue-300 text-sm shrink-0" :disabled="working" @click="openRenameDialog">{{ $t('common.edit') }}</button>
        <button
          v-if="topology?.auto_created"
          class="text-lg leading-none shrink-0"
          :class="topology.saved ? 'text-amber-400' : 'text-dark-muted hover:text-dark-text'"
          :disabled="savingTopology"
          :title="topology.saved ? $t('topology.unsaveOutageTopology') : $t('topology.saveOutageTopology')"
          @click="toggleTopologySaved"
        >{{ topology.saved ? '★' : '☆' }}</button>
      </div>
      <div class="flex items-center gap-2 shrink-0">
        <button class="btn-secondary" :disabled="!topology || (!nodes.length && !blocks.length)" @click="fitView">{{ $t('topology.fitView') }}</button>
        <button
          v-if="topology && !topology.auto_created"
          class="btn-secondary"
          :disabled="autoWiring || !topology || nodes.length < 2"
          @click="runAutoWire"
        >{{ autoWiring ? $t('topology.autoWiring') : $t('topology.autoWire') }}</button>
        <button class="btn-secondary" :disabled="working || !topology" @click="openCreateBlockDialog">{{ $t('topology.addBlock') }}</button>
        <button class="btn-primary" :disabled="working || !topology" @click="openCreateDeviceDialog">{{ $t('topology.addDevice') }}</button>
        <button class="btn-danger" :disabled="working || !topology" @click="openDeleteTopologyDialog">{{ $t('topology.deleteTopology') }}</button>
      </div>
    </div>

    <div v-if="error" class="bg-red-900/30 border-r-4 border-red-500 text-red-300 p-4 rounded mb-4">
      <p>{{ error }}</p>
    </div>
    <div v-if="actionError" class="bg-red-900/30 border-r-4 border-red-500 text-red-300 p-4 rounded mb-4">
      <p>{{ actionError }}</p>
    </div>
    <div v-if="autoWireNotice" class="bg-green-900/30 border-r-4 border-green-500 text-green-300 p-4 rounded mb-4">
      <p>{{ autoWireNotice }}</p>
    </div>

    <div v-if="loading" class="flex justify-center items-center h-64">
      <div class="animate-spin rounded-full h-12 w-12 border-b-2 border-blue-500"></div>
    </div>

    <template v-else-if="topology">
      <p v-if="!nodes.length" class="text-sm text-dark-muted mb-2">{{ $t('topology.emptyCanvas') }}</p>

      <div
        ref="canvasRef"
        class="topology-canvas-viewport"
        :style="{ backgroundPosition: `${pan.x}px ${pan.y}px`, backgroundSize: `${22 * zoom}px ${22 * zoom}px` }"
        @pointerdown="onCanvasPointerDown"
        @wheel.prevent="onCanvasWheel"
        @contextmenu="onCanvasContextMenu"
      >
        <div class="topology-zoom-indicator">{{ Math.round(zoom * 100) }}%</div>
        <div
          class="topology-canvas-content"
          :style="{ transform: `translate(${pan.x}px, ${pan.y}px) scale(${zoom})` }"
        >
          <div
            v-for="block in blocks"
            :key="block.id"
            class="topology-block"
            :data-block-id="block.id"
            :style="{
              left: block.x + 'px', top: block.y + 'px',
              width: block.width + 'px', height: block.height + 'px',
              backgroundColor: hexToRgba(block.color, 0.28),
              borderColor: hexToRgba(block.color, 0.85),
            }"
            @pointerdown="onBlockPointerDown(block, $event)"
          >
            <div class="topology-block-actions">
              <button type="button" class="topology-node-action-btn" :title="$t('common.edit')" @pointerdown.stop @click.stop="openEditBlockDialog(block)">✎</button>
              <button type="button" class="topology-node-action-btn" :title="$t('common.delete')" @pointerdown.stop @click.stop="openDeleteBlockDialog(block)">×</button>
            </div>
            <div class="topology-block-resize-handle topology-block-resize-handle--nw" @pointerdown.stop="onBlockResizePointerDown(block, 'nw', $event)"></div>
            <div class="topology-block-resize-handle topology-block-resize-handle--ne" @pointerdown.stop="onBlockResizePointerDown(block, 'ne', $event)"></div>
            <div class="topology-block-resize-handle topology-block-resize-handle--sw" @pointerdown.stop="onBlockResizePointerDown(block, 'sw', $event)"></div>
            <div class="topology-block-resize-handle topology-block-resize-handle--se" @pointerdown.stop="onBlockResizePointerDown(block, 'se', $event)"></div>
          </div>

          <svg
            class="topology-edges-layer"
            :style="{ left: worldBounds.left + 'px', top: worldBounds.top + 'px', width: worldBounds.width + 'px', height: worldBounds.height + 'px' }"
            :viewBox="`${worldBounds.left} ${worldBounds.top} ${worldBounds.width} ${worldBounds.height}`"
          >
            <g v-for="edge in edgesWithCoords" :key="edge.id">
              <path
                :d="edgePathD(edge)"
                fill="none"
                class="topology-edge-line"
                :class="edge.statusClass"
                @click.stop="openEdgeMenu(edge, $event)"
                @contextmenu.prevent.stop="openEdgeMenu(edge, $event)"
              />
              <path
                v-if="edge.statusClass"
                :d="edgePathD(edge)"
                fill="none"
                class="topology-edge-pulse"
                :class="edge.statusClass"
              />
              <circle
                :cx="edge.x1" :cy="edge.y1" r="15"
                class="topology-edge-endpoint-hit"
                :title="$t('topology.rewireHint')"
                @pointerdown.stop="onEdgeEndpointPointerDown(edge, 'a', $event)"
              />
              <circle
                :cx="edge.x2" :cy="edge.y2" r="15"
                class="topology-edge-endpoint-hit"
                :title="$t('topology.rewireHint')"
                @pointerdown.stop="onEdgeEndpointPointerDown(edge, 'b', $event)"
              />
              <circle :cx="edge.x1" :cy="edge.y1" r="6" class="topology-edge-terminal" />
              <circle :cx="edge.x2" :cy="edge.y2" r="6" class="topology-edge-terminal" />
              <text
                v-if="edge.label"
                :x="edge.midX" :y="edge.midY - 6"
                class="topology-edge-label"
                :style="{ fontSize: edgeLabelSize(edge) + 'px' }"
              >{{ edge.label }}</text>
            </g>
            <line
              v-if="wirePreviewLine"
              :x1="wirePreviewLine.x1" :y1="wirePreviewLine.y1" :x2="wirePreviewLine.x2" :y2="wirePreviewLine.y2"
              class="topology-wire-preview"
            />
            <line
              v-if="rewirePreviewLine"
              :x1="rewirePreviewLine.x1" :y1="rewirePreviewLine.y1" :x2="rewirePreviewLine.x2" :y2="rewirePreviewLine.y2"
              class="topology-wire-preview"
            />
          </svg>

          <div
            v-for="block in blocks"
            :key="'block-text-' + block.id"
            class="topology-block-text-layer"
            :style="{
              left: block.x + 'px', top: block.y + 'px',
              width: block.width + 'px', height: block.height + 'px',
            }"
          >
            <span
              class="topology-block-title bidi-text"
              :style="{ fontSize: (block.title_size || 14) + 'px' }"
              :title="block.title"
            >{{ block.title }}</span>
            <p
              v-if="block.note"
              class="topology-block-note bidi-text"
              :style="{ top: blockNoteTop(block) + 'px', fontSize: (block.note_size || 11) + 'px' }"
              :title="block.note"
            >{{ block.note }}</p>
          </div>

          <div
            v-for="node in nodes"
            :key="node.id"
            class="topology-node"
            :data-node-id="node.id"
            :style="{ left: node.x + 'px', top: node.y + 'px' }"
            @pointerdown="onNodePointerDown(node, $event)"
          >
            <div class="topology-node-actions">
              <button type="button" class="topology-node-action-btn" :title="$t('common.edit')" @pointerdown.stop @click.stop="openEditDeviceDialog(node)">✎</button>
              <button type="button" class="topology-node-action-btn" :title="$t('common.delete')" @pointerdown.stop @click.stop="openDeleteNodeDialog(node)">×</button>
            </div>

            <div class="topology-node-shape" :class="nodeStatusClass(node)">
              <DeviceTypeIcon :type="node.type" :size-px="NODE_ICON_SIZE" />
              <span
                class="topology-node-fitted-text bidi-text font-bold text-center"
                :style="{ fontSize: nameFontSize(node) + 'px' }"
              >{{ node.name }}</span>
              <span
                v-if="displayIp(node)"
                class="topology-node-fitted-text font-black text-dark-text font-mono tracking-tight"
                :style="{ fontSize: ipFontSize(node) + 'px' }"
                dir="ltr"
              >{{ displayIp(node) }}</span>
            </div>

            <span v-if="node.linked_device" class="topology-node-monitored-badge">{{ $t('topology.monitored') }}</span>

            <div class="topology-connect-handle" :title="$t('topology.addDevice')" @pointerdown.stop="onConnectHandlePointerDown(node, $event)"></div>
          </div>
        </div>
      </div>
    </template>

    <div
      v-if="edgeContextMenu.visible"
      class="topology-edge-context-menu"
      :style="{ left: edgeContextMenu.x + 'px', top: edgeContextMenu.y + 'px' }"
      @click.stop
      @contextmenu.prevent.stop
    >
      <label class="block text-xs text-dark-muted mb-1">{{ $t('topology.wireLabel') }}</label>
      <div class="flex gap-1.5">
        <input v-model="edgeContextMenu.label" class="form-input text-right text-sm py-1" type="text" maxlength="120" @keydown.enter="saveEdgeLabel">
        <button class="btn-secondary text-xs px-2" @click="saveEdgeLabel">{{ $t('common.save') }}</button>
      </div>
      <div class="flex items-center justify-between mt-2">
        <label class="text-xs text-dark-muted">{{ $t('topology.wireLabelSize') }}</label>
        <span class="text-xs text-dark-muted font-mono">{{ edgeContextMenu.labelSize }}px</span>
      </div>
      <input
        v-model.number="edgeContextMenu.labelSize"
        type="range"
        :min="BLOCK_TITLE_SIZE_MIN"
        :max="BLOCK_TITLE_SIZE_MAX"
        step="1"
        class="w-full accent-blue-600"
      >
      <button class="btn-danger text-xs w-full mt-2" @click="deleteEdgeFromMenu">{{ $t('topology.deleteWire') }}</button>
    </div>

    <div
      v-if="canvasContextMenu.visible"
      class="topology-edge-context-menu"
      :style="{ left: canvasContextMenu.x + 'px', top: canvasContextMenu.y + 'px' }"
      @click.stop
      @contextmenu.prevent.stop
    >
      <button class="btn-secondary text-xs w-full" @click="createDeviceFromCanvasMenu">{{ $t('topology.addDevice') }}</button>
      <button class="btn-secondary text-xs w-full mt-1.5" @click="createBlockFromCanvasMenu">{{ $t('topology.addBlock') }}</button>
    </div>

    <!-- Rename topology dialog -->
    <AppDialog :show="Boolean(renameState)" :title="$t('topology.editTopology')" @close="closeRenameDialog">
      <form class="space-y-4" @submit.prevent="submitRename">
        <div class="space-y-2">
          <label class="block text-sm font-semibold text-dark-text">{{ $t('topology.name') }}</label>
          <input v-model="renameState.name" class="form-input text-right" type="text" maxlength="255" required>
        </div>
        <div class="space-y-2">
          <label class="block text-sm font-semibold text-dark-text">{{ $t('topology.note') }}</label>
          <textarea v-model="renameState.note" class="form-input text-right resize-none" rows="3" maxlength="1000"></textarea>
        </div>
        <div v-if="actionError" class="rounded-lg border border-red-700 bg-red-900/30 px-3 py-2 text-sm text-red-200">{{ actionError }}</div>
      </form>
      <template #actions>
        <button class="btn-secondary" :disabled="working" @click="closeRenameDialog">{{ $t('common.cancel') }}</button>
        <button class="btn-primary" :disabled="working || !renameState?.name?.trim()" @click="submitRename">{{ $t('common.save') }}</button>
      </template>
    </AppDialog>

    <!-- Delete topology dialog -->
    <AppDialog :show="deleteTopologyConfirm" :title="$t('topology.deleteTopology')" @close="closeDeleteTopologyDialog">
      <p class="text-sm leading-6 text-dark-muted">{{ $t('topology.confirmDelete') }}</p>
      <div v-if="actionError" class="mt-4 rounded-lg border border-red-700 bg-red-900/30 px-3 py-2 text-sm text-red-200">{{ actionError }}</div>
      <template #actions>
        <button class="btn-secondary" :disabled="working" @click="closeDeleteTopologyDialog">{{ $t('common.cancel') }}</button>
        <button class="btn-danger" :disabled="working" @click="confirmDeleteTopology">{{ $t('common.delete') }}</button>
      </template>
    </AppDialog>

    <!-- Add/edit device dialog -->
    <AppDialog
      :show="Boolean(deviceFormState)"
      :title="deviceFormState?.mode === 'create' ? $t('topology.addDevice') : $t('topology.editDevice')"
      @close="closeDeviceFormDialog"
    >
      <form class="space-y-4" @submit.prevent="submitDeviceForm">
        <div class="flex gap-2">
          <button
            type="button" class="flex-1 py-2 rounded text-sm font-semibold border transition-colors"
            :class="deviceFormState.linkMode === 'standalone' ? 'bg-blue-600 border-blue-600 text-white' : 'border-dark-border text-dark-muted'"
            @click="setLinkMode('standalone')"
          >{{ $t('topology.standalone') }}</button>
          <button
            type="button" class="flex-1 py-2 rounded text-sm font-semibold border transition-colors"
            :class="deviceFormState.linkMode === 'link' ? 'bg-blue-600 border-blue-600 text-white' : 'border-dark-border text-dark-muted'"
            @click="setLinkMode('link')"
          >{{ $t('topology.linkExisting') }}</button>
        </div>

        <div v-if="deviceFormState.linkMode === 'link'" class="space-y-2">
          <div class="grid grid-cols-2 gap-2">
            <select v-model="deviceFormState.filterDashboardId" class="form-input text-right text-sm">
              <option :value="null">{{ $t('topology.filterAllDashboards') }}</option>
              <option v-for="d in dashboardFilterOptions" :key="d.id" :value="d.id">{{ d.name }} ({{ d.panelCount }} {{ $t('topology.panelsUnit') }})</option>
            </select>
            <select v-model="deviceFormState.filterPanelId" class="form-input text-right text-sm">
              <option :value="null">{{ $t('topology.filterAllPanels') }}</option>
              <option v-for="p in panelFilterOptions" :key="p.id" :value="p.id">{{ p.name }} ({{ p.deviceCount }} {{ $t('topology.devicesUnit') }})</option>
            </select>
          </div>
          <input
            v-model="deviceFormState.deviceSearchQuery"
            class="form-input text-right"
            type="text"
            :placeholder="$t('topology.searchDevices')"
          >
          <div class="flex items-center justify-between gap-2">
            <span class="text-xs text-blue-400">{{ selectedDeviceCount ? $t('topology.selectedDevicesCount', { count: selectedDeviceCount }) : '' }}</span>
            <button
              v-if="deviceFormState.mode === 'create' && filteredLinkableDevices.length"
              type="button" class="text-xs text-blue-400 hover:text-blue-300 shrink-0"
              @click="toggleSelectAllFiltered"
            >{{ allFilteredSelected ? $t('topology.deselectAll') : $t('topology.selectAll') }}</button>
          </div>
          <div class="max-h-64 overflow-y-auto space-y-1 border border-dark-border rounded-md p-1">
            <button
              v-for="d in filteredLinkableDevices"
              :key="d.id"
              type="button"
              class="w-full flex items-center gap-2 px-2 py-1.5 rounded text-sm text-right transition-colors"
              :class="d.alreadyLinked ? 'opacity-40 cursor-not-allowed' : 'hover:bg-dark-surface'"
              :disabled="d.alreadyLinked"
              @click="toggleDeviceSelection(d)"
            >
              <input type="checkbox" class="shrink-0 pointer-events-none" :checked="deviceFormState.selectedDeviceIds.includes(d.id)" tabindex="-1">
              <DeviceTypeIcon :type="d.type" size="sm" />
              <span class="flex-1 bidi-text truncate">{{ d.name }}</span>
              <span v-if="d.alreadyLinked" class="text-xs text-dark-muted shrink-0">{{ $t('topology.alreadyInTopology') }}</span>
              <span v-else class="text-xs text-dark-muted shrink-0">{{ d.dashboard_name }} / {{ d.panel_name }}</span>
            </button>
            <p v-if="!filteredLinkableDevices.length" class="text-xs text-dark-muted text-center py-2">{{ $t('topology.noDevicesFound') }}</p>
          </div>
        </div>

        <div v-if="deviceFormState.linkMode === 'standalone' || selectedDeviceCount <= 1" class="space-y-2">
          <label class="block text-sm font-semibold text-dark-text">{{ $t('device.name') }}</label>
          <input v-model="deviceFormState.name" class="form-input text-right" type="text" maxlength="255" required>
        </div>

        <div v-if="deviceFormState.linkMode === 'standalone' || selectedDeviceCount <= 1" class="space-y-2">
          <label class="block text-sm font-semibold text-dark-text">{{ $t('device.type') }}</label>
          <select v-model="deviceFormState.type" class="form-input text-right">
            <option v-for="opt in deviceTypeOptions" :key="opt.value" :value="opt.value">{{ $t(`device.types.${opt.key}`) }}</option>
          </select>
        </div>

        <div v-if="deviceFormState.linkMode === 'standalone'" class="space-y-2">
          <label class="block text-sm font-semibold text-dark-text">{{ $t('device.ip') }}</label>
          <input
            v-model="deviceFormState.ip"
            class="form-input text-left font-mono"
            type="text"
            dir="ltr"
            maxlength="2048"
            :placeholder="$t('device.addressHint')"
          >
        </div>

        <div v-if="deviceFormState.linkMode === 'standalone'" class="space-y-2">
          <label class="block text-sm font-semibold text-dark-text">{{ $t('topology.status') }}</label>
          <select v-model="deviceFormState.status" class="form-input text-right" required>
            <option value="UP">{{ $t('common.status.up') }}</option>
            <option value="FLICKERING">{{ $t('common.status.flickering') }}</option>
            <option value="DOWN">{{ $t('common.status.down') }}</option>
          </select>
        </div>

        <div v-if="actionError" class="rounded-lg border border-red-700 bg-red-900/30 px-3 py-2 text-sm text-red-200">{{ actionError }}</div>
      </form>

      <template #actions>
        <button
          v-if="deviceFormState?.mode === 'edit' && deviceFormState?.selectedDeviceIds?.length"
          type="button" class="btn-secondary" :disabled="working" @click="unlinkDevice"
        >{{ $t('topology.unlink') }}</button>
        <button v-if="deviceFormState?.mode === 'edit'" type="button" class="btn-danger" :disabled="working" @click="deleteDeviceFromForm">{{ $t('common.delete') }}</button>
        <button class="btn-secondary" :disabled="working" @click="closeDeviceFormDialog">{{ $t('common.cancel') }}</button>
        <button class="btn-primary" :disabled="!canSubmitDeviceForm" @click="submitDeviceForm">
          {{ selectedDeviceCount > 1 ? $t('topology.addSelectedDevices', { count: selectedDeviceCount }) : $t('common.save') }}
        </button>
      </template>
    </AppDialog>

    <!-- Delete device dialog -->
    <AppDialog :show="Boolean(nodeDeleteTarget)" :title="$t('topology.deleteDevice')" @close="closeDeleteNodeDialog">
      <p class="text-sm leading-6 text-dark-muted">
        {{ $t('topology.confirmDeleteDevice') }}<br>
        "<span class="bidi-text text-dark-text">{{ nodeDeleteTarget?.name }}</span>"
      </p>
      <div v-if="actionError" class="mt-4 rounded-lg border border-red-700 bg-red-900/30 px-3 py-2 text-sm text-red-200">{{ actionError }}</div>
      <template #actions>
        <button class="btn-secondary" :disabled="working" @click="closeDeleteNodeDialog">{{ $t('common.cancel') }}</button>
        <button class="btn-danger" :disabled="working" @click="confirmDeleteNode">{{ $t('common.delete') }}</button>
      </template>
    </AppDialog>

    <!-- Add/edit background block dialog -->
    <AppDialog
      :show="Boolean(blockFormState)"
      :title="blockFormState?.mode === 'create' ? $t('topology.addBlock') : $t('topology.editBlock')"
      @close="closeBlockFormDialog"
    >
      <form class="space-y-4" @submit.prevent="submitBlockForm">
        <div class="space-y-2">
          <label class="block text-sm font-semibold text-dark-text">{{ $t('topology.blockTitle') }}</label>
          <input v-model="blockFormState.title" class="form-input text-right" type="text" maxlength="120" required>
        </div>
        <div class="space-y-2">
          <div class="flex items-center justify-between">
            <label class="block text-sm font-semibold text-dark-text">{{ $t('topology.blockTitleSize') }}</label>
            <span class="text-xs text-dark-muted font-mono">{{ blockFormState.titleSize }}px</span>
          </div>
          <input
            v-model.number="blockFormState.titleSize"
            type="range"
            :min="BLOCK_TITLE_SIZE_MIN"
            :max="BLOCK_TITLE_SIZE_MAX"
            step="1"
            class="w-full accent-blue-600"
          >
        </div>
        <div class="space-y-2">
          <label class="block text-sm font-semibold text-dark-text">{{ $t('topology.note') }}</label>
          <textarea v-model="blockFormState.note" class="form-input text-right resize-none" rows="3" maxlength="1000"></textarea>
        </div>
        <div class="space-y-2">
          <div class="flex items-center justify-between">
            <label class="block text-sm font-semibold text-dark-text">{{ $t('topology.blockNoteSize') }}</label>
            <span class="text-xs text-dark-muted font-mono">{{ blockFormState.noteSize }}px</span>
          </div>
          <input
            v-model.number="blockFormState.noteSize"
            type="range"
            :min="BLOCK_TITLE_SIZE_MIN"
            :max="BLOCK_TITLE_SIZE_MAX"
            step="1"
            class="w-full accent-blue-600"
          >
        </div>
        <div class="flex items-center gap-3">
          <label class="text-sm font-semibold text-dark-text shrink-0">{{ $t('topology.blockColor') }}</label>
          <input v-model="blockFormState.color" type="color" class="h-9 w-16 rounded border border-dark-border bg-transparent p-0.5 cursor-pointer">
        </div>
        <div class="flex gap-3">
          <div class="flex-1 space-y-2">
            <label class="block text-sm font-semibold text-dark-text">{{ $t('topology.blockWidth') }}</label>
            <input v-model.number="blockFormState.width" class="form-input text-left" type="number" :min="BLOCK_MIN_SIZE" :max="BLOCK_MAX_SIZE" dir="ltr">
          </div>
          <div class="flex-1 space-y-2">
            <label class="block text-sm font-semibold text-dark-text">{{ $t('topology.blockHeight') }}</label>
            <input v-model.number="blockFormState.height" class="form-input text-left" type="number" :min="BLOCK_MIN_SIZE" :max="BLOCK_MAX_SIZE" dir="ltr">
          </div>
        </div>
        <div v-if="actionError" class="rounded-lg border border-red-700 bg-red-900/30 px-3 py-2 text-sm text-red-200">{{ actionError }}</div>
      </form>
      <template #actions>
        <button class="btn-secondary" :disabled="working" @click="closeBlockFormDialog">{{ $t('common.cancel') }}</button>
        <button class="btn-primary" :disabled="working || !blockFormState?.title?.trim()" @click="submitBlockForm">{{ $t('common.save') }}</button>
      </template>
    </AppDialog>

    <!-- Delete background block dialog -->
    <AppDialog :show="Boolean(blockDeleteTarget)" :title="$t('topology.deleteBlock')" @close="closeDeleteBlockDialog">
      <p class="text-sm leading-6 text-dark-muted">
        {{ $t('topology.confirmDeleteBlock') }}<br>
        "<span class="bidi-text text-dark-text">{{ blockDeleteTarget?.title }}</span>"
      </p>
      <div v-if="actionError" class="mt-4 rounded-lg border border-red-700 bg-red-900/30 px-3 py-2 text-sm text-red-200">{{ actionError }}</div>
      <template #actions>
        <button class="btn-secondary" :disabled="working" @click="closeDeleteBlockDialog">{{ $t('common.cancel') }}</button>
        <button class="btn-danger" :disabled="working" @click="confirmDeleteBlock">{{ $t('common.delete') }}</button>
      </template>
    </AppDialog>
  </div>
</template>

<script setup>
import { computed, nextTick, onMounted, onUnmounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'
import { storeToRefs } from 'pinia'
import { useTopologyStore } from '../store/topology'
import { useDashboardStore } from '../store/dashboard'
import AppDialog from '../components/AppDialog.vue'
import DeviceTypeIcon from '../components/DeviceTypeIcon.vue'
import { DEVICE_TYPE_OPTIONS } from '../constants/deviceTypes'

const NODE_WIDTH = 150
// The node box (.topology-node) is a FIXED size in CSS, matching these
// constants exactly - not auto-sized to content - so every point computed
// from them (wire attachment via rectEdgePoint, obstacle avoidance, collision
// detection) always lines up with the real visual border. Content that needs
// more room than this spills past the box via overflow:visible rather than
// resizing it or being cropped.
const NODE_HEIGHT = 150
const CANVAS_MIN_WIDTH = 1200
const CANVAS_MIN_HEIGHT = 700
const CANVAS_MARGIN = 400

// Background blocks are purely visual grouping/zone rectangles - they never
// enter collidesWithAnother's device-collision checks or routeEdge's obstacle
// list (both only ever iterate nodes.value), so devices and wires are always
// free to sit "on top" of a block without any special-casing here.
const BLOCK_MIN_SIZE = 40
const BLOCK_MAX_SIZE = 4000
const BLOCK_DEFAULT_WIDTH = 320
const BLOCK_DEFAULT_HEIGHT = 220
const BLOCK_DEFAULT_COLOR = '#3b82f6'
// Title and note share the same allowed font-size range (matches the
// backend's isValidBlockFontSize).
const BLOCK_TITLE_SIZE_MIN = 10
const BLOCK_TITLE_SIZE_MAX = 48
const BLOCK_DEFAULT_TITLE_SIZE = 14
const BLOCK_DEFAULT_NOTE_SIZE = 11

function hexToRgba(hex, alpha) {
  const match = /^#([0-9a-fA-F]{6})$/.exec(hex || '')
  if (!match) return `rgba(59, 130, 246, ${alpha})`
  const int = parseInt(match[1], 16)
  const r = (int >> 16) & 255, g = (int >> 8) & 255, b = int & 255
  return `rgba(${r}, ${g}, ${b}, ${alpha})`
}

// Where the note paragraph starts, in pixels from the block's top - just
// below the title, whose own line height varies with the user-chosen title
// font size (blockFormState.titleSize).
function blockNoteTop(block) {
  const titleSize = block.title_size || BLOCK_DEFAULT_TITLE_SIZE
  return 6 + Math.ceil(titleSize * 1.3) + 4
}

// ── Shrink-to-fit node text (same technique as Panel.vue's device name/IP
// fitting) - measures actual rendered text width via an offscreen canvas and
// picks the largest font size that provably fits, so the name/IP can never
// visually exceed the node box regardless of how long they are.
const NODE_TEXT_PADDING_X = 12 * 2 + 10 // .topology-node-shape's own padding, plus a small safety margin
const NODE_TEXT_AVAILABLE_WIDTH = NODE_WIDTH - NODE_TEXT_PADDING_X
const NAME_FONT_MIN = 10
const NAME_FONT_MAX = 18
const IP_FONT_MIN = 10
const IP_FONT_MAX = 20

// The icon fills whatever vertical space is left above the name/IP once
// their worst-case (largest, single-line) height is reserved - the biggest
// it can be while still guaranteeing room for text at its own max size,
// however short a given node's actual name/IP happen to be.
const NODE_SHAPE_PADDING_Y = 10 * 2 // .topology-node-shape's own top+bottom padding
const NODE_CONTENT_GAPS = 4 * 2 // icon<->name gap + name<->IP gap
const NAME_LINE_HEIGHT_MAX = Math.ceil(NAME_FONT_MAX * 1.3)
const IP_LINE_HEIGHT_MAX = Math.ceil(IP_FONT_MAX * 1.3)
const NODE_ICON_SIZE = NODE_HEIGHT - NODE_SHAPE_PADDING_Y - NODE_CONTENT_GAPS - NAME_LINE_HEIGHT_MAX - IP_LINE_HEIGHT_MAX

const textMeasureCanvas = document.createElement('canvas')
const textMeasureContext = textMeasureCanvas.getContext('2d')
const textWidthCache = new Map()

function measureTextWidth(text, fontSizePx, fontFamily, fontWeight = 700) {
  if (!textMeasureContext || !text) return 0
  const key = `${fontFamily}|${fontWeight}|${fontSizePx}|${text}`
  const cached = textWidthCache.get(key)
  if (cached != null) return cached
  textMeasureContext.font = `${fontWeight} ${fontSizePx}px ${fontFamily}`
  const width = Math.ceil(textMeasureContext.measureText(text).width)
  if (textWidthCache.size > 2000) textWidthCache.clear() // simple cap, not expected to matter in practice
  textWidthCache.set(key, width)
  return width
}

function fittedFontSize(text, fontFamily, minPx, maxPx, fontWeight = 700) {
  if (!text) return maxPx
  let size = maxPx
  while (size > minPx) {
    if (measureTextWidth(text, size, fontFamily, fontWeight) <= NODE_TEXT_AVAILABLE_WIDTH) break
    size -= 1
  }
  return size
}

function nameFontSize(node) {
  return fittedFontSize(node.name, 'sans-serif', NAME_FONT_MIN, NAME_FONT_MAX, 700)
}
function ipFontSize(node) {
  return fittedFontSize(displayIp(node), 'monospace', IP_FONT_MIN, IP_FONT_MAX, 900)
}

const route = useRoute()
const router = useRouter()
const { t } = useI18n()
const topologyStore = useTopologyStore()
const dashboardStore = useDashboardStore()
const { currentTopology, currentTopologyLoading: loading, currentTopologyError: error } = storeToRefs(topologyStore)

const deviceTypeOptions = DEVICE_TYPE_OPTIONS
const topology = computed(() => currentTopology.value)
const nodes = computed(() => topology.value?.nodes || [])
const edges = computed(() => topology.value?.edges || [])
const blocks = computed(() => topology.value?.blocks || [])

const working = ref(false)
const actionError = ref(null)
const savingTopology = ref(false)
const autoWiring = ref(false)
const autoWireNotice = ref(null)

function extractError(err, fallback) {
  return err?.response?.data?.error || err?.response?.data?.message || fallback
}

// ── Auto-wire ─────────────────────────────────────────────────────────────
async function runAutoWire() {
  if (!topology.value || autoWiring.value) return
  autoWiring.value = true
  actionError.value = null
  autoWireNotice.value = null
  try {
    const result = await topologyStore.autoWireTopology(topology.value.id)
    const count = result?.created || 0
    autoWireNotice.value = count > 0
      ? t('topology.autoWireDone', { count })
      : t('topology.autoWireNone')
  } catch (err) {
    actionError.value = extractError(err, 'שגיאה בחיווט האוטומטי')
  } finally {
    autoWiring.value = false
  }
}

// ── Load ──────────────────────────────────────────────────────────────────
// Fit the view to every device on every load - a fresh page load (F5) or
// navigating in from the topology list, not just the manual button.
watch(() => route.params.id, async (id) => {
  if (!id) return
  await topologyStore.fetchTopologyById(id)
  await nextTick() // let the canvas/nodes actually mount before measuring them
  fitView()
}, { immediate: true })

// ── World bounds (sizes the SVG edge layer to cover every node, however far
// out they've been dragged in any direction - not a movement limit) ─────────
const worldBounds = computed(() => {
  let minX = 0, minY = 0, maxX = CANVAS_MIN_WIDTH, maxY = CANVAS_MIN_HEIGHT
  for (const n of nodes.value) {
    minX = Math.min(minX, n.x)
    minY = Math.min(minY, n.y)
    maxX = Math.max(maxX, n.x + NODE_WIDTH)
    maxY = Math.max(maxY, n.y + NODE_HEIGHT)
  }
  return {
    left: minX - CANVAS_MARGIN,
    top: minY - CANVAS_MARGIN,
    width: (maxX - minX) + CANVAS_MARGIN * 2,
    height: (maxY - minY) + CANVAS_MARGIN * 2,
  }
})

function nodeById(id) {
  return nodes.value.find(n => n.id === id)
}
function nodeCenter(id) {
  const node = nodeById(id)
  if (!node) return { x: 0, y: 0 }
  return { x: node.x + NODE_WIDTH / 2, y: node.y + NODE_HEIGHT / 2 }
}

// Minimum required gap between two device boxes - devices may not sit in the
// same spot or touch each other.
const NODE_GAP = 16
function boxesTooClose(x1, y1, x2, y2) {
  return Math.abs(x1 - x2) < NODE_WIDTH + NODE_GAP && Math.abs(y1 - y2) < NODE_HEIGHT + NODE_GAP
}
// Would placing a node's top-left corner at (x,y) put it in/touching another
// device's box? excludeId lets a node being dragged ignore itself.
function collidesWithAnother(excludeId, x, y) {
  return nodes.value.some(n => n.id !== excludeId && boxesTooClose(x, y, n.x, n.y))
}

// Where a straight line from a box's center toward (tx,ty) crosses the box's
// rectangular boundary - i.e. the point the box's *edge* is closest to that
// direction. Used so wires visibly plug into the device icon's perimeter
// (Packet Tracer style) instead of running center-to-center underneath it.
function rectEdgePoint(cx, cy, halfWidth, halfHeight, tx, ty) {
  const dx = tx - cx
  const dy = ty - cy
  if (dx === 0 && dy === 0) return { x: cx, y: cy }
  const scaleX = dx !== 0 ? halfWidth / Math.abs(dx) : Infinity
  const scaleY = dy !== 0 ? halfHeight / Math.abs(dy) : Infinity
  const scale = Math.min(scaleX, scaleY)
  return { x: cx + dx * scale, y: cy + dy * scale }
}

// Which face of the box (top/bottom/left/right) rectEdgePoint would land a
// ray on, given the same direction it was given. Mirrors its own scaleX vs
// scaleY comparison so the two agree on which face was actually hit.
function boxExitSide(halfWidth, halfHeight, dx, dy) {
  const scaleX = dx !== 0 ? halfWidth / Math.abs(dx) : Infinity
  const scaleY = dy !== 0 ? halfHeight / Math.abs(dy) : Infinity
  if (scaleX < scaleY) return dx >= 0 ? 'right' : 'left'
  return dy >= 0 ? 'bottom' : 'top'
}

// Pulls a box-boundary point back from whichever corner it's nearest to.
// Two wires approaching from directions just a few degrees apart on either
// side of a corner (one landing on the top face, the other on the left face)
// can each get a touchdown point within a couple pixels of that corner even
// though they're on different faces - too close together for the same-face
// fan-out above to ever notice or separate. Keeping every touchdown at least
// `inset` away from a corner guarantees daylight between them regardless of
// which two faces are involved.
function insetFromCorner(point, side, cx, cy, halfWidth, halfHeight, inset) {
  if (side === 'top' || side === 'bottom') {
    const minX = cx - halfWidth + inset
    const maxX = cx + halfWidth - inset
    return { x: Math.min(maxX, Math.max(minX, point.x)), y: point.y }
  }
  const minY = cy - halfHeight + inset
  const maxY = cy + halfHeight - inset
  return { x: point.x, y: Math.min(maxY, Math.max(minY, point.y)) }
}

// How far a wire must clear another device's center to be considered "not
// interfering" with it, and the radius of the little hop drawn where two
// independent wires cross.
const OBSTACLE_CLEARANCE = Math.max(NODE_WIDTH, NODE_HEIGHT) / 2 + 24
const HOP_RADIUS = 7
// Margin added beyond a device's own box when deciding whether a wire leg
// clears it - kept as one constant since both the hit-test and the detour
// itself (routeEdge) need to agree on the same clearance.
const OBSTACLE_MARGIN = 24

// Closest point on segment (x1,y1)-(x2,y2) to (px,py); t is how far along
// the segment that point is (0 = start, 1 = end).
function closestPointOnSegment(x1, y1, x2, y2, px, py) {
  const dx = x2 - x1, dy = y2 - y1
  const lenSq = dx * dx + dy * dy
  let t = lenSq === 0 ? 0 : ((px - x1) * dx + (py - y1) * dy) / lenSq
  t = Math.max(0, Math.min(1, t))
  const x = x1 + t * dx, y = y1 + t * dy
  return { x, y, t, dist: Math.hypot(px - x, py - y) }
}

// Does segment (x1,y1)-(x2,y2) pass through the axis-aligned box centered at
// (cx,cy) (half-extents halfW/halfH), expanded by margin? Standard
// Liang-Barsky slab clip. A circular "is the obstacle's center within some
// radius" check (what OBSTACLE_CLEARANCE alone gives) can miss a wide box
// grazed at a shallow angle near its corner - this checks the actual
// rectangle the box occupies instead.
function segmentIntersectsBox(x1, y1, x2, y2, cx, cy, halfW, halfH, margin) {
  const minX = cx - halfW - margin, maxX = cx + halfW + margin
  const minY = cy - halfH - margin, maxY = cy + halfH + margin
  const dx = x2 - x1, dy = y2 - y1
  let tMin = 0, tMax = 1
  const clips = [
    [-dx, x1 - minX],
    [dx, maxX - x1],
    [-dy, y1 - minY],
    [dy, maxY - y1],
  ]
  for (const [p, q] of clips) {
    if (p === 0) {
      if (q < 0) return false
      continue
    }
    const r = q / p
    if (p < 0) {
      if (r > tMax) return false
      if (r > tMin) tMin = r
    } else {
      if (r < tMin) return false
      if (r < tMax) tMax = r
    }
  }
  return tMin <= tMax
}

// Does the 3-segment orthogonal detour p0->w1->w2->p1 clear EVERY obstacle,
// not just the one it was built to dodge? Densely-packed devices mean the
// "natural" detour around one node can land right on top of its neighbor -
// this is what lets candidateDetours below reject that case instead of
// rendering a wire that still clips a device.
function detourClearsAll(p0, w1, w2, p1, obstacles) {
  const legs = [[p0, w1], [w1, w2], [w2, p1]]
  for (const ob of obstacles) {
    for (const [a, b] of legs) {
      if (segmentIntersectsBox(a.x, a.y, b.x, b.y, ob.x, ob.y, NODE_WIDTH / 2, NODE_HEIGHT / 2, OBSTACLE_MARGIN)) return false
    }
  }
  return true
}

// How many (leg, obstacle) pairs a detour still fails to clear - used to pick
// the least-bad option on the rare cluster so tight that no candidate is
// fully clear, instead of a plain shortest-length fallback that can pick a
// candidate which doesn't even resolve the obstacle it was built for.
function detourViolationCount(p0, w1, w2, p1, obstacles) {
  const legs = [[p0, w1], [w1, w2], [w2, p1]]
  let count = 0
  for (const ob of obstacles) {
    for (const [a, b] of legs) {
      if (segmentIntersectsBox(a.x, a.y, b.x, b.y, ob.x, ob.y, NODE_WIDTH / 2, NODE_HEIGHT / 2, OBSTACLE_MARGIN)) count++
    }
  }
  return count
}

// All four ways to orthogonally detour leg p0->p1 around obstacle's box:
// bump above it, below it, left of it, or right of it. Only one axis is
// actually needed to clear a single obstacle, but offering all four lets the
// caller pick whichever also happens to clear every OTHER obstacle nearby.
// `lane` staggers the clearance a bit further out per wire (0, 1, 2, ...) so
// that two independent wires detouring around the very same device don't
// compute the exact same bend line and render as one indistinguishable wire.
function candidateDetours(p0, p1, ob, lane = 0) {
  // A couple pixels beyond the exact margin boundary segmentIntersectsBox
  // itself tests against - landing a bend line exactly ON that boundary
  // counts as touching (not clearing) it, which would make detourClearsAll
  // reject every candidate against its own target obstacle and silently
  // fall through to the raw-shortest fallback every single time.
  const stagger = lane * 7
  const clearY = NODE_HEIGHT / 2 + OBSTACLE_MARGIN + 4 + stagger
  const clearX = NODE_WIDTH / 2 + OBSTACLE_MARGIN + 4 + stagger
  const above = ob.y - clearY
  const below = ob.y + clearY
  const left = ob.x - clearX
  const right = ob.x + clearX
  return [
    { w1: { x: p0.x, y: above }, w2: { x: p1.x, y: above } },
    { w1: { x: p0.x, y: below }, w2: { x: p1.x, y: below } },
    { w1: { x: left, y: p0.y }, w2: { x: left, y: p1.y } },
    { w1: { x: right, y: p0.y }, w2: { x: right, y: p1.y } },
  ].map(c => ({
    ...c,
    len: Math.hypot(c.w1.x - p0.x, c.w1.y - p0.y) +
         Math.hypot(c.w2.x - c.w1.x, c.w2.y - c.w1.y) +
         Math.hypot(p1.x - c.w2.x, p1.y - c.w2.y),
  }))
}

// Routes a wire between two device centers around every OTHER device that
// ends up in its way - not just the ones in the way of the original straight
// line. Starts straight, then repeatedly re-checks every leg of the
// (possibly already-bent) path against every obstacle and inserts an
// orthogonal (Manhattan-style) detour at the worst remaining violation, so a
// waypoint added to dodge one device that happens to clip a *different*
// device gets caught and fixed too, instead of only ever checking the
// original A-B line once.
function routeEdge(centerA, centerB, obstacles, lane = 0) {
  const path = [centerA, centerB]

  for (let iter = 0; iter < 8; iter++) {
    let worstLeg = -1
    let worstObstacle = null
    let worstPenetration = 0

    for (let i = 0; i < path.length - 1; i++) {
      const p0 = path[i], p1 = path[i + 1]
      const legLen = Math.hypot(p1.x - p0.x, p1.y - p0.y)
      for (const ob of obstacles) {
        // The real trigger: does this leg actually pass through the device's
        // rectangular footprint (plus a margin)? A circular "is the center
        // within some radius" test alone can miss a wide box grazed near a
        // corner at a shallow angle - this is exact regardless of angle or
        // the obstacle's aspect ratio.
        if (!segmentIntersectsBox(p0.x, p0.y, p1.x, p1.y, ob.x, ob.y, NODE_WIDTH / 2, NODE_HEIGHT / 2, OBSTACLE_MARGIN)) continue

        const closest = closestPointOnSegment(p0.x, p0.y, p1.x, p1.y, ob.x, ob.y)
        // Skip a hit essentially at either end of this leg (within 20 units) -
        // that's effectively at a device/waypoint already, not "in the way".
        if (closest.t * legLen <= 20 || (1 - closest.t) * legLen <= 20) continue

        const penetration = OBSTACLE_CLEARANCE - closest.dist
        if (penetration > worstPenetration) {
          worstPenetration = penetration
          worstLeg = i
          worstObstacle = ob
        }
      }
    }

    if (worstLeg === -1) break // nothing left in the way

    const p0 = path[worstLeg], p1 = path[worstLeg + 1]

    // Try every detour direction around the worst obstacle, shortest first,
    // and take the first one that's actually clear of every obstacle - not
    // just the one it targets. If none are fully clear (a very tight
    // cluster), fall back to whichever leaves the FEWEST remaining
    // violations rather than just the shortest - a short detour that
    // doesn't even resolve the obstacle it targets produces a visibly wrong
    // "turns, then keeps going anyway" shape, which is worse than a slightly
    // longer one that gets closer to fully clearing everything.
    const candidates = candidateDetours(p0, p1, worstObstacle, lane).sort((a, b) => a.len - b.len)
    const chosen = candidates.find(c => detourClearsAll(p0, c.w1, c.w2, p1, obstacles)) ||
      candidates
        .map(c => ({ ...c, violations: detourViolationCount(p0, c.w1, c.w2, p1, obstacles) }))
        .sort((a, b) => a.violations - b.violations || a.len - b.len)[0]

    path.splice(worstLeg + 1, 0, chosen.w1, chosen.w2)
  }

  return { waypoints: simplifyOrthogonalPath(path).slice(1, -1) }
}

// Drops any waypoint that isn't an actual turn - three consecutive points in
// a straight line (all sharing an x, or all sharing a y) collapse to just the
// two ends. Detour insertion can leave these behind (e.g. a later detour
// bending a leg that was already straight through where an earlier one
// ended), and left in, they render as a wire that "keeps going" past a bend
// before the real turn happens instead of turning cleanly once.
function simplifyOrthogonalPath(points) {
  if (points.length <= 2) return points
  const out = [points[0]]
  for (let i = 1; i < points.length - 1; i++) {
    const prev = out[out.length - 1]
    const curr = points[i]
    const next = points[i + 1]
    const collinear = (curr.x === prev.x && next.x === curr.x) || (curr.y === prev.y && next.y === curr.y)
    if (collinear) continue
    out.push(curr)
  }
  out.push(points[points.length - 1])
  return out
}

// Standard segment/segment intersection; ignores hits within 4% of either
// segment's ends so two wires that merely meet at a shared point (or nearly
// do) aren't treated as a crossing.
function segmentIntersection(x1, y1, x2, y2, x3, y3, x4, y4) {
  const d1x = x2 - x1, d1y = y2 - y1
  const d2x = x4 - x3, d2y = y4 - y3
  const denom = d1x * d2y - d1y * d2x
  if (Math.abs(denom) < 1e-6) return null
  const t = ((x3 - x1) * d2y - (y3 - y1) * d2x) / denom
  const u = ((x3 - x1) * d1y - (y3 - y1) * d1x) / denom
  if (t <= 0.04 || t >= 0.96 || u <= 0.04 || u >= 0.96) return null
  return { x: x1 + t * d1x, y: y1 + t * d1y, t }
}

// A wire's shape as a polyline: just its two endpoints if straight, or
// endpoints plus every detour waypoint in between if routed around
// obstacles. Crossing detection and hop rendering both work off this same
// representation regardless of how many bends a wire has.
function edgePolyline(e) {
  if (!e.waypoints.length) return [{ x: e.x1, y: e.y1 }, { x: e.x2, y: e.y2 }]
  return [{ x: e.x1, y: e.y1 }, ...e.waypoints, { x: e.x2, y: e.y2 }]
}

// Point at the middle of a polyline's total arc length (not just its
// point-count midpoint), used to place the wire's label sensibly regardless
// of how many detour bends it has.
function polylineMidpoint(points) {
  const segLens = []
  let total = 0
  for (let i = 0; i < points.length - 1; i++) {
    const l = Math.hypot(points[i + 1].x - points[i].x, points[i + 1].y - points[i].y)
    segLens.push(l)
    total += l
  }
  let remaining = total / 2
  for (let i = 0; i < segLens.length; i++) {
    if (segLens[i] >= remaining || i === segLens.length - 1) {
      const t = segLens[i] > 0 ? remaining / segLens[i] : 0
      return {
        x: points[i].x + (points[i + 1].x - points[i].x) * Math.min(1, Math.max(0, t)),
        y: points[i].y + (points[i + 1].y - points[i].y) * Math.min(1, Math.max(0, t)),
      }
    }
    remaining -= segLens[i]
  }
  return points[Math.floor(points.length / 2)]
}

const edgesWithCoords = computed(() => {
  const list = edges.value.map(edge => {
    const nodeA = nodeById(edge.node_a_id)
    const nodeB = nodeById(edge.node_b_id)
    if (!nodeA || !nodeB) return null
    const centerA = nodeCenter(nodeA.id)
    const centerB = nodeCenter(nodeB.id)
    const obstacleCenters = nodes.value
      .filter(n => n.id !== nodeA.id && n.id !== nodeB.id)
      .map(n => nodeCenter(n.id))

    // Lane number staggers this wire's obstacle detours a bit further out
    // than other wires' (see candidateDetours), so two wires bumping around
    // the same device don't land on the exact same bend line.
    const route = routeEdge(centerA, centerB, obstacleCenters, edge.id % 5)
    const aim = route.waypoints.length ? route.waypoints[0] : centerB
    const bim = route.waypoints.length ? route.waypoints[route.waypoints.length - 1] : centerA
    const a = rectEdgePoint(centerA.x, centerA.y, NODE_WIDTH / 2, NODE_HEIGHT / 2, aim.x, aim.y)
    const b = rectEdgePoint(centerB.x, centerB.y, NODE_WIDTH / 2, NODE_HEIGHT / 2, bim.x, bim.y)
    const sideA = boxExitSide(NODE_WIDTH / 2, NODE_HEIGHT / 2, aim.x - centerA.x, aim.y - centerA.y)
    const sideB = boxExitSide(NODE_WIDTH / 2, NODE_HEIGHT / 2, bim.x - centerB.x, bim.y - centerB.y)
    // Corner-inset is applied further below, and only where a second wire's
    // touchdown actually turns out to be nearby - see CORNER_INSET pass.

    return {
      ...edge,
      x1: a.x, y1: a.y, x2: b.x, y2: b.y,
      // Which face of each node's box this wire plugs into - used below to
      // fan out multiple wires that would otherwise plug into the exact same
      // point (e.g. two wires both leaving a device's bottom edge toward
      // roughly the same direction).
      sideA, sideB,
      waypoints: route.waypoints,
      midX: 0, midY: 0, // filled in below, once fan-out has settled x1/y1/x2/y2
      crossings: [],
      statusClass: edgeStatusClass(nodeEffectiveStatus(nodeA), nodeEffectiveStatus(nodeB)),
    }
  }).filter(Boolean)

  // Pull a touchdown point back from whichever corner it's nearest to, but
  // ONLY when another wire actually has a touchdown close enough on that
  // same node to visually clash with it (see insetFromCorner). Applying the
  // pull-back unconditionally - as an earlier version of this code did - move
  // a lone wire's touchdown off the straight line between the two device
  // centers for no reason whenever those centers happen to sit roughly
  // diagonal from each other (|dx| ~= |dy|, common e.g. for a hop wired to
  // the nearest node in an auto-generated traceroute chain), rendering as a
  // spurious kink partway along an otherwise-straight cable.
  const CORNER_INSET = 16
  const nodeTouchdowns = new Map()
  for (const e of list) {
    if (!nodeTouchdowns.has(e.node_a_id)) nodeTouchdowns.set(e.node_a_id, [])
    if (!nodeTouchdowns.has(e.node_b_id)) nodeTouchdowns.set(e.node_b_id, [])
    nodeTouchdowns.get(e.node_a_id).push({ edge: e, end: 'a' })
    nodeTouchdowns.get(e.node_b_id).push({ edge: e, end: 'b' })
  }
  for (const [nodeId, touches] of nodeTouchdowns) {
    const center = nodeCenter(nodeId)
    for (const t of touches) {
      const rawX = t.end === 'a' ? t.edge.x1 : t.edge.x2
      const rawY = t.end === 'a' ? t.edge.y1 : t.edge.y2
      const side = t.end === 'a' ? t.edge.sideA : t.edge.sideB
      const nudged = insetFromCorner({ x: rawX, y: rawY }, side, center.x, center.y, NODE_WIDTH / 2, NODE_HEIGHT / 2, CORNER_INSET)
      if (nudged.x === rawX && nudged.y === rawY) continue // not near a corner

      const hasNeighbor = touches.some(o => {
        if (o === t) return false
        const ox = o.end === 'a' ? o.edge.x1 : o.edge.x2
        const oy = o.end === 'a' ? o.edge.y1 : o.edge.y2
        return Math.hypot(ox - rawX, oy - rawY) < CORNER_INSET * 2
      })
      if (!hasNeighbor) continue // lone wire near a corner - leave it on its direct line

      if (t.end === 'a') { t.edge.x1 = nudged.x; t.edge.y1 = nudged.y } else { t.edge.x2 = nudged.x; t.edge.y2 = nudged.y }
    }
  }

  // Fan out wires that would otherwise plug into the same node on the same
  // face at (nearly) the same point - spreads them evenly along that face
  // instead of overlapping for their whole approach into the device. Simply
  // sliding the touchdown point sideways would leave a diagonal kink right
  // at the device (the rest of the route still aims at the ORIGINAL point),
  // so instead each shifted wire gets a small orthogonal dogleg right at the
  // end: straight out from the device by JOG, sideways by the fan offset,
  // then back to whatever the route already does - two clean right angles
  // tucked next to the device instead of one diagonal.
  const FAN_SPACING = 16
  const JOG = 18
  const faceGroups = new Map()
  for (const e of list) {
    const keyA = `${e.node_a_id}:${e.sideA}`
    const keyB = `${e.node_b_id}:${e.sideB}`
    if (!faceGroups.has(keyA)) faceGroups.set(keyA, [])
    if (!faceGroups.has(keyB)) faceGroups.set(keyB, [])
    faceGroups.get(keyA).push({ edge: e, end: 'a' })
    faceGroups.get(keyB).push({ edge: e, end: 'b' })
  }

  // boxExitSide buckets a wire's exit into just 4 faces, so two wires that
  // happen to round to the same face - e.g. one running straight up from a
  // node and another leaving it on a steep diagonal - can land in the same
  // faceGroups bucket despite their touchdowns already sitting far apart
  // (near-opposite corners of that face). Fanning those out anyway would tug
  // the already-clear one sideways for nothing, so each bucket is split into
  // proximity clusters first; only a cluster that actually has 2+ touchdowns
  // within FAN_CLUSTER_DIST of one another needs spreading. Kept at (rather
  // than above) FAN_SPACING's own 16px target gap: two touchdowns already
  // farther apart than fanning would even push them to don't need it.
  const FAN_CLUSTER_DIST = 20
  function touchdownPoint({ edge, end }) {
    return end === 'a' ? { x: edge.x1, y: edge.y1 } : { x: edge.x2, y: edge.y2 }
  }
  function clusterByProximity(entries) {
    const clusters = []
    for (const entry of entries) {
      const p = touchdownPoint(entry)
      const cluster = clusters.find(c => c.some(m => Math.hypot(touchdownPoint(m).x - p.x, touchdownPoint(m).y - p.y) < FAN_CLUSTER_DIST))
      if (cluster) cluster.push(entry)
      else clusters.push([entry])
    }
    return clusters
  }

  for (const group of faceGroups.values()) {
    if (group.length < 2) continue
    for (const entries of clusterByProximity(group)) {
      if (entries.length < 2) continue
      entries.sort((p, q) => p.edge.id - q.edge.id)
      const n = entries.length
      const maxOffset = Math.max(NODE_WIDTH, NODE_HEIGHT) / 2 - 15
      entries.forEach(({ edge: e, end }, idx) => {
        const raw = (idx - (n - 1) / 2) * FAN_SPACING
        const offset = Math.max(-maxOffset, Math.min(maxOffset, raw))
        if (offset === 0) return // dead-center wire in an odd-sized group needs no jog

        const side = end === 'a' ? e.sideA : e.sideB
        const origX = end === 'a' ? e.x1 : e.x2
        const origY = end === 'a' ? e.y1 : e.y2
        const horizontal = side === 'top' || side === 'bottom'
        const outX = side === 'left' ? -JOG : side === 'right' ? JOG : 0
        const outY = side === 'top' ? -JOG : side === 'bottom' ? JOG : 0

        const pullBack = { x: origX + outX, y: origY + outY } // straight out from the device, at the original spot
        const shifted = horizontal ? { x: origX + offset, y: origY } : { x: origX, y: origY + offset } // final touchdown, spread along the face
        const jogAtShift = { x: pullBack.x + (horizontal ? offset : 0), y: pullBack.y + (horizontal ? 0 : offset) } // pulled-out, but at the shifted spot

        if (end === 'a') {
          e.x1 = shifted.x; e.y1 = shifted.y
          e.waypoints = [jogAtShift, pullBack, ...e.waypoints]
        } else {
          e.x2 = shifted.x; e.y2 = shifted.y
          e.waypoints = [...e.waypoints, pullBack, jogAtShift]
        }
      })
    }
  }
  for (const e of list) {
    const mid = polylineMidpoint([{ x: e.x1, y: e.y1 }, ...e.waypoints, { x: e.x2, y: e.y2 }])
    e.midX = mid.x
    e.midY = mid.y
  }

  const polylines = new Map(list.map(e => [e.id, edgePolyline(e)]))

  // Crossing hops apply to every pair of wires - straight or bowed alike -
  // including two wires that share a device at one end (e.g. two cables
  // fanning out from the same switch can still cross each other's routed
  // path further along). The two wires actually meeting AT that shared
  // device isn't itself a "crossing" needing a hop, but that's already
  // handled below: segmentIntersection ignores hits within 4% of either
  // segment's ends, and the shared device sits exactly at one end of each
  // wire's polyline, so it's naturally excluded without special-casing it
  // here. Only the higher-id wire in a pair hops, so a crossing pair never
  // both try to jump at the same spot. segmentIndex records which leg of the
  // polyline the crossing falls on, so edgePathD() can splice the hop in at
  // the right place while preserving the wire's overall shape. A bowed wire
  // can legitimately cross another wire more than once, so every crossing
  // found gets its own hop rather than stopping at the first - otherwise a
  // real second crossing renders as a bare, un-hopped notch.
  for (const e1 of list) {
    const poly1 = polylines.get(e1.id)
    const crossings = []
    for (const e2 of list) {
      if (e1.id <= e2.id) continue
      const poly2 = polylines.get(e2.id)
      for (let i = 0; i < poly1.length - 1; i++) {
        for (let j = 0; j < poly2.length - 1; j++) {
          const hit = segmentIntersection(poly1[i].x, poly1[i].y, poly1[i + 1].x, poly1[i + 1].y, poly2[j].x, poly2[j].y, poly2[j + 1].x, poly2[j + 1].y)
          if (hit) {
            crossings.push({ x: hit.x, y: hit.y, segmentIndex: i })
            break // at most one hit per (i,j2) leg pair - a straight leg can't cross another straight leg twice
          }
        }
      }
    }
    crossings.sort((c1, c2) => c1.segmentIndex - c2.segmentIndex)

    // A bowed wire is sampled into many short legs, so one true crossing can
    // land right on the boundary between two adjacent legs and get detected
    // twice, a hair's width apart - rendering as two overlapping hops jammed
    // together instead of one clean jump. Merge any crossings closer than a
    // hop's own width into a single hop.
    const merged = []
    for (const c of crossings) {
      const prev = merged[merged.length - 1]
      if (prev && Math.hypot(c.x - prev.x, c.y - prev.y) < HOP_RADIUS * 4) continue
      merged.push(c)
    }
    e1.crossings = merged
  }

  return list
})

// Builds the SVG path "d" for one wire by walking its polyline (straight, or
// bent through detour waypoints) and splicing a small semicircular hop in
// wherever it crosses another independent wire.
function edgePathD(e) {
  const polyline = edgePolyline(e)
  if (!e.crossings.length) {
    let d = `M ${polyline[0].x} ${polyline[0].y}`
    for (let i = 1; i < polyline.length; i++) d += ` L ${polyline[i].x} ${polyline[i].y}`
    return d
  }

  let d = `M ${polyline[0].x} ${polyline[0].y}`
  let ci = 0
  for (let i = 0; i < polyline.length - 1; i++) {
    const from = polyline[i], to = polyline[i + 1]
    while (ci < e.crossings.length && e.crossings[ci].segmentIndex === i) {
      const c = e.crossings[ci]
      const segDx = to.x - from.x, segDy = to.y - from.y
      const segLen = Math.hypot(segDx, segDy) || 1
      const ux = segDx / segLen, uy = segDy / segLen
      d += ` L ${c.x - ux * HOP_RADIUS} ${c.y - uy * HOP_RADIUS}`
      d += ` A ${HOP_RADIUS} ${HOP_RADIUS} 0 0 1 ${c.x + ux * HOP_RADIUS} ${c.y + uy * HOP_RADIUS}`
      ci++
    }
    d += ` L ${to.x} ${to.y}`
  }
  return d
}

// Same clipping applied to the in-progress wire preview, so the cable being
// dragged also hugs the source device's edge instead of starting mid-box.
const wirePreviewLine = computed(() => {
  if (!wiring.value) return null
  const from = nodeCenter(wiring.value.fromNodeId)
  const clipped = rectEdgePoint(from.x, from.y, NODE_WIDTH / 2, NODE_HEIGHT / 2, wiring.value.x, wiring.value.y)
  return { x1: clipped.x, y1: clipped.y, x2: wiring.value.x, y2: wiring.value.y }
})

const rewirePreviewLine = computed(() => {
  if (!rewiring.value) return null
  const from = nodeCenter(rewiring.value.fixedNodeId)
  const clipped = rectEdgePoint(from.x, from.y, NODE_WIDTH / 2, NODE_HEIGHT / 2, rewiring.value.x, rewiring.value.y)
  return { x1: clipped.x, y1: clipped.y, x2: rewiring.value.x, y2: rewiring.value.y }
})

// Dedicated (fully opaque) status classes, defined below in <style scoped> -
// deliberately NOT reusing the app's shared .device-card-up/-down/-flickering
// classes, since those are translucent (bg-status-up/25 etc.) by design for
// cards sitting on a plain surface. On the canvas that translucency let the
// dotted background bleed through the node, so topology nodes get their own
// solid backgrounds instead.
// A node's live status: a linked node takes it from its device, a
// standalone node from its own user-chosen status field.
function nodeEffectiveStatus(node) {
  return String((node.linked_device ? node.linked_device.status : node.status) || 'UNKNOWN').toUpperCase()
}

function nodeStatusClass(node) {
  const status = nodeEffectiveStatus(node)
  if (status === 'UP') return 'topology-node-up'
  if (status === 'DOWN') return 'topology-node-down'
  if (status === 'FLICKERING') return 'topology-node-flickering'
  return 'topology-node-unknown'
}

// A wire's color reflects the health of what it connects: flickering on
// either end takes priority (a wire touching an unstable device is itself
// suspect, whatever its other end is doing), otherwise both ends up is the
// only case that reads as fully healthy. Anything else (e.g. a down
// endpoint with no flickering) keeps the default neutral wire color.
function edgeStatusClass(statusA, statusB) {
  if (statusA === 'FLICKERING' || statusB === 'FLICKERING') return 'topology-edge-flickering'
  if (statusA === 'UP' && statusB === 'UP') return 'topology-edge-up'
  return ''
}

// Prefer the linked device's real IP (kept live); fall back to the node's own
// user-entered IP, which only ever applies to standalone nodes.
function displayIp(node) {
  return node.linked_device?.ip || node.ip || ''
}

// Places a new node near the center of whatever part of the infinite canvas
// the user is currently looking at (not always world-origin, since pan can
// have moved the visible area anywhere), staggered so it doesn't land on top
// of (or touching) an existing device.
function nextNodePosition() {
  const viewportCenterX = canvasRef.value ? canvasRef.value.clientWidth / 2 : 400
  const viewportCenterY = canvasRef.value ? canvasRef.value.clientHeight / 2 : 300
  const baseX = (viewportCenterX - pan.value.x) / zoom.value - NODE_WIDTH / 2
  const baseY = (viewportCenterY - pan.value.y) / zoom.value - NODE_HEIGHT / 2
  for (let i = 0; i < 200; i++) {
    const x = Math.round(baseX + (i % 6) * 150)
    const y = Math.round(baseY + Math.floor(i / 6) * 130)
    if (!collidesWithAnother(null, x, y)) return { x, y }
  }
  return { x: Math.round(baseX), y: Math.round(baseY) }
}

// ── Canvas panning (drag empty space) ────────────────────────────────────────
// Pure JS offset applied via CSS transform - deliberately not native element
// scrolling (scrollLeft/scrollTop), whose semantics differ under RTL and
// which caps panning to a finite scrollWidth/scrollHeight. This gives a true
// unbounded canvas in every direction, like Packet Tracer/Visio, with no
// scrollbars.
const canvasRef = ref(null)
const pan = ref({ x: 0, y: 0 })
const panState = ref(null)

// ── Zoom (mouse wheel, anchored to the cursor) ───────────────────────────────
const ZOOM_MIN = 0.2
const ZOOM_MAX = 3
const zoom = ref(1)

function onCanvasWheel(event) {
  if (!canvasRef.value) return
  const oldZoom = zoom.value
  const step = event.deltaY > 0 ? -0.05 : 0.05
  const nextZoom = Math.min(ZOOM_MAX, Math.max(ZOOM_MIN, oldZoom + step))
  if (nextZoom === oldZoom) return

  // Keep the world point currently under the cursor fixed on screen, so
  // zooming feels anchored to the mouse instead of the canvas's origin.
  const rect = canvasRef.value.getBoundingClientRect()
  const cursorX = event.clientX - rect.left
  const cursorY = event.clientY - rect.top
  const worldX = (cursorX - pan.value.x) / oldZoom
  const worldY = (cursorY - pan.value.y) / oldZoom

  pan.value = {
    x: cursorX - worldX * nextZoom,
    y: cursorY - worldY * nextZoom,
  }
  zoom.value = nextZoom
}

// "Back to normal": frame every device and center on them. Zooms out just
// enough to fit them all when they don't already fit at 100%, but never
// zooms IN past 100% just because there's extra room - real size is
// preferred whenever everything is already visible at it.
const FIT_VIEW_PADDING = 80

function fitView() {
  if (!canvasRef.value) return
  if (!nodes.value.length && !blocks.value.length) {
    zoom.value = 1
    pan.value = { x: 0, y: 0 }
    return
  }

  let minX = Infinity, minY = Infinity, maxX = -Infinity, maxY = -Infinity
  for (const n of nodes.value) {
    minX = Math.min(minX, n.x)
    minY = Math.min(minY, n.y)
    maxX = Math.max(maxX, n.x + NODE_WIDTH)
    maxY = Math.max(maxY, n.y + NODE_HEIGHT)
  }
  for (const b of blocks.value) {
    minX = Math.min(minX, b.x)
    minY = Math.min(minY, b.y)
    maxX = Math.max(maxX, b.x + b.width)
    maxY = Math.max(maxY, b.y + b.height)
  }

  const viewportW = canvasRef.value.clientWidth
  const viewportH = canvasRef.value.clientHeight
  const contentW = (maxX - minX) + FIT_VIEW_PADDING * 2
  const contentH = (maxY - minY) + FIT_VIEW_PADDING * 2

  const fitZoom = Math.min(viewportW / contentW, viewportH / contentH)
  const nextZoom = Math.min(1, Math.max(ZOOM_MIN, Math.min(ZOOM_MAX, fitZoom)))

  const centerX = (minX + maxX) / 2
  const centerY = (minY + maxY) / 2
  pan.value = {
    x: viewportW / 2 - centerX * nextZoom,
    y: viewportH / 2 - centerY * nextZoom,
  }
  zoom.value = nextZoom
}

function onCanvasPointerDown(event) {
  if (event.button !== 0) return
  if (event.target.closest('[data-node-id]') || event.target.closest('[data-block-id]') || event.target.closest('.topology-edge-line')) return
  closeEdgeMenu()
  closeCanvasContextMenu()
  panState.value = { startX: event.clientX, startY: event.clientY, panX: pan.value.x, panY: pan.value.y }
  window.addEventListener('pointermove', onCanvasPointerMove)
  window.addEventListener('pointerup', onCanvasPointerUp)
}
function onCanvasPointerMove(event) {
  const state = panState.value
  if (!state) return
  pan.value = {
    x: state.panX + (event.clientX - state.startX),
    y: state.panY + (event.clientY - state.startY),
  }
}
function onCanvasPointerUp() {
  panState.value = null
  window.removeEventListener('pointermove', onCanvasPointerMove)
  window.removeEventListener('pointerup', onCanvasPointerUp)
}

function pointerToCanvas(event) {
  const rect = canvasRef.value.getBoundingClientRect()
  return {
    x: (event.clientX - rect.left - pan.value.x) / zoom.value,
    y: (event.clientY - rect.top - pan.value.y) / zoom.value,
  }
}

// ── Node drag ────────────────────────────────────────────────────────────────
const dragState = ref(null)

function onNodePointerDown(node, event) {
  if (event.button !== 0) return
  event.preventDefault()
  event.stopPropagation()
  const pos = pointerToCanvas(event)
  dragState.value = { nodeId: node.id, offsetX: pos.x - node.x, offsetY: pos.y - node.y, moved: false }
  window.addEventListener('pointermove', onNodePointerMove)
  window.addEventListener('pointerup', onNodePointerUp)
}
function onNodePointerMove(event) {
  const state = dragState.value
  if (!state) return
  const pos = pointerToCanvas(event)
  const node = nodeById(state.nodeId)
  if (!node) return
  // No clamping for canvas bounds - it's unbounded in every direction - but
  // devices may not end up in the same spot or touching. If the full move
  // would collide, try sliding along just one axis (whichever is still
  // clear) so dragging along another device's edge feels like sliding past
  // it rather than snapping to a dead stop.
  const nextX = Math.round(pos.x - state.offsetX)
  const nextY = Math.round(pos.y - state.offsetY)
  if (!collidesWithAnother(node.id, nextX, nextY)) {
    node.x = nextX
    node.y = nextY
  } else if (!collidesWithAnother(node.id, nextX, node.y)) {
    node.x = nextX
  } else if (!collidesWithAnother(node.id, node.x, nextY)) {
    node.y = nextY
  }
  state.moved = true
}
function onNodePointerUp() {
  window.removeEventListener('pointermove', onNodePointerMove)
  window.removeEventListener('pointerup', onNodePointerUp)
  const state = dragState.value
  dragState.value = null
  if (!state?.moved) return
  const node = nodeById(state.nodeId)
  if (!node) return
  topologyStore.updateNodePosition(node.id, node.x, node.y).catch(err => {
    actionError.value = extractError(err, 'שגיאה בעדכון המיקום')
  })
}

// ── Background block move/resize ─────────────────────────────────────────────
// No collision or obstacle-avoidance logic applies to blocks (unlike node
// drag above) - they're free-floating background decoration devices are
// meant to sit on top of, so no clamping beyond the min/max size guard.
function blockById(id) {
  return blocks.value.find(b => b.id === id)
}

const blockDragState = ref(null)
function onBlockPointerDown(block, event) {
  if (event.button !== 0) return
  event.preventDefault()
  event.stopPropagation()
  const pos = pointerToCanvas(event)
  blockDragState.value = { blockId: block.id, offsetX: pos.x - block.x, offsetY: pos.y - block.y, moved: false }
  window.addEventListener('pointermove', onBlockPointerMove)
  window.addEventListener('pointerup', onBlockPointerUp)
}
function onBlockPointerMove(event) {
  const state = blockDragState.value
  if (!state) return
  const pos = pointerToCanvas(event)
  const block = blockById(state.blockId)
  if (!block) return
  block.x = Math.round(pos.x - state.offsetX)
  block.y = Math.round(pos.y - state.offsetY)
  state.moved = true
}
function onBlockPointerUp() {
  window.removeEventListener('pointermove', onBlockPointerMove)
  window.removeEventListener('pointerup', onBlockPointerUp)
  const state = blockDragState.value
  blockDragState.value = null
  if (!state?.moved) return
  const block = blockById(state.blockId)
  if (!block) return
  topologyStore.updateBlockGeometry(block.id, block.x, block.y, block.width, block.height).catch(err => {
    actionError.value = extractError(err, 'שגיאה בעדכון מיקום אזור הרקע')
  })
}

const blockResizeState = ref(null)
function onBlockResizePointerDown(block, corner, event) {
  if (event.button !== 0) return
  event.preventDefault()
  event.stopPropagation()
  const pos = pointerToCanvas(event)
  blockResizeState.value = {
    blockId: block.id, corner,
    startX: pos.x, startY: pos.y,
    startWidth: block.width, startHeight: block.height,
    startBlockX: block.x, startBlockY: block.y,
    moved: false,
  }
  window.addEventListener('pointermove', onBlockResizePointerMove)
  window.addEventListener('pointerup', onBlockResizePointerUp)
}
function onBlockResizePointerMove(event) {
  const state = blockResizeState.value
  if (!state) return
  const pos = pointerToCanvas(event)
  const block = blockById(state.blockId)
  if (!block) return
  const dx = pos.x - state.startX
  const dy = pos.y - state.startY
  const clamp = v => Math.round(Math.min(BLOCK_MAX_SIZE, Math.max(BLOCK_MIN_SIZE, v)))

  // Each corner grows away from its opposite edge, which stays anchored in
  // place - e.g. dragging the nw handle keeps the se corner fixed. Deriving
  // x/y from that fixed edge (rather than tracking a running delta) keeps
  // the anchor exact even once width/height hit the min/max clamp.
  const growsRight = state.corner === 'se' || state.corner === 'ne'
  const growsDown = state.corner === 'se' || state.corner === 'sw'

  const newWidth = clamp(state.startWidth + (growsRight ? dx : -dx))
  const newHeight = clamp(state.startHeight + (growsDown ? dy : -dy))

  block.width = newWidth
  block.height = newHeight
  block.x = growsRight ? state.startBlockX : state.startBlockX + state.startWidth - newWidth
  block.y = growsDown ? state.startBlockY : state.startBlockY + state.startHeight - newHeight
  state.moved = true
}
function onBlockResizePointerUp() {
  window.removeEventListener('pointermove', onBlockResizePointerMove)
  window.removeEventListener('pointerup', onBlockResizePointerUp)
  const state = blockResizeState.value
  blockResizeState.value = null
  if (!state?.moved) return
  const block = blockById(state.blockId)
  if (!block) return
  topologyStore.updateBlockGeometry(block.id, block.x, block.y, block.width, block.height).catch(err => {
    actionError.value = extractError(err, 'שגיאה בעדכון גודל אזור הרקע')
  })
}

// ── Add / edit background block ──────────────────────────────────────────────
const blockFormState = ref(null)
function openCreateBlockDialog() {
  actionError.value = null
  const viewportCenterX = canvasRef.value ? canvasRef.value.clientWidth / 2 : 400
  const viewportCenterY = canvasRef.value ? canvasRef.value.clientHeight / 2 : 300
  const x = Math.round((viewportCenterX - pan.value.x) / zoom.value - BLOCK_DEFAULT_WIDTH / 2)
  const y = Math.round((viewportCenterY - pan.value.y) / zoom.value - BLOCK_DEFAULT_HEIGHT / 2)
  blockFormState.value = {
    mode: 'create',
    title: '',
    titleSize: BLOCK_DEFAULT_TITLE_SIZE,
    note: '',
    noteSize: BLOCK_DEFAULT_NOTE_SIZE,
    color: BLOCK_DEFAULT_COLOR,
    x, y,
    width: BLOCK_DEFAULT_WIDTH,
    height: BLOCK_DEFAULT_HEIGHT,
  }
}
function openEditBlockDialog(block) {
  actionError.value = null
  blockFormState.value = {
    mode: 'edit',
    id: block.id,
    title: block.title,
    titleSize: block.title_size || BLOCK_DEFAULT_TITLE_SIZE,
    note: block.note || '',
    noteSize: block.note_size || BLOCK_DEFAULT_NOTE_SIZE,
    color: block.color,
    x: block.x, y: block.y,
    width: block.width,
    height: block.height,
  }
}
function closeBlockFormDialog() {
  if (working.value) return
  actionError.value = null
  blockFormState.value = null
}
async function submitBlockForm() {
  const state = blockFormState.value
  if (!state) return
  const trimmedTitle = state.title?.trim()
  if (!trimmedTitle) return
  const width = Math.min(BLOCK_MAX_SIZE, Math.max(BLOCK_MIN_SIZE, Number(state.width) || BLOCK_DEFAULT_WIDTH))
  const height = Math.min(BLOCK_MAX_SIZE, Math.max(BLOCK_MIN_SIZE, Number(state.height) || BLOCK_DEFAULT_HEIGHT))
  const titleSize = Math.min(BLOCK_TITLE_SIZE_MAX, Math.max(BLOCK_TITLE_SIZE_MIN, Number(state.titleSize) || BLOCK_DEFAULT_TITLE_SIZE))
  const noteSize = Math.min(BLOCK_TITLE_SIZE_MAX, Math.max(BLOCK_TITLE_SIZE_MIN, Number(state.noteSize) || BLOCK_DEFAULT_NOTE_SIZE))

  working.value = true
  actionError.value = null
  try {
    if (state.mode === 'create') {
      await topologyStore.addBlock({
        topology_id: topology.value.id,
        title: trimmedTitle,
        title_size: titleSize,
        note: state.note?.trim() || '',
        note_size: noteSize,
        color: state.color,
        x: state.x, y: state.y,
        width, height,
      })
    } else {
      const block = blockById(state.id)
      await topologyStore.updateBlock(state.id, { title: trimmedTitle, title_size: titleSize, note: state.note?.trim() || '', note_size: noteSize, color: state.color })
      if (block && (width !== block.width || height !== block.height)) {
        await topologyStore.updateBlockGeometry(state.id, block.x, block.y, width, height)
      }
    }
    blockFormState.value = null
  } catch (err) {
    actionError.value = extractError(err, 'שגיאה בשמירת אזור הרקע')
  } finally {
    working.value = false
  }
}

// ── Delete background block ──────────────────────────────────────────────────
const blockDeleteTarget = ref(null)
function openDeleteBlockDialog(block) {
  actionError.value = null
  blockDeleteTarget.value = { id: block.id, title: block.title }
}
function closeDeleteBlockDialog() {
  if (working.value) return
  actionError.value = null
  blockDeleteTarget.value = null
}
async function confirmDeleteBlock() {
  const target = blockDeleteTarget.value
  if (!target) return
  working.value = true
  actionError.value = null
  try {
    await topologyStore.removeBlock(target.id)
    blockDeleteTarget.value = null
  } catch (err) {
    actionError.value = extractError(err, 'שגיאה במחיקת אזור הרקע')
  } finally {
    working.value = false
  }
}

// ── Wiring (connect two nodes) ────────────────────────────────────────────────
const wiring = ref(null)

function onConnectHandlePointerDown(node, event) {
  event.preventDefault()
  const pos = pointerToCanvas(event)
  wiring.value = { fromNodeId: node.id, x: pos.x, y: pos.y }
  window.addEventListener('pointermove', onWirePointerMove)
  window.addEventListener('pointerup', onWirePointerUp)
}
function onWirePointerMove(event) {
  if (!wiring.value) return
  const pos = pointerToCanvas(event)
  wiring.value.x = pos.x
  wiring.value.y = pos.y
}
function onWirePointerUp(event) {
  window.removeEventListener('pointermove', onWirePointerMove)
  window.removeEventListener('pointerup', onWirePointerUp)
  const from = wiring.value
  wiring.value = null
  if (!from) return
  const targetEl = document.elementFromPoint(event.clientX, event.clientY)?.closest('[data-node-id]')
  const targetId = targetEl ? Number(targetEl.dataset.nodeId) : null
  if (!targetId || targetId === from.fromNodeId) return
  topologyStore.addEdge({ topology_id: topology.value.id, node_a_id: from.fromNodeId, node_b_id: targetId }).catch(err => {
    actionError.value = extractError(err, 'שגיאה בהוספת החיווט')
  })
}

// ── Rewiring (drag an existing edge's endpoint to a different device) ───────
const rewiring = ref(null)

function onEdgeEndpointPointerDown(edge, end, event) {
  event.preventDefault()
  closeEdgeMenu()
  const pos = pointerToCanvas(event)
  const fixedNodeId = end === 'a' ? edge.node_b_id : edge.node_a_id
  rewiring.value = { edgeId: edge.id, end, fixedNodeId, x: pos.x, y: pos.y }
  window.addEventListener('pointermove', onRewirePointerMove)
  window.addEventListener('pointerup', onRewirePointerUp)
}
function onRewirePointerMove(event) {
  if (!rewiring.value) return
  const pos = pointerToCanvas(event)
  rewiring.value.x = pos.x
  rewiring.value.y = pos.y
}
function onRewirePointerUp(event) {
  window.removeEventListener('pointermove', onRewirePointerMove)
  window.removeEventListener('pointerup', onRewirePointerUp)
  const rw = rewiring.value
  rewiring.value = null
  if (!rw) return
  const targetEl = document.elementFromPoint(event.clientX, event.clientY)?.closest('[data-node-id]')
  const targetId = targetEl ? Number(targetEl.dataset.nodeId) : null
  if (!targetId || targetId === rw.fixedNodeId) return
  const payload = rw.end === 'a' ? { node_a_id: targetId } : { node_b_id: targetId }
  topologyStore.updateEdgeEndpoint(rw.edgeId, payload).catch(err => {
    actionError.value = extractError(err, 'שגיאה בעדכון החיווט')
  })
}

// ── Edge context menu ────────────────────────────────────────────────────────
const edgeContextMenu = ref({ visible: false, id: null, x: 0, y: 0, label: '', labelSize: BLOCK_DEFAULT_NOTE_SIZE })
// While the menu is open for this edge, preview the slider's live value on
// the canvas; it's only persisted to the server once שמור is pressed.
function edgeLabelSize(edge) {
  if (edgeContextMenu.value.visible && edgeContextMenu.value.id === edge.id) {
    return Math.min(BLOCK_TITLE_SIZE_MAX, Math.max(BLOCK_TITLE_SIZE_MIN, Number(edgeContextMenu.value.labelSize) || BLOCK_DEFAULT_NOTE_SIZE))
  }
  return edge.label_size || BLOCK_DEFAULT_NOTE_SIZE
}
function openEdgeMenu(edge, event) {
  edgeContextMenu.value = { visible: true, id: edge.id, x: event.clientX, y: event.clientY, label: edge.label || '', labelSize: edge.label_size || BLOCK_DEFAULT_NOTE_SIZE }
}
function closeEdgeMenu() {
  if (edgeContextMenu.value.visible) edgeContextMenu.value = { ...edgeContextMenu.value, visible: false }
}

// ── Canvas (empty space) context menu ────────────────────────────────────────
const canvasContextMenu = ref({ visible: false, x: 0, y: 0 })
function onCanvasContextMenu(event) {
  if (event.target.closest('[data-node-id]') || event.target.closest('[data-block-id]') || event.target.closest('.topology-edge-line') || event.target.closest('.topology-edge-endpoint-hit')) return
  event.preventDefault()
  closeEdgeMenu()
  canvasContextMenu.value = { visible: true, x: event.clientX, y: event.clientY }
}
function closeCanvasContextMenu() {
  if (canvasContextMenu.value.visible) canvasContextMenu.value = { ...canvasContextMenu.value, visible: false }
}
function createDeviceFromCanvasMenu() {
  closeCanvasContextMenu()
  openCreateDeviceDialog()
}
function createBlockFromCanvasMenu() {
  closeCanvasContextMenu()
  openCreateBlockDialog()
}
async function saveEdgeLabel() {
  const { id, label, labelSize } = edgeContextMenu.value
  const clampedSize = Math.min(BLOCK_TITLE_SIZE_MAX, Math.max(BLOCK_TITLE_SIZE_MIN, Number(labelSize) || BLOCK_DEFAULT_NOTE_SIZE))
  closeEdgeMenu()
  try {
    await topologyStore.updateEdge(id, { label: label.trim(), label_size: clampedSize })
  } catch (err) {
    actionError.value = extractError(err, 'שגיאה בעדכון תווית החיווט')
  }
}
async function deleteEdgeFromMenu() {
  const id = edgeContextMenu.value.id
  closeEdgeMenu()
  try {
    await topologyStore.removeEdge(id)
  } catch (err) {
    actionError.value = extractError(err, 'שגיאה במחיקת החיווט')
  }
}

// ── Rename topology ────────────────────────────────────────────────────────
const renameState = ref(null)
function openRenameDialog() {
  actionError.value = null
  renameState.value = { name: topology.value.name, note: topology.value.note || '' }
}
function closeRenameDialog() {
  if (working.value) return
  actionError.value = null
  renameState.value = null
}
async function submitRename() {
  const state = renameState.value
  if (!state) return
  const trimmedName = state.name?.trim()
  if (!trimmedName) return
  working.value = true
  actionError.value = null
  try {
    if (trimmedName !== topology.value.name) await topologyStore.updateTopology(topology.value.id, trimmedName)
    if ((state.note ?? '') !== (topology.value.note || '')) await topologyStore.updateTopologyNote(topology.value.id, state.note ?? '')
    renameState.value = null
  } catch (err) {
    actionError.value = extractError(err, 'שגיאה בשמירת הטופולוגיה')
  } finally {
    working.value = false
  }
}

async function toggleTopologySaved() {
  if (!topology.value || savingTopology.value) return
  savingTopology.value = true
  actionError.value = null
  try {
    await topologyStore.setTopologySaved(topology.value.id, !topology.value.saved)
  } catch (err) {
    actionError.value = extractError(err, 'שגיאה בעדכון הטופולוגיה')
  } finally {
    savingTopology.value = false
  }
}

// ── Delete topology ──────────────────────────────────────────────────────────
const deleteTopologyConfirm = ref(false)
function openDeleteTopologyDialog() {
  actionError.value = null
  deleteTopologyConfirm.value = true
}
function closeDeleteTopologyDialog() {
  if (working.value) return
  actionError.value = null
  deleteTopologyConfirm.value = false
}
async function confirmDeleteTopology() {
  if (!topology.value) return
  working.value = true
  actionError.value = null
  try {
    await topologyStore.deleteTopology(topology.value.id)
    router.push('/topologies')
  } catch (err) {
    actionError.value = extractError(err, 'שגיאה במחיקת הטופולוגיה')
    working.value = false
  }
}

// ── Add / edit device node ────────────────────────────────────────────────────
const deviceFormState = ref(null)
let dashboardsLoadPromise = null

// dashboardStore already eagerly loads every dashboard's full nested
// panels/devices on first use, so the "link existing device" picker can
// filter by dashboard/panel and search entirely client-side - no server
// round-trip per keystroke and no arbitrary result cap.
function ensureDashboardsLoaded() {
  if (dashboardStore.dashboards.length || dashboardsLoadPromise) return
  dashboardsLoadPromise = dashboardStore.fetchDashboards({ silent: true }).finally(() => {
    dashboardsLoadPromise = null
  })
}

const allLinkableDevices = computed(() => {
  const list = []
  for (const dash of dashboardStore.dashboards) {
    for (const panel of dash.panels || []) {
      for (const dev of panel.devices || []) {
        list.push({ ...dev, dashboard_id: dash.id, dashboard_name: dash.name, panel_id: panel.id, panel_name: panel.name })
      }
    }
  }
  return list
})

const dashboardFilterOptions = computed(() =>
  dashboardStore.dashboards.map(d => ({ id: d.id, name: d.name, panelCount: d.panels?.length || 0 }))
)

const panelFilterOptions = computed(() => {
  const dashId = deviceFormState.value?.filterDashboardId
  const seen = new Map()
  for (const dash of dashboardStore.dashboards) {
    if (dashId && dash.id !== dashId) continue
    for (const panel of dash.panels || []) {
      if (!seen.has(panel.id)) {
        seen.set(panel.id, { id: panel.id, name: panel.name, dashboard_name: dash.name, deviceCount: panel.devices?.length || 0 })
      }
    }
  }
  return Array.from(seen.values())
})

const filteredLinkableDevices = computed(() => {
  const state = deviceFormState.value
  if (!state) return []
  const q = state.deviceSearchQuery.trim().toLowerCase()
  const excludeNodeId = state.mode === 'edit' ? state.id : null
  return allLinkableDevices.value
    .filter(d => !state.filterDashboardId || d.dashboard_id === state.filterDashboardId)
    .filter(d => !state.filterPanelId || d.panel_id === state.filterPanelId)
    .filter(d => !q || d.name.toLowerCase().includes(q) || (d.ip || '').toLowerCase().includes(q))
    .map(d => ({ ...d, alreadyLinked: nodes.value.some(n => n.id !== excludeNodeId && n.device_id === d.id) }))
})

const selectedDeviceCount = computed(() => deviceFormState.value?.selectedDeviceIds?.length || 0)

const canSubmitDeviceForm = computed(() => {
  const state = deviceFormState.value
  if (!state || working.value) return false
  if (state.linkMode === 'link') {
    if (selectedDeviceCount.value === 0) return false
    if (selectedDeviceCount.value === 1) return Boolean(state.name?.trim())
    return true
  }
  return Boolean(state.name?.trim()) && Boolean(state.status)
})

function openCreateDeviceDialog() {
  actionError.value = null
  deviceFormState.value = {
    mode: 'create',
    linkMode: 'standalone',
    name: '',
    type: DEVICE_TYPE_OPTIONS[0].value,
    selectedDeviceIds: [],
    deviceIp: '',
    ip: '',
    status: 'UP',
    deviceSearchQuery: '',
    filterDashboardId: null,
    filterPanelId: null,
  }
}
function openEditDeviceDialog(node) {
  actionError.value = null
  deviceFormState.value = {
    mode: 'edit',
    id: node.id,
    linkMode: node.device_id ? 'link' : 'standalone',
    name: node.name,
    type: node.type,
    selectedDeviceIds: node.device_id ? [node.device_id] : [],
    deviceIp: node.linked_device?.ip || '',
    ip: node.ip || '',
    status: node.status || 'UP',
    deviceSearchQuery: '',
    filterDashboardId: node.linked_device?.dashboard_id || null,
    filterPanelId: null,
  }
  if (node.device_id) ensureDashboardsLoaded()
}
function closeDeviceFormDialog() {
  if (working.value) return
  actionError.value = null
  deviceFormState.value = null
}
function setLinkMode(mode) {
  if (!deviceFormState.value) return
  deviceFormState.value.linkMode = mode
  if (mode === 'standalone') {
    deviceFormState.value.selectedDeviceIds = []
  } else {
    ensureDashboardsLoaded()
  }
}
function unlinkDevice() {
  if (!deviceFormState.value) return
  deviceFormState.value.linkMode = 'standalone'
  deviceFormState.value.selectedDeviceIds = []
  deviceFormState.value.deviceIp = ''
}
function toggleDeviceSelection(device) {
  const state = deviceFormState.value
  if (!state || device.alreadyLinked) return
  const idx = state.selectedDeviceIds.indexOf(device.id)
  if (state.mode === 'edit') {
    // Editing always targets exactly one existing node - picking a new
    // device replaces the previous pick rather than accumulating a list.
    state.selectedDeviceIds = idx === -1 ? [device.id] : []
  } else if (idx === -1) {
    state.selectedDeviceIds = [...state.selectedDeviceIds, device.id]
  } else {
    state.selectedDeviceIds = state.selectedDeviceIds.filter(id => id !== device.id)
  }
  // With exactly one device picked, prefill the (still-editable) name/type/ip
  // fields for the classic single-add flow. With 2+, each new node takes its
  // name/type straight from its own device, so those fields stay hidden.
  if (state.selectedDeviceIds.length === 1) {
    const picked = allLinkableDevices.value.find(d => d.id === state.selectedDeviceIds[0])
    if (picked) {
      state.name = picked.name
      state.type = picked.type
      state.deviceIp = picked.ip || ''
    }
  }
}
// IDs of the currently filtered/visible devices that aren't already linked
// elsewhere in this topology - what "select all" operates over.
const selectableFilteredDeviceIds = computed(() =>
  filteredLinkableDevices.value.filter(d => !d.alreadyLinked).map(d => d.id)
)
const allFilteredSelected = computed(() => {
  const ids = selectableFilteredDeviceIds.value
  const state = deviceFormState.value
  return ids.length > 0 && Boolean(state) && ids.every(id => state.selectedDeviceIds.includes(id))
})
function toggleSelectAllFiltered() {
  const state = deviceFormState.value
  if (!state) return
  const ids = selectableFilteredDeviceIds.value
  if (allFilteredSelected.value) {
    state.selectedDeviceIds = state.selectedDeviceIds.filter(id => !ids.includes(id))
  } else {
    state.selectedDeviceIds = Array.from(new Set([...state.selectedDeviceIds, ...ids]))
  }
}
async function submitDeviceForm() {
  const state = deviceFormState.value
  if (!state) return

  actionError.value = null

  // Bulk path: 2+ existing devices picked at once - each becomes its own
  // topology node using its own name/type; the single-node name/IP duplicate
  // checks below only make sense for one node at a time, so this path skips them.
  if (state.mode === 'create' && state.linkMode === 'link' && state.selectedDeviceIds.length > 1) {
    working.value = true
    try {
      for (const deviceId of state.selectedDeviceIds) {
        const device = allLinkableDevices.value.find(d => d.id === deviceId)
        if (!device) continue
        const pos = nextNodePosition()
        await topologyStore.addNode({
          topology_id: topology.value.id,
          name: device.name,
          type: device.type,
          x: pos.x,
          y: pos.y,
          device_id: device.id,
          ip: '',
        })
      }
      deviceFormState.value = null
    } catch (err) {
      actionError.value = extractError(err, 'שגיאה בהוספת ההתקנים')
    } finally {
      working.value = false
    }
    return
  }

  const trimmedName = state.name?.trim()
  if (!trimmedName) return

  const deviceId = state.linkMode === 'link' ? (state.selectedDeviceIds[0] ?? null) : null
  const ip = state.linkMode === 'standalone' ? (state.ip || '').trim() : ''
  const status = state.linkMode === 'standalone' ? state.status : 'UP'
  const effectiveIp = state.linkMode === 'link' ? (state.deviceIp || '') : ip
  const excludeId = state.mode === 'edit' ? state.id : null

  // Client-side duplicate check against the already-loaded topology, for
  // instant feedback. The backend re-validates independently (see
  // checkTopologyNodeConflicts in topology_handlers.go) as the source of truth.
  const nameLower = trimmedName.toLowerCase()
  if (nodes.value.some(n => n.id !== excludeId && n.name.trim().toLowerCase() === nameLower)) {
    actionError.value = 'כבר קיים התקן בשם זה בטופולוגיה זו'
    return
  }
  if (effectiveIp && nodes.value.some(n => n.id !== excludeId && (n.linked_device?.ip || n.ip) === effectiveIp)) {
    actionError.value = 'כבר קיים התקן עם כתובת IP זו בטופולוגיה זו'
    return
  }

  working.value = true
  try {
    if (state.mode === 'create') {
      const pos = nextNodePosition()
      await topologyStore.addNode({
        topology_id: topology.value.id,
        name: trimmedName,
        type: state.type,
        x: pos.x,
        y: pos.y,
        device_id: deviceId,
        ip,
        status,
      })
    } else {
      await topologyStore.updateNode(state.id, { name: trimmedName, type: state.type, device_id: deviceId, ip, status })
    }
    deviceFormState.value = null
  } catch (err) {
    actionError.value = extractError(err, 'שגיאה בשמירת ההתקן')
  } finally {
    working.value = false
  }
}
function deleteDeviceFromForm() {
  const id = deviceFormState.value?.id
  const name = deviceFormState.value?.name
  deviceFormState.value = null
  if (id) openDeleteNodeDialog({ id, name })
}

// ── Delete device node ────────────────────────────────────────────────────────
const nodeDeleteTarget = ref(null)
function openDeleteNodeDialog(node) {
  actionError.value = null
  nodeDeleteTarget.value = { id: node.id, name: node.name }
}
function closeDeleteNodeDialog() {
  if (working.value) return
  actionError.value = null
  nodeDeleteTarget.value = null
}
async function confirmDeleteNode() {
  const target = nodeDeleteTarget.value
  if (!target) return
  working.value = true
  actionError.value = null
  try {
    await topologyStore.removeNode(target.id)
    nodeDeleteTarget.value = null
  } catch (err) {
    actionError.value = extractError(err, 'שגיאה במחיקת ההתקן')
  } finally {
    working.value = false
  }
}

onMounted(() => {
  window.addEventListener('click', closeEdgeMenu)
  window.addEventListener('click', closeCanvasContextMenu)
})
onUnmounted(() => {
  window.removeEventListener('click', closeEdgeMenu)
  window.removeEventListener('click', closeCanvasContextMenu)
  window.removeEventListener('pointermove', onCanvasPointerMove)
  window.removeEventListener('pointerup', onCanvasPointerUp)
  window.removeEventListener('pointermove', onNodePointerMove)
  window.removeEventListener('pointerup', onNodePointerUp)
  window.removeEventListener('pointermove', onBlockPointerMove)
  window.removeEventListener('pointerup', onBlockPointerUp)
  window.removeEventListener('pointermove', onBlockResizePointerMove)
  window.removeEventListener('pointerup', onBlockResizePointerUp)
  window.removeEventListener('pointermove', onWirePointerMove)
  window.removeEventListener('pointerup', onWirePointerUp)
  window.removeEventListener('pointermove', onRewirePointerMove)
  window.removeEventListener('pointerup', onRewirePointerUp)
})
</script>

<style scoped>
.topology-canvas-viewport {
  /* A true infinite canvas: panning is a JS-tracked offset (pan.x/pan.y)
     applied to .topology-canvas-content via CSS transform, never native
     element scrolling. No scrollLeft/scrollTop involved anywhere, so there
     is no RTL-vs-LTR scroll-semantics mismatch and no finite scroll extent
     to hit a boundary against - it works identically in every direction. */
  position: relative;
  overflow: hidden;
  border: 1px solid #475569;
  border-radius: 0.69rem;
  flex: 1;
  min-height: 420px;
  background-color: #0f172a;
  background-image: radial-gradient(circle, rgba(148, 163, 184, 0.18) 1px, transparent 1px);
  background-size: 22px 22px;
  cursor: grab;
}
.topology-canvas-viewport:active {
  cursor: grabbing;
}
.topology-canvas-content {
  position: relative;
  /* Must match the translate-then-scale math in onCanvasWheel()/pointerToCanvas() -
     scaling around any other origin would shift the content on every zoom step. */
  transform-origin: 0 0;
}
.topology-zoom-indicator {
  position: absolute;
  bottom: 10px;
  right: 10px;
  z-index: 5;
  padding: 2px 8px;
  border-radius: 9999px;
  background: rgba(15, 23, 42, 0.75);
  border: 1px solid #475569;
  color: #cbd5e1;
  font-size: 11px;
  font-variant-numeric: tabular-nums;
  pointer-events: none;
}
.topology-block {
  /* Background-decoration layer: rendered before the edges SVG and node divs
     in DOM order (see template), so both wires and devices always stack
     visually on top of its rectangle/border. Deliberately excluded from
     collidesWithAnother and routeEdge's obstacle list (both only iterate
     nodes.value) - a device is meant to be placeable freely anywhere on/over
     a block. The block's title/note text is intentionally NOT rendered in
     here - see .topology-block-text-layer below, which renders the same
     text after the edges SVG so it stays readable above wires that cross
     the block, while the block's own background/border still sits under
     them. */
  position: absolute;
  border-width: 2px;
  border-style: solid;
  border-radius: 0.69rem;
  box-sizing: border-box;
  cursor: grab;
  touch-action: none;
}
.topology-block:active {
  cursor: grabbing;
}
.topology-block-text-layer {
  /* Mirrors the geometry (left/top/width/height) of the matching
     .topology-block div above via inline style, but is rendered after the
     edges SVG in DOM order (see template) so the title/note text it holds
     paints above wires. pointer-events: none lets clicks/drags pass through
     to the block or nodes underneath - this layer is display-only. */
  position: absolute;
  pointer-events: none;
}
.topology-block-title {
  /* font-size is bound inline per-block (block.title_size) - the user picks
     it via a slider in the add/edit dialog. */
  position: absolute;
  top: 6px;
  left: 10px;
  right: 10px;
  font-weight: 700;
  line-height: 1.3;
  color: #e2e8f0;
  text-shadow: 0 1px 2px rgba(0, 0, 0, 0.6);
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
  pointer-events: none;
}
.topology-block-note {
  /* font-size is bound inline per-block (block.note_size), same as the
     title. top offset is computed in JS (blockNoteTop) to clear the title,
     whose own height varies with its own chosen font size. Clamped to a few
     lines so a long note can't visually overflow the block; the full text
     is still available via the native title-attribute tooltip. */
  position: absolute;
  left: 10px;
  right: 10px;
  margin: 0;
  line-height: 1.4;
  color: #cbd5e1;
  text-shadow: 0 1px 2px rgba(0, 0, 0, 0.6);
  overflow: hidden;
  display: -webkit-box;
  -webkit-line-clamp: 4;
  -webkit-box-orient: vertical;
  pointer-events: none;
}
.topology-block-actions {
  position: absolute;
  top: -10px;
  right: -6px;
  display: flex;
  gap: 2px;
  opacity: 0;
  transition: opacity 0.15s;
}
.topology-block:hover .topology-block-actions {
  opacity: 1;
}
.topology-block-resize-handle {
  position: absolute;
  width: 16px;
  height: 16px;
}
.topology-block-resize-handle--se {
  right: 0;
  bottom: 0;
  cursor: nwse-resize;
  border-bottom: 3px solid rgba(226, 232, 240, 0.55);
  border-right: 3px solid rgba(226, 232, 240, 0.55);
  border-radius: 0 0 0.375rem 0;
}
.topology-block-resize-handle--nw {
  left: 0;
  top: 0;
  cursor: nwse-resize;
  border-top: 3px solid rgba(226, 232, 240, 0.55);
  border-left: 3px solid rgba(226, 232, 240, 0.55);
  border-radius: 0.375rem 0 0 0;
}
.topology-block-resize-handle--ne {
  right: 0;
  top: 0;
  cursor: nesw-resize;
  border-top: 3px solid rgba(226, 232, 240, 0.55);
  border-right: 3px solid rgba(226, 232, 240, 0.55);
  border-radius: 0 0.375rem 0 0;
}
.topology-block-resize-handle--sw {
  left: 0;
  bottom: 0;
  cursor: nesw-resize;
  border-bottom: 3px solid rgba(226, 232, 240, 0.55);
  border-left: 3px solid rgba(226, 232, 240, 0.55);
  border-radius: 0 0 0 0.375rem;
}
.topology-edges-layer {
  position: absolute;
  overflow: visible;
  pointer-events: none;
}
.topology-edge-line {
  stroke: #64748b;
  stroke-width: 3.5;
  pointer-events: stroke;
  cursor: pointer;
}
.topology-edge-terminal {
  fill: #94a3b8;
  stroke: #0f172a;
  stroke-width: 1.5;
  pointer-events: none;
}
.topology-edge-endpoint-hit {
  fill: transparent;
  pointer-events: all;
  cursor: grab;
}
.topology-edge-endpoint-hit:hover {
  fill: rgba(59, 130, 246, 0.3);
  stroke: rgba(59, 130, 246, 0.6);
  stroke-width: 1;
}
.topology-edge-endpoint-hit:active {
  cursor: grabbing;
}
.topology-edge-line:hover {
  stroke: #94a3b8;
  stroke-width: 4.5;
}
.topology-edge-up {
  stroke: #15803d;
}
.topology-edge-up:hover {
  stroke: #16a34a;
}
.topology-edge-flickering {
  stroke: #f97316;
}
.topology-edge-flickering:hover {
  stroke: #fb923c;
}
/* Animated highlight traveling along a healthy/flickering wire, layered on
   top of the solid .topology-edge-line so the wire stays fully solid and
   clickable underneath - this overlay is purely decorative
   (pointer-events: none) and never the click target. */
.topology-edge-pulse {
  fill: none;
  pointer-events: none;
}
.topology-edge-pulse.topology-edge-up {
  stroke: #4ade80;
  stroke-width: 3.5;
  stroke-linecap: round;
  stroke-dasharray: 14 10;
  opacity: 0.85;
  mix-blend-mode: screen;
  animation: topology-edge-flow-up 1.8s linear infinite;
}
.topology-edge-pulse.topology-edge-flickering {
  stroke: #fed7aa;
  stroke-width: 3.5;
  stroke-linecap: round;
  stroke-dasharray: 9 7;
  opacity: 0.9;
  mix-blend-mode: screen;
  animation: topology-edge-flow-flicker 0.45s linear infinite, topology-edge-pulse-glow 0.45s ease-in-out infinite;
}
@keyframes topology-edge-flow-up {
  to {
    stroke-dashoffset: -24;
  }
}
@keyframes topology-edge-flow-flicker {
  to {
    stroke-dashoffset: -16;
  }
}
@keyframes topology-edge-pulse-glow {
  0%, 100% {
    filter: drop-shadow(0 0 4px rgba(251, 146, 60, 0.9));
  }
  50% {
    filter: drop-shadow(0 0 0 rgba(251, 146, 60, 0));
  }
}
@media (prefers-reduced-motion: reduce) {
  .topology-edge-pulse {
    display: none;
  }
}
.topology-edge-label {
  fill: #cbd5e1;
  paint-order: stroke;
  stroke: #0f172a;
  stroke-width: 3;
  text-anchor: middle;
  pointer-events: none;
}
.topology-wire-preview {
  stroke: #3b82f6;
  stroke-width: 3.5;
  stroke-dasharray: 6 4;
  pointer-events: none;
}
.topology-node {
  /* Fixed, not min-height: percentage sizing on a min-height-only (no
     explicit height) ancestor is not guaranteed to resolve, and did not
     reliably stretch .topology-node-shape to fill it - leaving invisible
     empty space below the visible box that wire attachment (which trusts
     NODE_WIDTH/HEIGHT exactly) would reach into while the visible box did
     not, creating a gap between where a wire stops and the border. A fixed
     size keeps the box's real geometry always exactly NODE_WIDTH x
     NODE_HEIGHT, matching the JS constants precisely. */
  position: absolute;
  width: 150px; /* keep in sync with NODE_WIDTH in <script setup> */
  height: 150px; /* keep in sync with NODE_HEIGHT in <script setup> */
  user-select: none;
  touch-action: none;
  cursor: grab;
  z-index: 0;
}
.topology-node:active {
  cursor: grabbing;
}
/* The edit/delete buttons poke slightly outside the node's own box (see
   .topology-node-actions below), so with tightly-packed nodes a neighboring
   node - later in DOM order and thus painted on top by default - can cover
   them. Raising the hovered node's stacking context (exactly when the
   buttons become visible) keeps them clickable regardless of layout. */
.topology-node:hover {
  z-index: 30;
}
.topology-node-shape {
  position: absolute;
  inset: 0;
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 4px;
  padding: 10px 12px;
  border-width: 2px;
  border-style: solid;
  border-radius: 0.69rem;
  text-align: center;
  box-sizing: border-box;
  overflow: visible;
}
.topology-node-fitted-text {
  /* Font-size is computed in JS (nameFontSize/ipFontSize) to the largest
     size that measurably fits NODE_WIDTH, so this never needs to wrap or
     shrink itself - forced single-line so height is always just one line,
     never variable. text-overflow is a last-resort safety net for a name so
     pathologically long it doesn't fit even at the smallest allowed size;
     it does not engage in the normal case. */
  display: block;
  max-width: 100%;
  overflow: hidden;
  white-space: nowrap;
  text-overflow: ellipsis;
}
.topology-node-up {
  @apply bg-green-900 border-status-up;
}
.topology-node-up:hover {
  @apply bg-green-800;
}
.topology-node-down {
  @apply bg-red-900 border-status-down;
}
.topology-node-down:hover {
  @apply bg-red-800;
}
.topology-node-flickering {
  @apply bg-yellow-900 border-status-flickering;
}
.topology-node-flickering:hover {
  @apply bg-yellow-800;
}
.topology-node-unknown {
  @apply bg-gray-700 border-gray-500;
}
.topology-node-unknown:hover {
  @apply bg-gray-600;
}
.topology-node-actions {
  position: absolute;
  top: -10px;
  right: -6px;
  z-index: 2; /* .topology-node-shape (inset:0, later in DOM) would otherwise
                 paint over the bottom half of these buttons, since they poke
                 only partway outside the node's own box. */
  display: flex;
  gap: 2px;
  opacity: 0;
  transition: opacity 0.15s;
}
.topology-node:hover .topology-node-actions {
  opacity: 1;
}
.topology-node-action-btn {
  width: 20px;
  height: 20px;
  border-radius: 9999px;
  display: flex;
  align-items: center;
  justify-content: center;
  font-size: 12px;
  line-height: 1;
  background: #1e293b;
  border: 1px solid #475569;
  color: #e2e8f0;
  cursor: pointer;
  box-shadow: 0 1px 4px rgba(0, 0, 0, 0.6);
}
.topology-node-action-btn:hover {
  background: #334155;
  border-color: #64748b;
}
.topology-node-monitored-badge {
  position: absolute;
  top: 4px;
  right: 4px;
  padding: 1px 6px;
  border-radius: 9999px;
  background: rgba(15, 23, 42, 0.65);
  color: #e2e8f0;
  font-size: 9px;
  font-weight: 700;
  line-height: 1.4;
  white-space: nowrap;
  pointer-events: none;
}
.topology-connect-handle {
  position: absolute;
  bottom: -7px;
  left: 50%;
  transform: translateX(-50%);
  width: 14px;
  height: 14px;
  border-radius: 9999px;
  background: #3b82f6;
  border: 2px solid #0f172a;
  cursor: crosshair;
  opacity: 0;
  transition: opacity 0.15s;
}
.topology-node:hover .topology-connect-handle {
  opacity: 1;
}
.topology-edge-context-menu {
  position: fixed;
  z-index: 50;
  background: #1e293b;
  border: 1px solid #475569;
  border-radius: 0.69rem;
  padding: 8px;
  box-shadow: 0 10px 28px rgba(0, 0, 0, 0.32);
  min-width: 210px;
}
</style>

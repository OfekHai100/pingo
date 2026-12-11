<template>
  <div class="w-full px-4 py-6">
    <div class="flex justify-between items-center mb-6">
      <div>
        <h1 class="text-2xl font-bold">{{ $t('topology.myTopologies') }}</h1>
      </div>
      <div class="flex items-center gap-3">
        <button
          type="button"
          class="mute-filter-toggle"
          :class="{ 'mute-filter-toggle-active': hideAutoCreated }"
          @click="toggleHideAutoCreated"
        >
          <span class="mute-filter-toggle-track"><span class="mute-filter-toggle-knob"></span></span>
          <span class="mute-filter-toggle-label">{{ $t('topology.hideAutoCreated') }}</span>
        </button>
        <button class="btn-primary" :disabled="working" @click="openCreateDialog">
          {{ $t('topology.addTopology') }}
        </button>
      </div>
    </div>

    <div v-if="error || actionError" class="bg-red-900/30 border-r-4 border-red-500 text-red-300 p-4 rounded mb-4">
      <p>{{ actionError || error }}</p>
    </div>

    <div v-if="loading" class="flex justify-center items-center h-64">
      <div class="animate-spin rounded-full h-12 w-12 border-b-2 border-blue-500"></div>
    </div>

    <div v-else-if="!topologies.length" class="bg-dark-card p-6 rounded-lg text-center border border-dark-border">
      <p class="text-dark-muted mb-4">{{ $t('common.noResults') }}</p>
      <button class="btn-primary" :disabled="working" @click="openCreateDialog">{{ $t('topology.createFirst') }}</button>
    </div>

    <div v-else-if="!visibleTopologies.length" class="bg-dark-card p-6 rounded-lg text-center border border-dark-border">
      <p class="text-dark-muted">{{ $t('topology.noAutoCreatedResults') }}</p>
    </div>

    <div v-else class="grid grid-cols-1 md:grid-cols-2 lg:grid-cols-3 gap-4">
      <div
        v-for="topology in visibleTopologies"
        :key="topology.id"
        class="card transition-colors duration-200 cursor-pointer relative group hover:border-blue-500"
        @click="openTopology(topology.id)"
      >
        <div class="flex justify-between items-start mb-4">
          <h2 class="bidi-text text-xl font-semibold text-dark-text flex items-center gap-1.5">
            {{ topology.name }}
            <span v-if="topology.loadFailed" class="text-amber-400" :title="$t('dashboard.loadFailed')" aria-hidden="true">⚠</span>
          </h2>
          <div class="flex items-center gap-2" @click.stop>
            <button
              v-if="topology.auto_created"
              class="text-sm leading-none transition-opacity duration-200"
              :class="topology.saved ? 'text-amber-400 opacity-100' : 'text-dark-muted hover:text-dark-text opacity-0 group-hover:opacity-100'"
              :disabled="savingId === topology.id"
              :title="topology.saved ? $t('topology.unsaveOutageTopology') : $t('topology.saveOutageTopology')"
              @click="toggleSaved(topology)"
            >{{ topology.saved ? '★' : '☆' }}</button>
            <div class="flex items-center gap-2 opacity-0 group-hover:opacity-100 transition-opacity duration-200">
              <button class="text-blue-400 hover:text-blue-300 text-sm" :disabled="working" @click="openEditDialog(topology)">{{ $t('common.edit') }}</button>
              <button class="text-red-400 hover:text-red-300 text-sm" :disabled="working" @click="openDeleteDialog(topology)">{{ $t('common.delete') }}</button>
            </div>
          </div>
        </div>

        <div class="flex justify-between items-center mb-1">
          <span class="text-sm text-dark-muted">{{ $t('topology.nodes') }}:</span>
          <span class="font-bold">{{ topology.nodeCount || 0 }}</span>
        </div>
        <div class="flex justify-between items-center mb-2">
          <span class="text-sm text-dark-muted">{{ $t('topology.wires') }}:</span>
          <span class="font-bold">{{ topology.edgeCount || 0 }}</span>
        </div>

        <div v-if="topology.upDevices || topology.downDevices || topology.flickeringDevices" class="space-y-2">
          <div class="flex items-center">
            <div class="w-3 h-3 rounded-full bg-status-up mr-2"></div>
            <span class="text-sm flex-grow text-dark-muted">{{ $t('common.status.up') }}</span>
            <span class="font-bold text-green-400">{{ topology.upDevices || 0 }}</span>
          </div>
          <div class="flex items-center">
            <div class="w-3 h-3 rounded-full bg-status-flickering mr-2"></div>
            <span class="text-sm flex-grow text-dark-muted">{{ $t('common.status.flickering') }}</span>
            <span class="font-bold text-yellow-400">{{ topology.flickeringDevices || 0 }}</span>
          </div>
          <div class="flex items-center">
            <div class="w-3 h-3 rounded-full bg-status-down mr-2"></div>
            <span class="text-sm flex-grow text-dark-muted">{{ $t('common.status.down') }}</span>
            <span class="font-bold text-red-400">{{ topology.downDevices || 0 }}</span>
          </div>
        </div>

        <p v-if="topology.note" class="mt-3 text-xs text-dark-muted border-t border-dark-border/40 pt-2 line-clamp-2 text-right bidi-text">{{ topology.note }}</p>
      </div>
    </div>

    <AppDialog
      :show="Boolean(formState)"
      :title="formState?.mode === 'create' ? $t('topology.addTopology') : $t('topology.editTopology')"
      @close="closeFormDialog"
    >
      <form class="space-y-4" @submit.prevent="submitForm">
        <div class="space-y-2">
          <label class="block text-sm font-semibold text-dark-text" for="topology-name-input">{{ $t('topology.name') }}</label>
          <input
            id="topology-name-input"
            v-model="formState.name"
            class="form-input text-right"
            type="text"
            maxlength="255"
            required
          >
        </div>

        <div class="space-y-2">
          <label class="block text-sm font-semibold text-dark-text" for="topology-note-input">{{ $t('topology.note') }}</label>
          <textarea
            id="topology-note-input"
            v-model="formState.note"
            class="form-input text-right resize-none"
            rows="3"
            maxlength="1000"
          ></textarea>
        </div>

        <div v-if="actionError" class="rounded-lg border border-red-700 bg-red-900/30 px-3 py-2 text-sm text-red-200">
          {{ actionError }}
        </div>
      </form>

      <template #actions>
        <button class="btn-secondary" :disabled="working" @click="closeFormDialog">{{ $t('common.cancel') }}</button>
        <button class="btn-primary" :disabled="working || !formState?.name?.trim()" @click="submitForm">{{ $t('common.save') }}</button>
      </template>
    </AppDialog>

    <AppDialog
      :show="Boolean(deleteTarget)"
      :title="$t('topology.deleteTopology')"
      @close="closeDeleteDialog"
    >
      <p class="text-sm leading-6 text-dark-muted">
        {{ $t('topology.confirmDelete') }}<br>
        "<span class="bidi-text text-dark-text">{{ deleteTarget?.name }}</span>"
      </p>

      <div v-if="actionError" class="mt-4 rounded-lg border border-red-700 bg-red-900/30 px-3 py-2 text-sm text-red-200">
        {{ actionError }}
      </div>

      <template #actions>
        <button class="btn-secondary" :disabled="working" @click="closeDeleteDialog">{{ $t('common.cancel') }}</button>
        <button class="btn-danger" :disabled="working" @click="confirmDelete">{{ $t('common.delete') }}</button>
      </template>
    </AppDialog>
  </div>
</template>

<script setup>
import { computed, onMounted, ref } from 'vue'
import { useRouter } from 'vue-router'
import { storeToRefs } from 'pinia'
import { useTopologyStore } from '../store/topology'
import { useAuthStore } from '../store/auth'
import AppDialog from '../components/AppDialog.vue'

const router = useRouter()
const topologyStore = useTopologyStore()
const authStore = useAuthStore()
const { topologies, topologiesLoading: loading, topologiesError: error } = storeToRefs(topologyStore)

const working = ref(false)
const actionError = ref(null)
const formState = ref(null)
const savingId = ref(null)
const deleteTarget = ref(null)

// Auto-created (correlated-outage) topologies can quickly outnumber the
// user's own manually-built ones - this toggle lets them filter the
// clutter out without deleting/unsaving anything. Persisted per-user like
// Dashboard.vue's analogous hideMutedFleet toggle.
function hideAutoCreatedStorageKey() {
  return `pingo:v2:hide-auto-created-topologies:${authStore.user?.id ?? 'anonymous'}`
}

// Defaults to on: auto-created topologies are noisy by default, and a
// first-time visitor shouldn't have to discover and flip this toggle just
// to get a clean list. Only an explicit stored '0' (the user turned it off
// themselves) overrides that default.
const hideAutoCreated = ref(true)

function loadHideAutoCreatedState() {
  if (typeof window === 'undefined') return
  const stored = window.localStorage.getItem(hideAutoCreatedStorageKey())
  hideAutoCreated.value = stored === null ? true : stored === '1'
}

function toggleHideAutoCreated() {
  hideAutoCreated.value = !hideAutoCreated.value
  if (typeof window === 'undefined') return
  window.localStorage.setItem(hideAutoCreatedStorageKey(), hideAutoCreated.value ? '1' : '0')
}

const visibleTopologies = computed(() => {
  if (!hideAutoCreated.value) return topologies.value
  return topologies.value.filter(t => !t.auto_created)
})

function extractError(err, fallback) {
  return err?.response?.data?.error || err?.response?.data?.message || fallback
}

function openTopology(id) {
  router.push(`/topologies/${id}`)
}

function openCreateDialog() {
  actionError.value = null
  formState.value = { mode: 'create', name: '', note: '' }
}

function openEditDialog(topology) {
  actionError.value = null
  formState.value = {
    mode: 'edit',
    id: topology.id,
    originalName: topology.name,
    name: topology.name,
    originalNote: topology.note || '',
    note: topology.note || '',
  }
}

function closeFormDialog() {
  if (working.value) return
  actionError.value = null
  formState.value = null
}

async function submitForm() {
  const state = formState.value
  if (!state) return
  const trimmedName = state.name?.trim()
  if (!trimmedName) return
  const trimmedNote = state.note ?? ''

  working.value = true
  actionError.value = null
  try {
    if (state.mode === 'create') {
      const created = await topologyStore.createTopology(trimmedName)
      if (trimmedNote) await topologyStore.updateTopologyNote(created.id, trimmedNote)
    } else {
      if (trimmedName !== state.originalName) await topologyStore.updateTopology(state.id, trimmedName)
      if (trimmedNote !== state.originalNote) await topologyStore.updateTopologyNote(state.id, trimmedNote)
    }
    formState.value = null
    await topologyStore.fetchTopologies()
  } catch (err) {
    actionError.value = extractError(err, 'שגיאה בשמירת הטופולוגיה')
  } finally {
    working.value = false
  }
}

async function toggleSaved(topology) {
  if (savingId.value) return
  savingId.value = topology.id
  actionError.value = null
  try {
    await topologyStore.setTopologySaved(topology.id, !topology.saved)
  } catch (err) {
    actionError.value = extractError(err, 'שגיאה בעדכון הטופולוגיה')
  } finally {
    savingId.value = null
  }
}

function openDeleteDialog(topology) {
  actionError.value = null
  deleteTarget.value = { id: topology.id, name: topology.name }
}

function closeDeleteDialog() {
  if (working.value) return
  actionError.value = null
  deleteTarget.value = null
}

async function confirmDelete() {
  const target = deleteTarget.value
  if (!target) return
  working.value = true
  actionError.value = null
  try {
    await topologyStore.deleteTopology(target.id)
    deleteTarget.value = null
  } catch (err) {
    actionError.value = extractError(err, 'שגיאה במחיקת הטופולוגיה')
  } finally {
    working.value = false
  }
}

onMounted(() => {
  loadHideAutoCreatedState()
  topologyStore.fetchTopologies()
})
</script>

<style scoped>
.mute-filter-toggle {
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

.mute-filter-toggle:hover {
  border-color: rgb(96 165 250 / 0.5);
  color: var(--color-dark-text, #e2e8f0);
}

.mute-filter-toggle.mute-filter-toggle-active {
  border-color: rgb(96 165 250 / 0.7);
  color: rgb(96 165 250);
}

.mute-filter-toggle-track {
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

.mute-filter-toggle-active .mute-filter-toggle-track {
  background: rgb(96 165 250 / 0.9);
}

.mute-filter-toggle-knob {
  position: absolute;
  top: 2px;
  left: 2px;
  width: 12px;
  height: 12px;
  border-radius: 9999px;
  background: #fff;
  transition: transform 0.15s;
}

.mute-filter-toggle-active .mute-filter-toggle-knob {
  transform: translateX(12px);
}
</style>

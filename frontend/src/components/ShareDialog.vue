<template>
  <AppDialog
    :show="show"
    :title="entityType === 'dashboard' ? 'שיתוף לוח בקרה' : 'שיתוף פאנל'"
    @close="$emit('close')"
  >
    <div class="space-y-4">
      <!-- Current shares -->
      <div>
        <div class="text-sm font-semibold text-dark-text mb-2">שיתופים פעילים</div>
        <div v-if="shares.length === 0" class="text-xs text-dark-muted">אין שיתופים פעילים</div>
        <ul v-else class="space-y-1">
          <li
            v-for="share in shares"
            :key="share.id"
            class="flex items-center justify-between rounded px-2 py-1.5 bg-dark-surface text-sm"
          >
            <span class="text-dark-text">
              <span v-if="share.shared_to_user_id == null" class="font-semibold">כל המשתמשים</span>
              <span v-else class="bidi-text">{{ share.shared_to_username || `#${share.shared_to_user_id}` }}</span>
            </span>
            <button
              class="text-xs text-red-400 hover:text-red-300"
              :disabled="working"
              @click="removeShare(share)"
            >
              הסר
            </button>
          </li>
        </ul>
      </div>

      <!-- Add share -->
      <div class="border-t border-dark-border pt-3 space-y-2">
        <div class="text-sm font-semibold text-dark-text">הוסף שיתוף</div>
        <div class="flex gap-2">
          <select v-model="selectedUserID" class="form-input flex-1 text-right">
            <option :value="null">כל המשתמשים</option>
            <option
              v-for="user in availableUsers"
              :key="user.id"
              :value="user.id"
            >
              {{ user.username }}
            </option>
          </select>
          <button
            class="btn-primary whitespace-nowrap"
            :disabled="working || alreadyShared(selectedUserID)"
            @click="addShare"
          >
            שתף
          </button>
        </div>
        <div v-if="alreadyShared(selectedUserID)" class="text-xs text-yellow-400">
          {{ selectedUserID == null ? 'כבר משותף עם כולם' : 'משתמש זה כבר מוסף' }}
        </div>
      </div>

      <div v-if="error" class="rounded-lg border border-red-700 bg-red-900/30 px-3 py-2 text-sm text-red-200">
        {{ error }}
      </div>
    </div>

    <template #actions>
      <button class="btn-secondary" @click="$emit('close')">סגור</button>
    </template>
  </AppDialog>
</template>

<script setup>
import { ref, computed, watch } from 'vue'
import AppDialog from './AppDialog.vue'
import apiService from '../services/api'
import { useAuthStore } from '../store/auth'
import { translateApiError } from '../utils/apiErrors'

const props = defineProps({
  show: { type: Boolean, required: true },
  entityType: { type: String, required: true }, // 'dashboard' | 'panel'
  entityId: { type: Number, default: null },
})
const emit = defineEmits(['close'])

const authStore = useAuthStore()
const shares = ref([])
const allUsers = ref([])
const selectedUserID = ref(null)
const working = ref(false)
const error = ref(null)

const availableUsers = computed(() =>
  allUsers.value.filter(u => u.id !== authStore.user?.id && u.role !== 'admin')
)

function alreadyShared(userId) {
  if (userId == null) return shares.value.some(s => s.shared_to_user_id == null)
  return shares.value.some(s => s.shared_to_user_id === userId)
}

async function load() {
  if (!props.entityId) return
  error.value = null
  try {
    const [sharesResp, usersResp] = await Promise.all([
      props.entityType === 'dashboard'
        ? apiService.getDashboardShares(props.entityId)
        : apiService.getPanelShares(props.entityId),
      apiService.getUsers(),
    ])
    shares.value = sharesResp.data || []
    allUsers.value = usersResp.data || []
  } catch {
    error.value = 'שגיאה בטעינת השיתופים'
  }
}

async function addShare() {
  if (!props.entityId) return
  working.value = true
  error.value = null
  try {
    const resp = props.entityType === 'dashboard'
      ? await apiService.createDashboardShare(props.entityId, { user_id: selectedUserID.value })
      : await apiService.createPanelShare(props.entityId, { user_id: selectedUserID.value })
    shares.value.push(resp.data)
    selectedUserID.value = null
  } catch (e) {
    error.value = translateApiError(e, 'שגיאה בשמירת השיתוף')
  } finally {
    working.value = false
  }
}

async function removeShare(share) {
  if (!props.entityId) return
  working.value = true
  error.value = null
  try {
    if (props.entityType === 'dashboard') {
      await apiService.deleteDashboardShare(props.entityId, share.id)
    } else {
      await apiService.deletePanelShare(props.entityId, share.id)
    }
    shares.value = shares.value.filter(s => s.id !== share.id)
  } catch (e) {
    error.value = translateApiError(e, 'שגיאה בהסרת השיתוף')
  } finally {
    working.value = false
  }
}

watch(() => [props.show, props.entityId], ([show]) => {
  if (show) {
    selectedUserID.value = null
    error.value = null
    load()
  } else {
    shares.value = []
  }
})
</script>

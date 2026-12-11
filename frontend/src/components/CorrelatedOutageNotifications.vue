<template>
  <Teleport to="body">
    <div
      v-if="isVisible"
      class="fixed bottom-4 right-4 z-50 w-[24rem] max-w-[calc(100vw-2rem)] space-y-2"
    >
      <CorrelatedOutageCard
        v-for="item in notifications"
        :key="item.id"
        :hop="item.hop"
        :hop-devices="item.hopDevices"
        :targets="item.targets"
        :timestamp="item.timestamp"
        dismissible
        @dismiss="store.remove(item.id)"
        @go-to-device="goToDevice"
      />
    </div>
  </Teleport>
</template>

<script setup>
import { computed } from 'vue'
import { useRouter } from 'vue-router'
import { useCorrelatedOutageNotificationsStore } from '../store/correlatedOutageNotifications'
import CorrelatedOutageCard from './CorrelatedOutageCard.vue'

const router = useRouter()
const store = useCorrelatedOutageNotificationsStore()

function goToDevice(deviceId) {
  if (!deviceId) return
  router.push(`/device/${deviceId}`)
}

const notifications = computed(() => store.notifications)
const isVisible = computed(() => notifications.value.length > 0)
</script>

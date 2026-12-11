<template>
  <div v-if="store.isVisible" class="host-network-banner" :class="bannerClass">
    <div class="host-network-banner-inner">
      <span class="host-network-badge">{{ badgeText }}</span>
      <span class="bidi-text">{{ messageText }}</span>
      <span v-if="detailText" class="font-mono" dir="ltr">{{ detailText }}</span>
      <span class="host-network-time">{{ formattedTime }}</span>
    </div>
  </div>
</template>

<script setup>
import { computed, onMounted } from 'vue'
import { formatDateTime24 } from '../utils/dateTime'
import {
  useHostNetworkStatusStore,
  HOST_NETWORK_REASON_GATEWAY,
  HOST_NETWORK_REASON_DOMAIN,
  HOST_NETWORK_REASON_MASSIVE_OUTAGE
} from '../store/hostNetworkStatus'

const store = useHostNetworkStatusStore()

// The WebSocket message only fires on transitions - a freshly loaded client
// needs this snapshot to know whether the banner should already be showing.
onMounted(() => {
  if (!store.loaded) store.fetchInitial()
})

const bannerClass = computed(() => {
  switch (store.reason) {
    case HOST_NETWORK_REASON_GATEWAY:
    case HOST_NETWORK_REASON_DOMAIN:
      return 'host-network-banner--critical'
    case HOST_NETWORK_REASON_MASSIVE_OUTAGE:
      return 'host-network-banner--outage'
    default:
      return ''
  }
})

const badgeText = computed(() => {
  switch (store.reason) {
    case HOST_NETWORK_REASON_GATEWAY:
      return 'תקלת רשת מקומית'
    case HOST_NETWORK_REASON_DOMAIN:
      return 'תקלת רשת מקומית'
    case HOST_NETWORK_REASON_MASSIVE_OUTAGE:
      return 'נפילה מאסיבית'
    default:
      return ''
  }
})

const messageText = computed(() => {
  switch (store.reason) {
    case HOST_NETWORK_REASON_GATEWAY:
      return 'השרת המנטר אינו מחובר לשער ברירת המחדל (Default Gateway) - כל הסטטוסים המוצגים כרגע אינם אמינים.'
    case HOST_NETWORK_REASON_DOMAIN:
      return 'השרת המנטר אינו מחובר לדומיין - כל הסטטוסים המוצגים כרגע אינם אמינים.'
    case HOST_NETWORK_REASON_MASSIVE_OUTAGE:
      return `כל ${store.totalDeviceCount} ההתקנים המנוטרים אינם זמינים, בעוד שחיבור השרת המנטר לרשת תקין - ייתכן כשל תשתיתי רחב היקף.`
    default:
      return ''
  }
})

const detailText = computed(() => {
  if (store.reason === HOST_NETWORK_REASON_GATEWAY) return store.gatewayIp
  if (store.reason === HOST_NETWORK_REASON_DOMAIN) return store.domainName
  return ''
})

const formattedTime = computed(() => (store.checkedAt ? formatDateTime24(store.checkedAt) : ''))
</script>

<style scoped>
.host-network-banner {
  /* An in-flow flex child of .app-container (see App.vue), sitting above
     .nav-shell -- not position:fixed. This banner used to be position:fixed
     + Teleport-ed to <body>, which overlaid it on top of the nav bar instead
     of pushing it down, silently eating clicks on every nav button while
     visible. .app-container itself never scrolls (only .app-main's interior
     does), so being in normal flow here keeps it just as permanently visible
     as the nav bar already is, without the overlap. */
  flex-shrink: 0;
  padding: 8px 16px;
  text-align: center;
  border-bottom: 1px solid rgba(251, 146, 60, 0.4);
  background: rgba(120, 53, 15, 0.95);
  color: #fed7aa;
}

.host-network-banner--critical {
  background: rgba(127, 29, 29, 0.95);
  border-bottom-color: rgba(248, 113, 113, 0.5);
  color: #fecaca;
}

.host-network-banner--outage {
  background: rgba(120, 53, 15, 0.95);
  border-bottom-color: rgba(251, 146, 60, 0.5);
  color: #fed7aa;
}

.host-network-banner-inner {
  display: flex;
  flex-wrap: wrap;
  align-items: baseline;
  justify-content: center;
  gap: 8px;
  font-size: 13px;
}

.host-network-badge {
  flex-shrink: 0;
  font-size: 10px;
  font-weight: 700;
  padding: 1px 8px;
  border-radius: 9999px;
  background: rgba(255, 255, 255, 0.12);
  letter-spacing: 0.02em;
}

.host-network-time {
  flex-shrink: 0;
  opacity: 0.75;
  font-size: 11px;
}
</style>

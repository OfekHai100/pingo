<template>
  <div class="hn-indicators">
    <span class="hn-indicator" :class="`hn-indicator--${gateway.state}`" :title="gateway.tooltip">
      <span class="hn-indicator-dot" aria-hidden="true"></span>
      {{ gateway.label }}
    </span>
    <span class="hn-indicator" :class="`hn-indicator--${domain.state}`" :title="domain.tooltip">
      <span class="hn-indicator-dot" aria-hidden="true"></span>
      {{ domain.label }}
    </span>
  </div>
</template>

<script setup>
import { computed, onMounted } from 'vue'
import {
  useHostNetworkStatusStore,
  HOST_NETWORK_STATUS_UP,
  HOST_NETWORK_STATUS_FLICKERING,
  HOST_NETWORK_STATUS_DOWN
} from '../store/hostNetworkStatus'

const store = useHostNetworkStatusStore()

// Same guarded fetch as HostNetworkStatusBanner.vue - whichever of the two
// mounts first performs it, the other is a no-op via store.loaded.
onMounted(() => {
  if (!store.loaded) store.fetchInitial()
})

// Maps a domain.Status* value (the same vocabulary a real device's status
// uses - the gateway/domain controller are monitored through the identical
// state machine) to an indicator visual state + Hebrew description.
function describeStatus(status, ip) {
  switch (status) {
    case HOST_NETWORK_STATUS_UP:
      return { state: 'ok', detail: ip ? `מחובר (${ip})` : 'מחובר' }
    case HOST_NETWORK_STATUS_FLICKERING:
      return { state: 'flickering', detail: ip ? `לא יציב (${ip})` : 'לא יציב' }
    case HOST_NETWORK_STATUS_DOWN:
      return { state: 'down', detail: ip ? `לא פעיל (${ip})` : 'לא פעיל' }
    default:
      return { state: 'neutral', detail: 'לא נבדק עדיין' }
  }
}

const gateway = computed(() => {
  if (!store.active) {
    return {
      state: 'inactive',
      label: 'שער ברירת מחדל',
      tooltip: 'ניטור מצב הרשת המקומית אינו פעיל (זמין ב-Windows בלבד, ניתן להפעיל בקובץ ההגדרות של השרת)'
    }
  }
  const { state, detail } = describeStatus(store.gatewayStatus, store.gatewayIp)
  const prefix = state === 'down' || state === 'flickering'
    ? 'השרת המנטר אינו מחובר כרגע לשער ברירת המחדל'
    : 'השרת המנטר'
  return {
    state,
    label: 'שער ברירת מחדל',
    tooltip: state === 'down'
      ? `${prefix} - כל הסטטוסים המוצגים כרגע אינם אמינים (${detail})`
      : `${prefix} - שער ברירת מחדל: ${detail}`
  }
})

const domain = computed(() => {
  if (!store.active) {
    return {
      state: 'inactive',
      label: 'דומיין/קבוצת עבודה',
      tooltip: 'ניטור מצב הרשת המקומית אינו פעיל (זמין ב-Windows בלבד, ניתן להפעיל בקובץ ההגדרות של השרת)'
    }
  }
  if (!store.domainJoined) {
    return {
      state: 'neutral',
      label: 'דומיין/קבוצת עבודה',
      tooltip: 'השרת המנטר אינו חבר בדומיין (Workgroup) - אין בדיקת קישוריות רלוונטית'
    }
  }
  const label = store.domainName || 'דומיין'
  if (!store.domainChecked) {
    return {
      state: 'neutral',
      label,
      tooltip: 'בדיקת החיבור לדומיין דולגה בבדיקה האחרונה (למשל כי השער מנותק, או שהבדיקה כבויה בהגדרות)'
    }
  }
  const { state, detail } = describeStatus(store.domainStatus, '')
  return {
    state,
    label,
    tooltip: state === 'down'
      ? `השרת המנטר אינו מחובר לבקר הדומיין (${label}) - כל הסטטוסים המוצגים כרגע אינם אמינים`
      : `השרת המנטר מחובר לדומיין ${label} - בקר הדומיין: ${detail}`
  }
})
</script>

<style scoped>
.hn-indicators {
  display: inline-flex;
  align-items: center;
  gap: 0.4rem;
}

.hn-indicator {
  display: inline-flex;
  align-items: center;
  gap: 0.4rem;
  padding: 0.28rem 0.6rem;
  font-size: 0.78rem;
  font-weight: 600;
  color: var(--color-dark-muted, #94a3b8);
  background: var(--color-dark-surface, #0f172a);
  border: 1px solid var(--color-dark-border, #2d2d2d);
  border-radius: 0.54rem;
  white-space: nowrap;
}

.hn-indicator-dot {
  width: 8px;
  height: 8px;
  flex-shrink: 0;
  border-radius: 9999px;
  background: rgb(100 116 139 / 0.6);
}

.hn-indicator--ok {
  color: #6ee7b7;
  border-color: rgb(16 185 129 / 0.4);
}
.hn-indicator--ok .hn-indicator-dot {
  background: #10b981;
  box-shadow: 0 0 4px rgb(16 185 129 / 0.7);
}

.hn-indicator--flickering {
  color: #fde68a;
  border-color: rgb(250 204 21 / 0.5);
}
.hn-indicator--flickering .hn-indicator-dot {
  background: #facc15;
  box-shadow: 0 0 4px rgb(250 204 21 / 0.7);
}

.hn-indicator--down {
  color: #fca5a5;
  border-color: rgb(239 68 68 / 0.5);
}
.hn-indicator--down .hn-indicator-dot {
  background: #ef4444;
  box-shadow: 0 0 4px rgb(239 68 68 / 0.7);
}

.hn-indicator--neutral,
.hn-indicator--inactive {
  color: var(--color-dark-muted, #94a3b8);
}
</style>

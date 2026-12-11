<template>
  <section class="card overflow-hidden">
    <div class="px-6 py-4 border-b border-dark-border">
      <h2 class="text-lg font-semibold text-dark-text">{{ $t('admin.alertNotifications') }}</h2>
      <p class="mt-1 text-sm text-dark-muted">{{ $t('admin.alertNotificationsHelp') }}</p>
    </div>

    <div v-if="loading" class="px-6 py-8 text-center text-dark-muted text-sm">{{ $t('common.loading') }}</div>
    <div v-else-if="loadError" class="px-6 py-6 text-red-300 text-sm">{{ loadError }}</div>

    <div v-else class="divide-y divide-dark-border">
      <!-- Chat -->
      <div class="p-4 space-y-4">
        <div class="flex items-center justify-between gap-3">
          <div>
            <div class="text-sm font-semibold text-dark-text">{{ $t('admin.alertChatTitle') }}</div>
            <div class="mt-0.5 text-xs text-dark-muted">{{ $t('admin.alertChatHelp') }}</div>
          </div>
          <label class="inline-flex items-center gap-2 cursor-pointer shrink-0">
            <span class="text-xs text-dark-muted">{{ $t('admin.alertEnable') }}</span>
            <input v-model="chat.enabled" type="checkbox" class="h-4 w-4 rounded" />
          </label>
        </div>

        <div v-if="chat.enabled" class="space-y-3">
          <div>
            <label class="block text-xs font-medium text-dark-muted mb-1">{{ $t('admin.alertProvider') }}</label>
            <select v-model="chat.provider" class="form-input w-full sm:w-64">
              <option value="telegram">{{ $t('admin.alertProviderTelegram') }}</option>
              <option value="webhook">{{ $t('admin.alertProviderWebhook') }}</option>
              <option value="custom">{{ $t('admin.alertProviderCustom') }}</option>
            </select>
          </div>

          <template v-if="chat.provider === 'telegram'">
            <div>
              <label class="block text-xs font-medium text-dark-muted mb-1">{{ $t('admin.alertTelegramBaseURL') }}</label>
              <input
                v-model="chat.telegram_base_url"
                type="text"
                class="form-input w-full font-mono text-sm"
                dir="ltr"
                :placeholder="$t('admin.alertTelegramBaseURLPlaceholder')"
              />
            </div>
            <div class="grid grid-cols-1 sm:grid-cols-2 gap-3">
              <div>
                <label class="block text-xs font-medium text-dark-muted mb-1">{{ $t('admin.alertTelegramBotToken') }}</label>
                <input
                  v-model="chat.telegram_bot_token"
                  type="password"
                  class="form-input w-full font-mono text-sm"
                  dir="ltr"
                  autocomplete="off"
                  :placeholder="chat.has_bot_token ? $t('admin.alertTelegramBotTokenSet') : ''"
                />
              </div>
              <div>
                <label class="block text-xs font-medium text-dark-muted mb-1">{{ $t('admin.alertTelegramChatID') }}</label>
                <input v-model="chat.telegram_chat_id" type="text" class="form-input w-full font-mono text-sm" dir="ltr" />
              </div>
            </div>
          </template>

          <template v-else-if="chat.provider === 'webhook'">
            <div>
              <label class="block text-xs font-medium text-dark-muted mb-1">{{ $t('admin.alertWebhookURL') }}</label>
              <input v-model="chat.webhook_url" type="text" class="form-input w-full font-mono text-sm" dir="ltr" />
            </div>
            <div>
              <label class="block text-xs font-medium text-dark-muted mb-1">{{ $t('admin.alertMessageField') }}</label>
              <input v-model="chat.message_field" type="text" class="form-input w-full sm:w-64 font-mono text-sm" dir="ltr" placeholder="text" />
            </div>
          </template>

          <template v-else>
            <div class="grid grid-cols-1 sm:grid-cols-3 gap-3">
              <div>
                <label class="block text-xs font-medium text-dark-muted mb-1">{{ $t('admin.alertCustomMethod') }}</label>
                <input v-model="chat.custom_method" type="text" class="form-input w-full font-mono text-sm" dir="ltr" placeholder="POST" />
              </div>
              <div class="sm:col-span-2">
                <label class="block text-xs font-medium text-dark-muted mb-1">{{ $t('admin.alertCustomURL') }}</label>
                <input v-model="chat.custom_url" type="text" class="form-input w-full font-mono text-sm" dir="ltr" />
              </div>
            </div>
            <div>
              <label class="block text-xs font-medium text-dark-muted mb-1">{{ $t('admin.alertCustomHeaders') }}</label>
              <input
                v-model="customHeadersText"
                type="text"
                class="form-input w-full font-mono text-sm"
                dir="ltr"
                :placeholder="$t('admin.alertCustomHeadersPlaceholder')"
              />
            </div>
            <div>
              <label class="block text-xs font-medium text-dark-muted mb-1">{{ $t('admin.alertCustomBodyTemplate') }}</label>
              <textarea v-model="chat.custom_body_template" rows="3" class="form-input w-full font-mono text-sm" dir="ltr"></textarea>
              <div class="mt-1 text-xs text-dark-muted">{{ $t('admin.alertCustomBodyTemplateHelp') }}</div>
              <pre class="mt-1 text-xs font-mono text-dark-muted bg-dark-surface/40 rounded p-2 overflow-x-auto" dir="ltr">{{ customBodyExample }}</pre>
            </div>
          </template>

          <div class="flex items-center gap-3 pt-1">
            <button class="btn-secondary text-sm" :disabled="chatTesting" @click="testChat">
              {{ chatTesting ? $t('admin.alertSendingTest') : $t('admin.alertSendTest') }}
            </button>
            <span v-if="chatTestResult === true" class="text-sm text-green-300">✓ {{ $t('admin.alertTestSuccess') }}</span>
            <span v-else-if="chatTestResult" class="text-sm text-red-300">✗ {{ chatTestResult }}</span>
          </div>
        </div>
      </div>

      <!-- Email -->
      <div class="p-4 space-y-4">
        <div class="flex items-center justify-between gap-3">
          <div>
            <div class="text-sm font-semibold text-dark-text">{{ $t('admin.alertEmailTitle') }}</div>
            <div class="mt-0.5 text-xs text-dark-muted">{{ $t('admin.alertEmailHelp') }}</div>
          </div>
          <label class="inline-flex items-center gap-2 cursor-pointer shrink-0">
            <span class="text-xs text-dark-muted">{{ $t('admin.alertEnable') }}</span>
            <input v-model="email.enabled" type="checkbox" class="h-4 w-4 rounded" />
          </label>
        </div>

        <div v-if="email.enabled" class="space-y-3">
          <div class="grid grid-cols-1 sm:grid-cols-3 gap-3">
            <div class="sm:col-span-2">
              <label class="block text-xs font-medium text-dark-muted mb-1">{{ $t('admin.alertSMTPHost') }}</label>
              <input v-model="email.smtp_host" type="text" class="form-input w-full font-mono text-sm" dir="ltr" />
            </div>
            <div>
              <label class="block text-xs font-medium text-dark-muted mb-1">{{ $t('admin.alertSMTPPort') }}</label>
              <input v-model.number="email.smtp_port" type="number" class="form-input w-full font-mono text-sm" dir="ltr" />
            </div>
          </div>
          <div class="grid grid-cols-1 sm:grid-cols-2 gap-3">
            <div>
              <label class="block text-xs font-medium text-dark-muted mb-1">{{ $t('admin.alertSMTPUsername') }}</label>
              <input v-model="email.username" type="text" class="form-input w-full font-mono text-sm" dir="ltr" autocomplete="off" />
            </div>
            <div>
              <label class="block text-xs font-medium text-dark-muted mb-1">{{ $t('admin.alertSMTPPassword') }}</label>
              <input
                v-model="email.password"
                type="password"
                class="form-input w-full font-mono text-sm"
                dir="ltr"
                autocomplete="off"
                :placeholder="email.has_password ? $t('admin.alertSMTPPasswordSet') : ''"
              />
            </div>
          </div>
          <div>
            <label class="block text-xs font-medium text-dark-muted mb-1">{{ $t('admin.alertFrom') }}</label>
            <input v-model="email.from" type="text" class="form-input w-full font-mono text-sm" dir="ltr" />
          </div>
          <div>
            <label class="block text-xs font-medium text-dark-muted mb-1">{{ $t('admin.alertTo') }}</label>
            <input v-model="emailToText" type="text" class="form-input w-full font-mono text-sm" dir="ltr" placeholder="noc@example.com, oncall@example.com" />
          </div>
          <label class="inline-flex items-center gap-2 cursor-pointer">
            <input v-model="email.use_implicit_tls" type="checkbox" class="h-4 w-4 rounded" />
            <span class="text-xs text-dark-muted">{{ $t('admin.alertUseImplicitTLS') }}</span>
          </label>

          <div class="flex items-center gap-3 pt-1">
            <button class="btn-secondary text-sm" :disabled="emailTesting" @click="testEmail">
              {{ emailTesting ? $t('admin.alertSendingTest') : $t('admin.alertSendTest') }}
            </button>
            <span v-if="emailTestResult === true" class="text-sm text-green-300">✓ {{ $t('admin.alertTestSuccess') }}</span>
            <span v-else-if="emailTestResult" class="text-sm text-red-300">✗ {{ emailTestResult }}</span>
          </div>
        </div>
      </div>

      <!-- Save -->
      <div class="p-4 flex items-center gap-3">
        <button class="btn-primary text-sm" :disabled="saving" @click="save">
          {{ saving ? $t('admin.alertSaving') : $t('admin.alertSave') }}
        </button>
        <Transition enter-active-class="transition duration-200" enter-from-class="opacity-0" enter-to-class="opacity-100">
          <span v-if="saveMsg" class="text-sm text-green-300">{{ saveMsg }}</span>
        </Transition>
        <span v-if="saveError" class="text-sm text-red-300">{{ saveError }}</span>
      </div>
    </div>
  </section>
</template>

<script setup>
import { ref, onMounted, onUnmounted } from 'vue'
import { useI18n } from 'vue-i18n'
import apiService from '../services/api'
import { translateApiError } from '../utils/apiErrors'

const { t } = useI18n()

const loading = ref(true)
const loadError = ref('')
const saving = ref(false)
const saveMsg = ref('')
const saveError = ref('')
let saveMsgTimer = null

const chat = ref({
  enabled: false,
  provider: 'telegram',
  telegram_base_url: '',
  telegram_bot_token: '',
  has_bot_token: false,
  telegram_chat_id: '',
  webhook_url: '',
  message_field: '',
  custom_method: '',
  custom_url: '',
  custom_body_template: '',
})
const customHeadersText = ref('')

const email = ref({
  enabled: false,
  smtp_host: '',
  smtp_port: 587,
  username: '',
  password: '',
  has_password: false,
  from: '',
  use_implicit_tls: false,
})
const emailToText = ref('')

const chatTesting = ref(false)
const chatTestResult = ref(null) // true | string | null
const emailTesting = ref(false)
const emailTestResult = ref(null)

// Shown as a plain-text example under the custom-template textarea — not a
// live binding, just a literal string, so Vue's own {{ }} template compiler
// never sees the Go-template braces inside it.
const customBodyExample = '{"text": {{json .Message}}}'

function applySettings(data) {
  chat.value = {
    enabled: Boolean(data.chat?.enabled),
    provider: data.chat?.provider || 'telegram',
    telegram_base_url: data.chat?.telegram_base_url || '',
    telegram_bot_token: '',
    has_bot_token: Boolean(data.chat?.has_bot_token),
    telegram_chat_id: data.chat?.telegram_chat_id || '',
    webhook_url: data.chat?.webhook_url || '',
    message_field: data.chat?.message_field || '',
    custom_method: data.chat?.custom_method || '',
    custom_url: data.chat?.custom_url || '',
    custom_body_template: data.chat?.custom_body_template || '',
  }
  customHeadersText.value = data.chat?.custom_headers ? JSON.stringify(data.chat.custom_headers) : ''

  email.value = {
    enabled: Boolean(data.email?.enabled),
    smtp_host: data.email?.smtp_host || '',
    smtp_port: data.email?.smtp_port || 587,
    username: data.email?.username || '',
    password: '',
    has_password: Boolean(data.email?.has_password),
    from: data.email?.from || '',
    use_implicit_tls: Boolean(data.email?.use_implicit_tls),
  }
  emailToText.value = (data.email?.to || []).join(', ')
}

async function fetchSettings() {
  loading.value = true
  loadError.value = ''
  try {
    const res = await apiService.getAlertSettings()
    applySettings(res.data)
  } catch (err) {
    loadError.value = translateApiError(err, t('admin.alertLoadError'))
  } finally {
    loading.value = false
  }
}

function buildChatPayload() {
  let customHeaders
  if (chat.value.provider === 'custom' && customHeadersText.value.trim()) {
    try {
      customHeaders = JSON.parse(customHeadersText.value)
    } catch {
      customHeaders = undefined
    }
  }
  return {
    enabled: chat.value.enabled,
    provider: chat.value.provider,
    telegram_base_url: chat.value.telegram_base_url,
    telegram_bot_token: chat.value.telegram_bot_token,
    telegram_chat_id: chat.value.telegram_chat_id,
    webhook_url: chat.value.webhook_url,
    message_field: chat.value.message_field,
    custom_method: chat.value.custom_method,
    custom_url: chat.value.custom_url,
    custom_headers: customHeaders,
    custom_body_template: chat.value.custom_body_template,
  }
}

function buildEmailPayload() {
  return {
    enabled: email.value.enabled,
    smtp_host: email.value.smtp_host,
    smtp_port: Number(email.value.smtp_port) || 0,
    username: email.value.username,
    password: email.value.password,
    from: email.value.from,
    to: emailToText.value.split(',').map(s => s.trim()).filter(Boolean),
    use_implicit_tls: email.value.use_implicit_tls,
  }
}

function errorMessage(err, fallback) {
  return err?.response?.data?.error || translateApiError(err, fallback)
}

async function save() {
  saving.value = true
  saveError.value = ''
  saveMsg.value = ''
  try {
    const res = await apiService.putAlertSettings({ chat: buildChatPayload(), email: buildEmailPayload() })
    applySettings(res.data)
    saveMsg.value = t('admin.alertSaved')
    clearTimeout(saveMsgTimer)
    saveMsgTimer = setTimeout(() => { saveMsg.value = '' }, 4000)
  } catch (err) {
    saveError.value = errorMessage(err, t('admin.alertSaveError'))
  } finally {
    saving.value = false
  }
}

async function testChat() {
  chatTesting.value = true
  chatTestResult.value = null
  try {
    const res = await apiService.testChatAlert(buildChatPayload())
    chatTestResult.value = res.data.success ? true : (res.data.error || t('admin.alertTestFailed'))
  } catch (err) {
    chatTestResult.value = errorMessage(err, t('admin.alertTestFailed'))
  } finally {
    chatTesting.value = false
  }
}

async function testEmail() {
  emailTesting.value = true
  emailTestResult.value = null
  try {
    const res = await apiService.testEmailAlert(buildEmailPayload())
    emailTestResult.value = res.data.success ? true : (res.data.error || t('admin.alertTestFailed'))
  } catch (err) {
    emailTestResult.value = errorMessage(err, t('admin.alertTestFailed'))
  } finally {
    emailTesting.value = false
  }
}

onMounted(fetchSettings)
onUnmounted(() => clearTimeout(saveMsgTimer))
</script>

<template>
  <div class="min-h-screen flex items-center justify-center py-12 px-4 sm:px-6 lg:px-8">
    <div class="max-w-md w-full space-y-8 bg-dark-card p-6 rounded-lg shadow-lg border border-dark-border">
      <div class="text-center">
        <div class="login-wordmark">
          <img src="/pingo-wordmark.png" alt="Pingo" class="login-wm-img" />
        </div>
      </div>

      <div v-if="error" class="bg-red-900/30 border-r-4 border-red-500 text-red-300 p-4 mb-4 rounded" role="alert">
        <p>{{ error }}</p>
      </div>

      <div v-if="success" class="bg-green-900/30 border-r-4 border-green-500 text-green-200 p-4 mb-4 rounded" role="status">
        <p>{{ success }}</p>
      </div>

      <div v-if="!isForgotMode" class="grid grid-cols-2 gap-2 rounded-xl bg-dark-surface p-1">
        <button
          type="button"
          :class="['login-mode-btn', { 'login-mode-btn-active': !isRegisterMode }]"
          @click="setMode('login')"
        >
          {{ $t('login.submit') }}
        </button>
        <button
          type="button"
          :class="['login-mode-btn', { 'login-mode-btn-active': isRegisterMode }]"
          @click="setMode('register')"
        >
          {{ registerTexts.action }}
        </button>
      </div>

      <!-- Forgot password form -->
      <form v-if="isForgotMode" class="mt-8 space-y-4" @submit.prevent="handleForgotPassword">
        <div>
          <label for="fp-username" class="block text-sm font-medium text-dark-muted text-right">
            {{ $t('login.username') }}
          </label>
          <input
            id="fp-username"
            name="fp-username"
            type="text"
            required
            v-model="username"
            class="form-input mt-1 text-right"
            :placeholder="$t('login.username')"
            dir="rtl"
          />
        </div>

        <div>
          <label class="block text-sm font-medium text-dark-muted text-right mb-1">
            הערה למנהל <span class="text-dark-muted/60">(אופציונלי)</span>
          </label>
          <textarea
            v-model="note"
            class="form-input mt-1 text-right resize-none"
            rows="3"
            placeholder="הסבר קצר לבקשה..."
            dir="rtl"
          />
        </div>

        <div>
          <button
            type="submit"
            class="btn-primary w-full flex justify-center py-2 px-4"
            :disabled="loading"
          >
            <span v-if="loading" class="absolute left-0 inset-y-0 flex items-center pl-3">
              <svg class="animate-spin h-5 w-5 text-white" xmlns="http://www.w3.org/2000/svg" fill="none" viewBox="0 0 24 24">
                <circle class="opacity-25" cx="12" cy="12" r="10" stroke="currentColor" stroke-width="4"></circle>
                <path class="opacity-75" fill="currentColor" d="M4 12a8 8 0 018-8V0C5.373 0 0 5.373 0 12h4zm2 5.291A7.962 7.962 0 014 12H0c0 3.042 1.135 5.824 3 7.938l3-2.647z"></path>
              </svg>
            </span>
            {{ $t('login.forgotPasswordSubmit') }}
          </button>
        </div>

        <p class="text-center text-sm text-dark-muted">
          <button type="button" class="text-blue-300 hover:text-blue-200" @click="setMode('login')">
            {{ $t('login.backToLogin') }}
          </button>
        </p>
      </form>

      <!-- Login / Register form -->
      <form v-else class="mt-8 space-y-4" @submit.prevent="handleSubmit">
        <div class="rounded-md shadow-sm space-y-4">
          <div>
            <label for="username" class="block text-sm font-medium text-dark-muted text-right">
              {{ $t('login.username') }}
            </label>
            <input
              id="username"
              name="username"
              type="text"
              required
              v-model="username"
              class="form-input mt-1 text-right"
              :placeholder="$t('login.username')"
              dir="rtl"
            />
          </div>

          <div>
            <label for="password" class="block text-sm font-medium text-dark-muted text-right">
              {{ $t('login.password') }}
            </label>
            <input
              id="password"
              name="password"
              type="password"
              required
              v-model="password"
              class="form-input mt-1 text-right"
              :placeholder="$t('login.password')"
              dir="rtl"
            />
          </div>

          <div v-if="isRegisterMode">
            <label for="confirm-password" class="block text-sm font-medium text-dark-muted text-right">
              {{ registerTexts.confirmPassword }}
            </label>
            <input
              id="confirm-password"
              name="confirm-password"
              type="password"
              required
              v-model="confirmPassword"
              class="form-input mt-1 text-right"
              :placeholder="registerTexts.confirmPassword"
              dir="rtl"
            />
          </div>

          <div v-if="isRegisterMode">
            <label for="register-note" class="block text-sm font-medium text-dark-muted text-right">
              הערה למנהל <span class="text-dark-muted/60">(אופציונלי)</span>
            </label>
            <textarea
              id="register-note"
              v-model="note"
              class="form-input mt-1 text-right resize-none"
              rows="3"
              placeholder="הסבר קצר מי אתה ולמה אתה צריך גישה..."
              dir="rtl"
            />
          </div>
        </div>

        <div v-if="!isRegisterMode" class="flex items-center justify-between">
          <button type="button" class="text-sm text-blue-300 hover:text-blue-200" @click="setMode('forgot')">
            {{ $t('login.forgotPassword') }}
          </button>
          <div class="flex items-center">
            <input
              id="remember-me"
              name="remember-me"
              type="checkbox"
              v-model="rememberMe"
              class="h-4 w-4 text-blue-600 focus:ring-blue-500 border-dark-border bg-dark-surface rounded ml-2"
            />
            <label for="remember-me" class="text-sm text-dark-muted">
              {{ $t('login.rememberMe') }}
            </label>
          </div>
        </div>

        <div>
          <button
            type="submit"
            class="btn-primary w-full flex justify-center py-2 px-4"
            :disabled="loading"
          >
            <span v-if="loading" class="absolute left-0 inset-y-0 flex items-center pl-3">
              <svg class="animate-spin h-5 w-5 text-white" xmlns="http://www.w3.org/2000/svg" fill="none" viewBox="0 0 24 24">
                <circle class="opacity-25" cx="12" cy="12" r="10" stroke="currentColor" stroke-width="4"></circle>
                <path class="opacity-75" fill="currentColor" d="M4 12a8 8 0 018-8V0C5.373 0 0 5.373 0 12h4zm2 5.291A7.962 7.962 0 014 12H0c0 3.042 1.135 5.824 3 7.938l3-2.647z"></path>
              </svg>
            </span>
            {{ isRegisterMode ? registerTexts.submit : $t('login.submit') }}
          </button>
        </div>

        <p class="text-center text-sm text-dark-muted">
          <button type="button" class="text-blue-300 hover:text-blue-200" @click="toggleMode">
            {{ isRegisterMode ? registerTexts.switchToLogin : registerTexts.switchToRegister }}
          </button>
        </p>
      </form>
    </div>
  </div>
</template>

<script setup>
import { computed, ref } from 'vue'
import { useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { useAuthStore } from '../store/auth'
import apiService from '../services/api'

const { t, locale } = useI18n()
const router = useRouter()
const authStore = useAuthStore()

const username = ref('')
const password = ref('')
const confirmPassword = ref('')
const note = ref('')
const rememberMe = ref(false)
const loading = ref(false)
const error = ref('')
const success = ref('')
const mode = ref('login')

const isRegisterMode = computed(() => mode.value === 'register')
const isForgotMode = computed(() => mode.value === 'forgot')
const registerTexts = computed(() => ({
  title: 'הרשמה למערכת',
  action: 'הרשם',
  submit: 'שלח בקשת הרשמה',
  confirmPassword: 'אימות סיסמה',
  switchToRegister: 'אין לך חשבון? הרשם כעת',
  switchToLogin: 'כבר יש לך חשבון? חזר להתחברות',
  passwordMismatch: 'הסיסמאות אינן תואמות',
  success: 'בקשת ההרשמה נשלחה בהצלחה. יש להמתין לאישור מנהל.',
  error: 'לא הצלחנו לשלוח את בקשת ההרשמה',
  unexpected: 'אירעה שגיאה בלתי צפויה בשליחת בקשת ההרשמה',
}))

function clearMessages() {
  error.value = ''
  success.value = ''
}

function setMode(nextMode) {
  mode.value = nextMode
  clearMessages()
  password.value = ''
  confirmPassword.value = ''
  note.value = ''
}

function toggleMode() {
  setMode(isRegisterMode.value ? 'login' : 'register')
}

async function handleForgotPassword() {
  if (!username.value.trim()) {
    error.value = t('login.fillUsername')
    return
  }

  loading.value = true
  clearMessages()

  try {
    await apiService.forgotPassword({ username: username.value.trim(), note: note.value.trim() })
    success.value = t('login.forgotPasswordSuccess')
    username.value = ''
  } catch (err) {
    error.value = t('login.forgotPasswordError')
    console.error(err)
  } finally {
    loading.value = false
  }
}

async function handleSubmit() {
  if (!username.value || !password.value) {
    error.value = t('login.fillBoth')
    return
  }
  if (isRegisterMode.value && password.value !== confirmPassword.value) {
    error.value = registerTexts.value.passwordMismatch
    return
  }

  loading.value = true
  clearMessages()

  try {
    if (isRegisterMode.value) {
      const result = await authStore.register(username.value, password.value, note.value.trim())
      if (result.ok) {
        mode.value = 'login'
        success.value = registerTexts.value.success
        password.value = ''
        confirmPassword.value = ''
      } else {
        error.value = authStore.error || registerTexts.value.error
      }
      return
    }

    const loggedIn = await authStore.login(username.value, password.value)
    if (loggedIn) {
      router.push('/dashboard')
    } else {
      error.value = authStore.error || t('login.error')
    }
  } catch (err) {
    error.value = isRegisterMode.value ? registerTexts.value.unexpected : t('login.unexpected')
    console.error(err)
  } finally {
    loading.value = false
  }
}
</script>

<style scoped>
.login-wordmark {
  display: flex;
  justify-content: center;
}
.login-wm-img {
  width: 100%;
  max-width: 320px;
  height: auto;
}

.login-mode-btn {
  width: 100%;
  border-radius: 1.14rem;
  padding: 0.65rem 0.9rem;
  font-size: 0.95rem;
  font-weight: 700;
  color: #cbd5e1;
  transition: background-color 0.15s ease, color 0.15s ease;
}

.login-mode-btn-active {
  background: rgba(59, 130, 246, 0.18);
  color: #f8fafc;
}
</style>

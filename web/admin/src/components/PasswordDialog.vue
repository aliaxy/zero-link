<template>
  <el-dialog
    v-model="open"
    title="Change password"
    width="min(440px, calc(100vw - 32px))"
    destroy-on-close
    :show-close="!saving"
    :close-on-press-escape="!saving"
    :close-on-click-modal="!saving"
    @close="reset"
  >
    <p class="notice">Changing your password signs you out on every device.</p>
    <el-form label-position="top" :disabled="saving" @submit.prevent="submit">
      <el-form-item label="Current password">
        <el-input v-model="current" autocomplete="current-password" type="password" show-password />
      </el-form-item>
      <el-form-item label="New password">
        <el-input v-model="replacement" autocomplete="new-password" type="password" show-password />
      </el-form-item>
      <el-form-item label="Confirm new password">
        <el-input v-model="confirmation" autocomplete="new-password" type="password" show-password />
      </el-form-item>
      <p v-if="message" role="alert">{{ message }}</p>
      <div class="actions">
        <el-button native-type="button" @click="open = false">Cancel</el-button>
        <el-button type="primary" native-type="submit" :loading="saving">Change password</el-button>
      </div>
    </el-form>
  </el-dialog>
</template>

<script setup>
import { onBeforeUnmount, ref } from 'vue'
import { useAuthStore } from '@/stores/auth'

const open = defineModel({ type: Boolean, required: true })
const auth = useAuthStore()
const current = ref('')
const replacement = ref('')
const confirmation = ref('')
const message = ref('')
const saving = ref(false)

function reset() {
  current.value = replacement.value = confirmation.value = message.value = ''
}
onBeforeUnmount(reset)

function validationError() {
  if (!current.value || !replacement.value || !confirmation.value) return 'Fill in all three fields.'
  if (replacement.value !== confirmation.value) return 'The new passwords do not match.'
  if (new TextEncoder().encode(replacement.value).length > 72) return 'The new password exceeds 72 bytes.'
  return ''
}

async function submit() {
  if (saving.value) return
  message.value = validationError()
  if (message.value) return
  saving.value = true
  try {
    await auth.changePassword(() => ({ current: current.value, replacement: replacement.value }))
    reset()
    open.value = false
  } catch (error) {
    current.value = ''
    const messages = {
      CURRENT_PASSWORD_INVALID: 'The current password is incorrect.',
      RETRY_WRITE: 'Session renewed. Enter your current password again to submit.',
      INVALID_ARGUMENT: 'Check the password requirements.',
      RATE_LIMITED: 'Too many attempts. Try again later.',
    }
    message.value = messages[error.code] ?? 'Could not change your password. Check your session.'
  } finally {
    saving.value = false
  }
}
</script>

<style scoped>
.notice { margin-bottom: 20px; color: var(--color-label-secondary); }
[role="alert"] { margin-bottom: 16px; color: var(--el-color-danger-dark-2); }
.actions { display: flex; justify-content: flex-end; }
</style>

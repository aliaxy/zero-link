<template>
  <router-view v-if="canRender" :key="auth.epoch" />
  <main v-else class="session-page" aria-live="polite">
    <section class="session-card">
      <span class="session-brand">zero·link</span>
      <template v-if="auth.phase === 'unsupported'">
        <h1>Browser support required</h1>
        <p>Use a secure browser with Web Locks, BroadcastChannel and site storage enabled.</p>
      </template>
      <template v-else-if="auth.phase === 'pending-logout'">
        <h1>Confirming sign out</h1>
        <p>Your data is hidden. We’ll finish signing out when you reconnect.</p>
        <el-button type="primary" @click="auth.retry()">Retry sign out</el-button>
      </template>
      <template v-else-if="auth.phase === 'temporary-failure'">
        <h1>Session paused</h1>
        <p v-if="auth.reason === 'OUTCOME_UNKNOWN'">
          Your change may have been saved. Restore the session and check before submitting again.
        </p>
        <p v-else-if="auth.reason === 'RATE_LIMITED'">Too many requests. Wait before retrying.</p>
        <p v-else>We couldn’t verify your session. Check your connection and try again.</p>
        <el-button type="primary" @click="auth.retry()">Restore session</el-button>
        <el-button @click="auth.logout()">Sign out</el-button>
      </template>
      <p v-else>Checking your session…</p>
    </section>
  </main>
</template>

<script setup>
import { computed, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { useAuthStore } from '@/stores/auth'
import { sessionRedirect } from '@/router'

const auth = useAuthStore()
const route = useRoute()
const router = useRouter()
const canRender = computed(() => route.name && (route.meta.public
  ? auth.phase === 'signed-out' : auth.isLoggedIn))

watch([() => auth.phase, () => route.fullPath], () => {
  if (!route.name) return
  const target = sessionRedirect(auth, route)
  if (target) router.replace(target)
}, { immediate: true })
</script>

<style scoped>
.session-page {
  min-height: 100vh;
  display: grid;
  place-items: center;
  background: var(--color-bg);
  padding: 24px;
}

.session-card {
  width: min(100%, 380px);
  background: var(--color-surface);
  padding: 32px;
  border-radius: var(--radius-xl);
  box-shadow: var(--shadow-card);
}

.session-brand {
  font-family: var(--font-mono);
  font-size: 20px;
  color: var(--color-accent);
}

h1 { font-size: 20px; margin-top: 24px; }
p { color: var(--color-label-secondary); margin: 14px 0; }
</style>

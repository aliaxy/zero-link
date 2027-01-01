import { createRouter, createWebHistory } from 'vue-router'

const routes = [
  {
    path: '/login',
    name: 'login',
    component: () => import('@/views/LoginView.vue'),
    meta: { public: true },
  },
  {
    path: '/',
    redirect: '/links',
    component: () => import('@/components/AppLayout.vue'),
    children: [
      {
        path: 'links',
        name: 'links',
        component: () => import('@/views/LinksView.vue'),
      },
      {
        path: 'links/:id',
        name: 'link-detail',
        component: () => import('@/views/LinkDetailView.vue'),
      },
      {
        path: 'links/:id/stats',
        name: 'link-stats',
        component: () => import('@/views/LinkStatsView.vue'),
      },
    ],
  },
]

export function destination(route) {
  const path = route.query.redirect
  return typeof path === 'string' && /^\/links(?:\/\d+(?:\/stats)?)?(?:[?#].*)?$/.test(path)
    ? path : '/links'
}

export function sessionRedirect(auth, to) {
  if (!to.meta.public && auth.phase === 'signed-out') {
    return { name: 'login', query: { redirect: to.fullPath } }
  }
  if (to.name === 'login' && auth.isLoggedIn) return destination(to)
}

export function createAdminRouter(auth, history = createWebHistory()) {
  const router = createRouter({ history, routes })
  router.beforeEach(async (to, from) => {
    await auth.start()
    const target = sessionRedirect(auth, to)
    if (target) return target
    // Initial routing, login and automatic recovery must never extend idle time.
    to.meta.foreground = Boolean(from.name && !from.meta.public && auth.isLoggedIn)
  })
  return router
}

export function takeNavigationActivity(route) {
  const foreground = route.meta.foreground === true
  route.meta.foreground = false
  return foreground
}

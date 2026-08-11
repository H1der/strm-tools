import { createRouter, createWebHistory } from 'vue-router'
import { useAuthStore } from '../store/auth'

const router = createRouter({
  history: createWebHistory(),
  routes: [
    { path: '/login', name: 'login', component: () => import('../views/LoginView.vue') },
    { path: '/register', name: 'register', component: () => import('../views/RegisterView.vue') },
    { path: '/forgot-password', name: 'forgot', component: () => import('../views/ForgotPasswordView.vue') },
    {
      path: '/',
      component: () => import('../layout/MainLayout.vue'),
      redirect: '/configs',
      children: [
        { path: 'configs', name: 'configs', component: () => import('../views/ConfigsView.vue') },
        { path: 'engines', name: 'engines', component: () => import('../views/EnginesView.vue') },
        { path: 'tasks', name: 'tasks', component: () => import('../views/TasksView.vue') },
        { path: 'logs/:configId?', name: 'logs', component: () => import('../views/LogsView.vue') },
        { path: 'invalid', name: 'invalid', component: () => import('../views/InvalidView.vue') },
        { path: 'settings', name: 'settings', component: () => import('../views/SettingsView.vue') },
        { path: 'tools', name: 'tools', component: () => import('../views/ToolsView.vue') },
        { path: 'about', name: 'about', component: () => import('../views/AboutView.vue') },
      ],
    },
  ],
})

router.beforeEach((to) => {
  const auth = useAuthStore()
  if (to.name !== 'login' && to.name !== 'register' && to.name !== 'forgot' && !auth.token) {
    return { name: 'login' }
  }
})

export default router

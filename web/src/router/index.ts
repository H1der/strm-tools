import { createRouter, createWebHistory } from 'vue-router'
import { useAuthStore } from '../store/auth'

const router = createRouter({
  history: createWebHistory(),
  routes: [
    { path: '/login', name: 'login', meta: { title: '登录' }, component: () => import('../views/LoginView.vue') },
    { path: '/register', name: 'register', meta: { title: '注册账号' }, component: () => import('../views/RegisterView.vue') },
    { path: '/forgot-password', name: 'forgot', meta: { title: '重置密码' }, component: () => import('../views/ForgotPasswordView.vue') },
    {
      path: '/',
      component: () => import('../layout/MainLayout.vue'),
      redirect: '/tasks',
      children: [
        { path: 'engines', name: 'engines', meta: { title: '引擎管理' }, component: () => import('../views/EnginesView.vue') },
        { path: 'tasks', name: 'tasks', meta: { title: '任务管理' }, component: () => import('../views/TasksView.vue') },
        { path: 'logs/:taskId?', name: 'logs', meta: { title: '运行日志' }, component: () => import('../views/LogsView.vue') },
        { path: 'invalid', name: 'invalid', meta: { title: '失效记录' }, component: () => import('../views/InvalidView.vue') },
        { path: 'settings', name: 'settings', meta: { title: '系统设置' }, component: () => import('../views/SettingsView.vue') },
        { path: 'tools', name: 'tools', meta: { title: '域名替换' }, component: () => import('../views/ToolsView.vue') },
        { path: 'about', name: 'about', meta: { title: '关于' }, component: () => import('../views/AboutView.vue') },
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

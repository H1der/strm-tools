<template>
  <div class="app-layout">
    <aside class="app-sidebar desktop-only">
      <div class="app-brand">
        <span class="app-brand__mark">ST</span>
        <div>
          <strong>strm-tools</strong>
          <span>媒体任务工作台</span>
        </div>
      </div>

      <nav class="app-nav" aria-label="主导航">
        <p class="app-nav__label">工作区</p>
        <RouterLink
          v-for="item in navItems"
          :key="item.path"
          :to="item.path"
          class="app-nav__item"
        >
          <el-icon><component :is="item.icon" /></el-icon>
          <span>{{ item.label }}</span>
        </RouterLink>
      </nav>

      <div class="app-sidebar__footer">
        <span class="app-sidebar__status" />
        服务已连接
      </div>
    </aside>

    <section class="app-workspace">
      <header class="app-topbar">
        <el-button
          class="icon-button mobile-only"
          text
          aria-label="打开导航"
          title="打开导航"
          @click="drawerVisible = true"
        >
          <el-icon :size="21"><Menu /></el-icon>
        </el-button>
        <div class="app-topbar__mobile-brand mobile-only">strm-tools</div>
        <div class="app-topbar__location desktop-only">
          <span>工作区</span>
          <strong>{{ currentTitle }}</strong>
        </div>

        <el-dropdown trigger="click" @command="onCommand">
          <button class="account-trigger" type="button">
            <span class="account-trigger__avatar"><User /></span>
            <span class="account-trigger__copy desktop-only">
              <strong>{{ auth.username || '管理员' }}</strong>
              <small>本地账户</small>
            </span>
            <el-icon class="desktop-only"><ArrowDown /></el-icon>
          </button>
          <template #dropdown>
            <el-dropdown-menu>
              <el-dropdown-item command="change-password">
                <el-icon><Lock /></el-icon>
                修改密码
              </el-dropdown-item>
              <el-dropdown-item command="logout" divided>
                <el-icon><SwitchButton /></el-icon>
                退出登录
              </el-dropdown-item>
            </el-dropdown-menu>
          </template>
        </el-dropdown>
      </header>

      <main class="app-main">
        <div class="app-main__inner">
          <router-view />
        </div>
      </main>
    </section>

    <el-drawer
      v-model="drawerVisible"
      class="mobile-nav-drawer"
      direction="ltr"
      size="min(82vw, 310px)"
      :with-header="false"
    >
      <div class="app-brand app-brand--drawer">
        <span class="app-brand__mark">ST</span>
        <div>
          <strong>strm-tools</strong>
          <span>媒体任务工作台</span>
        </div>
      </div>
      <nav class="app-nav" aria-label="移动端主导航">
        <p class="app-nav__label">工作区</p>
        <RouterLink
          v-for="item in navItems"
          :key="item.path"
          :to="item.path"
          class="app-nav__item"
          @click="drawerVisible = false"
        >
          <el-icon><component :is="item.icon" /></el-icon>
          <span>{{ item.label }}</span>
        </RouterLink>
      </nav>
    </el-drawer>

    <el-dialog v-model="pwdVisible" title="修改密码" width="440px">
      <el-form class="responsive-form" :model="pwdForm" label-width="88px">
        <el-form-item label="当前密码">
          <el-input v-model="pwdForm.old_password" type="password" show-password autocomplete="current-password" />
        </el-form-item>
        <el-form-item label="新密码">
          <el-input
            v-model="pwdForm.new_password"
            type="password"
            show-password
            autocomplete="new-password"
            placeholder="至少 4 位"
          />
        </el-form-item>
        <el-form-item label="确认密码">
          <el-input v-model="pwdForm.confirm_password" type="password" show-password autocomplete="new-password" />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="pwdVisible = false">取消</el-button>
        <el-button type="primary" :loading="pwdSaving" @click="changePassword">确认修改</el-button>
      </template>
    </el-dialog>
  </div>
</template>

<script setup lang="ts">
import { computed, reactive, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import {
  ArrowDown,
  Connection,
  Document,
  InfoFilled,
  Lock,
  Menu,
  Setting,
  SwitchButton,
  Timer,
  Tools,
  User,
  Warning,
} from '@element-plus/icons-vue'
import { ElMessage } from 'element-plus'
import { useAuthStore } from '../store/auth'
import api from '../api'

const navItems = [
  { path: '/tasks', label: '任务管理', icon: Timer },
  { path: '/engines', label: '引擎管理', icon: Connection },
  { path: '/logs', label: '运行日志', icon: Document },
  { path: '/invalid', label: '失效记录', icon: Warning },
  { path: '/settings', label: '系统设置', icon: Setting },
  { path: '/tools', label: '域名替换', icon: Tools },
  { path: '/about', label: '关于', icon: InfoFilled },
]

const auth = useAuthStore()
const route = useRoute()
const router = useRouter()
const drawerVisible = ref(false)
const pwdVisible = ref(false)
const pwdSaving = ref(false)
const pwdForm = reactive({ old_password: '', new_password: '', confirm_password: '' })
const currentTitle = computed(() => String(route.meta.title || '任务管理'))

function onCommand(cmd: string) {
  if (cmd === 'logout') {
    auth.logout()
    router.push({ name: 'login' })
  } else if (cmd === 'change-password') {
    Object.assign(pwdForm, { old_password: '', new_password: '', confirm_password: '' })
    pwdVisible.value = true
  }
}

async function changePassword() {
  if (!pwdForm.old_password || !pwdForm.new_password || !pwdForm.confirm_password) {
    ElMessage.warning('请完整填写三个密码字段')
    return
  }
  if (pwdForm.new_password !== pwdForm.confirm_password) {
    ElMessage.warning('两次输入的新密码不一致')
    return
  }
  pwdSaving.value = true
  try {
    await api.post('/api/auth/change-password', {
      old_password: pwdForm.old_password,
      new_password: pwdForm.new_password,
    })
    ElMessage.success('密码已修改，请重新登录')
    pwdVisible.value = false
    auth.logout()
    router.push({ name: 'login' })
  } catch (e) {
    /* 拦截器已提示 */
  } finally {
    pwdSaving.value = false
  }
}
</script>

<style scoped>
.app-layout {
  display: flex;
  width: 100%;
  min-height: 100vh;
  background: var(--color-canvas);
}

.app-sidebar {
  position: fixed;
  z-index: 20;
  inset: 0 auto 0 0;
  display: flex;
  width: var(--sidebar-width);
  flex-direction: column;
  background: var(--color-sidebar);
  color: #fff;
}

.app-brand {
  display: flex;
  height: var(--header-height);
  flex: 0 0 auto;
  align-items: center;
  gap: 11px;
  padding: 0 20px;
  border-bottom: 1px solid rgb(255 255 255 / 7%);
}

.app-brand__mark {
  display: inline-flex;
  width: 34px;
  height: 34px;
  flex: 0 0 auto;
  align-items: center;
  justify-content: center;
  border-radius: var(--radius-md);
  background: var(--color-primary);
  color: #fff;
  font-size: 13px;
  font-weight: 750;
}

.app-brand div {
  display: flex;
  min-width: 0;
  flex-direction: column;
}

.app-brand strong {
  color: #fff;
  font-size: 14px;
  font-weight: 700;
}

.app-brand span:last-child {
  color: #84918b;
  font-size: 10px;
}

.app-nav {
  display: flex;
  min-height: 0;
  flex: 1;
  flex-direction: column;
  gap: 4px;
  overflow-y: auto;
  padding: 20px 12px;
}

.app-nav__label {
  margin: 0 10px 8px;
  color: #6f7c76;
  font-size: 10px;
  font-weight: 700;
}

.app-nav__item {
  display: flex;
  height: 42px;
  align-items: center;
  gap: 12px;
  padding: 0 12px;
  border-radius: var(--radius-sm);
  color: #b5c0bb;
  font-size: 13px;
  font-weight: 550;
  transition: background 160ms ease, color 160ms ease;
}

.app-nav__item:hover {
  background: var(--color-sidebar-soft);
  color: #fff;
}

.app-nav__item.router-link-active {
  background: rgb(17 134 111 / 18%);
  color: #77d0b6;
}

.app-nav__item .el-icon {
  flex: 0 0 auto;
  font-size: 17px;
}

.app-sidebar__footer {
  display: flex;
  height: 54px;
  flex: 0 0 auto;
  align-items: center;
  gap: 8px;
  padding: 0 22px;
  border-top: 1px solid rgb(255 255 255 / 7%);
  color: #87938d;
  font-size: 11px;
}

.app-sidebar__status {
  width: 7px;
  height: 7px;
  border-radius: 50%;
  background: #4db78f;
}

.app-workspace {
  display: flex;
  width: calc(100% - var(--sidebar-width));
  min-width: 0;
  min-height: 100vh;
  margin-left: var(--sidebar-width);
  flex-direction: column;
}

.app-topbar {
  position: sticky;
  z-index: 15;
  top: 0;
  display: flex;
  height: var(--header-height);
  flex: 0 0 auto;
  align-items: center;
  gap: 12px;
  padding: 0 28px;
  border-bottom: 1px solid var(--color-line);
  background: rgb(255 255 255 / 94%);
  backdrop-filter: blur(12px);
}

.app-topbar__location {
  display: flex;
  flex-direction: column;
}

.app-topbar__location span {
  color: var(--color-subtle);
  font-size: 10px;
}

.app-topbar__location strong {
  color: var(--color-ink);
  font-size: 14px;
  font-weight: 650;
}

.app-topbar__mobile-brand {
  color: var(--color-ink);
  font-size: 14px;
  font-weight: 700;
}

.account-trigger {
  display: flex;
  min-width: 0;
  align-items: center;
  gap: 10px;
  margin-left: auto;
  padding: 4px;
  border: 0;
  border-radius: var(--radius-sm);
  background: transparent;
  color: var(--color-text);
  cursor: pointer;
}

.account-trigger:hover {
  background: #f1f4f2;
}

.account-trigger__avatar {
  display: inline-flex;
  width: 34px;
  height: 34px;
  flex: 0 0 auto;
  align-items: center;
  justify-content: center;
  border-radius: 50%;
  background: var(--color-primary-soft);
  color: var(--color-primary);
}

.account-trigger__avatar svg {
  width: 16px;
}

.account-trigger__copy {
  display: flex;
  min-width: 80px;
  flex-direction: column;
  align-items: flex-start;
}

.account-trigger__copy strong {
  max-width: 140px;
  overflow: hidden;
  color: var(--color-ink);
  font-size: 12px;
  font-weight: 650;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.account-trigger__copy small {
  color: var(--color-subtle);
  font-size: 10px;
}

.app-main {
  flex: 1;
  min-width: 0;
  padding: 28px;
}

.app-main__inner {
  width: min(100%, 1500px);
  margin: 0 auto;
}

.app-brand--drawer {
  height: var(--header-height);
  margin: 0 -20px;
}

:global(.mobile-nav-drawer) {
  background: var(--color-sidebar);
}

:global(.mobile-nav-drawer .el-drawer__body) {
  display: flex;
  overflow: hidden;
  flex-direction: column;
  padding: 0 20px;
}

@media (max-width: 767px) {
  .app-workspace {
    width: 100%;
    margin-left: 0;
  }

  .app-topbar {
    height: 56px;
    padding: 0 12px;
  }

  .app-main {
    padding: 18px 14px max(24px, env(safe-area-inset-bottom));
  }
}
</style>

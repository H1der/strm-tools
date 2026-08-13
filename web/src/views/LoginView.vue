<template>
  <AuthShell title="欢迎回来" description="登录后继续管理你的媒体任务。">
    <el-form class="auth-form" :model="form" label-position="top" @keyup.enter="submit">
      <el-form-item label="用户名">
        <el-input v-model="form.username" size="large" autocomplete="username" placeholder="请输入用户名">
          <template #prefix><el-icon><User /></el-icon></template>
        </el-input>
      </el-form-item>
      <el-form-item label="密码">
        <el-input
          v-model="form.password"
          type="password"
          size="large"
          show-password
          autocomplete="current-password"
          placeholder="请输入密码"
        >
          <template #prefix><el-icon><Lock /></el-icon></template>
        </el-input>
      </el-form-item>
      <el-button class="auth-submit" type="primary" size="large" :loading="loading" @click="submit">
        登录
      </el-button>
    </el-form>
    <div class="auth-links">
      <router-link to="/register">注册账号</router-link>
      <span />
      <router-link to="/forgot-password">忘记密码</router-link>
    </div>
  </AuthShell>
</template>

<script setup lang="ts">
import { reactive, ref } from 'vue'
import { useRouter } from 'vue-router'
import { Lock, User } from '@element-plus/icons-vue'
import { ElMessage } from 'element-plus'
import AuthShell from '../components/AuthShell.vue'
import { useAuthStore } from '../store/auth'

const router = useRouter()
const auth = useAuthStore()
const loading = ref(false)
const form = reactive({ username: '', password: '' })

async function submit() {
  if (!form.username || !form.password) {
    ElMessage.warning('请输入用户名和密码')
    return
  }
  loading.value = true
  try {
    await auth.login(form.username, form.password)
    ElMessage.success('登录成功')
    router.push('/tasks')
  } catch (e) {
    /* 拦截器已提示 */
  } finally {
    loading.value = false
  }
}
</script>

<style scoped>
.auth-form :deep(.el-form-item) {
  margin-bottom: 20px;
}

.auth-form :deep(.el-form-item__label) {
  margin-bottom: 7px;
  color: var(--color-text);
  font-weight: 600;
}

.auth-submit {
  width: 100%;
  margin-top: 4px;
}

.auth-links {
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 13px;
  margin-top: 24px;
  font-size: 13px;
}

.auth-links span {
  width: 1px;
  height: 12px;
  background: var(--color-line-strong);
}
</style>

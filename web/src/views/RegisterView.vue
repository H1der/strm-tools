<template>
  <AuthShell title="创建账号" description="建立本地管理员账号，开始配置媒体任务。">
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
          autocomplete="new-password"
          placeholder="至少 4 位"
        >
          <template #prefix><el-icon><Lock /></el-icon></template>
        </el-input>
      </el-form-item>
      <el-button class="auth-submit" type="primary" size="large" :loading="loading" @click="submit">
        注册账号
      </el-button>
    </el-form>
    <p class="auth-back">已有账号？<router-link to="/login">返回登录</router-link></p>
  </AuthShell>
</template>

<script setup lang="ts">
import { reactive, ref } from 'vue'
import { useRouter } from 'vue-router'
import { Lock, User } from '@element-plus/icons-vue'
import { ElMessage } from 'element-plus'
import api from '../api'
import AuthShell from '../components/AuthShell.vue'

const router = useRouter()
const loading = ref(false)
const form = reactive({ username: '', password: '' })

async function submit() {
  if (!form.username || !form.password) {
    ElMessage.warning('请输入用户名和密码')
    return
  }
  loading.value = true
  try {
    await api.post('/api/auth/register', form)
    ElMessage.success('账号已创建，请登录')
    router.push('/login')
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

.auth-back {
  margin: 24px 0 0;
  text-align: center;
  color: var(--color-muted);
  font-size: 13px;
}

.auth-back a {
  margin-left: 4px;
}
</style>

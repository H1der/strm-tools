<template>
  <AuthShell eyebrow="账户恢复" title="重置密码" description="使用系统安全码设置新的登录密码。">
    <el-form class="auth-form" :model="form" label-position="top" @keyup.enter="submit">
      <el-form-item label="系统安全码">
        <el-input v-model="form.security_code" size="large" autocomplete="off" placeholder="请输入系统设置中的安全码">
          <template #prefix><el-icon><Key /></el-icon></template>
        </el-input>
      </el-form-item>
      <el-form-item label="新密码">
        <el-input
          v-model="form.new_password"
          type="password"
          size="large"
          show-password
          autocomplete="new-password"
          placeholder="至少 4 位"
        >
          <template #prefix><el-icon><Lock /></el-icon></template>
        </el-input>
      </el-form-item>
      <el-form-item label="确认新密码">
        <el-input
          v-model="form.confirm_password"
          type="password"
          size="large"
          show-password
          autocomplete="new-password"
          placeholder="请再次输入新密码"
        >
          <template #prefix><el-icon><Lock /></el-icon></template>
        </el-input>
      </el-form-item>
      <el-button class="auth-submit" type="primary" size="large" :loading="loading" @click="submit">
        重置密码
      </el-button>
    </el-form>
    <p class="auth-back"><router-link to="/login">返回登录</router-link></p>
  </AuthShell>
</template>

<script setup lang="ts">
import { reactive, ref } from 'vue'
import { useRouter } from 'vue-router'
import { Key, Lock } from '@element-plus/icons-vue'
import { ElMessage } from 'element-plus'
import api from '../api'
import AuthShell from '../components/AuthShell.vue'

const router = useRouter()
const loading = ref(false)
const form = reactive({ security_code: '', new_password: '', confirm_password: '' })

async function submit() {
  if (!form.security_code || !form.new_password || !form.confirm_password) {
    ElMessage.warning('请完整填写安全码和密码')
    return
  }
  if (form.new_password !== form.confirm_password) {
    ElMessage.warning('两次输入的新密码不一致')
    return
  }
  loading.value = true
  try {
    await api.post('/api/auth/forgot-password', {
      security_code: form.security_code,
      new_password: form.new_password,
      confirm_password: form.confirm_password,
    })
    ElMessage.success('密码已重置，请登录')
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
  margin-bottom: 18px;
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
  font-size: 13px;
}
</style>

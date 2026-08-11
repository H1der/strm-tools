<template>
  <div class="auth-page">
    <el-card class="auth-card">
      <template #header><h2 style="text-align: center">重置密码</h2></template>
      <el-form :model="form" label-width="90px">
        <el-form-item label="安全码">
          <el-input v-model="form.security_code" placeholder="系统设置中的安全码" />
        </el-form-item>
        <el-form-item label="新密码">
          <el-input v-model="form.new_password" type="password" show-password placeholder="至少 4 位" />
        </el-form-item>
        <el-form-item label="确认密码">
          <el-input v-model="form.confirm_password" type="password" show-password />
        </el-form-item>
        <el-form-item>
          <el-button type="primary" style="width: 100%" :loading="loading" @click="submit">重置密码</el-button>
        </el-form-item>
      </el-form>
      <div style="text-align: center; font-size: 13px">
        <router-link to="/login">返回登录</router-link>
      </div>
    </el-card>
  </div>
</template>

<script setup lang="ts">
import { reactive, ref } from 'vue'
import { useRouter } from 'vue-router'
import { ElMessage } from 'element-plus'
import api from '../api'

const router = useRouter()
const loading = ref(false)
const form = reactive({ security_code: '', new_password: '', confirm_password: '' })

async function submit() {
  if (!form.security_code || !form.new_password) {
    ElMessage.warning('请填写完整')
    return
  }
  if (form.new_password !== form.confirm_password) {
    ElMessage.warning('两次输入的密码不一致')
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
.auth-page {
  height: 100vh;
  display: flex;
  align-items: center;
  justify-content: center;
  background: linear-gradient(135deg, #1f2d3d 0%, #2b3a4d 100%);
}
.auth-card {
  width: 420px;
}
</style>

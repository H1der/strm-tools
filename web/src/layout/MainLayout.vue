<template>
  <div style="height: 100%">
    <el-container style="height: 100%">
    <el-aside width="200px">
      <div class="app-brand">
        <span class="brand-logo">ST</span>
        <span class="brand-name">strm-tools</span>
      </div>
      <el-menu
        :default-active="$route.path"
        router
        background-color="#001529"
        text-color="#cfd8dc"
        active-text-color="#409eff"
        style="height: calc(100% - 56px)"
      >
        <el-menu-item index="/configs">📁 配置管理</el-menu-item>
        <el-menu-item index="/engines">🔌 引擎管理</el-menu-item>
        <el-menu-item index="/tasks">⏰ 定时任务</el-menu-item>
        <el-menu-item index="/logs">📄 运行日志</el-menu-item>
        <el-menu-item index="/invalid">⚠️ STRM 校验</el-menu-item>
        <el-menu-item index="/settings">⚙️ 系统设置</el-menu-item>
        <el-menu-item index="/tools">🔧 工具</el-menu-item>
        <el-menu-item index="/about">ℹ️ 关于</el-menu-item>
      </el-menu>
    </el-aside>
    <el-container>
      <el-header style="display: flex; justify-content: flex-end; align-items: center; background: #fff">
        <el-dropdown @command="onCommand">
          <span style="cursor: pointer">
            {{ auth.username }} <el-icon><ArrowDown /></el-icon>
          </span>
          <template #dropdown>
            <el-dropdown-menu>
              <el-dropdown-item command="change-password">修改密码</el-dropdown-item>
              <el-dropdown-item command="logout">退出登录</el-dropdown-item>
            </el-dropdown-menu>
          </template>
        </el-dropdown>
      </el-header>
      <el-main>
        <router-view />
      </el-main>
      </el-container>
    </el-container>

    <el-dialog v-model="pwdVisible" title="修改密码" width="400px">
    <el-form :model="pwdForm" label-width="80px">
      <el-form-item label="原密码">
        <el-input v-model="pwdForm.old_password" type="password" show-password />
      </el-form-item>
      <el-form-item label="新密码">
        <el-input v-model="pwdForm.new_password" type="password" show-password placeholder="至少 4 位" />
      </el-form-item>
      <el-form-item label="确认密码">
        <el-input v-model="pwdForm.confirm_password" type="password" show-password />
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
import { reactive, ref } from 'vue'
import { ArrowDown } from '@element-plus/icons-vue'
import { ElMessage } from 'element-plus'
import { useAuthStore } from '../store/auth'
import { useRouter } from 'vue-router'
import api from '../api'

const auth = useAuthStore()
const router = useRouter()

const pwdVisible = ref(false)
const pwdSaving = ref(false)
const pwdForm = reactive({ old_password: '', new_password: '', confirm_password: '' })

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
  if (!pwdForm.old_password || !pwdForm.new_password) {
    ElMessage.warning('请填写完整')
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
.app-brand {
  height: 56px;
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 8px;
  background: #001529;
}
.brand-logo {
  width: 28px;
  height: 28px;
  border-radius: 6px;
  background: #409eff;
  color: #fff;
  font-size: 14px;
  font-weight: bold;
  display: flex;
  align-items: center;
  justify-content: center;
}
.brand-name {
  color: #fff;
  font-size: 16px;
  font-weight: 600;
  letter-spacing: 1px;
}
</style>

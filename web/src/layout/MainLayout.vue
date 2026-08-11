<template>
  <el-container style="height: 100%">
    <el-aside width="200px">
      <el-menu
        :default-active="$route.path"
        router
        background-color="#001529"
        text-color="#cfd8dc"
        active-text-color="#409eff"
        style="height: 100%"
      >
        <el-menu-item index="/configs">📁 配置管理</el-menu-item>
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
</template>

<script setup lang="ts">
import { ArrowDown } from '@element-plus/icons-vue'
import { useAuthStore } from '../store/auth'
import { useRouter } from 'vue-router'

const auth = useAuthStore()
const router = useRouter()

function onCommand(cmd: string) {
  if (cmd === 'logout') {
    auth.logout()
    router.push({ name: 'login' })
  }
}
</script>

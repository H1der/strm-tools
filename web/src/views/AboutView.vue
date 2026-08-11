<template>
  <el-card>
    <template #header><span>ℹ️ 关于</span></template>
    <el-descriptions :column="1" border style="max-width: 480px">
      <el-descriptions-item label="项目">go-alist-strm（Gin + Vue 重写版）</el-descriptions-item>
      <el-descriptions-item label="本地版本">{{ localVersion }}</el-descriptions-item>
      <el-descriptions-item label="上游版本">
        <span v-if="latest">{{ latest }}</span>
        <el-button v-else size="small" :loading="checking" @click="check">检查更新</el-button>
        <span v-if="updateError" style="color: #e6a23c; margin-left: 8px">{{ updateError }}</span>
      </el-descriptions-item>
    </el-descriptions>
    <el-alert
      v-if="latest && latest !== localVersion"
      type="warning"
      :closable="false"
      title="发现新版本：请拉取最新 Docker 镜像或重新构建。"
      style="max-width: 480px; margin-top: 12px"
    />
  </el-card>
</template>

<script setup lang="ts">
import { onMounted, ref } from 'vue'
import api from '../api'

const localVersion = ref('0.1.0')
const latest = ref('')
const updateError = ref('')
const checking = ref(false)

async function check() {
  checking.value = true
  try {
    const res = await api.get('/api/update/check')
    latest.value = res.data.latest
    updateError.value = res.data.error || ''
  } catch (e) {
    /* 拦截器已提示 */
  } finally {
    checking.value = false
  }
}

onMounted(async () => {
  const res = await api.get('/api/version')
  localVersion.value = res.data.version
})
</script>

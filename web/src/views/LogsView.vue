<template>
  <el-card>
    <template #header>
      <div style="display: flex; justify-content: space-between; align-items: center">
        <span>📄 运行日志</span>
        <div style="display: flex; gap: 8px">
          <el-select v-model="taskId" placeholder="全部任务" clearable filterable style="width: 260px" @change="load(true)">
            <el-option v-for="t in tasks" :key="t.id" :label="t.name" :value="t.id" />
          </el-select>
          <el-button size="small" @click="load(true)">刷新</el-button>
        </div>
      </div>
    </template>

    <el-table :data="logs" size="small" border stripe>
      <el-table-column prop="id" label="ID" width="70" />
      <el-table-column label="任务" width="220" show-overflow-tooltip>
        <template #default="{ row }">{{ taskName(row.task_id) || row.task_id || '-' }}</template>
      </el-table-column>
      <el-table-column label="级别" width="80">
        <template #default="{ row }">
          <el-tag :type="row.level === 'error' ? 'danger' : 'info'" size="small">{{ row.level }}</el-tag>
        </template>
      </el-table-column>
      <el-table-column prop="message" label="内容" min-width="400" show-overflow-tooltip />
      <el-table-column label="时间" width="170">
        <template #default="{ row }">{{ fmt(row.created_at) }}</template>
      </el-table-column>
    </el-table>

    <div style="margin-top: 12px; display: flex; justify-content: space-between; align-items: center">
      <el-button size="small" :disabled="!hasMore" @click="loadMore">加载更早</el-button>
      <span style="color: #909399; font-size: 12px">共显示 {{ logs.length }} 条</span>
    </div>
  </el-card>
</template>

<script setup lang="ts">
import { onMounted, ref } from 'vue'
import api from '../api'

const tasks = ref<any[]>([])
const logs = ref<any[]>([])
const taskId = ref<string | undefined>()
const beforeId = ref(0)
const hasMore = ref(false)

function fmt(s?: string) {
  return s ? new Date(s).toLocaleString('zh-CN', { hour12: false }) : '-'
}

function taskName(id: string) {
  return tasks.value.find((t) => t.id === id)?.name || ''
}

async function load(reset: boolean) {
  if (reset) {
    beforeId.value = 0
    logs.value = []
  }
  const params: any = { page_size: 100 }
  if (taskId.value) params.task_id = taskId.value
  if (beforeId.value) params.before_id = beforeId.value
  const res = await api.get('/api/logs', { params })
  if (res.data.length === 0) {
    hasMore.value = false
    return
  }
  logs.value.push(...res.data)
  beforeId.value = res.data[res.data.length - 1].id
  hasMore.value = res.data.length === 100
}

async function loadMore() {
  await load(false)
}

onMounted(async () => {
  const t = await api.get('/api/tasks')
  tasks.value = t.data
  load(true)
})
</script>

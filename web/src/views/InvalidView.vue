<template>
  <el-card>
    <template #header><span>⚠️ STRM 失效校验</span></template>

    <el-table :data="items" border stripe>
      <el-table-column prop="id" label="ID" width="60" />
      <el-table-column prop="task_name" label="任务" min-width="130" show-overflow-tooltip />
      <el-table-column prop="directory" label="目标目录" min-width="200" show-overflow-tooltip />
      <el-table-column prop="reason" label="说明" min-width="160" />
      <el-table-column label="时间" width="170">
        <template #default="{ row }">{{ fmt(row.created_at) }}</template>
      </el-table-column>
      <el-table-column label="操作" width="160" fixed="right">
        <template #default="{ row }">
          <el-button size="small" @click="view(row)">查看</el-button>
          <el-button size="small" type="danger" @click="remove(row)">删除</el-button>
        </template>
      </el-table-column>
    </el-table>
    <el-empty v-if="!items.length" description="暂无失效记录" />

    <el-dialog v-model="viewVisible" title="失效目录树" width="720px">
      <pre class="tree-pre">{{ treeJson }}</pre>
    </el-dialog>
  </el-card>
</template>

<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import api from '../api'

const items = ref<any[]>([])
const viewVisible = ref(false)
const treeJson = ref('')

function fmt(s?: string) {
  return s ? new Date(s).toLocaleString('zh-CN', { hour12: false }) : '-'
}

async function load() {
  const res = await api.get('/api/invalid')
  items.value = res.data
}

async function view(row: any) {
  const res = await api.get(`/api/invalid/${row.id}`)
  treeJson.value = JSON.stringify(JSON.parse(res.data), null, 2)
  viewVisible.value = true
}

async function remove(row: any) {
  await ElMessageBox.confirm('确定删除该失效记录？', '确认删除', { type: 'warning' })
  await api.delete(`/api/invalid/${row.id}`)
  ElMessage.success('已删除')
  load()
}

onMounted(load)
</script>

<style scoped>
.tree-pre {
  max-height: 480px;
  overflow: auto;
  background: #f5f7fa;
  padding: 12px;
  border-radius: 4px;
  font-size: 12px;
  white-space: pre-wrap;
  word-break: break-all;
}
</style>

<template>
  <div class="page-shell">
    <PageHeader title="失效记录" description="查看 STRM 校验任务发现的失效目录与原因。" />

    <section class="surface">
      <div class="surface__header">
        <h2 class="surface__title">校验结果</h2>
        <span class="surface__meta">共 {{ items.length }} 条</span>
      </div>

      <template v-if="items.length">
        <el-table class="data-table desktop-table" :data="items">
          <el-table-column prop="task_name" label="任务" min-width="150" show-overflow-tooltip />
          <el-table-column prop="directory" label="目标目录" min-width="280" show-overflow-tooltip />
          <el-table-column prop="reason" label="失效原因" min-width="180" show-overflow-tooltip />
          <el-table-column label="发现时间" width="176">
            <template #default="{ row }">{{ formatDateTime(row.created_at) }}</template>
          </el-table-column>
          <el-table-column label="操作" width="154" align="right">
            <template #default="{ row }">
              <el-button link type="primary" @click="view(row)">
                <el-icon><View /></el-icon>
                查看
              </el-button>
              <el-button link type="danger" @click="remove(row)">
                <el-icon><Delete /></el-icon>
                删除
              </el-button>
            </template>
          </el-table-column>
        </el-table>

        <div class="mobile-list">
          <article v-for="item in items" :key="item.id" class="mobile-item">
            <div class="mobile-item__head">
              <div>
                <h3 class="mobile-item__title">{{ item.task_name || '未命名任务' }}</h3>
                <p class="mobile-item__subtitle">{{ item.directory }}</p>
              </div>
              <el-tag type="danger" effect="light" size="small">失效</el-tag>
            </div>
            <dl class="mobile-item__meta">
              <div>
                <dt>失效原因</dt>
                <dd>{{ item.reason || '-' }}</dd>
              </div>
              <div>
                <dt>发现时间</dt>
                <dd>{{ formatDateTime(item.created_at) }}</dd>
              </div>
            </dl>
            <div class="mobile-item__actions">
              <el-button @click="view(item)">
                <el-icon><View /></el-icon>
                查看详情
              </el-button>
              <el-button type="danger" plain @click="remove(item)">
                <el-icon><Delete /></el-icon>
                删除
              </el-button>
            </div>
          </article>
        </div>
      </template>
      <el-empty v-else class="empty-block" description="暂无失效记录" />
    </section>

    <el-dialog v-model="viewVisible" title="失效目录详情" width="760px">
      <pre class="code-block">{{ treeJson }}</pre>
    </el-dialog>
  </div>
</template>

<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { Delete, View } from '@element-plus/icons-vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import api from '../api'
import PageHeader from '../components/PageHeader.vue'
import { formatDateTime } from '../utils/display'

const items = ref<any[]>([])
const viewVisible = ref(false)
const treeJson = ref('')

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
  try {
    await ElMessageBox.confirm('确定删除这条失效记录？此操作不会删除实际文件。', '删除失效记录', {
      type: 'warning',
      confirmButtonText: '确认删除',
      cancelButtonText: '取消',
    })
  } catch {
    return
  }
  await api.delete(`/api/invalid/${row.id}`)
  ElMessage.success('失效记录已删除')
  load()
}

onMounted(load)
</script>

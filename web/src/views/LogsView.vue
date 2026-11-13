<template>
  <div class="page-shell">
    <PageHeader title="运行日志" description="查看任务执行过程中记录的事件与错误信息。" />

    <section class="surface">
      <div class="toolbar">
        <div class="toolbar__filters">
          <el-select v-model="taskId" clearable filterable placeholder="全部任务" @change="reload">
            <el-option v-for="task in tasks" :key="task.id" :label="task.name" :value="task.id" />
          </el-select>
        </div>
        <div class="toolbar__actions">
          <el-button :loading="loading" @click="load">
            <el-icon><Refresh /></el-icon>
            刷新
          </el-button>
        </div>
      </div>

      <template v-if="logs.length">
        <el-table class="data-table desktop-table" :data="logs">
          <el-table-column label="任务" width="220" show-overflow-tooltip>
            <template #default="{ row }">{{ taskName(row.task_id) || row.task_id || '-' }}</template>
          </el-table-column>
          <el-table-column label="级别" width="90">
            <template #default="{ row }">
              <el-tag :type="row.level === 'error' ? 'danger' : 'info'" effect="light" size="small">
                {{ levelText(row.level) }}
              </el-tag>
            </template>
          </el-table-column>
          <el-table-column prop="message" label="日志内容" min-width="420" show-overflow-tooltip />
          <el-table-column label="记录时间" width="176">
            <template #default="{ row }">{{ formatDateTime(row.created_at) }}</template>
          </el-table-column>
        </el-table>

        <div class="mobile-list">
          <article v-for="log in logs" :key="log.id" class="mobile-item log-item">
            <div class="mobile-item__head">
              <div>
                <el-tag :type="log.level === 'error' ? 'danger' : 'info'" effect="light" size="small">
                  {{ levelText(log.level) }}
                </el-tag>
                <h3 class="mobile-item__title log-item__task">{{ taskName(log.task_id) || log.task_id || '系统日志' }}</h3>
              </div>
              <time class="log-item__time">{{ formatDateTime(log.created_at) }}</time>
            </div>
            <p class="log-item__message">{{ log.message }}</p>
          </article>
        </div>
      </template>
      <el-empty v-else class="empty-block" description="暂无运行日志" />

      <footer class="log-footer">
        <span>共 {{ total }} 条{{ total > pageSize ? `，第 ${page} / ${pageCount} 页` : '' }}</span>
        <el-pagination
          v-if="total > 0"
          background
          layout="sizes, prev, pager, next, jumper"
          :total="total"
          :current-page="page"
          :page-size="pageSize"
          :page-sizes="[20, 50, 100, 200]"
          @update:current-page="onPageChange"
          @update:page-size="onPageSizeChange"
        />
      </footer>
    </section>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { Refresh } from '@element-plus/icons-vue'
import api from '../api'
import PageHeader from '../components/PageHeader.vue'
import { formatDateTime } from '../utils/display'

interface LogRow {
  id: number
  task_id: string
  run_id: number
  level: string
  message: string
  created_at: string
}

const tasks = ref<any[]>([])
const logs = ref<LogRow[]>([])
const taskId = ref<string | undefined>()
const page = ref(1)
const pageSize = ref(50)
const total = ref(0)
const loading = ref(false)

const pageCount = computed(() => Math.max(1, Math.ceil(total.value / pageSize.value)))

function taskName(id: string) {
  return tasks.value.find((task) => task.id === id)?.name || ''
}

function levelText(level: string) {
  return level === 'error' ? '错误' : level === 'warning' ? '警告' : '信息'
}

async function load() {
  loading.value = true
  try {
    const params: Record<string, string | number> = { page: page.value, page_size: pageSize.value }
    if (taskId.value) params.task_id = taskId.value
    const res = await api.get('/api/logs', { params })
    logs.value = res.data.items || []
    total.value = res.data.total || 0
    // 当前页已超出范围（日志被清理或筛选变化）时回退到最后一页
    if (!logs.value.length && total.value > 0 && page.value > pageCount.value) {
      page.value = pageCount.value
      return load()
    }
  } finally {
    loading.value = false
  }
}

function onPageChange(value: number) {
  page.value = value
  load()
}

function onPageSizeChange(value: number) {
  pageSize.value = value
  page.value = 1
  load()
}

function reload() {
  page.value = 1
  load()
}

onMounted(async () => {
  const response = await api.get('/api/tasks')
  tasks.value = response.data
  load()
})
</script>

<style scoped>
.toolbar__filters .el-select {
  width: 280px;
}

.log-footer {
  display: flex;
  min-height: 62px;
  align-items: center;
  justify-content: space-between;
  gap: 16px;
  padding: 12px 16px;
  border-top: 1px solid var(--color-line);
  color: var(--color-muted);
  font-size: 12px;
}

.log-item__task {
  margin-top: 9px;
}

.log-item__time {
  flex: 0 0 auto;
  color: var(--color-subtle);
  font-size: 11px;
}

.log-item__message {
  margin: 14px 0 0;
  overflow-wrap: anywhere;
  color: var(--color-text);
  font-family: "SFMono-Regular", Consolas, monospace;
  font-size: 12px;
  line-height: 1.65;
}

@media (max-width: 767px) {
  .log-footer {
    align-items: stretch;
    flex-direction: column;
  }

  .log-footer .el-pagination {
    flex-wrap: wrap;
    justify-content: center;
    row-gap: 8px;
  }

  .log-footer :deep(.el-pagination__sizes),
  .log-footer :deep(.el-pagination__jump) {
    display: none;
  }
}
</style>

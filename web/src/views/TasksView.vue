<template>
  <el-card>
    <template #header>
      <div style="display: flex; justify-content: space-between; align-items: center">
        <span>⏰ 定时任务</span>
        <el-button type="primary" size="small" @click="openCreate">新建任务</el-button>
      </div>
    </template>

    <el-table :data="tasks" border stripe>
      <el-table-column prop="name" label="任务名" min-width="130" />
      <el-table-column prop="interval_desc" label="执行间隔" min-width="110" />
      <el-table-column prop="cron_expr" label="Cron" min-width="120" />
      <el-table-column prop="config_id" label="配置ID" width="80" />
      <el-table-column label="模式" width="140">
        <template #default="{ row }">
          {{ modeText(row.task_mode) }}
        </template>
      </el-table-column>
      <el-table-column label="状态" width="80">
        <template #default="{ row }">
          <el-tag :type="row.enabled ? 'success' : 'info'" size="small">
            {{ row.enabled ? '启用' : '停用' }}
          </el-tag>
        </template>
      </el-table-column>
      <el-table-column label="上次执行" width="160">
        <template #default="{ row }">{{ fmt(row.last_run_at) }}</template>
      </el-table-column>
      <el-table-column label="下次执行" width="160">
        <template #default="{ row }">{{ fmt(row.next_run_at) }}</template>
      </el-table-column>
      <el-table-column label="操作" width="220" fixed="right">
        <template #default="{ row }">
          <el-button size="small" type="primary" @click="runNow(row)">立即运行</el-button>
          <el-button size="small" @click="openEdit(row)">编辑</el-button>
          <el-button size="small" type="danger" @click="remove(row)">删除</el-button>
        </template>
      </el-table-column>
    </el-table>

    <el-card style="margin-top: 16px" shadow="never">
      <template #header><span>📋 最近运行记录</span></template>
      <el-table :data="runs" size="small" border>
        <el-table-column prop="id" label="ID" width="60" />
        <el-table-column prop="task_name" label="任务" min-width="110" />
        <el-table-column prop="config_name" label="配置" min-width="110" />
        <el-table-column label="开始" width="160">
          <template #default="{ row }">{{ fmt(row.started_at) }}</template>
        </el-table-column>
        <el-table-column label="状态" width="90">
          <template #default="{ row }">
            <el-tag :type="row.status === 'success' ? 'success' : row.status === 'failed' ? 'danger' : 'warning'" size="small">
              {{ row.status }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column prop="error" label="错误" min-width="140" show-overflow-tooltip />
      </el-table>
    </el-card>

    <el-dialog v-model="dialogVisible" :title="editing ? '编辑任务' : '新建任务'" width="520px">
      <el-form :model="form" label-width="100px">
        <el-form-item label="任务名" required>
          <el-input v-model="form.name" />
        </el-form-item>
        <el-form-item label="配置ID" required>
          <el-select v-model="form.config_id" placeholder="选择配置" style="width: 100%">
            <el-option v-for="c in configs" :key="c.id" :label="`${c.id} - ${c.name}`" :value="c.id" />
          </el-select>
        </el-form-item>
        <el-form-item label="任务模式">
          <el-select v-model="form.task_mode" style="width: 100%">
            <el-option label="STRM 生成" value="strm_creation" />
            <el-option label="STRM 快速校验" value="strm_validation_quick" />
            <el-option label="STRM 慢速校验" value="strm_validation_slow" />
          </el-select>
        </el-form-item>
        <el-form-item label="间隔类型">
          <el-select v-model="form.interval_type" style="width: 100%">
            <el-option label="分钟" value="minute" />
            <el-option label="小时" value="hourly" />
            <el-option label="天" value="daily" />
            <el-option label="周" value="weekly" />
            <el-option label="月" value="monthly" />
            <el-option label="自定义" value="custom" />
          </el-select>
        </el-form-item>
        <el-form-item v-if="form.interval_type !== 'custom'" label="间隔值">
          <el-input-number v-model="form.interval_value" :min="0" :max="59" />
          <span style="margin-left: 8px; color: #909399; font-size: 12px">
            {{ intervalHint }}
          </span>
        </el-form-item>
        <el-form-item v-else label="Cron 表达式">
          <el-input v-model="form.cron_expr" placeholder="如：0 3 * * *（每天3点）" />
        </el-form-item>
        <el-form-item label="启用">
          <el-switch v-model="form.enabled" />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="dialogVisible = false">取消</el-button>
        <el-button type="primary" :loading="saving" @click="save">保存</el-button>
      </template>
    </el-dialog>
  </el-card>
</template>

<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import api from '../api'

interface TaskRow {
  id: string
  name: string
  config_id: number
  task_mode: string
  interval_type: string
  interval_value: string
  cron_expr: string
  enabled: boolean
  last_run_at?: string
  next_run_at?: string
}

const tasks = ref<TaskRow[]>([])
const configs = ref<any[]>([])
const runs = ref<any[]>([])
const dialogVisible = ref(false)
const editing = ref<string | null>(null)
const saving = ref(false)
const form = reactive({
  id: '', name: '', config_id: 0, task_mode: 'strm_creation', interval_type: 'daily',
  interval_value: 1, cron_expr: '', enabled: true,
})

const intervalHint = computed(() => {
  const v = Number(form.interval_value)
  switch (form.interval_type) {
    case 'minute': return `每 ${v} 分钟`
    case 'hourly': return `每 ${v} 小时`
    case 'daily': return `每 ${v} 天`
    case 'weekly': return v === 0 ? '每周日' : `每周${['日', '一', '二', '三', '四', '五', '六'][v]}`
    case 'monthly': return `每 ${v} 个月`
    default: return ''
  }
})

function modeText(m: string) {
  return { strm_creation: 'STRM 生成', strm_validation_quick: '快速校验', strm_validation_slow: '慢速校验' }[m] || m
}

function fmt(s?: string) {
  return s ? new Date(s).toLocaleString('zh-CN', { hour12: false }) : '-'
}

async function load() {
  const [t, c, r] = await Promise.all([
    api.get('/api/tasks'),
    api.get('/api/configs'),
    api.get('/api/task-runs'),
  ])
  tasks.value = t.data
  configs.value = c.data
  runs.value = r.data
}

function openCreate() {
  editing.value = null
  Object.assign(form, { id: '', name: '', config_id: 0, task_mode: 'strm_creation', interval_type: 'daily', interval_value: 1, cron_expr: '', enabled: true })
  dialogVisible.value = true
}

function openEdit(row: TaskRow) {
  editing.value = row.id
  Object.assign(form, {
    id: row.id, name: row.name, config_id: row.config_id, task_mode: row.task_mode,
    interval_type: row.interval_type, interval_value: Number(row.interval_value) || 1,
    cron_expr: row.cron_expr, enabled: row.enabled,
  })
  dialogVisible.value = true
}

async function save() {
  if (!form.name || !form.config_id) {
    ElMessage.warning('请填写任务名并选择配置')
    return
  }
  saving.value = true
  try {
    const payload: any = { ...form, interval_value: String(form.interval_value) }
    delete payload.id
    if (editing.value) {
      await api.put(`/api/tasks/${editing.value}`, payload)
    } else {
      await api.post('/api/tasks', payload)
    }
    ElMessage.success('已保存')
    dialogVisible.value = false
    load()
  } catch (e) {
    /* 拦截器已提示 */
  } finally {
    saving.value = false
  }
}

async function runNow(row: TaskRow) {
  await api.post(`/api/tasks/${row.id}/run`)
  ElMessage.success('任务已触发')
  setTimeout(load, 3000)
}

async function remove(row: TaskRow) {
  await ElMessageBox.confirm(`确定删除任务「${row.name}」？`, '确认删除', { type: 'warning' })
  await api.delete(`/api/tasks/${row.id}`)
  ElMessage.success('已删除')
  load()
}

onMounted(load)
</script>

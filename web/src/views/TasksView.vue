<template>
  <el-card>
    <template #header>
      <div style="display: flex; justify-content: space-between; align-items: center">
        <span>⏰ 任务管理</span>
        <el-button type="primary" size="small" @click="openCreate">新建任务</el-button>
      </div>
    </template>

    <!-- 工具条：名称/状态筛选 + 批量操作 -->
    <div style="display: flex; gap: 8px; margin-bottom: 12px; align-items: center; flex-wrap: wrap">
      <el-input v-model="nameFilter" placeholder="按名称筛选" clearable style="width: 220px" />
      <el-select v-model="statusFilter" style="width: 120px">
        <el-option label="全部状态" value="all" />
        <el-option label="启用" value="enabled" />
        <el-option label="停用" value="disabled" />
      </el-select>
      <div style="flex: 1" />
      <el-button type="success" size="small" :disabled="selectedIds.length === 0" @click="batchEnable">批量启用</el-button>
      <el-button size="small" :disabled="selectedIds.length === 0" @click="batchDisable">批量停用</el-button>
      <el-button type="danger" size="small" :disabled="selectedIds.length === 0" @click="batchDelete">批量删除</el-button>
    </div>

    <el-table :data="filteredTasks" border stripe @selection-change="onSelectionChange">
      <el-table-column type="selection" width="40" />
      <el-table-column prop="name" label="任务名" min-width="130" />
      <el-table-column label="引擎" min-width="110" show-overflow-tooltip>
        <template #default="{ row }">{{ row.engine_name || '-' }}</template>
      </el-table-column>
      <el-table-column label="远程路径" min-width="130" show-overflow-tooltip>
        <template #default="{ row }">{{ row.root_path || '-' }}</template>
      </el-table-column>
      <el-table-column label="模式" width="120">
        <template #default="{ row }">{{ modeText(row.task_mode) }}</template>
      </el-table-column>
      <el-table-column label="校验目标" min-width="110" show-overflow-tooltip>
        <template #default="{ row }">{{ row.target_task_name || '-' }}</template>
      </el-table-column>
      <el-table-column prop="interval_desc" label="间隔" min-width="90" />
      <el-table-column label="状态" width="70">
        <template #default="{ row }">
          <el-tag :type="row.enabled ? 'success' : 'info'" size="small">
            {{ row.enabled ? '启用' : '停用' }}
          </el-tag>
        </template>
      </el-table-column>
      <el-table-column label="上次执行" width="155">
        <template #default="{ row }">{{ fmt(row.last_run_at) }}</template>
      </el-table-column>
      <el-table-column label="下次执行" width="155">
        <template #default="{ row }">{{ fmt(row.next_run_at) }}</template>
      </el-table-column>
      <el-table-column label="操作" width="260" fixed="right">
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
        <el-table-column prop="task_name" label="任务" min-width="120" />
        <el-table-column label="开始" width="155">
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

    <el-dialog v-model="dialogVisible" :title="editing ? '编辑任务' : '新建任务'" width="640px">
      <el-form :model="form" label-width="110px">
        <el-form-item label="任务名" required>
          <el-input v-model="form.name" placeholder="如：移动云盘-电视剧" />
        </el-form-item>
        <el-form-item label="任务模式" required>
          <el-select v-model="form.task_mode" style="width: 100%" @change="onModeChange">
            <el-option label="STRM 生成" value="strm_creation" />
            <el-option label="STRM 快速校验" value="strm_validation_quick" />
            <el-option label="STRM 慢速校验" value="strm_validation_slow" />
            <el-option label="strm 复制" value="strm_copy" />
          </el-select>
        </el-form-item>

        <!-- STRM 生成 / strm 复制：引擎 + 路径选择器 + 输出 + 并发 + 下载间隔（公共字段） -->
        <template v-if="isCreation">
          <el-form-item label="引擎" required>
            <el-select v-model="form.engine_id" placeholder="请选择引擎" style="width: 100%" @change="onEngineChange">
              <el-option v-for="e in engines" :key="e.id" :label="`${e.name} (${e.url})`" :value="e.id" />
            </el-select>
          </el-form-item>
          <el-form-item label="远程路径" required>
            <PathSelect
              v-model="remotePathValue"
              :key="'remote-' + form.engine_id"
              :browse="browseRemote"
              :disabled="!form.engine_id"
              disabled-tip="请先选择引擎"
              placeholder="点击选择远程路径"
            />
          </el-form-item>
          <el-form-item label="输出目录" required>
            <PathSelect
              v-model="form.target_directory"
              :browse="browseLocal"
              root-label="本机根目录"
              placeholder="点击选择输出目录"
            />
          </el-form-item>
          <!-- 下载功能与更新模式仅 STRM 生成适用（strm 复制全量复制 .strm，不适用） -->
          <template v-if="form.task_mode === 'strm_creation'">
            <el-form-item label="下载功能">
              <el-switch v-model="form.download_enabled" />
            </el-form-item>
            <el-form-item label="更新模式">
              <el-radio-group v-model="form.update_mode">
                <el-radio value="incremental">增量</el-radio>
                <el-radio value="full">全量</el-radio>
              </el-radio-group>
            </el-form-item>
          </template>
          <!-- strm 复制：同步删除开关（默认关 = 仅新增，对标 taosync method 0/1） -->
          <el-form-item v-if="form.task_mode === 'strm_copy'" label="同步删除">
            <el-switch v-model="form.sync_delete" />
            <span style="margin-left: 8px; color: #909399; font-size: 12px">开启后删除本地在远端已不存在的 .strm 及空目录</span>
          </el-form-item>
          <el-form-item label="下载间隔(s)">
            <el-input-number v-model="form.download_min_interval" :min="0" :max="3600" /> ~
            <el-input-number v-model="form.download_max_interval" :min="0" :max="3600" />
          </el-form-item>
          <el-form-item label="并发数">
            <el-input-number v-model="form.concurrency" :min="1" :max="64" />
            <span style="margin-left: 8px; color: #909399; font-size: 12px">目录遍历 worker 数（越大越快，注意源站限流）</span>
          </el-form-item>
        </template>

        <!-- 校验任务：校验目标 -->
        <el-form-item v-else label="校验目标" required>
          <el-select v-model="form.target_task_id" placeholder="选择生成任务" style="width: 100%">
            <el-option v-for="t in creationTasks" :key="t.id" :label="t.name" :value="t.id" />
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
import PathSelect from '../components/PathSelect.vue'

interface TaskRow {
  id: string
  name: string
  engine_id: number
  engine_name: string
  engine_url: string
  root_path: string
  target_directory: string
  download_enabled: boolean
  download_min_interval: number
  download_max_interval: number
  concurrency: number
  update_mode: string
  sync_delete: boolean
  task_mode: string
  target_task_id: string
  target_task_name: string
  interval_type: string
  interval_value: string
  cron_expr: string
  enabled: boolean
  last_run_at?: string
  next_run_at?: string
}

const tasks = ref<TaskRow[]>([])
const engines = ref<any[]>([])
const runs = ref<any[]>([])
const dialogVisible = ref(false)
const editing = ref<string | null>(null)
const saving = ref(false)

// 筛选与批量选择
const nameFilter = ref('')
const statusFilter = ref('all') // all | enabled | disabled
const selectedIds = ref<string[]>([])

const form = reactive({
  id: '', name: '', task_mode: 'strm_creation',
  engine_id: null as number | null, root_path: '', target_directory: '',
  download_enabled: false, download_min_interval: 0, download_max_interval: 1,
  concurrency: 8, update_mode: 'incremental', sync_delete: false, target_task_id: '',
  interval_type: 'daily', interval_value: 1, cron_expr: '', enabled: true,
})

// STRM 生成与 strm 复制共享公共字段（引擎/远程路径/输出目录/并发/下载间隔）
const isCreation = computed(() => ['strm_creation', 'strm_copy'].includes(form.task_mode))
const creationTasks = computed(() => tasks.value.filter((t) => t.task_mode === 'strm_creation'))

// 表格数据：名称包含（忽略大小写）+ 状态匹配，前端即时过滤
const filteredTasks = computed(() => {
  const kw = nameFilter.value.trim().toLowerCase()
  return tasks.value.filter((t) => {
    if (kw && !t.name.toLowerCase().includes(kw)) return false
    if (statusFilter.value === 'enabled' && !t.enabled) return false
    if (statusFilter.value === 'disabled' && t.enabled) return false
    return true
  })
})

// 远程路径：PathSelect 选中原始 path 直接回填（无 /dav 前缀；token 化后无 WebDAV 语义）
const remotePathValue = computed<string>({
  get: () => form.root_path,
  set: (v: string) => {
    form.root_path = v
  },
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
  return { strm_creation: 'STRM 生成', strm_validation_quick: '快速校验', strm_validation_slow: '慢速校验', strm_copy: 'strm 复制' }[m] || m
}

function fmt(s?: string) {
  return s ? new Date(s).toLocaleString('zh-CN', { hour12: false }) : '-'
}

async function load() {
  const [t, e, r] = await Promise.all([
    api.get('/api/tasks'),
    api.get('/api/engines'),
    api.get('/api/task-runs'),
  ])
  tasks.value = t.data
  engines.value = e.data
  runs.value = r.data
}

// 远程目录浏览：复用引擎目录 API，只返回目录项
async function browseRemote(path: string) {
  if (!form.engine_id) return []
  const res = await api.get(`/api/engines/${form.engine_id}/fs`, { params: { path } })
  return res.data.entries
}

// 本地目录浏览：服务器本地目录树（Windows 盘符 / 根目录子目录）
async function browseLocal(path: string) {
  const res = await api.get('/api/local-fs', { params: { path } })
  return res.data.entries
}

function onSelectionChange(rows: TaskRow[]) {
  selectedIds.value = rows.map((r) => r.id)
}

// 批量启用/停用：后端逐条同步调度器（cron 注册/注销 + next_run_at）
async function batchEnable() {
  await runBatch('enable')
}

async function batchDisable() {
  await runBatch('disable')
}

// 批量删除：确认后后端级联清理运行记录/日志/失效记录
async function batchDelete() {
  if (!selectedIds.value.length) return
  try {
    await ElMessageBox.confirm(
      `确定删除选中的 ${selectedIds.value.length} 个任务？相关运行记录/日志/失效记录将一并删除。`,
      '批量删除',
      { type: 'warning' }
    )
  } catch {
    return // 用户取消
  }
  await runBatch('delete')
}

async function runBatch(action: 'enable' | 'disable' | 'delete') {
  if (!selectedIds.value.length) return
  try {
    const res = await api.post('/api/tasks/batch', { ids: selectedIds.value, action })
    const label = action === 'enable' ? '启用' : action === 'disable' ? '停用' : '删除'
    ElMessage.success(`已${label} ${res.data.count} 个任务`)
    load()
  } catch (e) {
    /* 拦截器已提示 */
  }
}

// 引擎切换：重置已选远程路径（远程 PathSelect 以 :key 重新挂载）
function onEngineChange() {
  form.root_path = ''
}

// 模式切换：清理另一侧字段
function onModeChange() {
  if (isCreation.value) {
    form.target_task_id = ''
  } else {
    form.engine_id = null
    form.root_path = ''
    form.target_directory = ''
  }
}

function openCreate() {
  editing.value = null
  Object.assign(form, {
    id: '', name: '', task_mode: 'strm_creation', engine_id: null, root_path: '',
    target_directory: '', download_enabled: false, download_min_interval: 0,
    download_max_interval: 1, concurrency: 8, update_mode: 'incremental', sync_delete: false,
    target_task_id: '',
    interval_type: 'daily', interval_value: 1, cron_expr: '', enabled: true,
  })
  dialogVisible.value = true
}

function openEdit(row: TaskRow) {
  editing.value = row.id
  Object.assign(form, {
    id: row.id, name: row.name, task_mode: row.task_mode,
    engine_id: row.engine_id, root_path: row.root_path, target_directory: row.target_directory,
    download_enabled: row.download_enabled,
    download_min_interval: row.download_min_interval, download_max_interval: row.download_max_interval,
    concurrency: row.concurrency || 8,
    update_mode: row.update_mode || 'incremental', sync_delete: row.sync_delete || false,
    target_task_id: row.target_task_id || '',
    interval_type: row.interval_type, interval_value: Number(row.interval_value) || 1,
    cron_expr: row.cron_expr, enabled: row.enabled,
  })
  dialogVisible.value = true
}

async function save() {
  if (!form.name) {
    ElMessage.warning('请填写任务名')
    return
  }
  if (isCreation.value) {
    if (!form.engine_id) {
      ElMessage.warning('请选择引擎')
      return
    }
    if (!form.root_path) {
      ElMessage.warning('请选择远程路径')
      return
    }
    if (!form.target_directory) {
      ElMessage.warning('请选择输出目录')
      return
    }
  } else if (!form.target_task_id) {
    ElMessage.warning('请选择校验目标（生成任务）')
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
  await ElMessageBox.confirm(`确定删除任务「${row.name}」？相关运行记录/日志/失效记录将一并删除。`, '确认删除', { type: 'warning' })
  await api.delete(`/api/tasks/${row.id}`)
  ElMessage.success('已删除')
  load()
}

onMounted(load)
</script>

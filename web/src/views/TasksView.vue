<template>
  <div class="page-shell">
    <PageHeader title="任务管理" description="配置 STRM 生成、复制与校验任务，并跟踪最近运行状态。">
      <el-button type="primary" @click="openCreate">
        <el-icon><Plus /></el-icon>
        新建任务
      </el-button>
    </PageHeader>

    <section class="surface">
      <div class="toolbar task-toolbar">
        <div class="toolbar__filters">
          <el-input v-model="nameFilter" clearable placeholder="搜索任务名称">
            <template #prefix><el-icon><Search /></el-icon></template>
          </el-input>
          <el-select v-model="statusFilter" aria-label="任务状态">
            <el-option label="全部状态" value="all" />
            <el-option label="已启用" value="enabled" />
            <el-option label="已停用" value="disabled" />
          </el-select>
        </div>
        <div class="toolbar__actions">
          <span class="toolbar__count">{{ selectedIds.length ? `已选择 ${selectedIds.length} 项` : `共 ${filteredTasks.length} 项` }}</span>
          <el-button :disabled="selectedIds.length === 0" @click="batchEnable">
            <el-icon><CircleCheck /></el-icon>
            启用
          </el-button>
          <el-button :disabled="selectedIds.length === 0" @click="batchDisable">
            <el-icon><CircleClose /></el-icon>
            停用
          </el-button>
          <el-button type="danger" plain :disabled="selectedIds.length === 0" @click="batchDelete">
            <el-icon><Delete /></el-icon>
            删除
          </el-button>
        </div>
      </div>

      <template v-if="filteredTasks.length">
        <el-table class="data-table desktop-table" :data="filteredTasks" @selection-change="onSelectionChange">
          <el-table-column type="selection" width="44" />
          <el-table-column prop="name" label="任务名称" min-width="138" show-overflow-tooltip />
          <el-table-column label="任务模式" width="108">
            <template #default="{ row }">{{ modeText(row.task_mode) }}</template>
          </el-table-column>
          <el-table-column label="来源 / 目标" min-width="170" show-overflow-tooltip>
            <template #default="{ row }">
              <div class="task-source">
                <span>{{ row.engine_name || row.target_task_name || '-' }}</span>
                <small>{{ row.root_path || (row.target_task_name ? '校验任务' : '-') }}</small>
              </div>
            </template>
          </el-table-column>
          <el-table-column prop="interval_desc" label="运行计划" width="88" />
          <el-table-column label="状态" width="82">
            <template #default="{ row }">
              <el-tag :type="row.enabled ? 'success' : 'info'" effect="light" size="small">
                {{ row.enabled ? '已启用' : '已停用' }}
              </el-tag>
            </template>
          </el-table-column>
          <el-table-column label="上次执行" width="154">
            <template #default="{ row }">{{ formatDateTime(row.last_run_at) }}</template>
          </el-table-column>
          <el-table-column label="下次执行" width="154">
            <template #default="{ row }">{{ formatDateTime(row.next_run_at) }}</template>
          </el-table-column>
          <el-table-column label="操作" width="206" align="right">
            <template #default="{ row }">
              <el-button link type="primary" @click="runNow(row)">
                <el-icon><VideoPlay /></el-icon>
                运行
              </el-button>
              <el-button link @click="openEdit(row)">
                <el-icon><EditPen /></el-icon>
                编辑
              </el-button>
              <el-button link type="danger" @click="remove(row)">
                <el-icon><Delete /></el-icon>
                删除
              </el-button>
            </template>
          </el-table-column>
        </el-table>

        <div class="mobile-list">
          <article v-for="task in filteredTasks" :key="task.id" class="mobile-item task-item">
            <div class="mobile-item__head">
              <div class="mobile-item__identity">
                <el-checkbox
                  :model-value="isSelected(task.id)"
                  :aria-label="`选择任务 ${task.name}`"
                  @change="setMobileSelected(task.id, $event)"
                />
                <div>
                  <h3 class="mobile-item__title">{{ task.name }}</h3>
                  <p class="mobile-item__subtitle">{{ modeText(task.task_mode) }}</p>
                </div>
              </div>
              <el-tag :type="task.enabled ? 'success' : 'info'" effect="light" size="small">
                {{ task.enabled ? '已启用' : '已停用' }}
              </el-tag>
            </div>
            <dl class="mobile-item__meta">
              <div>
                <dt>{{ task.target_task_name ? '校验目标' : '引擎' }}</dt>
                <dd>{{ task.target_task_name || task.engine_name || '-' }}</dd>
              </div>
              <div v-if="task.root_path">
                <dt>远程路径</dt>
                <dd>{{ task.root_path }}</dd>
              </div>
              <div>
                <dt>运行计划</dt>
                <dd>{{ task.interval_desc || '-' }}</dd>
              </div>
              <div>
                <dt>上次执行</dt>
                <dd>{{ formatDateTime(task.last_run_at) }}</dd>
              </div>
              <div>
                <dt>下次执行</dt>
                <dd>{{ formatDateTime(task.next_run_at) }}</dd>
              </div>
            </dl>
            <div class="mobile-item__actions">
              <el-button type="primary" @click="runNow(task)">
                <el-icon><VideoPlay /></el-icon>
                立即运行
              </el-button>
              <el-button @click="openEdit(task)">
                <el-icon><EditPen /></el-icon>
                编辑
              </el-button>
              <el-button type="danger" plain @click="remove(task)">
                <el-icon><Delete /></el-icon>
                删除
              </el-button>
            </div>
          </article>
        </div>
      </template>
      <el-empty v-else class="empty-block" :description="tasks.length ? '没有符合筛选条件的任务' : '暂无任务，请新建第一个任务'" />
    </section>

    <section class="surface">
      <div class="surface__header">
        <h2 class="surface__title">最近运行记录</h2>
        <span class="surface__meta">显示最近 {{ runs.length }} 条</span>
      </div>
      <template v-if="runs.length">
        <el-table class="data-table desktop-table" :data="runs">
          <el-table-column prop="task_name" label="任务名称" min-width="180" />
          <el-table-column label="开始时间" width="176">
            <template #default="{ row }">{{ formatDateTime(row.started_at) }}</template>
          </el-table-column>
          <el-table-column label="运行状态" width="110">
            <template #default="{ row }">
              <el-tag :type="runStatusType(row.status)" effect="light" size="small">
                {{ runStatusText(row.status) }}
              </el-tag>
            </template>
          </el-table-column>
          <el-table-column prop="error" label="运行结果" min-width="240" show-overflow-tooltip>
            <template #default="{ row }">{{ row.error || '任务执行完成' }}</template>
          </el-table-column>
        </el-table>

        <div class="mobile-list">
          <article v-for="run in runs" :key="run.id" class="mobile-item run-item">
            <div class="mobile-item__head">
              <div>
                <h3 class="mobile-item__title">{{ run.task_name || '未命名任务' }}</h3>
                <p class="mobile-item__subtitle">{{ formatDateTime(run.started_at) }}</p>
              </div>
              <el-tag :type="runStatusType(run.status)" effect="light" size="small">
                {{ runStatusText(run.status) }}
              </el-tag>
            </div>
            <p v-if="run.error" class="run-item__error">{{ run.error }}</p>
          </article>
        </div>
      </template>
      <el-empty v-else class="empty-block" description="暂无运行记录" />
    </section>

    <el-dialog v-model="dialogVisible" :title="editing ? '编辑任务' : '新建任务'" width="700px">
      <el-form class="responsive-form task-form" :model="form" label-width="112px">
        <div class="form-section">
          <h2 class="form-section__title">基本信息</h2>
          <el-form-item label="任务名称" required>
            <el-input v-model="form.name" placeholder="例如：媒体库电视剧" />
          </el-form-item>
          <el-form-item label="任务模式" required>
            <el-select v-model="form.task_mode" class="w-full" @change="onModeChange">
              <el-option label="STRM 生成" value="strm_creation" />
              <el-option label="STRM 快速校验" value="strm_validation_quick" />
              <el-option label="STRM 慢速校验" value="strm_validation_slow" />
              <el-option label="STRM 复制" value="strm_copy" />
            </el-select>
          </el-form-item>
          <el-form-item label="任务状态">
            <el-switch v-model="form.enabled" inline-prompt active-text="启用" inactive-text="停用" />
          </el-form-item>
        </div>

        <div class="form-section">
          <h2 class="form-section__title">{{ isCreation ? '数据来源与输出' : '校验目标' }}</h2>
          <template v-if="isCreation">
            <el-form-item label="OpenList 引擎" required>
              <el-select v-model="form.engine_id" class="w-full" placeholder="请选择引擎" @change="onEngineChange">
                <el-option v-for="engine in engines" :key="engine.id" :label="`${engine.name} (${engine.url})`" :value="engine.id" />
              </el-select>
            </el-form-item>
            <el-form-item label="远程路径" required>
              <PathSelect
                v-model="remotePathValue"
                :key="'remote-' + form.engine_id"
                :browse="browseRemote"
                :disabled="!form.engine_id"
                disabled-tip="请先选择 OpenList 引擎"
                placeholder="选择远程路径"
              />
            </el-form-item>
            <el-form-item label="输出目录" required>
              <PathSelect v-model="form.target_directory" :browse="browseLocal" placeholder="选择服务器输出目录" />
            </el-form-item>
          </template>
          <el-form-item v-else label="生成任务" required>
            <el-select v-model="form.target_task_id" class="w-full" placeholder="请选择需要校验的 STRM 生成任务">
              <el-option v-for="task in creationTasks" :key="task.id" :label="task.name" :value="task.id" />
            </el-select>
          </el-form-item>
        </div>

        <div v-if="isCreation" class="form-section">
          <h2 class="form-section__title">处理策略</h2>
          <template v-if="form.task_mode === 'strm_creation'">
            <el-form-item label="附属文件下载">
              <el-switch v-model="form.download_enabled" inline-prompt active-text="开启" inactive-text="关闭" />
              <span class="form-hint">下载匹配设置的字幕、图片和元数据文件。</span>
            </el-form-item>
            <el-form-item label="更新模式">
              <el-radio-group v-model="form.update_mode">
                <el-radio value="incremental">增量更新</el-radio>
                <el-radio value="full">全量更新</el-radio>
              </el-radio-group>
            </el-form-item>
          </template>
          <el-form-item v-if="form.task_mode === 'strm_copy'" label="同步删除">
            <el-switch v-model="form.sync_delete" inline-prompt active-text="开启" inactive-text="关闭" />
            <span class="form-hint">开启后会删除本地已不存在于远端的 .strm 文件及空目录。</span>
          </el-form-item>
          <el-form-item label="请求间隔">
            <div class="field-pair w-full">
              <div class="field-pair__item">
                <span class="field-pair__label">最短（秒）</span>
                <el-input-number v-model="form.download_min_interval" :min="0" :max="3600" controls-position="right" />
              </div>
              <div class="field-pair__item">
                <span class="field-pair__label">最长（秒）</span>
                <el-input-number v-model="form.download_max_interval" :min="0" :max="3600" controls-position="right" />
              </div>
            </div>
            <span class="form-hint">每个并发线程在自己的两次请求之间随机等待该区间；总速率约等于并发数除以平均间隔。</span>
          </el-form-item>
          <el-form-item label="目录并发数">
            <el-input-number v-model="form.concurrency" :min="1" :max="64" controls-position="right" />
            <span class="form-hint">并发越高遍历越快，也更容易触发源站限流。</span>
          </el-form-item>
        </div>

        <div class="form-section">
          <h2 class="form-section__title">运行计划</h2>
          <el-form-item label="计划类型">
            <el-select v-model="form.interval_type" class="w-full">
              <el-option label="按分钟" value="minute" />
              <el-option label="按小时" value="hourly" />
              <el-option label="按天" value="daily" />
              <el-option label="按周" value="weekly" />
              <el-option label="按月" value="monthly" />
              <el-option label="自定义 Cron" value="custom" />
            </el-select>
          </el-form-item>
          <el-form-item v-if="form.interval_type !== 'custom'" label="计划值">
            <el-input-number v-model="form.interval_value" :min="0" :max="59" controls-position="right" />
            <span class="schedule-preview">{{ intervalHint }}</span>
          </el-form-item>
          <el-form-item v-else label="Cron 表达式">
            <el-input v-model="form.cron_expr" placeholder="例如：0 3 * * *（每天 03:00）" />
          </el-form-item>
        </div>
      </el-form>
      <template #footer>
        <el-button @click="dialogVisible = false">取消</el-button>
        <el-button type="primary" :loading="saving" @click="save">{{ editing ? '保存修改' : '创建任务' }}</el-button>
      </template>
    </el-dialog>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import {
  CircleCheck,
  CircleClose,
  Delete,
  EditPen,
  Plus,
  Search,
  VideoPlay,
} from '@element-plus/icons-vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import api from '../api'
import PageHeader from '../components/PageHeader.vue'
import PathSelect from '../components/PathSelect.vue'
import { formatDateTime } from '../utils/display'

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
  interval_desc: string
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
const nameFilter = ref('')
const statusFilter = ref('all')
const selectedIds = ref<string[]>([])

const form = reactive({
  id: '', name: '', task_mode: 'strm_creation',
  engine_id: null as number | null, root_path: '', target_directory: '',
  download_enabled: false, download_min_interval: 0, download_max_interval: 1,
  concurrency: 8, update_mode: 'incremental', sync_delete: false, target_task_id: '',
  interval_type: 'hourly', interval_value: 1, cron_expr: '', enabled: true,
})

const isCreation = computed(() => ['strm_creation', 'strm_copy'].includes(form.task_mode))
const creationTasks = computed(() => tasks.value.filter((task) => task.task_mode === 'strm_creation'))
const filteredTasks = computed(() => {
  const keyword = nameFilter.value.trim().toLowerCase()
  return tasks.value.filter((task) => {
    if (keyword && !task.name.toLowerCase().includes(keyword)) return false
    if (statusFilter.value === 'enabled' && !task.enabled) return false
    if (statusFilter.value === 'disabled' && task.enabled) return false
    return true
  })
})

const remotePathValue = computed<string>({
  get: () => form.root_path,
  set: (value: string) => {
    form.root_path = value
  },
})

const intervalHint = computed(() => {
  const value = Number(form.interval_value)
  switch (form.interval_type) {
    case 'minute': return `每 ${value} 分钟运行`
    case 'hourly': return `每 ${value} 小时运行`
    case 'daily': return `每 ${value} 天运行`
    case 'weekly': return value === 0 ? '每周日运行' : `每周${['日', '一', '二', '三', '四', '五', '六'][value]}运行`
    case 'monthly': return `每 ${value} 个月运行`
    default: return ''
  }
})

function modeText(mode: string) {
  return {
    strm_creation: 'STRM 生成',
    strm_validation_quick: '快速校验',
    strm_validation_slow: '慢速校验',
    strm_copy: 'STRM 复制',
  }[mode] || mode
}

function runStatusText(status: string) {
  return { success: '运行成功', failed: '运行失败', running: '运行中', pending: '等待中' }[status] || status
}

function runStatusType(status: string): 'success' | 'danger' | 'warning' | 'info' {
  if (status === 'success') return 'success'
  if (status === 'failed') return 'danger'
  if (status === 'running') return 'warning'
  return 'info'
}

async function load() {
  const [taskResponse, engineResponse, runResponse] = await Promise.all([
    api.get('/api/tasks'),
    api.get('/api/engines'),
    api.get('/api/task-runs'),
  ])
  tasks.value = taskResponse.data
  engines.value = engineResponse.data
  runs.value = runResponse.data
  const validIds = new Set(tasks.value.map((task) => task.id))
  selectedIds.value = selectedIds.value.filter((id) => validIds.has(id))
}

async function browseRemote(path: string) {
  if (!form.engine_id) return []
  const res = await api.get(`/api/engines/${form.engine_id}/fs`, { params: { path } })
  return res.data.entries
}

async function browseLocal(path: string) {
  const res = await api.get('/api/local-fs', { params: { path } })
  return res.data.entries
}

function onSelectionChange(rows: TaskRow[]) {
  selectedIds.value = rows.map((row) => row.id)
}

function isSelected(id: string) {
  return selectedIds.value.includes(id)
}

function setMobileSelected(id: string, checked: string | number | boolean) {
  if (checked && !selectedIds.value.includes(id)) {
    selectedIds.value.push(id)
  } else if (!checked) {
    selectedIds.value = selectedIds.value.filter((selectedId) => selectedId !== id)
  }
}

async function batchEnable() {
  await runBatch('enable')
}

async function batchDisable() {
  await runBatch('disable')
}

async function batchDelete() {
  if (!selectedIds.value.length) return
  try {
    await ElMessageBox.confirm(
      `确定删除选中的 ${selectedIds.value.length} 个任务？相关运行记录、日志和失效记录将一并删除。`,
      '批量删除任务',
      { type: 'warning', confirmButtonText: '确认删除', cancelButtonText: '取消' }
    )
  } catch {
    return
  }
  await runBatch('delete')
}

async function runBatch(action: 'enable' | 'disable' | 'delete') {
  if (!selectedIds.value.length) return
  try {
    const res = await api.post('/api/tasks/batch', { ids: selectedIds.value, action })
    const label = action === 'enable' ? '启用' : action === 'disable' ? '停用' : '删除'
    ElMessage.success(`已${label} ${res.data.count} 个任务`)
    selectedIds.value = []
    load()
  } catch (e) {
    /* 拦截器已提示 */
  }
}

function onEngineChange() {
  form.root_path = ''
}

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
    target_task_id: '', interval_type: 'hourly', interval_value: 1, cron_expr: '', enabled: true,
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
    ElMessage.warning('请输入任务名称')
    return
  }
  if (isCreation.value) {
    if (!form.engine_id) {
      ElMessage.warning('请选择 OpenList 引擎')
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
    ElMessage.warning('请选择需要校验的 STRM 生成任务')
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
    ElMessage.success(editing.value ? '任务已更新' : '任务已创建')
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
  ElMessage.success(`任务「${row.name}」已触发`)
  setTimeout(load, 3000)
}

async function remove(row: TaskRow) {
  try {
    await ElMessageBox.confirm(
      `确定删除任务「${row.name}」？相关运行记录、日志和失效记录将一并删除。`,
      '删除任务',
      { type: 'warning', confirmButtonText: '确认删除', cancelButtonText: '取消' }
    )
  } catch {
    return
  }
  await api.delete(`/api/tasks/${row.id}`)
  ElMessage.success('任务已删除')
  load()
}

onMounted(load)
</script>

<style scoped>
.task-toolbar .toolbar__filters .el-input {
  width: 240px;
}

.task-toolbar .toolbar__filters .el-select {
  width: 132px;
}

.task-source {
  display: flex;
  min-width: 0;
  flex-direction: column;
}

.task-source span,
.task-source small {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.task-source small {
  margin-top: 2px;
  color: var(--color-subtle);
  font-size: 11px;
}

.task-item :deep(.el-checkbox) {
  height: 22px;
}

.run-item__error {
  margin: 12px 0 0;
  overflow-wrap: anywhere;
  color: var(--color-danger);
  font-size: 12px;
}

.task-form :deep(.el-input-number) {
  width: 180px;
}

.schedule-preview {
  margin-left: 12px;
  color: var(--color-primary);
  font-size: 12px;
}

@media (max-width: 1100px) and (min-width: 768px) {
  .task-toolbar {
    align-items: stretch;
    flex-direction: column;
  }

  .task-toolbar .toolbar__actions {
    margin-left: 0;
  }
}

@media (max-width: 767px) {
  .task-form :deep(.el-input-number) {
    width: 100%;
  }

  .schedule-preview {
    display: block;
    width: 100%;
    margin: 7px 0 0;
  }
}
</style>

<template>
  <el-card>
    <template #header>
      <div style="display: flex; justify-content: space-between; align-items: center">
        <span>📁 配置管理</span>
        <div>
          <el-button type="primary" size="small" @click="openCreate">新建配置</el-button>
          <el-button size="small" :disabled="!selected.length" @click="batchRun">批量运行</el-button>
        </div>
      </div>
    </template>

    <el-table :data="configs" border stripe @selection-change="onSelect">
      <el-table-column type="selection" width="45" />
      <el-table-column prop="id" label="ID" width="60" />
      <el-table-column prop="name" label="名称" min-width="140" />
      <el-table-column prop="url" label="地址" min-width="180" />
      <el-table-column prop="username" label="用户名" min-width="100" show-overflow-tooltip />
      <el-table-column prop="root_path" label="远程路径" min-width="160" show-overflow-tooltip />
      <el-table-column prop="target_directory" label="输出目录" min-width="160" show-overflow-tooltip />
      <el-table-column label="下载" width="70">
        <template #default="{ row }">
          <el-tag :type="row.download_enabled ? 'success' : 'info'" size="small">
            {{ row.download_enabled ? '开启' : '关闭' }}
          </el-tag>
        </template>
      </el-table-column>
      <el-table-column label="间隔" width="80">
        <template #default="{ row }">
          {{ row.download_min_interval }}-{{ row.download_max_interval }}s
        </template>
      </el-table-column>
      <el-table-column prop="update_mode" label="模式" width="90" />
      <el-table-column label="操作" width="260" fixed="right">
        <template #default="{ row }">
          <el-button size="small" @click="openEdit(row)">编辑</el-button>
          <el-button size="small" @click="copyConfig(row)">复制</el-button>
          <el-button size="small" type="primary" @click="runOne(row)">运行</el-button>
          <el-button size="small" type="danger" @click="deleteConfig(row)">删除</el-button>
        </template>
      </el-table-column>
    </el-table>

    <el-dialog v-model="dialogVisible" :title="editing ? '编辑配置' : '新建配置'" width="560px">
      <el-form :model="form" label-width="110px">
        <el-form-item label="名称" required>
          <el-input v-model="form.name" placeholder="如：移动云盘-电视剧" />
        </el-form-item>
        <el-form-item label="alist 地址" required>
          <el-input v-model="form.url" placeholder="http://host:port" />
        </el-form-item>
        <el-form-item label="令牌" :required="!editing">
          <el-input
            v-model="form.token"
            type="password"
            show-password
            autocomplete="new-password"
            :placeholder="editing ? '留空则保持原令牌' : 'AList 管理 - 设置 - 其他 中复制，保存后不要重置令牌否则令牌失效'"
          />
        </el-form-item>
        <el-form-item label="远程路径" required>
          <el-input v-model="form.root_path" placeholder="/dav/存储名/media/分类" />
        </el-form-item>
        <el-form-item label="输出目录" required>
          <el-input v-model="form.target_directory" placeholder="/netdisk/strm-link/Tmp/分类" />
        </el-form-item>
        <el-form-item label="下载功能">
          <el-switch v-model="form.download_enabled" />
        </el-form-item>
        <el-form-item label="下载间隔(s)">
          <el-input-number v-model="form.download_min_interval" :min="0" :max="3600" /> ~
          <el-input-number v-model="form.download_max_interval" :min="0" :max="3600" />
        </el-form-item>
        <el-form-item label="更新模式">
          <el-radio-group v-model="form.update_mode">
            <el-radio value="incremental">增量</el-radio>
            <el-radio value="full">全量</el-radio>
          </el-radio-group>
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
import { onMounted, reactive, ref } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import api from '../api'

interface ConfigRow {
  id: number
  name: string
  url: string
  username: string
  token?: string
  root_path: string
  target_directory: string
  download_enabled: boolean
  download_min_interval: number
  download_max_interval: number
  update_mode: string
}

const configs = ref<ConfigRow[]>([])
const selected = ref<ConfigRow[]>([])
const dialogVisible = ref(false)
const editing = ref<number | null>(null)
const saving = ref(false)
const editingOrigURL = ref('')
const form = reactive<ConfigRow>({
  id: 0, name: '', url: '', username: '', token: '', root_path: '',
  target_directory: '', download_enabled: false, download_min_interval: 0,
  download_max_interval: 1, update_mode: 'incremental',
})

async function load() {
  const res = await api.get('/api/configs')
  configs.value = res.data
}

function onSelect(rows: ConfigRow[]) {
  selected.value = rows
}

function resetForm() {
  Object.assign(form, { id: 0, name: '', url: '', username: '', token: '', root_path: '', target_directory: '', download_enabled: false, download_min_interval: 0, download_max_interval: 1, update_mode: 'incremental' })
}

function openCreate() {
  editing.value = null
  editingOrigURL.value = ''
  resetForm()
  dialogVisible.value = true
}

function openEdit(row: ConfigRow) {
  editing.value = row.id
  editingOrigURL.value = row.url
  Object.assign(form, { ...row, token: '' })
  dialogVisible.value = true
}

// 参考 taosync ensureHttpPrefix：无 http(s) 前缀时补 http://
function ensureHttpPrefix(url: string): string {
  if (!/^https?:\/\//i.test(url)) {
    if (url.startsWith('//')) {
      return 'http:' + url
    }
    return 'http://' + url
  }
  return url
}

async function save() {
  if (!form.name || !form.url || !form.root_path || !form.target_directory) {
    ElMessage.warning('请填写必填项')
    return
  }
  if (!editing.value && !form.token) {
    ElMessage.warning('请填写 AList 令牌')
    return
  }
  if (editing.value && !form.token && form.url !== editingOrigURL.value) {
    ElMessage.warning('修改地址必须填写新令牌')
    return
  }
  saving.value = true
  try {
    // username 仅展示用，不随提交发回；id 由 URL 指定
    const { id: _id, username: _username, ...rest } = form
    const payload = { ...rest, url: ensureHttpPrefix(rest.url) }
    if (editing.value) {
      await api.put(`/api/configs/${editing.value}`, payload)
    } else {
      await api.post('/api/configs', payload)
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

async function copyConfig(row: ConfigRow) {
  await api.post(`/api/configs/${row.id}/copy`)
  ElMessage.success('已复制')
  load()
}

async function runOne(row: ConfigRow) {
  await api.post('/api/configs/run', { ids: [row.id] })
  ElMessage.success(`配置「${row.name}」已提交运行`)
}

async function batchRun() {
  await api.post('/api/configs/run', { ids: selected.value.map((r) => r.id) })
  ElMessage.success(`已提交 ${selected.value.length} 个配置运行`)
}

async function deleteConfig(row: ConfigRow) {
  await ElMessageBox.confirm(`确定删除配置「${row.name}」？相关定时任务将一并删除。`, '确认删除', { type: 'warning' })
  await api.delete(`/api/configs/${row.id}`)
  ElMessage.success('已删除')
  load()
}

onMounted(load)
</script>

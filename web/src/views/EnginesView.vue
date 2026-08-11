<template>
  <el-card>
    <template #header>
      <div style="display: flex; justify-content: space-between; align-items: center">
        <span>🔌 引擎管理</span>
        <el-button type="primary" size="small" @click="openCreate">新建引擎</el-button>
      </div>
    </template>

    <el-table :data="engines" border stripe>
      <el-table-column prop="id" label="ID" width="60" />
      <el-table-column prop="name" label="名称" min-width="140" />
      <el-table-column prop="url" label="地址" min-width="200" show-overflow-tooltip />
      <el-table-column prop="username" label="用户名" min-width="100" show-overflow-tooltip />
      <el-table-column label="操作" width="160" fixed="right">
        <template #default="{ row }">
          <el-button size="small" @click="openEdit(row)">编辑</el-button>
          <el-button size="small" type="danger" @click="deleteEngine(row)">删除</el-button>
        </template>
      </el-table-column>
    </el-table>

    <el-dialog v-model="dialogVisible" :title="editing ? '编辑引擎' : '新建引擎'" width="520px">
      <el-form :model="form" label-width="90px">
        <el-form-item label="名称" required>
          <el-input v-model="form.name" placeholder="如：主库-OpenList" />
        </el-form-item>
        <el-form-item label="地址" required>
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

interface EngineRow {
  id: number
  name: string
  url: string
  username: string
  token?: string
}

const engines = ref<EngineRow[]>([])
const dialogVisible = ref(false)
const editing = ref<number | null>(null)
const saving = ref(false)
const editingOrigURL = ref('')
const form = reactive<EngineRow>({ id: 0, name: '', url: '', username: '', token: '' })

async function load() {
  const res = await api.get('/api/engines')
  engines.value = res.data
}

function resetForm() {
  Object.assign(form, { id: 0, name: '', url: '', username: '', token: '' })
}

function openCreate() {
  editing.value = null
  editingOrigURL.value = ''
  resetForm()
  dialogVisible.value = true
}

function openEdit(row: EngineRow) {
  editing.value = row.id
  editingOrigURL.value = row.url
  Object.assign(form, { ...row, token: '' })
  dialogVisible.value = true
}

// 与后端 normalizeURL 对齐：去尾部 /，无 http(s) 前缀时补 http://
// （参考 taosync ensureHttpPrefix；编辑时按规范化后的值比较，避免
//  去掉 http:// 或尾斜杠被误判为"地址变更"而强制要求新令牌）
function normalizeUrl(url: string): string {
  let u = url.trim().replace(/\/+$/, '')
  if (!/^https?:\/\//i.test(u)) {
    if (u.startsWith('//')) {
      u = 'http:' + u
    } else {
      u = 'http://' + u
    }
  }
  return u
}

async function save() {
  if (!form.name || !form.url) {
    ElMessage.warning('请填写必填项')
    return
  }
  if (!editing.value && !form.token) {
    ElMessage.warning('请填写 AList 令牌')
    return
  }
  if (editing.value && !form.token && normalizeUrl(form.url) !== editingOrigURL.value) {
    ElMessage.warning('修改地址必须填写新令牌')
    return
  }
  saving.value = true
  try {
    // username 仅展示用，不随提交发回；id 由 URL 指定
    const { id: _id, username: _username, ...rest } = form
    const payload = { ...rest, url: normalizeUrl(rest.url) }
    if (editing.value) {
      await api.put(`/api/engines/${editing.value}`, payload)
    } else {
      await api.post('/api/engines', payload)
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

async function deleteEngine(row: EngineRow) {
  await ElMessageBox.confirm(`确定删除引擎「${row.name}」？`, '确认删除', { type: 'warning' })
  await api.delete(`/api/engines/${row.id}`)
  ElMessage.success('已删除')
  load()
}

onMounted(load)
</script>

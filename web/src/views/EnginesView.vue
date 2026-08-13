<template>
  <div class="page-shell">
    <PageHeader title="引擎管理" description="管理用于浏览远程目录的 OpenList 实例与访问令牌。">
      <el-button type="primary" @click="openCreate">
        <el-icon><Plus /></el-icon>
        新建引擎
      </el-button>
    </PageHeader>

    <section class="surface">
      <div class="surface__header">
        <h2 class="surface__title">已连接的引擎</h2>
        <span class="surface__meta">共 {{ engines.length }} 个</span>
      </div>

      <template v-if="engines.length">
        <el-table class="data-table desktop-table" :data="engines">
          <el-table-column prop="name" label="名称" min-width="160" />
          <el-table-column prop="url" label="服务地址" min-width="260" show-overflow-tooltip />
          <el-table-column prop="username" label="登录用户" min-width="130" show-overflow-tooltip>
            <template #default="{ row }">{{ row.username || '-' }}</template>
          </el-table-column>
          <el-table-column label="操作" width="154" align="right">
            <template #default="{ row }">
              <el-button link type="primary" @click="openEdit(row)">
                <el-icon><EditPen /></el-icon>
                编辑
              </el-button>
              <el-button link type="danger" @click="deleteEngine(row)">
                <el-icon><Delete /></el-icon>
                删除
              </el-button>
            </template>
          </el-table-column>
        </el-table>

        <div class="mobile-list">
          <article v-for="engine in engines" :key="engine.id" class="mobile-item">
            <div class="mobile-item__head">
              <div class="mobile-item__identity">
                <span class="engine-icon"><Connection /></span>
                <div>
                  <h3 class="mobile-item__title">{{ engine.name }}</h3>
                  <p class="mobile-item__subtitle">{{ engine.url }}</p>
                </div>
              </div>
            </div>
            <dl class="mobile-item__meta">
              <div>
                <dt>登录用户</dt>
                <dd>{{ engine.username || '-' }}</dd>
              </div>
              <div>
                <dt>引擎编号</dt>
                <dd>#{{ engine.id }}</dd>
              </div>
            </dl>
            <div class="mobile-item__actions">
              <el-button @click="openEdit(engine)">
                <el-icon><EditPen /></el-icon>
                编辑
              </el-button>
              <el-button type="danger" plain @click="deleteEngine(engine)">
                <el-icon><Delete /></el-icon>
                删除
              </el-button>
            </div>
          </article>
        </div>
      </template>
      <el-empty v-else class="empty-block" description="暂无引擎，请先新建一个 OpenList 引擎" />
    </section>

    <el-dialog v-model="dialogVisible" :title="editing ? '编辑引擎' : '新建引擎'" width="540px">
      <el-form class="responsive-form" :model="form" label-width="92px">
        <el-form-item label="引擎名称" required>
          <el-input v-model="form.name" placeholder="例如：主库 OpenList" />
        </el-form-item>
        <el-form-item label="服务地址" required>
          <el-input v-model="form.url" placeholder="例如：http://192.168.1.10:5244" />
          <span class="form-hint">未填写协议时将自动使用 http://。</span>
        </el-form-item>
        <el-form-item label="访问令牌" :required="!editing">
          <el-input
            v-model="form.token"
            type="password"
            show-password
            autocomplete="new-password"
            :placeholder="editing ? '留空则保留原令牌' : '请输入 OpenList 访问令牌'"
          />
          <span class="form-hint">令牌可在 OpenList 管理后台的设置中获取。修改服务地址时必须重新填写。</span>
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="dialogVisible = false">取消</el-button>
        <el-button type="primary" :loading="saving" @click="save">保存引擎</el-button>
      </template>
    </el-dialog>
  </div>
</template>

<script setup lang="ts">
import { onMounted, reactive, ref } from 'vue'
import { Connection, Delete, EditPen, Plus } from '@element-plus/icons-vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import api from '../api'
import PageHeader from '../components/PageHeader.vue'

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

function normalizeUrl(url: string): string {
  let u = url.trim().replace(/\/+$/, '')
  if (!/^https?:\/\//i.test(u)) {
    u = u.startsWith('//') ? 'http:' + u : 'http://' + u
  }
  return u
}

async function save() {
  if (!form.name || !form.url) {
    ElMessage.warning('请填写引擎名称和服务地址')
    return
  }
  if (!editing.value && !form.token) {
    ElMessage.warning('请输入 OpenList 访问令牌')
    return
  }
  if (editing.value && !form.token && normalizeUrl(form.url) !== editingOrigURL.value) {
    ElMessage.warning('修改服务地址时必须填写新的访问令牌')
    return
  }
  saving.value = true
  try {
    const { id: _id, username: _username, ...rest } = form
    const payload = { ...rest, url: normalizeUrl(rest.url) }
    if (editing.value) {
      await api.put(`/api/engines/${editing.value}`, payload)
    } else {
      await api.post('/api/engines', payload)
    }
    ElMessage.success(editing.value ? '引擎已更新' : '引擎已创建')
    dialogVisible.value = false
    load()
  } catch (e) {
    /* 拦截器已提示 */
  } finally {
    saving.value = false
  }
}

async function deleteEngine(row: EngineRow) {
  try {
    await ElMessageBox.confirm(`确定删除引擎「${row.name}」？`, '删除引擎', {
      type: 'warning',
      confirmButtonText: '确认删除',
      cancelButtonText: '取消',
    })
  } catch {
    return
  }
  await api.delete(`/api/engines/${row.id}`)
  ElMessage.success('引擎已删除')
  load()
}

onMounted(load)
</script>

<style scoped>
.engine-icon {
  display: inline-flex;
  width: 34px;
  height: 34px;
  flex: 0 0 auto;
  align-items: center;
  justify-content: center;
  border-radius: var(--radius-sm);
  background: var(--color-primary-soft);
  color: var(--color-primary);
}

.engine-icon svg {
  width: 17px;
}
</style>

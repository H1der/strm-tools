<template>
  <div class="page-shell">
    <PageHeader title="域名替换" description="批量更新指定目录内 STRM 文件中的服务地址。" />

    <section class="surface tool-surface">
      <div class="tool-notice">
        <span class="tool-notice__icon"><InfoFilled /></span>
        <div>
          <strong>执行前请确认目标目录</strong>
          <p>系统会遍历目录下所有 .strm 文件，将匹配的旧域名替换为新域名，其他内容保持不变。</p>
        </div>
      </div>
      <div class="surface__body">
        <el-form class="responsive-form tool-form" :model="form" label-width="108px">
          <el-form-item label="目标目录" required>
            <el-input v-model="form.target_directory" placeholder="例如：/data/strm" />
          </el-form-item>
          <el-form-item label="旧域名" required>
            <el-input v-model="form.old_domain" placeholder="例如：192.168.1.10:5244" />
          </el-form-item>
          <el-form-item label="新域名" required>
            <el-input v-model="form.new_domain" placeholder="例如：openlist.example.com" />
          </el-form-item>
          <div class="tool-actions">
            <el-button type="primary" :loading="running" @click="run">
              <el-icon><RefreshRight /></el-icon>
              开始替换
            </el-button>
          </div>
        </el-form>
      </div>
    </section>
  </div>
</template>

<script setup lang="ts">
import { reactive, ref } from 'vue'
import { InfoFilled, RefreshRight } from '@element-plus/icons-vue'
import { ElMessage } from 'element-plus'
import api from '../api'
import PageHeader from '../components/PageHeader.vue'

const form = reactive({ target_directory: '', old_domain: '', new_domain: '' })
const running = ref(false)

async function run() {
  if (!form.target_directory || !form.old_domain || !form.new_domain) {
    ElMessage.warning('请完整填写目标目录、旧域名和新域名')
    return
  }
  running.value = true
  try {
    const res = await api.post('/api/tools/replace-domain', form)
    ElMessage.success(res.data.message)
  } catch (e) {
    /* 拦截器已提示 */
  } finally {
    running.value = false
  }
}
</script>

<style scoped>
.tool-surface {
  max-width: 820px;
}

.tool-notice {
  display: flex;
  gap: 12px;
  padding: 16px 20px;
  border-bottom: 1px solid #cce6de;
  background: #edf8f4;
}

.tool-notice__icon {
  display: inline-flex;
  width: 28px;
  height: 28px;
  flex: 0 0 auto;
  align-items: center;
  justify-content: center;
  color: var(--color-primary);
}

.tool-notice__icon svg {
  width: 18px;
}

.tool-notice strong {
  color: #245546;
  font-size: 13px;
}

.tool-notice p {
  margin: 3px 0 0;
  color: #547268;
  font-size: 12px;
}

.tool-form {
  max-width: 640px;
}

.tool-actions {
  display: flex;
  justify-content: flex-end;
  margin-top: 28px;
  padding-top: 18px;
  border-top: 1px solid var(--color-line);
}

@media (max-width: 767px) {
  .tool-actions .el-button {
    width: 100%;
  }
}
</style>

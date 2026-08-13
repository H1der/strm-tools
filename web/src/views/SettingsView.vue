<template>
  <div class="page-shell">
    <PageHeader title="系统设置" description="设置参与 STRM 处理的文件类型与大小阈值。" />

    <section class="surface settings-surface">
      <div class="surface__body">
        <el-form class="responsive-form settings-form" :model="form" label-width="128px">
          <div class="form-section">
            <h2 class="form-section__title">文件类型</h2>
            <el-form-item label="视频格式">
              <el-input v-model="form.video_formats" placeholder="mp4,mkv,avi" />
              <span class="form-hint">多个扩展名使用英文逗号分隔。</span>
            </el-form-item>
            <el-form-item label="字幕格式">
              <el-input v-model="form.subtitle_formats" placeholder="srt,ass,sub" />
            </el-form-item>
            <el-form-item label="图片格式">
              <el-input v-model="form.image_formats" placeholder="jpg,png" />
            </el-form-item>
            <el-form-item label="元数据格式">
              <el-input v-model="form.metadata_formats" placeholder="nfo" />
            </el-form-item>
          </div>

          <div class="form-section">
            <h2 class="form-section__title">处理规则</h2>
            <el-form-item label="大小阈值">
              <el-input-number v-model="form.size_threshold_mb" :min="0" controls-position="right" />
              <span class="form-unit">MB</span>
              <span class="form-hint form-hint--full">小于该值的视频文件不会生成 STRM 文件。</span>
            </el-form-item>
          </div>

          <div class="settings-actions">
            <el-button type="primary" :loading="saving" @click="save">
              <el-icon><Check /></el-icon>
              保存设置
            </el-button>
          </div>
        </el-form>
      </div>
    </section>
  </div>
</template>

<script setup lang="ts">
import { onMounted, reactive, ref } from 'vue'
import { Check } from '@element-plus/icons-vue'
import { ElMessage } from 'element-plus'
import api from '../api'
import PageHeader from '../components/PageHeader.vue'

const form = reactive({
  video_formats: '', subtitle_formats: '', image_formats: '', metadata_formats: '', size_threshold_mb: 100,
})
const saving = ref(false)

async function load() {
  const res = await api.get('/api/settings')
  Object.assign(form, res.data)
}

async function save() {
  saving.value = true
  try {
    await api.put('/api/settings', form)
    ElMessage.success('系统设置已保存')
  } catch (e) {
    /* 拦截器已提示 */
  } finally {
    saving.value = false
  }
}

onMounted(load)
</script>

<style scoped>
.settings-surface {
  max-width: 780px;
}

.settings-form {
  max-width: 620px;
}

.settings-form :deep(.el-input-number) {
  width: 180px;
}

.form-unit {
  margin-left: 10px;
  color: var(--color-muted);
  font-size: 13px;
}

.form-hint--full {
  flex-basis: 100%;
}

.settings-actions {
  display: flex;
  justify-content: flex-end;
  margin-top: 28px;
  padding-top: 18px;
  border-top: 1px solid var(--color-line);
}

@media (max-width: 767px) {
  .settings-form :deep(.el-input-number) {
    width: calc(100% - 38px);
  }

  .settings-actions .el-button {
    width: 100%;
  }
}
</style>

<template>
  <el-card>
    <template #header><span>⚙️ 系统设置</span></template>
    <el-form :model="form" label-width="150px" style="max-width: 520px">
      <el-form-item label="视频格式">
        <el-input v-model="form.video_formats" placeholder="mp4,mkv,avi" />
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
      <el-form-item label="大小阈值 (MB)">
        <el-input-number v-model="form.size_threshold_mb" :min="0" />
      </el-form-item>
      <el-form-item>
        <el-button type="primary" :loading="saving" @click="save">保存设置</el-button>
      </el-form-item>
    </el-form>
  </el-card>
</template>

<script setup lang="ts">
import { onMounted, reactive, ref } from 'vue'
import { ElMessage } from 'element-plus'
import api from '../api'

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
    ElMessage.success('设置已保存')
  } catch (e) {
    /* 拦截器已提示 */
  } finally {
    saving.value = false
  }
}

onMounted(load)
</script>

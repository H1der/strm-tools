<template>
  <el-card>
    <template #header><span>🔧 工具</span></template>
    <el-form :model="form" label-width="120px" style="max-width: 560px">
      <el-form-item label="目标目录" required>
        <el-input v-model="form.target_directory" placeholder="/netdisk/strm-link/Tmp" />
      </el-form-item>
      <el-form-item label="旧域名" required>
        <el-input v-model="form.old_domain" placeholder="192.168.0.186:35244" />
      </el-form-item>
      <el-form-item label="新域名" required>
        <el-input v-model="form.new_domain" placeholder="strm.example.com" />
      </el-form-item>
      <el-form-item>
        <el-button type="primary" :loading="running" @click="run">批量替换</el-button>
      </el-form-item>
    </el-form>
    <el-alert
      type="info"
      :closable="false"
      title="说明：遍历目标目录下所有 .strm 文件，将其中的旧域名替换为新域名。适用于 alist 地址变更的场景。"
      style="max-width: 560px"
    />
  </el-card>
</template>

<script setup lang="ts">
import { reactive, ref } from 'vue'
import { ElMessage } from 'element-plus'
import api from '../api'

const form = reactive({ target_directory: '', old_domain: '', new_domain: '' })
const running = ref(false)

async function run() {
  if (!form.target_directory || !form.old_domain || !form.new_domain) {
    ElMessage.warning('请填写完整')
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

<template>
  <div class="page-shell">
    <PageHeader title="关于" description="查看当前版本并检查 strm-tools 更新。" />

    <section class="surface about-surface">
      <div class="about-product">
        <span class="about-product__mark">ST</span>
        <div>
          <h2>strm-tools</h2>
          <p>轻量的 STRM 任务管理与校验工具</p>
        </div>
      </div>

      <dl class="about-list">
        <div>
          <dt>当前版本</dt>
          <dd><code>{{ localVersion }}</code></dd>
        </div>
        <div>
          <dt>最新版本</dt>
          <dd>
            <span v-if="latest"><code>{{ latest }}</code></span>
            <span v-else class="text-muted">尚未检查</span>
          </dd>
        </div>
        <div>
          <dt>更新状态</dt>
          <dd>
            <el-tag v-if="latest && latest === localVersion" type="success" effect="light">已是最新版本</el-tag>
            <el-tag v-else-if="latest" type="warning" effect="light">发现新版本</el-tag>
            <span v-else class="text-muted">-</span>
          </dd>
        </div>
      </dl>

      <div v-if="updateError" class="about-message about-message--warning">
        <el-icon><Warning /></el-icon>
        {{ updateError }}
      </div>
      <div v-else-if="latest && latest !== localVersion" class="about-message">
        <el-icon><InfoFilled /></el-icon>
        请拉取最新 Docker 镜像或重新构建应用以完成更新。
      </div>

      <div class="about-actions">
        <el-button type="primary" :loading="checking" @click="check">
          <el-icon><Refresh /></el-icon>
          {{ latest ? '重新检查' : '检查更新' }}
        </el-button>
      </div>
    </section>
  </div>
</template>

<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { InfoFilled, Refresh, Warning } from '@element-plus/icons-vue'
import api from '../api'
import PageHeader from '../components/PageHeader.vue'

const localVersion = ref('0.1.0')
const latest = ref('')
const updateError = ref('')
const checking = ref(false)

async function check() {
  checking.value = true
  try {
    const res = await api.get('/api/update/check')
    latest.value = res.data.latest
    updateError.value = res.data.error || ''
  } catch (e) {
    /* 拦截器已提示 */
  } finally {
    checking.value = false
  }
}

onMounted(async () => {
  const res = await api.get('/api/version')
  localVersion.value = res.data.version
})
</script>

<style scoped>
.about-surface {
  max-width: 720px;
}

.about-product {
  display: flex;
  align-items: center;
  gap: 14px;
  padding: 24px;
  border-bottom: 1px solid var(--color-line);
}

.about-product__mark {
  display: inline-flex;
  width: 46px;
  height: 46px;
  flex: 0 0 auto;
  align-items: center;
  justify-content: center;
  border-radius: var(--radius-md);
  background: var(--color-primary);
  color: #fff;
  font-size: 16px;
  font-weight: 750;
}

.about-product h2 {
  margin: 0;
  color: var(--color-ink);
  font-size: 18px;
  font-weight: 680;
  letter-spacing: 0;
}

.about-product p {
  margin: 4px 0 0;
  color: var(--color-muted);
  font-size: 13px;
}

.about-list {
  margin: 0;
  padding: 4px 24px;
}

.about-list > div {
  display: grid;
  grid-template-columns: 120px minmax(0, 1fr);
  align-items: center;
  min-height: 54px;
  border-bottom: 1px solid #edf0ee;
}

.about-list > div:last-child {
  border-bottom: 0;
}

.about-list dt {
  color: var(--color-muted);
  font-size: 13px;
}

.about-list dd {
  margin: 0;
  color: var(--color-ink);
}

.about-list code {
  padding: 3px 6px;
  border-radius: 3px;
  background: #f0f3f1;
  font-size: 12px;
}

.about-message {
  display: flex;
  align-items: flex-start;
  gap: 9px;
  margin: 8px 24px 0;
  padding: 12px 14px;
  border: 1px solid #cce6de;
  border-radius: var(--radius-sm);
  background: #edf8f4;
  color: #39685a;
  font-size: 13px;
}

.about-message--warning {
  border-color: #ecd9bd;
  background: #fff8ee;
  color: #8a5b20;
}

.about-message .el-icon {
  flex: 0 0 auto;
  margin-top: 2px;
}

.about-actions {
  display: flex;
  justify-content: flex-end;
  padding: 20px 24px 24px;
}

@media (max-width: 767px) {
  .about-product,
  .about-list {
    padding-right: 16px;
    padding-left: 16px;
  }

  .about-list > div {
    grid-template-columns: 100px minmax(0, 1fr);
  }

  .about-message {
    margin-right: 16px;
    margin-left: 16px;
  }

  .about-actions {
    padding: 16px;
  }

  .about-actions .el-button {
    width: 100%;
  }
}
</style>

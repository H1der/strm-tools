<template>
  <main class="auth-shell">
    <section class="auth-brand" aria-label="strm-tools">
      <div class="auth-brand__content">
        <div class="brand-mark brand-mark--large">ST</div>
        <p class="auth-brand__name">strm-tools</p>
        <h1 class="auth-brand__headline">让媒体目录维护更清晰、更可控</h1>
        <p class="auth-brand__description">集中管理 STRM 生成、校验与运行记录。</p>
        <div class="auth-brand__status">
          <span class="auth-brand__status-dot" />
          本地部署 · 数据自主掌控
        </div>
      </div>
    </section>

    <section class="auth-panel">
      <div class="auth-panel__inner">
        <div class="auth-panel__mobile-brand">
          <div class="brand-mark">ST</div>
          <span>strm-tools</span>
        </div>
        <div class="auth-panel__heading">
          <p class="auth-panel__eyebrow">{{ eyebrow }}</p>
          <h2>{{ title }}</h2>
          <p>{{ description }}</p>
        </div>
        <slot />
      </div>
    </section>
  </main>
</template>

<script setup lang="ts">
withDefaults(
  defineProps<{
    eyebrow?: string
    title: string
    description: string
  }>(),
  { eyebrow: 'STRM 管理工作台' }
)
</script>

<style scoped>
.auth-shell {
  display: grid;
  grid-template-columns: minmax(360px, 0.9fr) minmax(480px, 1.1fr);
  min-height: 100vh;
  background: var(--color-surface);
}

.auth-brand {
  position: relative;
  display: flex;
  min-height: 100vh;
  align-items: center;
  overflow: hidden;
  padding: clamp(48px, 7vw, 96px);
  background: var(--color-sidebar);
  color: #fff;
}

.auth-brand::before,
.auth-brand::after {
  position: absolute;
  content: "";
}

.auth-brand::before {
  inset: 0;
  opacity: 0.38;
  background-image:
    linear-gradient(rgb(255 255 255 / 5%) 1px, transparent 1px),
    linear-gradient(90deg, rgb(255 255 255 / 5%) 1px, transparent 1px);
  background-size: 42px 42px;
}

.auth-brand::after {
  right: -120px;
  bottom: -180px;
  width: 420px;
  height: 420px;
  border: 80px solid rgb(17 134 111 / 18%);
  border-radius: 50%;
}

.auth-brand__content {
  position: relative;
  z-index: 1;
  max-width: 520px;
}

.brand-mark {
  display: inline-flex;
  width: 38px;
  height: 38px;
  align-items: center;
  justify-content: center;
  border-radius: var(--radius-md);
  background: var(--color-primary);
  color: #fff;
  font-size: 14px;
  font-weight: 750;
}

.brand-mark--large {
  width: 52px;
  height: 52px;
  font-size: 18px;
}

.auth-brand__name {
  margin: 18px 0 56px;
  color: #dfe7e3;
  font-size: 15px;
  font-weight: 650;
}

.auth-brand__headline {
  max-width: 460px;
  margin: 0;
  color: #fff;
  font-size: 36px;
  font-weight: 680;
  line-height: 1.25;
  letter-spacing: 0;
}

.auth-brand__description {
  margin: 18px 0 0;
  color: #aebbb5;
  font-size: 16px;
}

.auth-brand__status {
  display: flex;
  align-items: center;
  gap: 8px;
  margin-top: 64px;
  color: #aebbb5;
  font-size: 13px;
}

.auth-brand__status-dot {
  width: 8px;
  height: 8px;
  border-radius: 50%;
  background: #56c49a;
  box-shadow: 0 0 0 4px rgb(86 196 154 / 12%);
}

.auth-panel {
  display: flex;
  min-height: 100vh;
  align-items: center;
  justify-content: center;
  padding: 48px;
  background: #fbfcfb;
}

.auth-panel__inner {
  width: min(100%, 420px);
}

.auth-panel__mobile-brand {
  display: none;
}

.auth-panel__heading {
  margin-bottom: 30px;
}

.auth-panel__eyebrow {
  margin: 0 0 9px;
  color: var(--color-primary);
  font-size: 12px;
  font-weight: 700;
}

.auth-panel__heading h2 {
  margin: 0;
  color: var(--color-ink);
  font-size: 28px;
  font-weight: 680;
  line-height: 1.3;
  letter-spacing: 0;
}

.auth-panel__heading > p:last-child {
  margin: 9px 0 0;
  color: var(--color-muted);
  font-size: 14px;
}

@media (max-width: 900px) {
  .auth-shell {
    display: block;
    min-height: 100dvh;
  }

  .auth-brand {
    display: none;
  }

  .auth-panel {
    min-height: 100dvh;
    align-items: flex-start;
    padding: max(48px, env(safe-area-inset-top)) 22px 36px;
  }

  .auth-panel__inner {
    margin: auto;
  }

  .auth-panel__mobile-brand {
    display: flex;
    align-items: center;
    gap: 11px;
    margin-bottom: 48px;
    color: var(--color-ink);
    font-size: 15px;
    font-weight: 700;
  }

  .auth-panel__heading h2 {
    font-size: 25px;
  }
}
</style>

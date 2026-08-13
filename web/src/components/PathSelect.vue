<template>
  <div class="path-select">
    <el-input
      :class="{ 'path-select--disabled': disabled }"
      :model-value="modelValue"
      readonly
      :placeholder="placeholder"
      :aria-disabled="disabled"
      @click="openDialog"
    >
      <template #prefix><el-icon><FolderOpened /></el-icon></template>
      <template #suffix><el-icon><ArrowRight /></el-icon></template>
    </el-input>
    <el-dialog
      :model-value="visible"
      :title="placeholder"
      width="520px"
      append-to-body
      :close-on-click-modal="false"
      @update:model-value="visible = $event"
      @closed="onDialogClosed"
    >
      <p class="path-select__hint">展开目录并选择需要使用的路径。</p>
      <el-tree
        class="path-select__tree"
        :props="treeProps"
        :load="loadNode"
        lazy
        highlight-current
        :expand-on-click-node="false"
        @node-click="onSelect"
      >
        <template #default="{ data }">
          <span class="path-select__node">
            <el-icon><Folder /></el-icon>
            <span>{{ data.name }}</span>
          </span>
        </template>
      </el-tree>
    </el-dialog>
  </div>
</template>

<script setup lang="ts">
import { ref } from 'vue'
import { ArrowRight, Folder, FolderOpened } from '@element-plus/icons-vue'
import { ElMessage } from 'element-plus'

type FsEntry = { name: string; is_dir: boolean; path: string }

const props = withDefaults(
  defineProps<{
    modelValue: string
    browse: (path: string) => Promise<FsEntry[]>
    placeholder?: string
    disabled?: boolean
    disabledTip?: string
  }>(),
  {
    placeholder: '选择目录',
    disabled: false,
    disabledTip: '请先选择引擎',
  }
)

const emit = defineEmits<{ (e: 'update:modelValue', value: string): void }>()
const visible = ref(false)
const treeProps = { label: 'name', isLeaf: 'isLeaf' }

function openDialog() {
  if (props.disabled) {
    ElMessage.warning(props.disabledTip)
    return
  }
  visible.value = true
}

function onDialogClosed() {
  visible.value = false
}

async function loadNode(node: any, resolve: any) {
  const path = node.level === 0 ? '' : node.data.path
  try {
    const entries = await props.browse(path)
    resolve(entries.map((entry) => ({ ...entry, isLeaf: !entry.is_dir })))
  } catch (e) {
    resolve([])
  }
}

function onSelect(data: any) {
  emit('update:modelValue', data.path)
  visible.value = false
}
</script>

<style scoped>
.path-select {
  width: 100%;
}

.path-select :deep(.el-input) {
  cursor: pointer;
}

.path-select--disabled :deep(.el-input__wrapper) {
  cursor: not-allowed;
  background: var(--el-fill-color-light);
  opacity: 0.72;
}

.path-select :deep(.el-input__inner) {
  cursor: pointer;
}

.path-select__hint {
  margin: 0 0 12px;
  color: var(--color-muted);
  font-size: 12px;
}

.path-select__tree {
  min-height: 260px;
  max-height: min(440px, 54vh);
  overflow: auto;
  border: 1px solid var(--color-line);
  border-radius: var(--radius-sm);
  padding: 8px;
}

.path-select__node {
  display: inline-flex;
  min-width: 0;
  align-items: center;
  gap: 7px;
}

.path-select__node .el-icon {
  flex: 0 0 auto;
  color: var(--color-primary);
}

.path-select__node span {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
</style>

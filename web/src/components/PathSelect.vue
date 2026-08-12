<template>
  <div>
    <el-input :model-value="modelValue" readonly :placeholder="placeholder" @click="openDialog" />
    <el-dialog
    :model-value="visible"
    :title="placeholder"
    width="480px"
    append-to-body
    :close-on-click-modal="false"
    @update:model-value="visible = $event"
    @closed="onDialogClosed"
  >
    <!-- 目录树：不传 :data，lazy 树挂载时自动加载根节点(level 0)，与 taosync 同构 -->
    <el-tree
      :props="treeProps"
      :load="loadNode"
      lazy
      highlight-current
      :expand-on-click-node="false"
      style="max-height: 360px; overflow: auto"
      @node-click="onSelect"
    />
    </el-dialog>
  </div>
</template>

<script setup lang="ts">
import { ElMessage } from 'element-plus'
import { ref } from 'vue'

// PathSelect 路径选择器：只读输入框回显当前值，点击打开目录树对话框（懒加载）；
// 选中目录后 emit update:modelValue（原始 path，由调用方做转换）并关闭。
// 交互与 taosync 引擎目录选择一致：el-dialog + el-tree lazy（不传 :data，自动加载根）。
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
    placeholder: '点击选择目录',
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

// 懒加载目录：展开节点 → browse(path) 取子目录（根节点 level=0 → browse('')）
// 返回条目必须显式标记 isLeaf：目录 isLeaf=false 显示展开箭头并可继续懒加载
// （el-tree 对无 children 字段的数据默认视为叶子，会导致目录无法展开）
async function loadNode(node: any, resolve: any) {
  const path = node.level === 0 ? '' : node.data.path
  try {
    const entries = await props.browse(path)
    resolve(entries.map((e) => ({ ...e, isLeaf: !e.is_dir })))
  } catch (e) {
    resolve([]) // 错误信息已由拦截器提示
  }
}

// 选中目录 → 回填路径并关闭
function onSelect(data: any) {
  emit('update:modelValue', data.path)
  visible.value = false
}
</script>

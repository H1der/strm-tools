<template>
  <!-- 注意：不能用受控 :visible + trigger="click"（Element Plus 受控模式下点击不切换显隐，
       见 issue #5897），改用非受控 + ref.hide() 手动关闭 -->
  <el-popover
    ref="popRef"
    :width="320"
    placement="bottom-start"
    trigger="click"
  >
    <template #reference>
      <el-input :model-value="modelValue" readonly :placeholder="placeholder" />
    </template>
    <el-tree
      :data="[rootNode]"
      lazy
      :load="loadNode"
      node-key="path"
      :props="{ label: 'name', isLeaf: 'isLeaf' }"
      highlight-current
      :expand-on-click-node="false"
      style="max-height: 280px; overflow: auto"
      @node-click="onSelect"
    />
  </el-popover>
</template>

<script setup lang="ts">
import { ref } from 'vue'

// PathSelect 只读路径选择器：输入框回显当前值，点击弹出目录树（懒加载）；
// 选中目录后 emit update:modelValue（原始 path，由调用方做 /dav 等转换）并关闭弹层。
type FsEntry = { name: string; is_dir: boolean; path: string }

const props = withDefaults(
  defineProps<{
    modelValue: string
    browse: (path: string) => Promise<FsEntry[]>
    rootLabel?: string
    placeholder?: string
  }>(),
  {
    rootLabel: '根目录',
    placeholder: '点击选择目录',
  }
)

const emit = defineEmits<{ (e: 'update:modelValue', value: string): void }>()

const popRef = ref<{ hide: () => void }>()
// 根节点 path=''：展开时调 browse('')（远程 = 引擎根目录，本地 = 盘符列表/根目录子目录）
const rootNode = { name: props.rootLabel, path: '', is_dir: true, isLeaf: false }

// 懒加载子目录：展开节点 → browse(path) 取子目录
// 注意：返回条目必须显式标记 isLeaf（目录 isLeaf=false 才显示展开箭头并可继续懒加载；
// el-tree 对无 children 字段的数据默认视为叶子，会导致目录无法展开）
async function loadNode(node: any, resolve: any) {
  const path = node.level === 0 ? '' : node.data.path
  try {
    const entries = await props.browse(path)
    resolve(entries.map((e) => ({ ...e, isLeaf: !e.is_dir })))
  } catch (e) {
    resolve([]) // 错误信息已由拦截器提示
  }
}

// 选中目录 → 回填路径并关闭弹层（非受控 popover 用 ref.hide()）
// 根节点(path='')无实际意义，点击时不选中、只作为展开入口
function onSelect(data: any) {
  if (!data.path) return
  emit('update:modelValue', data.path)
  popRef.value?.hide()
}
</script>

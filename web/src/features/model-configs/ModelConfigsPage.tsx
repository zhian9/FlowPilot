import { ModulePlaceholder } from '@/components/common/ModulePlaceholder'

/** 模型配置（P1 阶段实现：列表、创建/编辑、删除、连通性测试）。 */
export function ModelConfigsPage() {
  return (
    <ModulePlaceholder
      title="模型配置"
      description="管理对话模型与向量模型配置，API Key 加密存储且只展示掩码。"
      note="模型配置列表、表单与连通性测试将在 P1 阶段实现。"
    />
  )
}

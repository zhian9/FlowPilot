import { ModulePlaceholder } from '@/components/common/ModulePlaceholder'

/** 工作流列表（P2 阶段实现：分页、搜索、状态筛选、创建/复制/删除、进入编辑器）。 */
export function WorkflowsPage() {
  return (
    <ModulePlaceholder
      title="工作流"
      description="创建、编排、校验、调试并发布你的 AI 工作流。"
      note="工作流列表与 React Flow 编辑器将在 P2 阶段实现。"
    />
  )
}

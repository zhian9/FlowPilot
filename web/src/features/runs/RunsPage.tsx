import { ModulePlaceholder } from '@/components/common/ModulePlaceholder'

/** 运行记录（P3 阶段实现：筛选/分页列表、运行详情、节点时间线、日志、取消运行）。 */
export function RunsPage() {
  return (
    <ModulePlaceholder
      title="运行记录"
      description="查看调试与发布运行的历史记录、节点状态、输入输出与日志。"
      note="运行记录列表与实时运行详情（SSE）将在 P3 阶段实现。"
    />
  )
}

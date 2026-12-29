import { ModulePlaceholder } from '@/components/common/ModulePlaceholder'

/** 已发布工作流（P3 阶段实现：浏览已发布工作流、按输入定义填写参数并运行）。 */
export function PublishedPage() {
  return (
    <ModulePlaceholder
      title="已发布工作流"
      description="浏览全站已发布的工作流，填写参数后直接运行。"
      note="已发布工作流列表、详情与运行入口将在 P3 阶段实现。"
    />
  )
}

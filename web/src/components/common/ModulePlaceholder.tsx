import { Construction } from 'lucide-react'

import { EmptyState } from '@/components/common/EmptyState'
import { PageHeader } from '@/components/common/PageHeader'

interface ModulePlaceholderProps {
  title: string
  description: string
  /** 该模块计划实现的阶段与内容说明 */
  note: string
}

/** 尚未实现的模块占位页（P0 仅搭骨架，不展示任何 Mock 业务数据）。 */
export function ModulePlaceholder({ title, description, note }: ModulePlaceholderProps) {
  return (
    <div>
      <PageHeader title={title} description={description} />
      <EmptyState icon={Construction} title="模块建设中" description={note} />
    </div>
  )
}

import type { DocumentSourceType, DocumentStatus } from '@/api'
import { Badge } from '@/components/ui/badge'

export const DOCUMENT_STATUS_LABEL: Record<DocumentStatus, string> = {
  pending: '等待处理',
  processing: '处理中',
  ready: '已就绪',
  failed: '处理失败',
}

export const DOCUMENT_SOURCE_LABEL: Record<DocumentSourceType, string> = {
  file: '文件',
  text: '粘贴文本',
}

/** 文档处理状态徽标。 */
export function DocumentStatusBadge({ status }: { status: DocumentStatus }) {
  const variant =
    status === 'ready'
      ? 'success'
      : status === 'failed'
        ? 'destructive'
        : status === 'processing'
          ? 'info'
          : 'outline'
  return (
    <Badge variant={variant} className="gap-1" data-document-status={status}>
      {status === 'processing' ? (
        <span className="h-1.5 w-1.5 animate-pulse rounded-full bg-current" aria-hidden="true" />
      ) : null}
      {DOCUMENT_STATUS_LABEL[status]}
    </Badge>
  )
}

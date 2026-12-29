import { Copy, Loader2, Pencil, Trash2 } from 'lucide-react'
import { Link } from 'react-router-dom'

import type { WorkflowSummary } from '@/api'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { formatDateTime } from '@/lib/format'

interface WorkflowTableProps {
  items: WorkflowSummary[]
  duplicatingId: number | null
  disabled?: boolean
  onDuplicate: (workflow: WorkflowSummary) => void
  onDelete: (workflow: WorkflowSummary) => void
}

/** 工作流列表表格：名称、状态、发布版本、草稿修订号、更新时间、操作。 */
export function WorkflowTable({
  items,
  duplicatingId,
  disabled = false,
  onDuplicate,
  onDelete,
}: WorkflowTableProps) {
  return (
    <div className="overflow-x-auto rounded-lg border bg-card">
      <table className="w-full min-w-[880px] text-sm">
        <thead>
          <tr className="border-b bg-muted/40 text-left text-xs text-muted-foreground">
            <th className="px-4 py-2.5 font-medium">名称</th>
            <th className="px-4 py-2.5 font-medium">状态</th>
            <th className="px-4 py-2.5 font-medium">发布版本</th>
            <th className="px-4 py-2.5 font-medium">草稿修订</th>
            <th className="px-4 py-2.5 font-medium">更新时间</th>
            <th className="px-4 py-2.5 text-right font-medium">操作</th>
          </tr>
        </thead>
        <tbody>
          {items.map((workflow) => {
            const editHref = `/workflows/${workflow.id}/edit`
            const duplicating = duplicatingId === workflow.id
            return (
              <tr key={workflow.id} className="border-b last:border-b-0 hover:bg-muted/20">
                <td className="max-w-[320px] px-4 py-3 align-top">
                  <Link
                    to={editHref}
                    className="font-medium text-foreground hover:text-primary hover:underline"
                  >
                    {workflow.name}
                  </Link>
                  {workflow.description ? (
                    <p className="mt-0.5 truncate text-xs text-muted-foreground" title={workflow.description}>
                      {workflow.description}
                    </p>
                  ) : null}
                  <p className="mt-0.5 text-[11px] text-muted-foreground">ID {workflow.id}</p>
                </td>
                <td className="px-4 py-3 align-top">
                  {workflow.status === 'published' ? (
                    <Badge variant="success">已发布</Badge>
                  ) : (
                    <Badge variant="secondary">草稿</Badge>
                  )}
                </td>
                <td className="px-4 py-3 align-top text-xs tabular-nums">
                  {workflow.publishedVersion !== null ? `v${workflow.publishedVersion}` : '—'}
                </td>
                <td className="px-4 py-3 align-top text-xs tabular-nums text-muted-foreground">
                  r{workflow.draftRevision}
                </td>
                <td className="px-4 py-3 align-top text-xs tabular-nums text-muted-foreground">
                  {formatDateTime(workflow.updatedAt)}
                </td>
                <td className="px-4 py-3 align-top">
                  <div className="flex items-center justify-end gap-1">
                    <Button asChild variant="ghost" size="sm" title="编辑">
                      <Link to={editHref} data-testid={`workflow-edit-${workflow.id}`}>
                        <Pencil />
                        编辑
                      </Link>
                    </Button>
                    <Button
                      type="button"
                      variant="ghost"
                      size="sm"
                      onClick={() => onDuplicate(workflow)}
                      disabled={disabled || duplicating}
                      title="复制工作流"
                      data-testid={`workflow-duplicate-${workflow.id}`}
                    >
                      {duplicating ? <Loader2 className="animate-spin" /> : <Copy />}
                      复制
                    </Button>
                    <Button
                      type="button"
                      variant="ghost"
                      size="sm"
                      className="text-destructive hover:bg-destructive/10 hover:text-destructive"
                      onClick={() => onDelete(workflow)}
                      disabled={disabled}
                      title="删除工作流"
                      data-testid={`workflow-delete-${workflow.id}`}
                    >
                      <Trash2 />
                      删除
                    </Button>
                  </div>
                </td>
              </tr>
            )
          })}
        </tbody>
      </table>
    </div>
  )
}

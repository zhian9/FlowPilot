import { Link } from 'react-router-dom'

import type { Approval } from '@/api'
import { cn } from '@/lib/utils'

import { ApprovalDecisionForm } from './ApprovalDecisionForm'
import { ApprovalStatusBadge } from './status'

interface ApprovalCardProps {
  approval: Approval
  onDecided: (approval: Approval) => void
  onStale?: () => void
  testIdPrefix?: string
  /** 是否展示运行链接（独立审批页不重复展示） */
  showRunLink?: boolean
  className?: string
}

/** 待审批卡片：标题、说明、通过/拒绝与意见输入（用于运行详情、调试面板、实时面板）。 */
export function ApprovalCard({
  approval,
  onDecided,
  onStale,
  testIdPrefix = 'run-approval',
  showRunLink = false,
  className,
}: ApprovalCardProps) {
  return (
    <div
      className={cn(
        'space-y-2 rounded-md border border-amber-500/40 bg-amber-500/5 p-3',
        className,
      )}
      data-testid={`${testIdPrefix}-card-${approval.id}`}
      data-approval-id={approval.id}
      data-node-id={approval.nodeId}
    >
      <div className="flex flex-wrap items-start justify-between gap-2">
        <div className="min-w-0">
          <p className="text-sm font-medium" data-testid={`${testIdPrefix}-card-title-${approval.id}`}>
            {approval.title || '人工审批'}
          </p>
          <p className="mt-0.5 font-mono text-[11px] text-muted-foreground">
            节点 {approval.nodeId}
            {showRunLink ? (
              <>
                {' · '}
                <Link
                  to={`/runs/${approval.runId}`}
                  className="text-primary hover:underline"
                  data-testid={`${testIdPrefix}-run-link-${approval.id}`}
                >
                  运行 #{approval.runId}
                </Link>
              </>
            ) : null}
          </p>
        </div>
        <ApprovalStatusBadge status={approval.status} />
      </div>
      {approval.description ? (
        <p
          className="whitespace-pre-wrap break-words rounded border bg-background/60 px-2 py-1.5 text-xs"
          data-testid={`${testIdPrefix}-card-description-${approval.id}`}
        >
          {approval.description}
        </p>
      ) : null}
      <ApprovalDecisionForm
        approvalId={approval.id}
        onDecided={onDecided}
        onStale={onStale}
        testIdPrefix={testIdPrefix}
      />
    </div>
  )
}

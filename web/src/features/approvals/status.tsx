import type { ApprovalStatus } from '@/api'
import { Badge, type BadgeProps } from '@/components/ui/badge'

type BadgeVariant = NonNullable<BadgeProps['variant']>

export const APPROVAL_STATUS_LABEL: Record<ApprovalStatus, string> = {
  pending: '待审批',
  approved: '已通过',
  rejected: '已拒绝',
  canceled: '已取消',
}

export const APPROVAL_STATUS_VARIANT: Record<ApprovalStatus, BadgeVariant> = {
  pending: 'warning',
  approved: 'success',
  rejected: 'destructive',
  canceled: 'secondary',
}

export function ApprovalStatusBadge({ status }: { status: ApprovalStatus }) {
  return (
    <Badge variant={APPROVAL_STATUS_VARIANT[status]} data-approval-status={status}>
      {APPROVAL_STATUS_LABEL[status]}
    </Badge>
  )
}

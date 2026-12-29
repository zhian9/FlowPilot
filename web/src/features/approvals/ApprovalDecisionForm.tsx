import { Check, Loader2, X } from 'lucide-react'
import { useState } from 'react'
import { toast } from 'sonner'

import {
  ERROR_CODES,
  approvalsApi,
  getErrorMessage,
  isApiError,
  type Approval,
  type ApprovalDecision,
} from '@/api'
import { Button } from '@/components/ui/button'
import { Textarea } from '@/components/ui/textarea'

const COMMENT_MAX_LENGTH = 500

interface ApprovalDecisionFormProps {
  approvalId: number
  /** 提交成功后回调（父组件刷新审批列表/运行状态） */
  onDecided: (approval: Approval) => void
  /** 审批已被处理/不存在时回调（用于刷新以移除过期卡片） */
  onStale?: () => void
  testIdPrefix?: string
  disabled?: boolean
}

/** 通过 / 拒绝操作 + 审批意见输入（≤ 500），提交中禁用防重复。 */
export function ApprovalDecisionForm({
  approvalId,
  onDecided,
  onStale,
  testIdPrefix = 'approval',
  disabled = false,
}: ApprovalDecisionFormProps) {
  const [comment, setComment] = useState('')
  const [submitting, setSubmitting] = useState<ApprovalDecision | null>(null)
  const [error, setError] = useState<string | null>(null)

  const decide = async (decision: ApprovalDecision) => {
    if (submitting || disabled) return
    setError(null)
    if (comment.length > COMMENT_MAX_LENGTH) {
      setError(`审批意见不能超过 ${COMMENT_MAX_LENGTH} 个字符`)
      return
    }
    setSubmitting(decision)
    try {
      const trimmed = comment.trim()
      const updated = await approvalsApi.decide(approvalId, {
        decision,
        ...(trimmed ? { comment: trimmed } : {}),
      })
      toast.success(decision === 'approved' ? '已通过审批' : '已拒绝审批')
      onDecided(updated)
    } catch (decideError) {
      const message = getErrorMessage(decideError, '提交审批失败，请稍后重试')
      setError(message)
      toast.error(message)
      if (
        isApiError(decideError) &&
        (decideError.code === ERROR_CODES.CONFLICT || decideError.code === ERROR_CODES.NOT_FOUND)
      ) {
        onStale?.()
      }
    } finally {
      setSubmitting(null)
    }
  }

  const busy = submitting !== null || disabled

  return (
    <div className="space-y-2">
      <div className="space-y-1">
        <Textarea
          value={comment}
          rows={2}
          maxLength={COMMENT_MAX_LENGTH}
          placeholder="审批意见（可选，最多 500 字符）"
          disabled={busy}
          onChange={(event) => setComment(event.target.value)}
          data-testid={`${testIdPrefix}-comment-${approvalId}`}
          aria-invalid={Boolean(error)}
        />
        <p className="text-right text-[11px] text-muted-foreground">
          {comment.length}/{COMMENT_MAX_LENGTH}
        </p>
      </div>
      {error ? (
        <p
          role="alert"
          className="text-xs text-destructive"
          data-testid={`${testIdPrefix}-error-${approvalId}`}
        >
          {error}
        </p>
      ) : null}
      <div className="flex flex-wrap gap-2">
        <Button
          type="button"
          size="sm"
          onClick={() => void decide('approved')}
          disabled={busy}
          data-testid={`${testIdPrefix}-approve-${approvalId}`}
        >
          {submitting === 'approved' ? <Loader2 className="animate-spin" /> : <Check />}
          通过
        </Button>
        <Button
          type="button"
          size="sm"
          variant="destructive"
          onClick={() => void decide('rejected')}
          disabled={busy}
          data-testid={`${testIdPrefix}-reject-${approvalId}`}
        >
          {submitting === 'rejected' ? <Loader2 className="animate-spin" /> : <X />}
          拒绝
        </Button>
      </div>
    </div>
  )
}

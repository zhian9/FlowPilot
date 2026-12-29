/**
 * MSW Mock 人工审批处理器：GET /approvals、POST /approvals/{id}/decision。
 * 规则见 docs/api/README.md 4.9 与 docs/api/openapi.yaml tags: Approvals。
 */
import { http } from 'msw'

import {
  APPROVAL_DECISIONS,
  ERROR_CODES,
  type Approval,
  type ApprovalDecision,
  type ApprovalPage,
} from '@/api/types'

import {
  readMockDb,
  writeMockDb,
  type MockApprovalRecord,
  type MockDb,
  type MockRunRecord,
} from './db'
import { advanceAndPublish, isTerminalRunStatus, resumeRunAfterApproval } from './run-simulator'
import { fail, ok, readJsonBody, requireAuth, simulateLatency } from './utils'

function parsePagination(url: URL): { page: number; pageSize: number } | null {
  const pageRaw = url.searchParams.get('page')
  const pageSizeRaw = url.searchParams.get('pageSize')
  const page = pageRaw === null ? 1 : Number(pageRaw)
  const pageSize = pageSizeRaw === null ? 20 : Number(pageSizeRaw)
  if (!Number.isInteger(page) || page < 1) return null
  if (!Number.isInteger(pageSize) || pageSize < 1 || pageSize > 100) return null
  return { page, pageSize }
}

function toApiApproval(record: MockApprovalRecord): Approval {
  return {
    id: record.id,
    runId: record.runId,
    workflowId: record.workflowId,
    workflowName: record.workflowName,
    nodeId: record.nodeId,
    title: record.title,
    description: record.description,
    status: record.status,
    decisionComment: record.decisionComment,
    decidedAt: record.decidedAt,
    createdAt: record.createdAt,
  }
}

function advanceApproverRuns(db: MockDb, approverUserId: number): void {
  for (const run of db.runs) {
    if (run.triggeredBy === approverUserId && !isTerminalRunStatus(run.status)) {
      advanceAndPublish(db, run)
    }
  }
}

function handleListApprovals() {
  return http.get('*/api/v1/approvals', async ({ request }) => {
    await simulateLatency()
    const auth = requireAuth(request)
    if (!auth.ok) return auth.response

    const url = new URL(request.url)
    const paging = parsePagination(url)
    if (!paging) {
      return fail(
        400,
        ERROR_CODES.VALIDATION_FAILED,
        '分页参数不合法：page 从 1 开始，pageSize 为 1～100',
      )
    }
    const statusRaw = url.searchParams.get('status')
    if (statusRaw !== null && statusRaw !== 'pending' && statusRaw !== 'all') {
      return fail(400, ERROR_CODES.VALIDATION_FAILED, 'status 只能为 pending 或 all')
    }
    const status = statusRaw === 'all' ? 'all' : 'pending'

    const runIdRaw = url.searchParams.get('runId')
    let runId: number | undefined
    if (runIdRaw !== null && runIdRaw !== '') {
      const parsed = Number(runIdRaw)
      if (!Number.isInteger(parsed) || parsed <= 0) {
        return fail(400, ERROR_CODES.VALIDATION_FAILED, 'runId 必须为正整数')
      }
      runId = parsed
    }

    const db = readMockDb()
    advanceApproverRuns(db, auth.userId)
    writeMockDb(db)

    const filtered = db.approvals
      .filter((item) => item.approverUserId === auth.userId)
      .filter((item) => (status === 'pending' ? item.status === 'pending' : true))
      .filter((item) => (runId !== undefined ? item.runId === runId : true))
      .sort((a, b) => b.createdAt.localeCompare(a.createdAt) || b.id - a.id)

    const start = (paging.page - 1) * paging.pageSize
    const items = filtered.slice(start, start + paging.pageSize).map(toApiApproval)
    const page: ApprovalPage = {
      items,
      total: filtered.length,
      page: paging.page,
      pageSize: paging.pageSize,
    }
    return ok<ApprovalPage>(page)
  })
}

function handleApprovalDecision() {
  return http.post('*/api/v1/approvals/:id/decision', async ({ request, params }) => {
    await simulateLatency()
    const auth = requireAuth(request)
    if (!auth.ok) return auth.response

    const body = await readJsonBody<{ decision?: unknown; comment?: unknown }>(request)
    if (!body) {
      return fail(400, ERROR_CODES.VALIDATION_FAILED, '请求体格式不正确')
    }
    if (
      typeof body.decision !== 'string' ||
      !(APPROVAL_DECISIONS as readonly string[]).includes(body.decision)
    ) {
      return fail(400, ERROR_CODES.VALIDATION_FAILED, 'decision 只能为 approved 或 rejected')
    }
    const decision = body.decision as ApprovalDecision
    let comment = ''
    if (body.comment !== undefined && body.comment !== null) {
      if (typeof body.comment !== 'string') {
        return fail(400, ERROR_CODES.VALIDATION_FAILED, 'comment 必须是字符串')
      }
      if (body.comment.length > 500) {
        return fail(400, ERROR_CODES.VALIDATION_FAILED, 'comment 不能超过 500 个字符')
      }
      comment = body.comment
    }

    const id = Number(params.id)
    if (!Number.isInteger(id) || id <= 0) {
      return fail(404, ERROR_CODES.NOT_FOUND, '审批不存在')
    }

    const db = readMockDb()
    const approval = db.approvals.find(
      (item) => item.id === id && item.approverUserId === auth.userId,
    )
    if (!approval) {
      return fail(404, ERROR_CODES.NOT_FOUND, '审批不存在')
    }
    const run: MockRunRecord | undefined = db.runs.find((item) => item.id === approval.runId)
    if (!run) {
      return fail(409, ERROR_CODES.CONFLICT, '审批已处理或运行已结束，无法再次操作')
    }

    // 先推进一次运行（可能因节点超时已把审批置为 canceled）
    advanceAndPublish(db, run)
    if (approval.status !== 'pending' || isTerminalRunStatus(run.status)) {
      writeMockDb(db)
      return fail(409, ERROR_CODES.CONFLICT, '审批已处理或运行已结束，无法再次操作')
    }

    const nowMs = Date.now()
    resumeRunAfterApproval(db, run, approval, decision, comment, nowMs)
    advanceAndPublish(db, run)
    writeMockDb(db)
    return ok<Approval>(toApiApproval(approval))
  })
}

export const approvalHandlers = [handleListApprovals(), handleApprovalDecision()]

/**
 * MSW Mock 运行结果任务清单处理器：
 * GET /runs/{id}/checklist 与 PUT /runs/{id}/checklist/{taskId}
 * 规则见 docs/api/README.md 4.10 与 docs/workflow-engine.md 7.6。
 */
import { http } from 'msw'

import {
  ERROR_CODES,
  type ChecklistToggleResult,
  type RunChecklist,
} from '@/api/types'
import { hasChecklistTask } from '@/features/execution/checklistTasks'

import { readMockDb, writeMockDb, type MockDb, type MockRunRecord } from './db'
import { advanceAndPublish, isTerminalRunStatus } from './run-simulator'
import { fail, ok, readJsonBody, requireAuth, simulateLatency } from './utils'

function getRunForChecklist(db: MockDb, rawId: string | readonly string[] | undefined): MockRunRecord | null {
  const id = Number(rawId)
  if (!Number.isInteger(id) || id <= 0) return null
  return db.runs.find((run) => run.id === id) ?? null
}

function canViewRun(run: MockRunRecord, userId: number): boolean {
  return run.workflowOwnerId === userId || run.triggeredBy === userId
}

function decodeTaskId(raw: string | readonly string[] | undefined): string {
  const value = typeof raw === 'string' ? raw : ''
  try {
    return decodeURIComponent(value)
  } catch {
    return value
  }
}

function handleGetRunChecklist() {
  return http.get('*/api/v1/runs/:id/checklist', async ({ request, params }) => {
    await simulateLatency()
    const auth = requireAuth(request)
    if (!auth.ok) return auth.response

    const db = readMockDb()
    const run = getRunForChecklist(db, params.id)
    if (!run || !canViewRun(run, auth.userId)) {
      return fail(404, ERROR_CODES.NOT_FOUND, '运行不存在')
    }
    if (!isTerminalRunStatus(run.status)) {
      advanceAndPublish(db, run)
      writeMockDb(db)
    }
    const checkedTaskIds = db.runChecklistItems
      .filter((item) => item.runId === run.id)
      .map((item) => item.taskId)
    return ok<RunChecklist>({ checkedTaskIds })
  })
}

function handleSetRunChecklistItem() {
  return http.put('*/api/v1/runs/:id/checklist/:taskId', async ({ request, params }) => {
    await simulateLatency()
    const auth = requireAuth(request)
    if (!auth.ok) return auth.response

    const db = readMockDb()
    const run = getRunForChecklist(db, params.id)
    if (!run || !canViewRun(run, auth.userId)) {
      return fail(404, ERROR_CODES.NOT_FOUND, '运行不存在')
    }
    // 仅运行触发者可修改（包括工作流所有者在内的其他可见者返回 40401）
    if (run.triggeredBy !== auth.userId) {
      return fail(404, ERROR_CODES.NOT_FOUND, '运行不存在或无权修改任务清单')
    }
    if (!isTerminalRunStatus(run.status)) {
      advanceAndPublish(db, run)
    }

    const body = await readJsonBody<{ checked?: unknown }>(request)
    if (!body || typeof body.checked !== 'boolean') {
      writeMockDb(db)
      return fail(400, ERROR_CODES.VALIDATION_FAILED, 'checked 必须为布尔值')
    }
    const checked = body.checked
    const taskId = decodeTaskId(params.taskId)
    if (!hasChecklistTask(run.output, taskId)) {
      writeMockDb(db)
      return fail(400, ERROR_CODES.VALIDATION_FAILED, 'taskId 不存在于运行输出的合法 tasks 中')
    }

    const updatedAt = new Date().toISOString()
    if (checked) {
      const existing = db.runChecklistItems.find(
        (item) => item.runId === run.id && item.taskId === taskId,
      )
      if (existing) {
        existing.checkedAt = updatedAt
      } else {
        db.runChecklistItems.push({ runId: run.id, taskId, checkedAt: updatedAt })
      }
    } else {
      db.runChecklistItems = db.runChecklistItems.filter(
        (item) => !(item.runId === run.id && item.taskId === taskId),
      )
    }
    writeMockDb(db)

    const result: ChecklistToggleResult = { taskId, checked, updatedAt }
    return ok<ChecklistToggleResult>(result)
  })
}

export const checklistHandlers = [handleGetRunChecklist(), handleSetRunChecklistItem()]

import { http, HttpResponse } from 'msw'

import {
  ERROR_CODES,
  RUN_STATUSES,
  type CancelResult,
  type CreateRunRequest,
  type PublishedWorkflow,
  type RunCreated,
  type RunDetail,
  type RunLog,
  type RunStatus,
  type RunSummary,
  type SseEventName,
  type StartInput,
  type StartInputType,
  type TriggerSource,
} from '@/api/types'

import { readMockDb, writeMockDb, type MockDb, type MockRunLogRecord, type MockRunRecord, type MockWorkflowRecord } from './db'
import { publishRunEvents, subscribeRunEvents, type MockRunEvent } from './runEvents'
import {
  advanceAndPublish,
  buildRunPlan,
  extractStartInputs,
  isTerminalRunStatus,
  nextRunEvent,
  runFinishedEventData,
  toRunDetail,
  toRunSummary,
  validateRunInputAgainstSchema,
} from './run-simulator'
import { fail, ok, readJsonBody, requireAuth, simulateLatency } from './utils'
import { validateWorkflowDefinition } from './workflow-validator'

const NODE_STEP_INTERVAL_MS = 120

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null && !Array.isArray(value)
}

function parsePagination(url: URL): { page: number; pageSize: number } | null {
  const pageRaw = url.searchParams.get('page')
  const pageSizeRaw = url.searchParams.get('pageSize')
  const page = pageRaw === null ? 1 : Number(pageRaw)
  const pageSize = pageSizeRaw === null ? 20 : Number(pageSizeRaw)
  if (!Number.isInteger(page) || page < 1) return null
  if (!Number.isInteger(pageSize) || pageSize < 1 || pageSize > 100) return null
  return { page, pageSize }
}

function canViewRun(run: MockRunRecord, userId: number): boolean {
  return run.workflowOwnerId === userId || run.triggeredBy === userId
}

function findRun(db: MockDb, rawId: string | readonly string[] | undefined): MockRunRecord | null {
  const id = Number(rawId)
  if (!Number.isInteger(id) || id <= 0) return null
  return db.runs.find((run) => run.id === id) ?? null
}

// ---------------------------------------------------------------------------
// 创建运行
// ---------------------------------------------------------------------------

function handleCreateRun() {
  return http.post('*/api/v1/workflows/:id/runs', async ({ request, params }) => {
    await simulateLatency()
    const auth = requireAuth(request)
    if (!auth.ok) return auth.response

    const workflowId = Number(params.id)
    if (!Number.isInteger(workflowId) || workflowId <= 0) {
      return fail(404, ERROR_CODES.NOT_FOUND, '工作流不存在')
    }

    const body = await readJsonBody<Partial<CreateRunRequest>>(request)
    if (!body) return fail(400, ERROR_CODES.VALIDATION_FAILED, '请求体格式不正确')
    const mode = body.mode
    if (mode !== 'debug' && mode !== 'published') {
      return fail(400, ERROR_CODES.VALIDATION_FAILED, 'mode 只能为 debug 或 published')
    }
    if (!isRecord(body.input)) {
      return fail(400, ERROR_CODES.VALIDATION_FAILED, 'input 必须为对象')
    }

    const db = readMockDb()
    const workflow = db.workflows.find((item) => item.id === workflowId && !item.deleted)
    if (!workflow) return fail(404, ERROR_CODES.NOT_FOUND, '工作流不存在')

    let definition
    let triggerSource: TriggerSource
    let workflowVersionId: number | null = null

    if (mode === 'debug') {
      if (workflow.userId !== auth.userId) {
        return fail(404, ERROR_CODES.NOT_FOUND, '工作流不存在')
      }
      definition = workflow.draftDefinition
      const ctx = {
        chatModelConfigIds: new Set(
          db.modelConfigs
            .filter((config) => config.userId === workflow.userId && config.kind === 'chat')
            .map((config) => config.id),
        ),
        knowledgeBaseIds: new Set(
          db.knowledgeBases
            .filter((kb) => kb.userId === workflow.userId)
            .map((kb) => kb.id),
        ),
      }
      const errors = validateWorkflowDefinition(definition, ctx)
      if (errors.length > 0) {
        return fail(400, ERROR_CODES.WORKFLOW_INVALID, '工作流定义校验未通过', { errors })
      }
      triggerSource = 'web_debug'
    } else {
      if (workflow.status !== 'published' || workflow.publishedVersion === null) {
        return fail(404, ERROR_CODES.NOT_FOUND, '工作流不存在')
      }
      const versionRecord = db.workflowVersions.find(
        (version) =>
          version.workflowId === workflow.id && version.version === workflow.publishedVersion,
      )
      definition = versionRecord?.definition ?? workflow.draftDefinition
      workflowVersionId = versionRecord?.id ?? null
      triggerSource =
        request.headers.get('X-Client') === 'miniprogram' ? 'miniprogram' : 'web_published'
    }

    const schema = extractStartInputs(definition)
    const validation = validateRunInputAgainstSchema(schema, body.input)
    if (!validation.ok) {
      return fail(400, ERROR_CODES.VALIDATION_FAILED, validation.message)
    }

    const runId = db.nextId.run
    db.nextId.run += 1
    const chatModelIds = new Set(
      db.modelConfigs
        .filter((config) => config.userId === workflow.userId && config.kind === 'chat')
        .map((config) => config.id),
    )
    const planResult = buildRunPlan({
      definition,
      runId,
      runMode: mode,
      triggerSource,
      rawInput: body.input,
      validatedInput: validation.value,
      chatModelIds,
      allocateNodeRunId: () => {
        const id = db.nextId.nodeRun
        db.nextId.nodeRun += 1
        return id
      },
    })

    const now = new Date()
    const record: MockRunRecord = {
      id: runId,
      workflowId: workflow.id,
      workflowName: workflow.name,
      workflowOwnerId: workflow.userId,
      triggeredBy: auth.userId,
      runMode: mode,
      triggerSource,
      workflowVersionId,
      status: 'pending',
      errorCode: null,
      errorMessage: null,
      cancelRequested: false,
      createdAt: now.toISOString(),
      startedAt: null,
      finishedAt: null,
      durationMs: null,
      input: validation.value,
      output: null,
      nodeRuns: planResult.nodeRuns,
      plan: planResult.plan,
      planStartedAt: now.getTime(),
      nextStepIndex: 0,
      eventSeq: 0,
      definition,
      executionState: planResult.executionState,
      waitingApproval: null,
    }
    db.runs.push(record)
    writeMockDb(db)

    const created: RunCreated = {
      id: runId,
      workflowId: workflow.id,
      runMode: mode,
      status: 'pending',
      createdAt: record.createdAt,
    }
    return ok<RunCreated>(created, 202)
  })
}

// ---------------------------------------------------------------------------
// 运行列表 / 详情 / 日志 / 取消
// ---------------------------------------------------------------------------

function handleListRuns() {
  return http.get('*/api/v1/runs', async ({ request }) => {
    await simulateLatency()
    const auth = requireAuth(request)
    if (!auth.ok) return auth.response

    const url = new URL(request.url)
    const paging = parsePagination(url)
    if (!paging) {
      return fail(400, ERROR_CODES.VALIDATION_FAILED, '分页参数不合法：page 从 1 开始，pageSize 为 1～100')
    }

    const workflowIdRaw = url.searchParams.get('workflowId')
    let workflowId: number | undefined
    if (workflowIdRaw !== null && workflowIdRaw !== '') {
      const parsed = Number(workflowIdRaw)
      if (!Number.isInteger(parsed) || parsed <= 0) {
        return fail(400, ERROR_CODES.VALIDATION_FAILED, 'workflowId 必须为正整数')
      }
      workflowId = parsed
    }
    const statusRaw = url.searchParams.get('status')
    if (statusRaw !== null && !(RUN_STATUSES as readonly string[]).includes(statusRaw)) {
      return fail(400, ERROR_CODES.VALIDATION_FAILED, 'status 取值不合法')
    }
    const status = statusRaw as RunStatus | null
    const scopeRaw = url.searchParams.get('scope')
    if (scopeRaw !== null && scopeRaw !== 'all' && scopeRaw !== 'mine') {
      return fail(400, ERROR_CODES.VALIDATION_FAILED, 'scope 只能为 all 或 mine')
    }
    const scope = scopeRaw === 'mine' ? 'mine' : 'all'

    const db = readMockDb()
    // 推进当前用户可见的非终态运行
    for (const run of db.runs) {
      if (!isTerminalRunStatus(run.status) && canViewRun(run, auth.userId)) {
        advanceAndPublish(db, run)
      }
    }
    writeMockDb(db)

    const filtered = db.runs
      .filter((run) => canViewRun(run, auth.userId))
      .filter((run) => (scope === 'mine' ? run.triggeredBy === auth.userId : true))
      .filter((run) => (workflowId !== undefined ? run.workflowId === workflowId : true))
      .filter((run) => (status ? run.status === status : true))
      .sort((a, b) => b.createdAt.localeCompare(a.createdAt) || b.id - a.id)

    const start = (paging.page - 1) * paging.pageSize
    const items: RunSummary[] = filtered.slice(start, start + paging.pageSize).map(toRunSummary)
    return ok({ items, total: filtered.length, page: paging.page, pageSize: paging.pageSize })
  })
}

function handleGetRun() {
  return http.get('*/api/v1/runs/:id', async ({ request, params }) => {
    await simulateLatency()
    const auth = requireAuth(request)
    if (!auth.ok) return auth.response

    const db = readMockDb()
    const run = findRun(db, params.id)
    if (!run || !canViewRun(run, auth.userId)) {
      return fail(404, ERROR_CODES.NOT_FOUND, '运行不存在')
    }
    advanceAndPublish(db, run)
    writeMockDb(db)
    return ok<RunDetail>(toRunDetail(run))
  })
}

function handleGetRunLogs() {
  return http.get('*/api/v1/runs/:id/logs', async ({ request, params }) => {
    await simulateLatency()
    const auth = requireAuth(request)
    if (!auth.ok) return auth.response

    const url = new URL(request.url)
    const afterIdRaw = url.searchParams.get('afterId')
    const afterId = afterIdRaw === null ? 0 : Number(afterIdRaw)
    if (!Number.isInteger(afterId) || afterId < 0) {
      return fail(400, ERROR_CODES.VALIDATION_FAILED, 'afterId 必须为非负整数')
    }
    const limitRaw = url.searchParams.get('limit')
    const limit = limitRaw === null ? 200 : Number(limitRaw)
    if (!Number.isInteger(limit) || limit < 1 || limit > 500) {
      return fail(400, ERROR_CODES.VALIDATION_FAILED, 'limit 需为 1～500')
    }

    const db = readMockDb()
    const run = findRun(db, params.id)
    if (!run || !canViewRun(run, auth.userId)) {
      return fail(404, ERROR_CODES.NOT_FOUND, '运行不存在')
    }
    advanceAndPublish(db, run)
    writeMockDb(db)

    const logs = db.runLogs
      .filter((log) => log.runId === run.id && log.id > afterId)
      .sort((a, b) => a.id - b.id)
    const items: RunLog[] = logs.slice(0, limit).map((log) => ({ ...log }))
    const hasMore = logs.length > items.length
    const lastId = items.length > 0 ? (items[items.length - 1] as RunLog).id : afterId
    return ok({ items, hasMore, lastId })
  })
}

function handleCancelRun() {
  return http.post('*/api/v1/runs/:id/cancel', async ({ request, params }) => {
    await simulateLatency()
    const auth = requireAuth(request)
    if (!auth.ok) return auth.response

    const db = readMockDb()
    const run = findRun(db, params.id)
    if (!run || !canViewRun(run, auth.userId)) {
      return fail(404, ERROR_CODES.NOT_FOUND, '运行不存在')
    }
    advanceAndPublish(db, run)
    if (isTerminalRunStatus(run.status)) {
      writeMockDb(db)
      return fail(409, ERROR_CODES.CONFLICT, '运行已结束，无法取消')
    }

    const now = new Date()
    const nowIso = now.toISOString()
    run.cancelRequested = true
    run.status = 'canceled'
    run.errorCode = 'RUN_CANCELED'
    run.errorMessage = '运行已被用户取消'
    run.finishedAt = nowIso
    run.durationMs = Math.max(0, now.getTime() - run.planStartedAt)
    run.waitingApproval = null
    for (const approval of db.approvals) {
      if (approval.runId === run.id && approval.status === 'pending') {
        approval.status = 'canceled'
        approval.decidedAt = nowIso
      }
    }
    for (const nodeRun of run.nodeRuns) {
      if (nodeRun.status === 'running') {
        nodeRun.status = 'canceled'
        nodeRun.finishedAt = nowIso
      }
    }

    const events: MockRunEvent[] = []
    const log: MockRunLogRecord = {
      id: db.nextId.runLog,
      runId: run.id,
      nodeRunId: null,
      nodeId: '',
      level: 'warn',
      message: '运行已被用户取消',
      fields: null,
      createdAt: nowIso,
    }
    db.nextId.runLog += 1
    db.runLogs.push(log)
    events.push({ id: log.id, event: 'run.log', data: { ...log } satisfies RunLog })
    events.push(nextRunEvent(run, 'run.finished', runFinishedEventData(run)))

    writeMockDb(db)
    publishRunEvents(run.id, events)

    const result: CancelResult = {
      id: run.id,
      status: run.status,
      cancelRequested: true,
    }
    return ok<CancelResult>(result)
  })
}

// ---------------------------------------------------------------------------
// SSE 事件流（Mock：ReadableStream 推送真实 SSE 帧）
// ---------------------------------------------------------------------------

function handleRunEvents() {
  return http.get('*/api/v1/runs/:id/events', async ({ request, params }) => {
    const auth = requireAuth(request)
    if (!auth.ok) return auth.response

    const runId = Number(params.id)
    const initialDb = readMockDb()
    const initialRun = initialDb.runs.find((run) => run.id === runId)
    if (!initialRun || !canViewRun(initialRun, auth.userId)) {
      return fail(404, ERROR_CODES.NOT_FOUND, '运行不存在')
    }

    const encoder = new TextEncoder()
    let closed = false
    let unsubscribe: () => void = () => undefined
    let timer: number | undefined
    let controllerRef: ReadableStreamDefaultController<Uint8Array> | null = null

    const cleanup = () => {
      unsubscribe()
      if (timer !== undefined) {
        window.clearInterval(timer)
        timer = undefined
      }
    }
    const closeStream = () => {
      if (closed) return
      closed = true
      cleanup()
      try {
        controllerRef?.close()
      } catch {
        // ignore
      }
    }

    const stream = new ReadableStream<Uint8Array>({
      start(controller) {
        controllerRef = controller

        const writeMessage = (event: SseEventName, data: unknown, id?: number) => {
          if (closed) return
          const frame = `${id !== undefined ? `id: ${id}\n` : ''}event: ${event}\ndata: ${JSON.stringify(data)}\n\n`
          try {
            controller.enqueue(encoder.encode(frame))
          } catch {
            closeStream()
          }
        }

        const db = readMockDb()
        const run = db.runs.find((item) => item.id === runId)
        if (!run) {
          closeStream()
          return
        }
        advanceAndPublish(db, run)
        writeMockDb(db)

        writeMessage('run.snapshot', toRunDetail(run), 0)
        if (isTerminalRunStatus(run.status)) {
          // 契约（docs/api/README.md 第 5 节）：连接建立时运行已终态只发送 run.snapshot（id: 0）后直接关闭
          closeStream()
          return
        }

        unsubscribe = subscribeRunEvents(runId, (event) => {
          writeMessage(event.event, event.data, event.id)
          if (event.event === 'run.finished') closeStream()
        })

        timer = window.setInterval(() => {
          const fresh = readMockDb()
          const current = fresh.runs.find((item) => item.id === runId)
          if (!current) {
            closeStream()
            return
          }
          const events = advanceAndPublish(fresh, current)
          if (events.length > 0) writeMockDb(fresh)
          if (isTerminalRunStatus(current.status) && !closed) closeStream()
        }, NODE_STEP_INTERVAL_MS)

        request.signal.addEventListener('abort', () => closeStream())
      },
      cancel() {
        closeStream()
      },
    })

    return new HttpResponse(stream, {
      status: 200,
      headers: {
        'Content-Type': 'text/event-stream; charset=utf-8',
        'Cache-Control': 'no-cache, no-transform',
        Connection: 'keep-alive',
      },
    })
  })
}

// ---------------------------------------------------------------------------
// 已发布工作流 / 知识库列表（供运行端与节点配置下拉使用）
// ---------------------------------------------------------------------------

function toPublishedWorkflow(db: MockDb, workflow: MockWorkflowRecord): PublishedWorkflow {
  const owner = db.users.find((user) => user.id === workflow.userId)
  const versionRecord = db.workflowVersions.find(
    (version) =>
      version.workflowId === workflow.id && version.version === workflow.publishedVersion,
  )
  const definition = versionRecord?.definition ?? workflow.draftDefinition
  const inputs: StartInput[] = extractStartInputs(definition).map((item) => ({
    name: item.name,
    type: (['string', 'number', 'boolean', 'object', 'array'].includes(item.type)
      ? item.type
      : 'string') as StartInputType,
    required: item.required,
    ...(item.default !== undefined ? { default: item.default } : {}),
    description: item.description,
  }))
  return {
    id: workflow.id,
    name: workflow.name,
    description: workflow.description,
    ownerNickname: owner?.nickname ?? owner?.username ?? '未知用户',
    publishedVersion: workflow.publishedVersion ?? 0,
    publishedAt: workflow.publishedAt ?? workflow.updatedAt,
    inputs,
  }
}

function handleListPublishedWorkflows() {
  return http.get('*/api/v1/published-workflows', async ({ request }) => {
    await simulateLatency()
    const auth = requireAuth(request)
    if (!auth.ok) return auth.response

    const url = new URL(request.url)
    const paging = parsePagination(url)
    if (!paging) {
      return fail(400, ERROR_CODES.VALIDATION_FAILED, '分页参数不合法：page 从 1 开始，pageSize 为 1～100')
    }
    const keyword = (url.searchParams.get('keyword') ?? '').trim()
    if (keyword.length > 100) {
      return fail(400, ERROR_CODES.VALIDATION_FAILED, 'keyword 不能超过 100 个字符')
    }
    const keywordLower = keyword.toLowerCase()

    const db = readMockDb()
    const filtered = db.workflows
      .filter((workflow) => workflow.status === 'published' && !workflow.deleted)
      .filter((workflow) =>
        keywordLower
          ? workflow.name.toLowerCase().includes(keywordLower) ||
            workflow.description.toLowerCase().includes(keywordLower)
          : true,
      )
      .sort((a, b) => {
        const aTime = a.publishedAt ?? a.updatedAt
        const bTime = b.publishedAt ?? b.updatedAt
        return bTime.localeCompare(aTime) || b.id - a.id
      })

    const start = (paging.page - 1) * paging.pageSize
    const items = filtered.slice(start, start + paging.pageSize).map((workflow) => toPublishedWorkflow(db, workflow))
    return ok({ items, total: filtered.length, page: paging.page, pageSize: paging.pageSize })
  })
}

function handleGetPublishedWorkflow() {
  return http.get('*/api/v1/published-workflows/:id', async ({ request, params }) => {
    await simulateLatency()
    const auth = requireAuth(request)
    if (!auth.ok) return auth.response

    const id = Number(params.id)
    const db = readMockDb()
    const workflow = db.workflows.find(
      (item) => item.id === id && item.status === 'published' && !item.deleted,
    )
    if (!workflow) return fail(404, ERROR_CODES.NOT_FOUND, '工作流不存在')
    return ok<PublishedWorkflow>(toPublishedWorkflow(db, workflow))
  })
}

export const runHandlers = [
  handleCreateRun(),
  handleListRuns(),
  handleGetRun(),
  handleGetRunLogs(),
  handleRunEvents(),
  handleCancelRun(),
  handleListPublishedWorkflows(),
  handleGetPublishedWorkflow(),
]

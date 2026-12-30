import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import type { WorkflowDefinitionJson } from '@/api/types'

import type { MockDb, MockRunRecord } from './db'
import { advanceRun, buildRunPlan, resumeRunAfterApproval } from './run-simulator'

function makeDefinition(options?: {
  title?: string
  description?: string
  timeoutMs?: number
}): WorkflowDefinitionJson {
  return {
    schemaVersion: 1,
    nodes: [
      {
        id: 'start_1',
        type: 'start',
        name: '开始',
        config: {
          inputs: [{ name: 'query', type: 'string', required: true, description: '' }],
        },
      },
      {
        id: 'approval_1',
        type: 'human_approval',
        name: '人工确认',
        ...(options?.timeoutMs !== undefined ? { timeoutMs: options.timeoutMs } : {}),
        config: {
          title: options?.title ?? '确认处理：{{ start_1.query }}',
          description: options?.description ?? '问题：{{ start_1.query }}',
        },
      },
      {
        id: 'end_1',
        type: 'end',
        name: '结束',
        config: {
          outputs: [
            {
              name: 'answer',
              value: '{{ approval_1.approved }}|{{ approval_1.comment }}',
            },
          ],
        },
      },
    ],
    edges: [
      { id: 'e1', source: 'start_1', sourceHandle: 'out', target: 'approval_1', targetHandle: 'in' },
      { id: 'e2', source: 'approval_1', sourceHandle: 'out', target: 'end_1', targetHandle: 'in' },
    ],
  }
}

function makeDb(run: MockRunRecord): MockDb {
  return {
    nextId: {
      user: 10,
      modelConfig: 1,
      workflow: 1,
      workflowVersion: 1,
      run: 2,
      nodeRun: 100,
      runLog: 1000,
      knowledgeBase: 1,
      document: 1,
      approval: 1,
    },
    users: [],
    refreshTokens: [],
    modelConfigs: [],
    workflows: [],
    workflowVersions: [],
    runs: [run],
    runLogs: [],
    knowledgeBases: [],
    documents: [],
    approvals: [],
    runChecklistItems: [],
  }
}

function createRun(options: {
  definition?: WorkflowDefinitionJson
  timeoutMs?: number
  planStartedAt: number
}): { db: MockDb; run: MockRunRecord } {
  const definition = options.definition ?? makeDefinition({ timeoutMs: options.timeoutMs })
  let nextNodeRunId = 1
  const planResult = buildRunPlan({
    definition,
    runId: 1,
    runMode: 'debug',
    triggerSource: 'web_debug',
    rawInput: { query: '退款' },
    validatedInput: { query: '退款' },
    chatModelIds: new Set<number>(),
    allocateNodeRunId: () => {
      const id = nextNodeRunId
      nextNodeRunId += 1
      return id
    },
  })
  const run: MockRunRecord = {
    id: 1,
    workflowId: 1,
    workflowName: '审批流程',
    workflowOwnerId: 7,
    triggeredBy: 7,
    runMode: 'debug',
    triggerSource: 'web_debug',
    workflowVersionId: null,
    status: 'pending',
    errorCode: null,
    errorMessage: null,
    cancelRequested: false,
    createdAt: new Date(options.planStartedAt).toISOString(),
    startedAt: null,
    finishedAt: null,
    durationMs: null,
    input: { query: '退款' },
    output: null,
    nodeRuns: planResult.nodeRuns,
    plan: planResult.plan,
    planStartedAt: options.planStartedAt,
    nextStepIndex: 0,
    eventSeq: 0,
    definition,
    executionState: planResult.executionState,
    waitingApproval: null,
  }
  return { db: makeDb(run), run }
}

describe('mock run simulator human_approval 节点', () => {
  beforeEach(() => {
    vi.useFakeTimers()
    vi.setSystemTime(new Date('2026-01-01T00:00:00.000Z'))
  })

  afterEach(() => {
    vi.useRealTimers()
  })

  it('到达节点创建 pending 审批并保持 running，approved 后输出 {approved, comment} 并继续下游', () => {
    const now = Date.now()
    const { db, run } = createRun({ planStartedAt: now - 10_000 })
    advanceRun(db, run)

    expect(run.status).toBe('running')
    expect(run.waitingApproval).not.toBeNull()
    expect(run.plan.some((step) => step.kind === 'run.finished')).toBe(false)
    const approval = db.approvals[0]!
    expect(approval).toMatchObject({
      id: 1,
      runId: 1,
      workflowId: 1,
      workflowName: '审批流程',
      nodeId: 'approval_1',
      approverUserId: 7,
      title: '确认处理：退款',
      description: '问题：退款',
      status: 'pending',
      decisionComment: '',
      decidedAt: null,
    })
    const approvalNodeRun = run.nodeRuns.find((item) => item.nodeId === 'approval_1')
    expect(approvalNodeRun?.status).toBe('running')
    expect(approvalNodeRun?.input).toEqual({ title: '确认处理：退款', description: '问题：退款' })

    // 未审批前继续推进不会结束运行
    vi.setSystemTime(new Date(now + 2000))
    advanceRun(db, run)
    expect(run.status).toBe('running')

    resumeRunAfterApproval(db, run, approval, 'approved', '同意退款', Date.now())
    expect(approval.status).toBe('approved')
    expect(approval.decisionComment).toBe('同意退款')
    expect(approval.decidedAt).not.toBeNull()

    vi.setSystemTime(new Date(now + 6000))
    advanceRun(db, run)

    expect(run.status).toBe('succeeded')
    expect(run.errorCode).toBeNull()
    expect(run.output).toEqual({ answer: 'true|同意退款' })
    expect(run.nodeRuns.find((item) => item.nodeId === 'approval_1')?.output).toEqual({
      approved: true,
      comment: '同意退款',
    })
    expect(run.nodeRuns.find((item) => item.nodeId === 'end_1')?.status).toBe('succeeded')
  })

  it('rejected 时节点与运行失败 APPROVAL_REJECTED，下游保持 pending', () => {
    const now = Date.now()
    const { db, run } = createRun({ planStartedAt: now - 10_000 })
    advanceRun(db, run)
    const approval = db.approvals[0]!

    resumeRunAfterApproval(db, run, approval, 'rejected', '金额不符', Date.now())
    vi.setSystemTime(new Date(now + 6000))
    advanceRun(db, run)

    expect(approval.status).toBe('rejected')
    expect(approval.decisionComment).toBe('金额不符')
    expect(run.status).toBe('failed')
    expect(run.errorCode).toBe('APPROVAL_REJECTED')
    expect(run.errorMessage).toContain('人工审批被拒绝：金额不符')
    expect(run.output).toBeNull()
    const approvalNodeRun = run.nodeRuns.find((item) => item.nodeId === 'approval_1')
    expect(approvalNodeRun?.status).toBe('failed')
    expect(approvalNodeRun?.errorCode).toBe('APPROVAL_REJECTED')
    expect(approvalNodeRun?.errorMessage).toBe('人工审批被拒绝：金额不符')
    expect(run.nodeRuns.find((item) => item.nodeId === 'end_1')?.status).toBe('pending')
  })

  it('rejected 且无审批意见时错误消息为“人工审批被拒绝”', () => {
    const now = Date.now()
    const { db, run } = createRun({ planStartedAt: now - 10_000 })
    advanceRun(db, run)
    const approval = db.approvals[0]!

    resumeRunAfterApproval(db, run, approval, 'rejected', '', Date.now())
    vi.setSystemTime(new Date(now + 6000))
    advanceRun(db, run)

    expect(run.errorCode).toBe('APPROVAL_REJECTED')
    expect(run.nodeRuns.find((item) => item.nodeId === 'approval_1')?.errorMessage).toBe(
      '人工审批被拒绝',
    )
    expect(approval.decisionComment).toBe('')
  })

  it('审批等待超时：节点 NODE_TIMEOUT、运行失败、pending 审批置为 canceled', () => {
    const now = Date.now()
    const { db, run } = createRun({ planStartedAt: now - 1000, timeoutMs: 1000 })
    advanceRun(db, run)
    const approval = db.approvals[0]!
    expect(approval?.status).toBe('pending')
    expect(run.waitingApproval).not.toBeNull()

    vi.setSystemTime(new Date(now + 4000))
    advanceRun(db, run)

    expect(approval?.status).toBe('canceled')
    expect(run.status).toBe('failed')
    expect(run.errorCode).toBe('NODE_TIMEOUT')
    const approvalNodeRun = run.nodeRuns.find((item) => item.nodeId === 'approval_1')
    expect(approvalNodeRun?.status).toBe('failed')
    expect(approvalNodeRun?.errorCode).toBe('NODE_TIMEOUT')
  })

  it('title 求值后去空白为空时节点失败 NODE_EXECUTION_FAILED 且不创建审批', () => {
    const now = Date.now()
    const definition = makeDefinition({ title: '   ' })
    const { db, run } = createRun({ definition, planStartedAt: now - 10_000 })
    advanceRun(db, run)

    expect(db.approvals).toHaveLength(0)
    expect(run.status).toBe('failed')
    expect(run.errorCode).toBe('NODE_EXECUTION_FAILED')
    const nodeRun = run.nodeRuns.find((item) => item.nodeId === 'approval_1')
    expect(nodeRun?.status).toBe('failed')
    expect(nodeRun?.errorCode).toBe('NODE_EXECUTION_FAILED')
  })
})

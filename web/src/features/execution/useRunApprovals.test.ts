import { describe, expect, it } from 'vitest'

import type { Approval, RunDetail } from '@/api'

import { filterPendingApprovalsForRun, shouldPollRunApprovals } from './useRunApprovals'

function makeRun(overrides: Partial<RunDetail> = {}): RunDetail {
  return {
    id: 5,
    workflowId: 1,
    workflowName: '审批流程',
    runMode: 'debug',
    triggerSource: 'web_debug',
    triggeredBy: 7,
    status: 'running',
    errorCode: null,
    errorMessage: null,
    cancelRequested: false,
    startedAt: null,
    finishedAt: null,
    durationMs: null,
    createdAt: '2026-01-01T00:00:00.000Z',
    workflowVersionId: null,
    input: {},
    output: null,
    nodeRuns: [
      {
        id: 1,
        nodeId: 'approval_1',
        nodeType: 'human_approval',
        nodeName: '人工审批',
        status: 'running',
        attempt: 1,
        outputTruncated: false,
      },
    ],
    ...overrides,
  }
}

function makeApproval(overrides: Partial<Approval> = {}): Approval {
  return {
    id: 1,
    runId: 5,
    workflowId: 1,
    workflowName: '审批流程',
    nodeId: 'approval_1',
    title: '确认',
    description: '',
    status: 'pending',
    decisionComment: '',
    decidedAt: null,
    createdAt: '2026-01-01T00:00:00.000Z',
    ...overrides,
  }
}

describe('shouldPollRunApprovals', () => {
  it('仅运行非终态且当前用户是触发者时轮询', () => {
    const running = makeRun()
    expect(shouldPollRunApprovals(5, running, 7)).toBe(true)
    expect(shouldPollRunApprovals(5, makeRun({ status: 'pending' }), 7)).toBe(true)
  })

  it('终态、非触发者、无运行或 runId 不匹配时不轮询', () => {
    expect(shouldPollRunApprovals(5, null, 7)).toBe(false)
    expect(shouldPollRunApprovals(null, makeRun(), 7)).toBe(false)
    expect(shouldPollRunApprovals(5, makeRun(), null)).toBe(false)
    expect(shouldPollRunApprovals(5, makeRun(), 8)).toBe(false)
    expect(shouldPollRunApprovals(6, makeRun(), 7)).toBe(false)
    for (const status of ['succeeded', 'failed', 'canceled', 'timed_out'] as const) {
      expect(shouldPollRunApprovals(5, makeRun({ status }), 7)).toBe(false)
    }
  })
})

describe('filterPendingApprovalsForRun', () => {
  it('只保留匹配 human_approval 节点的 pending 审批', () => {
    const run = makeRun({
      nodeRuns: [
        {
          id: 1,
          nodeId: 'approval_1',
          nodeType: 'human_approval',
          nodeName: '人工审批',
          status: 'running',
          attempt: 1,
          outputTruncated: false,
        },
        {
          id: 2,
          nodeId: 'llm_1',
          nodeType: 'llm',
          nodeName: 'LLM',
          status: 'pending',
          attempt: 0,
          outputTruncated: false,
        },
      ],
    })
    const approvals = [
      makeApproval({ id: 1, nodeId: 'approval_1', status: 'pending' }),
      makeApproval({ id: 2, nodeId: 'llm_1', status: 'pending' }),
      makeApproval({ id: 3, nodeId: 'approval_1', status: 'approved' }),
      makeApproval({ id: 4, nodeId: 'other_node', status: 'pending' }),
    ]
    expect(filterPendingApprovalsForRun(approvals, run).map((item) => item.id)).toEqual([1])
    expect(filterPendingApprovalsForRun(approvals, null)).toEqual([])
  })
})

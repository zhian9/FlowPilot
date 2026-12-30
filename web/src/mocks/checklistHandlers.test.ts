import { setupServer } from 'msw/node'
import { afterAll, afterEach, beforeAll, beforeEach, describe, expect, it } from 'vitest'

import { checklistHandlers } from './checklistHandlers'
import { resetMockDb, writeMockDb, type MockDb, type MockRunRecord } from './db'
import { issueAccessToken } from './utils'

const server = setupServer(...checklistHandlers)

beforeAll(() => server.listen({ onUnhandledRequest: 'error' }))
afterEach(() => server.resetHandlers())
afterAll(() => server.close())
beforeEach(() => resetMockDb())

const OWNER_ID = 7
const TRIGGERER_ID = 8
const OUTSIDER_ID = 9

function makeRun(overrides: Partial<MockRunRecord> = {}): MockRunRecord {
  return {
    id: 1,
    workflowId: 3,
    workflowName: '每日学习计划',
    workflowOwnerId: OWNER_ID,
    triggeredBy: TRIGGERER_ID,
    runMode: 'debug',
    triggerSource: 'web_debug',
    workflowVersionId: null,
    status: 'succeeded',
    errorCode: null,
    errorMessage: null,
    cancelRequested: false,
    createdAt: '2026-12-30T00:00:00.000Z',
    startedAt: '2026-12-30T00:00:00.000Z',
    finishedAt: '2026-12-30T00:00:01.000Z',
    durationMs: 1000,
    input: {},
    output: {
      answer: '# 计划',
      tasks: [
        { id: 'day1:t1', title: '阅读第一章', date: 'Day 1', detail: '完成笔记' },
        { id: 'day2-t1', title: '复习总结', date: 'Day 2' },
      ],
    },
    nodeRuns: [],
    plan: [],
    planStartedAt: Date.now(),
    nextStepIndex: 0,
    eventSeq: 0,
    ...overrides,
  }
}

function seedDb(run: MockRunRecord = makeRun()): void {
  const db: MockDb = {
    nextId: {
      user: 20,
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
  writeMockDb(db)
}

function authHeaders(userId: number): Record<string, string> {
  return {
    Authorization: `Bearer ${issueAccessToken(userId)}`,
    'Content-Type': 'application/json',
  }
}

const BASE = 'http://localhost/api/v1/runs/1/checklist'

async function getChecklist(userId: number) {
  const response = await fetch(BASE, { headers: authHeaders(userId) })
  return { status: response.status, body: (await response.json()) as any }
}

async function toggle(userId: number, taskId: string, body: unknown) {
  const response = await fetch(`${BASE}/${encodeURIComponent(taskId)}`, {
    method: 'PUT',
    headers: authHeaders(userId),
    body: JSON.stringify(body),
  })
  return { status: response.status, body: (await response.json()) as any }
}

describe('mock checklist handlers', () => {
  it('触发者可幂等勾选/取消勾选，GET 返回已勾选集合且持久化到 db', async () => {
    seedDb()
    const initial = await getChecklist(TRIGGERER_ID)
    expect(initial.status).toBe(200)
    expect(initial.body.data).toEqual({ checkedTaskIds: [] })

    const checked = await toggle(TRIGGERER_ID, 'day1:t1', { checked: true })
    expect(checked.status).toBe(200)
    expect(checked.body.data).toMatchObject({ taskId: 'day1:t1', checked: true })
    expect(checked.body.data.updatedAt).toMatch(/^\d{4}-\d{2}-\d{2}T/)

    // 幂等重复勾选
    const again = await toggle(TRIGGERER_ID, 'day1:t1', { checked: true })
    expect(again.status).toBe(200)
    expect(again.body.data).toMatchObject({ taskId: 'day1:t1', checked: true })
    const list = await getChecklist(TRIGGERER_ID)
    expect(list.body.data.checkedTaskIds).toEqual(['day1:t1'])

    // 取消勾选（幂等）
    const unchecked = await toggle(TRIGGERER_ID, 'day1:t1', { checked: false })
    expect(unchecked.status).toBe(200)
    expect(unchecked.body.data).toMatchObject({ taskId: 'day1:t1', checked: false })
    const againUnchecked = await toggle(TRIGGERER_ID, 'day1:t1', { checked: false })
    expect(againUnchecked.status).toBe(200)
    const empty = await getChecklist(TRIGGERER_ID)
    expect(empty.body.data.checkedTaskIds).toEqual([])
  })

  it('非触发者（含工作流所有者）可 GET 只读，但 PUT 返回 40401；无关用户 GET/PUT 均 40401', async () => {
    seedDb()
    await toggle(TRIGGERER_ID, 'day2-t1', { checked: true })

    const ownerGet = await getChecklist(OWNER_ID)
    expect(ownerGet.status).toBe(200)
    expect(ownerGet.body.data.checkedTaskIds).toEqual(['day2-t1'])

    const ownerPut = await toggle(OWNER_ID, 'day2-t1', { checked: false })
    expect(ownerPut.status).toBe(404)
    expect(ownerPut.body.code).toBe(40401)

    const outsiderGet = await getChecklist(OUTSIDER_ID)
    expect(outsiderGet.status).toBe(404)
    expect(outsiderGet.body.code).toBe(40401)
    const outsiderPut = await toggle(OUTSIDER_ID, 'day2-t1', { checked: true })
    expect(outsiderPut.status).toBe(404)
    expect(outsiderPut.body.code).toBe(40401)
  })

  it('校验 taskId 属于合法 tasks 与 checked 为布尔值（40001）', async () => {
    seedDb()
    const badTask = await toggle(TRIGGERER_ID, 'not-exist', { checked: true })
    expect(badTask.status).toBe(400)
    expect(badTask.body.code).toBe(40001)

    const badBody = await toggle(TRIGGERER_ID, 'day1:t1', { checked: 'yes' })
    expect(badBody.status).toBe(400)
    expect(badBody.body.code).toBe(40001)

    const missingBody = await fetch(`${BASE}/day1%3At1`, {
      method: 'PUT',
      headers: authHeaders(TRIGGERER_ID),
      body: 'not-json',
    })
    expect(missingBody.status).toBe(400)
  })

  it('无合法 tasks（含非法结构或未终态无输出）时 PUT 返回 40001', async () => {
    seedDb(makeRun({ output: { tasks: [{ id: 'bad id', title: 'x' }] } }))
    const invalid = await toggle(TRIGGERER_ID, 'bad id', { checked: true })
    expect(invalid.status).toBe(400)
    expect(invalid.body.code).toBe(40001)

    resetMockDb()
    seedDb(makeRun({ status: 'running', output: null }))
    const running = await toggle(TRIGGERER_ID, 'day1:t1', { checked: true })
    expect(running.status).toBe(400)
    expect(running.body.code).toBe(40001)

    const runningGet = await getChecklist(TRIGGERER_ID)
    expect(runningGet.status).toBe(200)
    expect(runningGet.body.data.checkedTaskIds).toEqual([])
  })
})

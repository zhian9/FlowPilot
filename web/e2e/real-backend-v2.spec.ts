import { expect, test, type Page } from '@playwright/test'

import {
  apiRequest,
  connectNodes,
  deleteEdgeByIndex,
  fitView,
  registerAccount,
  workflowNode,
} from './helpers'

/**
 * V2 节点真实后端 E2E（VITE_USE_MOCK=false）：
 *   E2E_REAL=1 PLAYWRIGHT_CHANNEL=chrome pnpm test:e2e
 *
 * 前置条件：真实后端运行在 http://localhost:8080（/readyz 200）；覆盖 json_parse / code /
 * human_approval（通过、拒绝），不依赖真实 LLM / Embedding API Key。
 * 每个用例注册唯一用户并创建唯一命名的工作流，结束时通过 API 清理工作流。
 */

const ENABLED = process.env.E2E_REAL === '1'
test.skip(!ENABLED, 'V2 真实后端 E2E 需设置 E2E_REAL=1（并确保后端运行在 http://localhost:8080）')

const PASSWORD = 'secret123'

let tagCounter = 0
function uniqueTag(prefix: string): string {
  tagCounter += 1
  return `${prefix}_${Date.now().toString(36)}${tagCounter}${Math.floor(Math.random() * 90 + 10)}`
}

async function createWorkflowViaUi(page: Page, name: string): Promise<number> {
  await page.getByTestId('create-workflow').click()
  await page.locator('#create-workflow-name').fill(name)
  await page.locator('button[form=create-workflow-form]').click()
  await expect(page).toHaveURL(/\/workflows\/\d+\/edit$/)
  const workflowId = Number(/\/workflows\/(\d+)\/edit/.exec(page.url())?.[1] ?? 0)
  expect(workflowId).toBeGreaterThan(0)
  await expect(page.getByTestId('workflow-node-start_1')).toBeVisible()
  return workflowId
}

async function addNode(page: Page, type: string, formTestId: string): Promise<string> {
  const before = await page.evaluate(() =>
    [...document.querySelectorAll('[data-testid^="workflow-node-"]')].map((element) =>
      element.getAttribute('data-testid'),
    ),
  )
  await page.getByTestId(`palette-${type}`).click()
  await expect(page.getByTestId(formTestId)).toBeVisible()
  const after = await page.evaluate(() =>
    [...document.querySelectorAll('[data-testid^="workflow-node-"]')].map((element) =>
      element.getAttribute('data-testid'),
    ),
  )
  const created = after.find((testId) => testId && !before.includes(testId))
  if (!created) throw new Error(`未能确定新建的 ${type} 节点 ID`)
  return created.replace('workflow-node-', '')
}

/** 在已打开的调试面板中提交一次运行，返回新建运行 ID（不等待运行终态）。 */
async function startDebugRun(page: Page, workflowId: number, input: string): Promise<number> {
  await page.getByTestId('debug-run-input-query').fill(input)
  const createPromise = page.waitForResponse(
    (response) =>
      response.request().method() === 'POST' &&
      new RegExp(`/api/v1/workflows/${workflowId}/runs$`).test(new URL(response.url()).pathname),
    { timeout: 30_000 },
  )
  await page.getByTestId('debug-start').click()
  const response = await createPromise
  expect(response.status()).toBe(202)
  const payload = (await response.json()) as { data: { id: number } }
  const runId = payload.data.id
  expect(runId).toBeGreaterThan(0)
  await expect(page.getByTestId('debug-run-id')).toContainText(`#${runId}`)
  return runId
}

async function waitDebugRunTerminal(page: Page): Promise<void> {
  await expect(page.getByTestId('debug-reset')).toBeVisible({ timeout: 45_000 })
}

async function cleanupWorkflow(page: Page, workflowId: number): Promise<void> {
  const removed = await apiRequest(page, 'DELETE', `/api/v1/workflows/${workflowId}`)
  expect(removed.status).toBe(200)
}

test.describe('V2 节点真实后端 E2E（VITE_USE_MOCK=false）', () => {
  test('json_parse：合法 JSON 提取字段；非法 JSON 与缺失路径返回对应错误码', async ({ page }) => {
    test.setTimeout(240_000)
    const tag = uniqueTag('rb2json')
    const workflowName = `${tag} JSON 解析`
    await registerAccount(page, tag, PASSWORD)
    const workflowId = await createWorkflowViaUi(page, workflowName)

    const jsonNodeId = await addNode(page, 'json_parse', 'json-parse-input')
    await deleteEdgeByIndex(page, 0)
    await connectNodes(page, 'start_1', 'out', jsonNodeId)
    await connectNodes(page, jsonNodeId, 'out', 'end_1')

    await workflowNode(page, 'end_1').click()
    await page.getByTestId('end-output-value-0').fill(`{{ ${jsonNodeId}.value }}`)

    await workflowNode(page, jsonNodeId).click()
    await page.getByTestId('json-parse-input-picker-toggle').click()
    await page.getByTestId('variable-option-start_1.query').click()
    await expect(page.getByTestId('json-parse-input')).toHaveValue('{{ start_1.query }}')
    await page.getByTestId('json-parse-path').fill('order.items[0].name')

    await page.getByTestId('editor-validate').click()
    await expect(page.getByTestId('validation-valid')).toBeVisible()

    // ---------- 正常提取 ----------
    await page.getByTestId('editor-debug').click()
    await expect(page.getByTestId('debug-panel')).toBeVisible()
    await startDebugRun(page, workflowId, '{"order":{"items":[{"name":"book"}]}}')
    await waitDebugRunTerminal(page)
    await expect(page.getByTestId(`debug-node-${jsonNodeId}`)).toHaveAttribute(
      'data-status',
      'succeeded',
    )
    await page.getByTestId(`debug-node-${jsonNodeId}`).click()
    await expect(page.getByTestId('debug-node-output')).toContainText('"value": "book"')
    await expect(page.getByTestId('debug-run-output')).toContainText('book')

    // ---------- 非法 JSON → JSON_PARSE_FAILED ----------
    await startDebugRun(page, workflowId, '{bad json')
    await waitDebugRunTerminal(page)
    await expect(page.getByTestId(`debug-node-${jsonNodeId}`)).toHaveAttribute(
      'data-status',
      'failed',
    )
    await page.getByTestId(`debug-node-${jsonNodeId}`).click()
    await expect(page.getByTestId('debug-node-detail')).toContainText('JSON_PARSE_FAILED')
    await expect(page.getByTestId('debug-run-error')).toContainText('JSON_PARSE_FAILED')

    // ---------- 缺失路径 → JSON_PATH_NOT_FOUND ----------
    await page.getByTestId('debug-close').click()
    await expect(page.getByTestId('debug-panel')).toHaveCount(0)
    await fitView(page)
    await workflowNode(page, jsonNodeId).click()
    await page.getByTestId('json-parse-path').fill('order.missing')

    await page.getByTestId('editor-debug').click()
    await startDebugRun(page, workflowId, '{"order":{"items":[{"name":"book"}]}}')
    await waitDebugRunTerminal(page)
    await expect(page.getByTestId(`debug-node-${jsonNodeId}`)).toHaveAttribute(
      'data-status',
      'failed',
    )
    await page.getByTestId(`debug-node-${jsonNodeId}`).click()
    await expect(page.getByTestId('debug-node-detail')).toContainText('JSON_PATH_NOT_FOUND')
    await expect(page.getByTestId('debug-run-error')).toContainText('JSON_PATH_NOT_FOUND')

    await cleanupWorkflow(page, workflowId)
  })

  test('code：ES5.1 转换输出 {value}；运行错误返回 CODE_EXECUTION_FAILED', async ({ page }) => {
    test.setTimeout(240_000)
    const tag = uniqueTag('rb2code')
    const workflowName = `${tag} 代码执行`
    await registerAccount(page, tag, PASSWORD)
    const workflowId = await createWorkflowViaUi(page, workflowName)

    const codeNodeId = await addNode(page, 'code', 'code-input')
    await deleteEdgeByIndex(page, 0)
    await connectNodes(page, 'start_1', 'out', codeNodeId)
    await connectNodes(page, codeNodeId, 'out', 'end_1')

    await workflowNode(page, 'end_1').click()
    await page.getByTestId('end-output-value-0').fill(`{{ ${codeNodeId}.value.total }}`)

    await workflowNode(page, codeNodeId).click()
    await page.getByTestId('code-input-picker-toggle').click()
    await page.getByTestId('variable-option-start_1.query').click()
    await expect(page.getByTestId('code-input')).toHaveValue('{{ start_1.query }}')
    const okCode =
      'var data = JSON.parse(input);\nreturn { total: data.items.length, message: data.message.toUpperCase() };'
    await page.getByTestId('code-code').fill(okCode)

    await page.getByTestId('editor-validate').click()
    await expect(page.getByTestId('validation-valid')).toBeVisible()

    // ---------- 正常执行 ----------
    await page.getByTestId('editor-debug').click()
    await expect(page.getByTestId('debug-panel')).toBeVisible()
    await startDebugRun(page, workflowId, '{"message":"hello","items":[1,2,3]}')
    await waitDebugRunTerminal(page)
    await expect(page.getByTestId(`debug-node-${codeNodeId}`)).toHaveAttribute(
      'data-status',
      'succeeded',
    )
    await page.getByTestId(`debug-node-${codeNodeId}`).click()
    await expect(page.getByTestId('debug-node-output')).toContainText('"value"')
    await expect(page.getByTestId('debug-node-output')).toContainText('"total": 3')
    await expect(page.getByTestId('debug-node-output')).toContainText('"message": "HELLO"')
    await expect(page.getByTestId('debug-run-output')).toContainText('3')

    // ---------- 运行期异常 → CODE_EXECUTION_FAILED ----------
    await page.getByTestId('debug-close').click()
    await expect(page.getByTestId('debug-panel')).toHaveCount(0)
    await fitView(page)
    await workflowNode(page, codeNodeId).click()
    await page.getByTestId('code-code').fill('throw new Error("boom");')

    await page.getByTestId('editor-debug').click()
    await startDebugRun(page, workflowId, '{"message":"hello","items":[1,2,3]}')
    await waitDebugRunTerminal(page)
    await expect(page.getByTestId(`debug-node-${codeNodeId}`)).toHaveAttribute(
      'data-status',
      'failed',
    )
    await page.getByTestId(`debug-node-${codeNodeId}`).click()
    await expect(page.getByTestId('debug-node-detail')).toContainText('CODE_EXECUTION_FAILED')
    await expect(page.getByTestId('debug-node-detail')).toContainText('boom')
    await expect(page.getByTestId('debug-run-error')).toContainText('CODE_EXECUTION_FAILED')

    await cleanupWorkflow(page, workflowId)
  })

  test('human_approval：调试进入待审批 → 审批页通过并填写意见 → 运行成功输出 approved/comment', async ({
    page,
  }) => {
    test.setTimeout(240_000)
    const tag = uniqueTag('rb2app')
    const workflowName = `${tag} 人工审批`
    await registerAccount(page, tag, PASSWORD)
    const workflowId = await createWorkflowViaUi(page, workflowName)

    const approvalNodeId = await addNode(page, 'human_approval', 'human-approval-title')
    await deleteEdgeByIndex(page, 0)
    await connectNodes(page, 'start_1', 'out', approvalNodeId)
    await connectNodes(page, approvalNodeId, 'out', 'end_1')

    await workflowNode(page, 'end_1').click()
    await page
      .getByTestId('end-output-value-0')
      .fill(`{{ ${approvalNodeId}.approved }}|{{ ${approvalNodeId}.comment }}`)

    await workflowNode(page, approvalNodeId).click()
    await page.getByTestId('human-approval-title').fill('确认执行：{{ start_1.query }}')
    await page.getByTestId('human-approval-description').fill('问题：{{ start_1.query }}')
    await page.getByTestId('editor-validate').click()
    await expect(page.getByTestId('validation-valid')).toBeVisible()

    await page.getByTestId('editor-debug').click()
    await expect(page.getByTestId('debug-panel')).toBeVisible()
    const runId = await startDebugRun(page, workflowId, '订单 123 退款')
    await expect(page.getByTestId(`debug-node-${approvalNodeId}`)).toHaveAttribute(
      'data-status',
      'running',
      { timeout: 30_000 },
    )
    const debugCard = page.locator('[data-testid^="debug-approval-card-"]').first()
    await expect(debugCard).toBeVisible({ timeout: 15_000 })
    await expect(debugCard).toContainText('确认执行：订单 123 退款')
    await expect(debugCard).toContainText('问题：订单 123 退款')

    // 审批页通过并填写意见
    await page.goto('/approvals')
    const item = page.locator('[data-testid^="approval-item-"]').filter({ hasText: workflowName })
    await expect(item.first()).toBeVisible({ timeout: 15_000 })
    const approvalId = await item.first().getAttribute('data-approval-id')
    expect(approvalId).toBeTruthy()
    await page.getByTestId(`approval-comment-${approvalId}`).fill('同意退款')
    await page.getByTestId(`approval-approve-${approvalId}`).click()
    await expect(item).toHaveCount(0, { timeout: 15_000 })

    // 运行成功并输出 approved/comment
    await page.goto(`/runs/${runId}`)
    await expect(page.locator('[data-run-status="succeeded"]').first()).toBeVisible({
      timeout: 45_000,
    })
    await expect(page.getByTestId('run-output')).toContainText('同意退款')
    await page.getByTestId(`run-node-${approvalNodeId}`).click()
    await expect(page.getByTestId('run-node-output')).toContainText('"approved": true')
    await expect(page.getByTestId('run-node-output')).toContainText('"comment": "同意退款"')

    await cleanupWorkflow(page, workflowId)
  })

  test('human_approval：运行详情拒绝审批 → APPROVAL_REJECTED', async ({ page }) => {
    test.setTimeout(240_000)
    const tag = uniqueTag('rb2rej')
    const workflowName = `${tag} 审批拒绝`
    await registerAccount(page, tag, PASSWORD)
    const workflowId = await createWorkflowViaUi(page, workflowName)

    const approvalNodeId = await addNode(page, 'human_approval', 'human-approval-title')
    await deleteEdgeByIndex(page, 0)
    await connectNodes(page, 'start_1', 'out', approvalNodeId)
    await connectNodes(page, approvalNodeId, 'out', 'end_1')

    await workflowNode(page, approvalNodeId).click()
    await page.getByTestId('human-approval-title').fill('确认高风险操作：{{ start_1.query }}')
    await page.getByTestId('human-approval-description').fill('请确认是否继续')
    await page.getByTestId('editor-validate').click()
    await expect(page.getByTestId('validation-valid')).toBeVisible()

    await page.getByTestId('editor-debug').click()
    await expect(page.getByTestId('debug-panel')).toBeVisible()
    const runId = await startDebugRun(page, workflowId, '删除数据')
    await expect(page.getByTestId(`debug-node-${approvalNodeId}`)).toHaveAttribute(
      'data-status',
      'running',
      { timeout: 30_000 },
    )

    // 运行详情展示审批卡片并拒绝
    await page.goto(`/runs/${runId}`)
    const card = page.locator('[data-testid^="run-approval-card-"]').first()
    await expect(card).toBeVisible({ timeout: 20_000 })
    await expect(card).toContainText('确认高风险操作：删除数据')
    const approvalId = await card.getAttribute('data-approval-id')
    expect(approvalId).toBeTruthy()
    await page.getByTestId(`run-approval-comment-${approvalId}`).fill('金额不符')
    await page.getByTestId(`run-approval-reject-${approvalId}`).click()

    await expect(page.getByTestId('run-error')).toContainText('APPROVAL_REJECTED', {
      timeout: 45_000,
    })
    await expect(page.getByTestId('run-approval-section')).toHaveCount(0)
    await page.getByTestId(`run-node-${approvalNodeId}`).click()
    await expect(page.getByTestId('run-node-detail')).toContainText('APPROVAL_REJECTED')
    await expect(page.getByTestId('run-node-detail')).toContainText('人工审批被拒绝：金额不符')

    // 审批页「全部」显示 rejected 记录
    await page.goto('/approvals')
    await page.getByTestId('approvals-filter-all').click()
    const allItem = page.locator(`[data-testid="approval-item-${approvalId}"]`)
    await expect(allItem).toBeVisible()
    await expect(allItem).toHaveAttribute('data-status', 'rejected')
    await expect(allItem).toContainText('审批意见：金额不符')

    await cleanupWorkflow(page, workflowId)
  })
})

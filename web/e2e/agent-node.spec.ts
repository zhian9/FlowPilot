import { expect, test, type Page } from '@playwright/test'

import {
  apiRequest,
  connectNodes,
  createChatModelViaApi,
  createEmbeddingModelViaApi,
  deleteEdgeByIndex,
  loginDemo,
  navTo,
  workflowNode,
} from './helpers'

async function addAgentNode(page: Page): Promise<string> {
  const before = await page.evaluate(() =>
    [...document.querySelectorAll('[data-testid^="workflow-node-"]')].map((element) =>
      element.getAttribute('data-testid'),
    ),
  )
  await page.getByTestId('palette-agent').click()
  await expect(page.getByTestId('agent-model-config')).toBeVisible()
  const after = await page.evaluate(() =>
    [...document.querySelectorAll('[data-testid^="workflow-node-"]')].map((element) =>
      element.getAttribute('data-testid'),
    ),
  )
  const created = after.find((testId) => testId && !before.includes(testId))
  if (!created) throw new Error('未能确定新建的 agent 节点 ID')
  return created.replace('workflow-node-', '')
}

test.describe('Agent 自主工具调用节点', () => {
  test('创建 agent 节点 → 配置工具与变量 → 校验定位 → 调试运行查看输出与日志', async ({
    page,
  }) => {
    await loginDemo(page)
    await createChatModelViaApi(page)
    const embeddingId = await createEmbeddingModelViaApi(page)
    const kbResult = await apiRequest(page, 'POST', '/api/v1/knowledge-bases', {
      name: '售后政策',
      description: 'Agent 工具知识库',
      embeddingModelId: embeddingId,
    })
    expect(kbResult.status).toBe(201)

    // ---------- 创建工作流并添加 agent 节点 ----------
    await navTo(page, '工作流', /\/workflows$/)
    await page.getByTestId('create-workflow').click()
    await page.locator('#create-workflow-name').fill('Agent 助手')
    await page.locator('button[form=create-workflow-form]').click()
    await expect(page).toHaveURL(/\/workflows\/1\/edit$/)
    await expect(page.getByTestId('workflow-node-start_1')).toBeVisible()

    const agentId = await addAgentNode(page)

    // ---------- 连线：start_1 → agent → end_1 ----------
    await deleteEdgeByIndex(page, 0)
    await connectNodes(page, 'start_1', 'out', agentId)
    await connectNodes(page, agentId, 'out', 'end_1')
    await expect(page.locator('.react-flow__edge')).toHaveCount(2)

    // ---------- 未配置时校验：错误按 nodeId 映射到画布高亮与错误面板 ----------
    await page.getByTestId('editor-validate').click()
    await expect(
      page.locator(`[data-testid^="validation-error-"][data-node-id="${agentId}"]`).first(),
    ).toBeVisible()
    await expect(page.getByTestId(`workflow-node-${agentId}`)).toHaveAttribute(
      'data-node-error',
      'true',
    )

    // ---------- 配置模型、提示词与变量选择器 ----------
    await workflowNode(page, agentId).click()
    await expect(page.getByTestId('agent-model-config')).toBeVisible()
    const modelSelect = page.getByTestId('agent-model-config')
    await expect.poll(async () => modelSelect.locator('option').count()).toBeGreaterThanOrEqual(2)
    await modelSelect.selectOption({ index: 1 })

    await page.getByTestId('agent-system-prompt').fill('你是订单助手，需要时调用提供的工具。')
    await page.getByTestId('agent-user-prompt-picker-toggle').click()
    await expect(page.getByTestId('agent-user-prompt-picker')).toBeVisible()
    await page.getByTestId('variable-option-start_1.query').click()
    await expect(page.getByTestId('agent-user-prompt')).toHaveValue('{{ start_1.query }}')
    await expect(page.getByTestId('agent-max-iterations')).toHaveValue('5')

    // ---------- 添加 HTTP 工具 ----------
    await page.getByTestId('agent-tool-add-http').click()
    await expect(page.getByTestId('agent-tool-0')).toBeVisible()
    await expect(page.getByTestId('agent-tool-0-type')).toHaveValue('http')
    await page.getByTestId('agent-tool-0-name').fill('query_order')
    await page.getByTestId('agent-tool-0-description').fill('按订单号查询订单接口')
    await page
      .getByTestId('agent-tool-0-http-url')
      .fill('https://api.example.com/orders')
    await expect(page.getByTestId('agent-tool-0-http-url')).toHaveValue(
      'https://api.example.com/orders',
    )

    // ---------- 添加知识库工具 ----------
    await page.getByTestId('agent-tool-add-knowledge').click()
    await expect(page.getByTestId('agent-tool-1')).toBeVisible()
    await expect(page.getByTestId('agent-tool-1-type')).toHaveValue('knowledge')
    await page.getByTestId('agent-tool-1-name').fill('search_policy')
    await page.getByTestId('agent-tool-1-description').fill('检索售后政策知识库')
    const kbSelect = page.getByTestId('agent-tool-1-kb')
    await expect.poll(async () => kbSelect.locator('option').count()).toBeGreaterThanOrEqual(2)
    await kbSelect.selectOption('1')
    await expect(page.getByTestId('agent-tools-count')).toHaveText('2/5')

    // ---------- 配置完整后校验通过 ----------
    await page.getByTestId('editor-validate').click()
    await expect(page.getByTestId('validation-valid')).toBeVisible()
    await expect(page.getByTestId(`workflow-node-${agentId}`)).toHaveAttribute(
      'data-node-error',
      'false',
    )

    // ---------- 调试运行 ----------
    await page.getByTestId('editor-debug').click()
    await expect(page.getByTestId('debug-panel')).toBeVisible()
    await page.getByTestId('debug-run-input-query').fill('订单 123 到哪了')
    await page.getByTestId('debug-start').click()
    await expect(page.getByTestId('debug-reset')).toBeVisible({ timeout: 25_000 })
    await expect(page.getByTestId(`debug-node-${agentId}`)).toHaveAttribute(
      'data-status',
      'succeeded',
    )

    await page.getByTestId(`debug-node-${agentId}`).click()
    await expect(page.getByTestId('debug-node-detail')).toBeVisible()
    const summary = page.getByTestId('debug-agent-output-summary')
    await expect(summary).toBeVisible()
    await expect(summary).toContainText('订单 123 到哪了')
    await expect(page.getByTestId('debug-agent-output-summary-meta')).toContainText('2')
    await expect(page.getByTestId('debug-node-output')).toContainText('"iterations": 2')
    await expect(page.getByTestId('debug-node-output')).toContainText('"toolCallCount": 2')

    const logs = page.getByTestId('debug-logs')
    await expect(logs).toContainText('Agent 第 1 轮模型调用完成')
    await expect(logs).toContainText('Agent 工具调用完成')
    await expect(logs).toContainText('query_order')
    await expect(logs).toContainText('search_policy')
    await expect(logs).toContainText('Agent 第 2 轮模型调用完成')
  })
})

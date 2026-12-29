import { expect, test, type Page } from '@playwright/test'

import {
  connectNodes,
  deleteEdgeByIndex,
  loginDemo,
  navTo,
  workflowNode,
} from './helpers'

async function addJsonParseNode(page: Page): Promise<string> {
  const before = await page.evaluate(() =>
    [...document.querySelectorAll('[data-testid^="workflow-node-"]')].map((element) =>
      element.getAttribute('data-testid'),
    ),
  )
  await page.getByTestId('palette-json_parse').click()
  await expect(page.getByTestId('json-parse-input')).toBeVisible()
  const after = await page.evaluate(() =>
    [...document.querySelectorAll('[data-testid^="workflow-node-"]')].map((element) =>
      element.getAttribute('data-testid'),
    ),
  )
  const created = after.find((testId) => testId && !before.includes(testId))
  if (!created) throw new Error('未能确定新建的 json_parse 节点 ID')
  return created.replace('workflow-node-', '')
}

test.describe('JSON 解析节点', () => {
  test('创建 json_parse 节点 → 配置 input 模板与 path → 校验定位 → 调试运行提取字段', async ({
    page,
  }) => {
    await loginDemo(page)
    await navTo(page, '工作流', /\/workflows$/)
    await page.getByTestId('create-workflow').click()
    await page.locator('#create-workflow-name').fill('JSON 解析流程')
    await page.locator('button[form=create-workflow-form]').click()
    await expect(page).toHaveURL(/\/workflows\/1\/edit$/)
    await expect(page.getByTestId('workflow-node-start_1')).toBeVisible()

    const jsonNodeId = await addJsonParseNode(page)

    // ---------- 连线：start_1 → json_parse → end_1 ----------
    await deleteEdgeByIndex(page, 0)
    await connectNodes(page, 'start_1', 'out', jsonNodeId)
    await connectNodes(page, jsonNodeId, 'out', 'end_1')
    await expect(page.locator('.react-flow__edge')).toHaveCount(2)

    // end_1 输出引用 json_parse.value
    await workflowNode(page, 'end_1').click()
    await expect(page.getByTestId('end-output-value-0')).toBeVisible()
    await page.getByTestId('end-output-value-0').fill(`{{ ${jsonNodeId}.value }}`)

    // ---------- 配置 input（变量选择器）与非法 path → 校验错误定位 ----------
    await workflowNode(page, jsonNodeId).click()
    await expect(page.getByTestId('json-parse-input')).toBeVisible()
    await page.getByTestId('json-parse-input-picker-toggle').click()
    await expect(page.getByTestId('json-parse-input-picker')).toBeVisible()
    await page.getByTestId('variable-option-start_1.query').click()
    await expect(page.getByTestId('json-parse-input')).toHaveValue('{{ start_1.query }}')

    await page.getByTestId('json-parse-path').fill('order..id')
    await page.getByTestId('editor-validate').click()
    const nodeError = page
      .locator(`[data-testid^="validation-error-"][data-node-id="${jsonNodeId}"]`)
      .first()
    await expect(nodeError).toBeVisible()
    await expect(nodeError).toContainText('INVALID_CONFIG')
    await expect(page.getByTestId(`workflow-node-${jsonNodeId}`)).toHaveAttribute(
      'data-node-error',
      'true',
    )

    // ---------- 修正 path 后校验通过 ----------
    await page.getByTestId('json-parse-path').fill('order.items[0].name')
    await page.getByTestId('editor-validate').click()
    await expect(page.getByTestId('validation-valid')).toBeVisible()
    await expect(page.getByTestId(`workflow-node-${jsonNodeId}`)).toHaveAttribute(
      'data-node-error',
      'false',
    )

    // ---------- 调试运行：从 start 的 JSON 字符串输入提取字段 ----------
    await page.getByTestId('editor-debug').click()
    await expect(page.getByTestId('debug-panel')).toBeVisible()
    await page
      .getByTestId('debug-run-input-query')
      .fill('{"order":{"id":123,"items":[{"name":"书"},{"name":"笔"}]}}')
    await page.getByTestId('debug-start').click()
    await expect(page.getByTestId('debug-reset')).toBeVisible({ timeout: 25_000 })
    await expect(page.getByTestId(`debug-node-${jsonNodeId}`)).toHaveAttribute(
      'data-status',
      'succeeded',
    )

    await page.getByTestId(`debug-node-${jsonNodeId}`).click()
    await expect(page.getByTestId('debug-node-detail')).toBeVisible()
    await expect(page.getByTestId('debug-node-output')).toContainText('"value": "书"')
    await expect(page.getByTestId('debug-run-output')).toContainText('书')

    // ---------- 路径不存在：节点失败 JSON_PATH_NOT_FOUND ----------
    await page.getByTestId('debug-run-input-query').fill('{"order":{}}')
    await page.getByTestId('debug-start').click()
    await expect(page.getByTestId(`debug-node-${jsonNodeId}`)).toHaveAttribute(
      'data-status',
      'failed',
      { timeout: 25_000 },
    )
    await page.getByTestId(`debug-node-${jsonNodeId}`).click()
    await expect(page.getByTestId('debug-node-detail')).toContainText('JSON_PATH_NOT_FOUND')
  })
})

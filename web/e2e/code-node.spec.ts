import { expect, test, type Page } from '@playwright/test'

import {
  connectNodes,
  deleteEdgeByIndex,
  loginDemo,
  navTo,
  workflowNode,
} from './helpers'

async function addCodeNode(page: Page): Promise<string> {
  const before = await page.evaluate(() =>
    [...document.querySelectorAll('[data-testid^="workflow-node-"]')].map((element) =>
      element.getAttribute('data-testid'),
    ),
  )
  await page.getByTestId('palette-code').click()
  await expect(page.getByTestId('code-input')).toBeVisible()
  const after = await page.evaluate(() =>
    [...document.querySelectorAll('[data-testid^="workflow-node-"]')].map((element) =>
      element.getAttribute('data-testid'),
    ),
  )
  const created = after.find((testId) => testId && !before.includes(testId))
  if (!created) throw new Error('未能确定新建的 code 节点 ID')
  return created.replace('workflow-node-', '')
}

test.describe('代码执行节点', () => {
  test('创建 code 节点 → input 变量选择器与 ES5.1 代码 → 校验定位 → 调试运行输出 value 与错误码', async ({
    page,
  }) => {
    await loginDemo(page)
    await navTo(page, '工作流', /\/workflows$/)
    await page.getByTestId('create-workflow').click()
    await page.locator('#create-workflow-name').fill('代码转换流程')
    await page.locator('button[form=create-workflow-form]').click()
    await expect(page).toHaveURL(/\/workflows\/1\/edit$/)
    await expect(page.getByTestId('workflow-node-start_1')).toBeVisible()

    const codeNodeId = await addCodeNode(page)
    await deleteEdgeByIndex(page, 0)
    await connectNodes(page, 'start_1', 'out', codeNodeId)
    await connectNodes(page, codeNodeId, 'out', 'end_1')
    await expect(page.locator('.react-flow__edge')).toHaveCount(2)

    // end 输出引用 code.value 的子字段
    await workflowNode(page, 'end_1').click()
    await page.getByTestId('end-output-value-0').fill(`{{ ${codeNodeId}.value.total }}`)

    // 配置 input（变量选择器）与脚本代码
    await workflowNode(page, codeNodeId).click()
    await expect(page.getByTestId('code-input')).toBeVisible()
    await page.getByTestId('code-input-picker-toggle').click()
    await expect(page.getByTestId('code-input-picker')).toBeVisible()
    await page.getByTestId('variable-option-start_1.query').click()
    await expect(page.getByTestId('code-input')).toHaveValue('{{ start_1.query }}')

    // 空白代码校验错误定位到节点
    await page.getByTestId('code-code').fill('   ')
    await page.getByTestId('editor-validate').click()
    const nodeError = page
      .locator(`[data-testid^="validation-error-"][data-node-id="${codeNodeId}"]`)
      .first()
    await expect(nodeError).toBeVisible()
    await expect(nodeError).toContainText('INVALID_CONFIG')
    await expect(page.getByTestId(`workflow-node-${codeNodeId}`)).toHaveAttribute(
      'data-node-error',
      'true',
    )

    // 填入正常 ES5.1 代码并通过校验
    await page
      .getByTestId('code-code')
      .fill(
        'var data = JSON.parse(input);\nreturn { message: data.message.toUpperCase(), total: data.items.length };',
      )
    await expect(page.getByTestId('code-source-meta')).toContainText('/4000')
    await page.getByTestId('editor-validate').click()
    await expect(page.getByTestId('validation-valid')).toBeVisible()
    await expect(page.getByTestId(`workflow-node-${codeNodeId}`)).toHaveAttribute(
      'data-node-error',
      'false',
    )

    // 调试运行：成功并输出 {value}
    await page.getByTestId('editor-debug').click()
    await expect(page.getByTestId('debug-panel')).toBeVisible()
    await page
      .getByTestId('debug-run-input-query')
      .fill('{"message":"hello","items":[1,2,3]}')
    await page.getByTestId('debug-start').click()
    await expect(page.getByTestId('debug-reset')).toBeVisible({ timeout: 25_000 })
    await expect(page.getByTestId(`debug-node-${codeNodeId}`)).toHaveAttribute(
      'data-status',
      'succeeded',
    )
    await page.getByTestId(`debug-node-${codeNodeId}`).click()
    await expect(page.getByTestId('debug-node-detail')).toBeVisible()
    await expect(page.getByTestId('debug-node-output')).toContainText('"value"')
    await expect(page.getByTestId('debug-node-output')).toContainText('"message": "HELLO"')
    await expect(page.getByTestId('debug-node-output')).toContainText('"total": 3')
    await expect(page.getByTestId('debug-run-output')).toContainText('3')

    // 语法错误：调试运行失败 CODE_EXECUTION_FAILED
    await page.getByTestId('debug-close').click()
    await expect(page.getByTestId('debug-panel')).toHaveCount(0)
    await workflowNode(page, codeNodeId).click()
    await page.getByTestId('code-code').fill('return {')
    await page.getByTestId('editor-debug').click()
    await page
      .getByTestId('debug-run-input-query')
      .fill('{"message":"hello","items":[1,2,3]}')
    await page.getByTestId('debug-start').click()
    await expect(page.getByTestId('debug-reset')).toBeVisible({ timeout: 25_000 })
    await expect(page.getByTestId(`debug-node-${codeNodeId}`)).toHaveAttribute(
      'data-status',
      'failed',
    )
    await page.getByTestId(`debug-node-${codeNodeId}`).click()
    await expect(page.getByTestId('debug-node-detail')).toContainText('CODE_EXECUTION_FAILED')
    await expect(page.getByTestId('debug-node-detail')).toContainText('语法错误')
  })
})

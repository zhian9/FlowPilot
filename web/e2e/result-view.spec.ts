import { expect, test, type Page } from '@playwright/test'

import {
  connectNodes,
  deleteEdgeByIndex,
  loginDemo,
  navTo,
  workflowNode,
} from './helpers'

const MARKDOWN_CODE = [
  'var lines = [',
  "  '# 分析结果',",
  "  '',",
  "  '- 要点一',",
  "  '- 要点二',",
  "  '',",
  "  '**关键结论** 与 `inline` 代码',",
  "  '',",
  "  '> 引用说明',",
  "  '',",
  "  '```js',",
  "  'var x = 1;',",
  "  '```',",
  "  '',",
  "  '| 列 | 值 |',",
  "  '| --- | --- |',",
  "  '| A | 1 |',",
  "  '',",
  "  '---',",
  "  '',",
  "  '[示例链接](https://example.com)'",
  '];',
  "return { answer: lines.join('\\n') };",
].join('\n')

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

async function expectRenderedMarkdown(container: ReturnType<Page['getByTestId']>) {
  await expect(container).toBeVisible()
  await expect(container.locator('h1')).toHaveText('分析结果')
  await expect(container.locator('ul li')).toHaveCount(2)
  await expect(container.locator('ul li').nth(0)).toHaveText('要点一')
  await expect(container.locator('strong')).toHaveText('关键结论')
  await expect(container.locator('pre')).toContainText('var x = 1;')
  await expect(container.locator('blockquote')).toContainText('引用说明')
  await expect(container.locator('table')).toContainText('列')
  await expect(container.locator('table')).toContainText('A')
  await expect(container.locator('hr')).toHaveCount(1)
  await expect(container.locator('a')).toHaveAttribute('target', '_blank')
  await expect(container.locator('a')).toHaveAttribute('rel', 'noopener noreferrer')
}

test.describe('运行结果 Markdown 渲染与操作', () => {
  test('调试/已发布/运行详情均渲染 Markdown 结果，支持切换原始 JSON 与复制/下载操作', async ({
    page,
  }) => {
    await loginDemo(page)
    await navTo(page, '工作流', /\/workflows$/)
    await page.getByTestId('create-workflow').click()
    await page.locator('#create-workflow-name').fill('结果渲染流程')
    await page.locator('button[form=create-workflow-form]').click()
    await expect(page).toHaveURL(/\/workflows\/1\/edit$/)
    await expect(page.getByTestId('workflow-node-start_1')).toBeVisible()

    const codeNodeId = await addCodeNode(page)
    await deleteEdgeByIndex(page, 0)
    await connectNodes(page, 'start_1', 'out', codeNodeId)
    await connectNodes(page, codeNodeId, 'out', 'end_1')
    await expect(page.locator('.react-flow__edge')).toHaveCount(2)

    await workflowNode(page, 'end_1').click()
    await page.getByTestId('end-output-value-0').fill(`{{ ${codeNodeId}.value.answer }}`)

    await workflowNode(page, codeNodeId).click()
    await page.getByTestId('code-input-picker-toggle').click()
    await page.getByTestId('variable-option-start_1.query').click()
    await page.getByTestId('code-code').fill(MARKDOWN_CODE)

    await page.getByTestId('editor-validate').click()
    await expect(page.getByTestId('validation-valid')).toBeVisible()

    // ---------- 调试面板：运行结束渲染 Markdown ----------
    await page.getByTestId('editor-debug').click()
    await expect(page.getByTestId('debug-panel')).toBeVisible()
    await page.getByTestId('debug-run-input-query').fill('渲染测试')
    await page.getByTestId('debug-start').click()
    await expect(page.getByTestId('debug-reset')).toBeVisible({ timeout: 25_000 })

    const debugResult = page.getByTestId('debug-run-output')
    await expect(debugResult).toHaveAttribute('data-view-mode', 'rendered')
    await expect(debugResult.getByTestId('debug-run-output-raw')).toHaveCount(0)
    await expectRenderedMarkdown(debugResult)

    // 操作按钮存在
    await expect(page.getByTestId('debug-run-output-copy')).toBeVisible()
    await expect(page.getByTestId('debug-run-output-download-md')).toBeVisible()
    await expect(page.getByTestId('debug-run-output-download-json')).toBeVisible()
    await expect(page.getByTestId('debug-run-output-copy-link')).toBeVisible()

    // 切换原始 JSON 再切回渲染结果
    await page.getByTestId('debug-run-output-toggle-raw').click()
    await expect(debugResult).toHaveAttribute('data-view-mode', 'raw')
    await expect(page.getByTestId('debug-run-output-raw')).toContainText('分析结果')
    await expect(debugResult.locator('h1')).toHaveCount(0)
    await page.getByTestId('debug-run-output-toggle-rendered').click()
    await expect(debugResult).toHaveAttribute('data-view-mode', 'rendered')
    await expect(debugResult.locator('h1')).toHaveText('分析结果')

    // ---------- 发布并从已发布页运行：实时面板渲染 ----------
    await page.getByTestId('debug-close').click()
    await expect(page.getByTestId('debug-panel')).toHaveCount(0)
    await page.getByTestId('editor-publish').click()
    await expect(page.getByTestId('publish-changelog')).toBeVisible()
    await page.getByTestId('publish-changelog').fill('结果渲染 E2E')
    await page.getByTestId('publish-confirm').click()
    await expect(page.getByText('已发布 v1').first()).toBeVisible()

    await page.getByTestId('editor-back').click()
    await expect(page).toHaveURL(/\/workflows$/)
    await navTo(page, '已发布', /\/published$/)
    await expect(page.getByTestId('published-card-1')).toBeVisible()
    await page.getByTestId('published-open-1').click()
    await expect(page).toHaveURL(/\/published\/1$/)

    await page.getByTestId('published-run-input-query').fill('已发布渲染测试')
    await page.getByTestId('published-run-submit').click()
    await expect(
      page.locator('[data-testid="run-live-panel"][data-run-status="succeeded"]'),
    ).toBeVisible({ timeout: 25_000 })

    const liveResult = page.getByTestId('live-run-output')
    await expect(liveResult).toHaveAttribute('data-view-mode', 'rendered')
    await expect(liveResult.getByTestId('live-run-output-raw')).toHaveCount(0)
    await expectRenderedMarkdown(liveResult)
    await expect(page.getByTestId('live-run-output-copy')).toBeVisible()
    await expect(page.getByTestId('live-run-output-download-md')).toBeVisible()
    await expect(page.getByTestId('live-run-output-download-json')).toBeVisible()
    await expect(page.getByTestId('live-run-output-copy-link')).toBeVisible()

    // ---------- 运行详情页同样渲染结果 ----------
    await page.getByTestId('live-open-detail').click()
    await expect(page).toHaveURL(/\/runs\/\d+$/)
    await expect(page.getByTestId('run-result-section')).toBeVisible()
    const runResult = page.getByTestId('run-output')
    await expect(runResult).toHaveAttribute('data-view-mode', 'rendered')
    await expect(runResult.getByTestId('run-output-raw')).toHaveCount(0)
    await expectRenderedMarkdown(runResult)
    await expect(page.getByTestId('run-output-copy')).toBeVisible()
    await expect(page.getByTestId('run-output-download-md')).toBeVisible()
    await expect(page.getByTestId('run-output-download-json')).toBeVisible()
    await expect(page.getByTestId('run-output-copy-link')).toBeVisible()
    await expect(page.getByTestId('run-input')).toBeVisible()

    await page.getByTestId('run-output-toggle-raw').click()
    await expect(page.getByTestId('run-output-raw')).toContainText('分析结果')
    await page.getByTestId('run-output-toggle-rendered').click()
    await expect(runResult.locator('h1')).toHaveText('分析结果')
  })
})

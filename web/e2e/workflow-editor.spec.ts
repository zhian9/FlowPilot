import { expect, test, type Page } from '@playwright/test'

import {
  connectNodes,
  createChatModelViaApi,
  deleteEdgeByIndex,
  fitView,
  listNodeIds,
  loginDemo,
  navTo,
  workflowNode,
} from './helpers'

async function addNode(page: Page, type: string): Promise<string> {
  const before = await listNodeIds(page)
  await page.getByTestId(`palette-${type}`).click()
  await expect.poll(async () => (await listNodeIds(page)).length).toBe(before.length + 1)
  const after = await listNodeIds(page)
  const created = after.find((id) => !before.includes(id))
  if (!created) throw new Error(`未能确定新建的 ${type} 节点 ID`)
  return created
}

async function configureLlm(page: Page, userPrompt: string): Promise<void> {
  const select = page.getByTestId('llm-model-config')
  await expect(select).toBeVisible()
  await expect.poll(async () => select.locator('option').count()).toBeGreaterThanOrEqual(2)
  await select.selectOption({ index: 1 })
  await page.getByTestId('llm-user-prompt').fill(userPrompt)
}

test.describe('工作流编辑器 → 调试 → 发布 → 已发布运行 → 运行记录', () => {
  test('条件分支工作流全链路', async ({ page }) => {
    await loginDemo(page)
    await createChatModelViaApi(page)

    // ---------- 创建工作流进入编辑器 ----------
    await navTo(page, '工作流', /\/workflows$/)
    await page.getByTestId('create-workflow').click()
    await page.locator('#create-workflow-name').fill('客服分支')
    await page.locator('button[form=create-workflow-form]').click()
    await expect(page).toHaveURL(/\/workflows\/1\/edit$/)
    await expect(page.getByTestId('workflow-node-start_1')).toBeVisible()

    // ---------- 添加并配置节点 ----------
    // llm_1：意图/回答模型
    const llm1 = await addNode(page, 'llm')
    await configureLlm(page, '问题：{{ start_1.query }}')

    // condition：query 是否包含「订单」
    const cond = await addNode(page, 'condition')
    await expect(page.getByTestId('condition-left-root-0')).toBeVisible()
    await page.getByTestId('condition-left-root-0').fill('{{ start_1.query }}')
    await page.getByTestId('condition-operator-root-0').selectOption('contains')
    await page.getByTestId('condition-right-root-0').fill('订单')

    // http：查询订单
    const http = await addNode(page, 'http')
    await page.getByTestId('http-url').fill('https://api.example.com/orders/{{ start_1.query }}')

    // llm_2：通用回答
    const llm2 = await addNode(page, 'llm')
    await configureLlm(page, '通用回答：{{ start_1.query }}')

    // end_false：false 分支的结束节点
    const endFalse = await addNode(page, 'end')
    await expect(page.getByTestId('end-output-value-0')).toHaveValue('')
    await page.getByTestId('end-output-value-0').fill('其他：{{ start_1.query }}')

    // end_1：true 分支的结束节点
    await fitView(page)
    await workflowNode(page, 'end_1').click()
    await expect(page.getByTestId('end-output-value-0')).toHaveValue('{{ start_1.query }}')

    // ---------- 连线：start→llm1→cond；true→http→end_1；false→llm2→end_false ----------
    await deleteEdgeByIndex(page, 0)
    const edgeCount = page.locator('.react-flow__edge')
    await connectNodes(page, 'start_1', 'out', llm1)
    await expect(edgeCount).toHaveCount(1)
    await connectNodes(page, llm1, 'out', cond)
    await expect(edgeCount).toHaveCount(2)
    await connectNodes(page, cond, 'true', http)
    await expect(edgeCount).toHaveCount(3)
    await connectNodes(page, http, 'out', 'end_1')
    await expect(edgeCount).toHaveCount(4)
    await connectNodes(page, cond, 'false', llm2)
    await expect(edgeCount).toHaveCount(5)
    await connectNodes(page, llm2, 'out', endFalse)
    await expect(edgeCount).toHaveCount(6)

    // ---------- 校验通过 ----------
    await page.getByTestId('editor-validate').click()
    await expect(page.getByTestId('validation-valid')).toBeVisible()

    // ---------- 调试运行（Mock SSE / 降级轮询） ----------
    await page.getByTestId('editor-debug').click()
    await expect(page.getByTestId('debug-panel')).toBeVisible()
    await page.getByTestId('debug-run-input-query').fill('我的订单 123')
    await page.getByTestId('debug-start').click()
    await expect(page.getByTestId('debug-run-id')).toBeVisible()

    // 能观察到运行中的中间状态（某个节点处于 running）
    await expect
      .poll(
        async () =>
          page.evaluate(() => {
            return [...document.querySelectorAll('[data-testid^="debug-node-"]')].some(
              (element) => element.getAttribute('data-status') === 'running',
            )
          }),
        { timeout: 10_000, intervals: [50, 100, 200, 300] },
      )
      .toBe(true)

    // 等待终态
    await expect(page.getByTestId('debug-reset')).toBeVisible({ timeout: 25_000 })
    // 终态后连接状态可能为 sse / polling（运行中）或 closed（已结束）
    const connection = await page.getByTestId('debug-connection').getAttribute('data-connection')
    expect(['sse', 'polling', 'closed']).toContain(connection)

    await expect(page.getByTestId('debug-node-start_1')).toHaveAttribute('data-status', 'succeeded')
    await expect(page.getByTestId(`debug-node-${llm1}`)).toHaveAttribute('data-status', 'succeeded')
    await expect(page.getByTestId(`debug-node-${cond}`)).toHaveAttribute('data-status', 'succeeded')
    await expect(page.getByTestId(`debug-node-${http}`)).toHaveAttribute('data-status', 'succeeded')
    await expect(page.getByTestId('debug-node-end_1')).toHaveAttribute('data-status', 'succeeded')
    await expect(page.getByTestId(`debug-node-${llm2}`)).toHaveAttribute('data-status', 'skipped')
    await expect(page.getByTestId(`debug-node-${endFalse}`)).toHaveAttribute('data-status', 'skipped')

    // 画布节点状态徽标
    await expect(page.getByTestId('node-status-end_1')).toHaveAttribute('data-status', 'succeeded')
    await expect(page.getByTestId(`node-status-${llm2}`)).toHaveAttribute('data-status', 'skipped')

    // 查看节点输入/输出与运行输出
    await page.getByTestId(`debug-node-${http}`).click()
    await expect(page.getByTestId('debug-node-detail')).toBeVisible()
    await expect(page.getByTestId('debug-node-input')).toBeVisible()
    await expect(page.getByTestId('debug-node-output')).toContainText('Mock HTTP 响应')
    await expect(page.getByTestId('debug-run-output')).toContainText('我的订单 123')

    await page.getByTestId('debug-close').click()
    await expect(page.getByTestId('debug-panel')).toHaveCount(0)

    // ---------- 保存 → 发布 ----------
    await page.getByTestId('editor-save').click()
    await expect(page.getByTestId('editor-save-status')).toContainText('已保存')
    await expect(page.getByText(/草稿已保存/).first()).toBeVisible()

    await page.getByTestId('editor-publish').click()
    await expect(page.getByTestId('publish-changelog')).toBeVisible()
    await page.getByTestId('publish-changelog').fill('E2E 首次发布')
    await page.getByTestId('publish-confirm').click()
    await expect(page.getByText('已发布 v1').first()).toBeVisible()
    await expect(page.locator('header').getByText('已发布', { exact: true })).toBeVisible()

    // ---------- 版本历史：v1 列表 + 只读定义 ----------
    await page.getByTestId('editor-versions').click()
    const versionDialog = page.getByTestId('version-history-dialog')
    await expect(versionDialog).toBeVisible()
    const v1Item = page.getByTestId('version-item-1')
    await expect(v1Item).toBeVisible()
    await expect(v1Item).toContainText('v1')
    await expect(v1Item).toContainText('当前线上')
    await expect(v1Item).toContainText('E2E 首次发布')
    await expect(page.getByTestId('version-definition')).toContainText('"schemaVersion": 1')
    await expect(page.getByTestId('version-definition')).toContainText('start_1')
    await expect(page.getByTestId('version-definition')).toContainText('"type": "condition"')
    await versionDialog.getByRole('button', { name: '关闭' }).click()
    await expect(versionDialog).toHaveCount(0)

    // ---------- 已发布页运行 → 结果展示 ----------
    await page.getByTestId('editor-back').click()
    await expect(page).toHaveURL(/\/workflows$/)
    await navTo(page, '已发布', /\/published$/)
    await expect(page.getByTestId('published-card-1')).toBeVisible()
    await page.getByTestId('published-open-1').click()
    await expect(page).toHaveURL(/\/published\/1$/)

    await page.getByTestId('published-run-input-query').fill('退款订单 999')
    await page.getByTestId('published-run-submit').click()
    await expect(page.getByTestId('run-live-panel')).toBeVisible()
    await expect(page.locator('[data-testid="run-live-panel"][data-run-status="succeeded"]')).toBeVisible({
      timeout: 25_000,
    })
    const liveNodes = page.getByTestId('live-node-list')
    await expect(liveNodes).toContainText('成功')
    await expect(liveNodes).toContainText('已跳过')
    await expect(page.getByTestId('live-run-output')).toContainText('退款订单 999')

    // ---------- 运行记录列表 / 详情 ----------
    await navTo(page, '运行记录', /\/runs$/)
    await expect(page.locator('tbody tr')).toHaveCount(2)
    const debugRow = page.locator('tbody tr').filter({ hasText: '调试运行' })
    await expect(debugRow).toContainText('客服分支')
    await expect(page.locator('tbody tr').filter({ hasText: '发布运行' })).toContainText('客服分支')
    await debugRow.locator('[data-testid^="run-link-"]').click()

    await expect(page).toHaveURL(/\/runs\/\d+$/)
    await expect(page.getByTestId('run-input')).toContainText('我的订单 123')
    await expect(page.getByTestId('run-output')).toContainText('我的订单 123')
    await expect(page.getByTestId('run-node-detail')).toBeVisible()

    await page.getByTestId(`run-node-${http}`).click()
    await expect(page.getByTestId('run-node-output')).toContainText('Mock HTTP 响应')
    await expect(page.getByTestId('run-logs')).toContainText('运行结束')

    // ---------- 下线：已发布时显示下线按钮 → 确认 → 回到草稿 ----------
    await page.goto('/workflows/1/edit')
    await expect(page.getByTestId('workflow-node-start_1')).toBeVisible()
    await expect(page.getByTestId('editor-offline')).toBeVisible()
    await page.getByTestId('editor-offline').click()
    await expect(page.getByText('下线后工作流回到草稿状态')).toBeVisible()
    await page.getByTestId('offline-confirm').click()
    await expect(page.getByText(/已下线工作流/).first()).toBeVisible()
    await expect(page.locator('header').getByText('草稿', { exact: true })).toBeVisible()
    await expect(page.getByTestId('editor-offline')).toHaveCount(0)

    // 版本历史保留 v1，但不再标注「当前线上」
    await page.getByTestId('editor-versions').click()
    await expect(page.getByTestId('version-item-1')).toBeVisible()
    await expect(page.getByTestId('version-item-1')).toContainText('v1')
    await expect(page.getByTestId('version-item-1')).not.toContainText('当前线上')
    await expect(page.getByTestId('version-item-1')).toHaveAttribute('data-current', 'false')
    await page.keyboard.press('Escape')
    await expect(page.getByTestId('version-history-dialog')).toHaveCount(0)

    // 已发布页不再出现该工作流
    await page.goto('/published')
    await expect(page.getByText('还没有已发布的工作流')).toBeVisible()
    await expect(page.getByTestId('published-card-1')).toHaveCount(0)
  })
})

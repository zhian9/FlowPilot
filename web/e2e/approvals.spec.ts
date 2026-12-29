import { expect, test, type Page } from '@playwright/test'

import {
  connectNodes,
  deleteEdgeByIndex,
  loginDemo,
  navTo,
  workflowNode,
} from './helpers'

async function addApprovalNode(page: Page): Promise<string> {
  const before = await page.evaluate(() =>
    [...document.querySelectorAll('[data-testid^="workflow-node-"]')].map((element) =>
      element.getAttribute('data-testid'),
    ),
  )
  await page.getByTestId('palette-human_approval').click()
  await expect(page.getByTestId('human-approval-title')).toBeVisible()
  const after = await page.evaluate(() =>
    [...document.querySelectorAll('[data-testid^="workflow-node-"]')].map((element) =>
      element.getAttribute('data-testid'),
    ),
  )
  const created = after.find((testId) => testId && !before.includes(testId))
  if (!created) throw new Error('未能确定新建的 human_approval 节点 ID')
  return created.replace('workflow-node-', '')
}

async function createApprovalWorkflow(
  page: Page,
  options: { name: string; title: string; description: string },
): Promise<string> {
  await navTo(page, '工作流', /\/workflows$/)
  await page.getByTestId('create-workflow').click()
  await page.locator('#create-workflow-name').fill(options.name)
  await page.locator('button[form=create-workflow-form]').click()
  await expect(page).toHaveURL(/\/workflows\/1\/edit$/)
  await expect(page.getByTestId('workflow-node-start_1')).toBeVisible()

  const approvalNodeId = await addApprovalNode(page)
  await deleteEdgeByIndex(page, 0)
  await connectNodes(page, 'start_1', 'out', approvalNodeId)
  await connectNodes(page, approvalNodeId, 'out', 'end_1')
  await expect(page.locator('.react-flow__edge')).toHaveCount(2)

  // end 输出引用审批意见（通过后可验证下游可取得审批输出）
  await workflowNode(page, 'end_1').click()
  await expect(page.getByTestId('end-output-value-0')).toBeVisible()
  await page
    .getByTestId('end-output-value-0')
    .fill(`{{ ${approvalNodeId}.approved }}|{{ ${approvalNodeId}.comment }}`)

  await workflowNode(page, approvalNodeId).click()
  await expect(page.getByTestId('human-approval-title')).toBeVisible()
  await page.getByTestId('human-approval-title').fill(options.title)
  await page.getByTestId('human-approval-description').fill(options.description)

  await page.getByTestId('editor-validate').click()
  await expect(page.getByTestId('validation-valid')).toBeVisible()
  return approvalNodeId
}

test.describe('人工审批节点与审批流', () => {
  test('调试运行进入待审批 → 审批页通过并填写意见 → 运行成功输出 approved/comment', async ({
    page,
  }) => {
    await loginDemo(page)
    const approvalNodeId = await createApprovalWorkflow(page, {
      name: '审批通过流程',
      title: '确认退款：{{ start_1.query }}',
      description: '用户问题：{{ start_1.query }}',
    })

    // 调试运行到达审批节点并保持运行中，调试面板展示审批卡片
    await page.getByTestId('editor-debug').click()
    await expect(page.getByTestId('debug-panel')).toBeVisible()
    await page.getByTestId('debug-run-input-query').fill('订单 123 退款')
    await page.getByTestId('debug-start').click()
    await expect(page.getByTestId('debug-run-id')).toBeVisible()
    await expect(page.getByTestId(`debug-node-${approvalNodeId}`)).toHaveAttribute(
      'data-status',
      'running',
    )
    const debugCard = page.locator('[data-testid^="debug-approval-card-"]').first()
    await expect(debugCard).toBeVisible({ timeout: 10_000 })
    await expect(debugCard).toContainText('确认退款：订单 123 退款')
    await expect(debugCard).toContainText('用户问题：订单 123 退款')
    await expect(page.getByTestId('debug-reset')).toHaveCount(0)

    // 到「审批」页处理待审批
    await page.goto('/approvals')
    await expect(page.getByTestId('approvals-filter-pending')).toHaveAttribute('aria-pressed', 'true')
    const item = page.locator('[data-testid^="approval-item-"]').first()
    await expect(item).toBeVisible()
    await expect(item).toHaveAttribute('data-status', 'pending')
    await expect(item).toContainText('审批通过流程')
    await expect(item).toContainText('确认退款：订单 123 退款')
    await expect(item).toContainText('用户问题：订单 123 退款')
    const approvalId = await item.getAttribute('data-approval-id')
    if (!approvalId) throw new Error('缺少审批 ID')

    await page.getByTestId(`approval-comment-${approvalId}`).fill('同意退款')
    await page.getByTestId(`approval-approve-${approvalId}`).click()
    await expect(page.getByText('没有待审批事项')).toBeVisible()

    // 运行详情：运行成功、节点输出 approved/comment
    await page.goto('/runs/1')
    await expect(page.getByTestId('run-error')).toHaveCount(0)
    await expect(page.locator('[data-run-status="succeeded"]').first()).toBeVisible({
      timeout: 10_000,
    })
    await expect(page.getByTestId('run-approval-section')).toHaveCount(0)
    await expect(page.getByTestId('run-output')).toContainText('同意退款')
    await page.getByTestId(`run-node-${approvalNodeId}`).click()
    await expect(page.getByTestId('run-node-output')).toContainText('"approved": true')
    await expect(page.getByTestId('run-node-output')).toContainText('"comment": "同意退款"')

    // 审批页「全部」可查到已通过记录
    await page.goto('/approvals')
    await page.getByTestId('approvals-filter-all').click()
    const allItem = page.locator(`[data-testid="approval-item-${approvalId}"]`)
    await expect(allItem).toBeVisible()
    await expect(allItem).toHaveAttribute('data-status', 'approved')
    await expect(allItem).toContainText('审批意见：同意退款')
  })

  test('运行详情拒绝审批 → 运行失败 APPROVAL_REJECTED 且审批记录 rejected', async ({ page }) => {
    await loginDemo(page)
    const approvalNodeId = await createApprovalWorkflow(page, {
      name: '审批拒绝流程',
      title: '确认高风险操作：{{ start_1.query }}',
      description: '请确认是否继续',
    })

    await page.getByTestId('editor-debug').click()
    await expect(page.getByTestId('debug-panel')).toBeVisible()
    await page.getByTestId('debug-run-input-query').fill('删除数据')
    await page.getByTestId('debug-start').click()
    await expect(page.getByTestId('debug-run-id')).toBeVisible()

    // 运行详情页展示待审批卡片
    await page.goto('/runs/1')
    const card = page.locator('[data-testid^="run-approval-card-"]').first()
    await expect(card).toBeVisible({ timeout: 10_000 })
    await expect(card).toContainText('确认高风险操作：删除数据')
    const approvalId = await card.getAttribute('data-approval-id')
    if (!approvalId) throw new Error('缺少审批 ID')

    await page.getByTestId(`run-approval-comment-${approvalId}`).fill('金额不符')
    await page.getByTestId(`run-approval-reject-${approvalId}`).click()
    await expect(page.getByTestId('run-error')).toContainText('APPROVAL_REJECTED', {
      timeout: 10_000,
    })
    await expect(page.getByTestId('run-approval-section')).toHaveCount(0)

    await page.getByTestId(`run-node-${approvalNodeId}`).click()
    await expect(page.getByTestId('run-node-detail')).toContainText('APPROVAL_REJECTED')
    await expect(page.getByTestId('run-node-detail')).toContainText('人工审批被拒绝：金额不符')

    // 审批页「全部」显示 rejected 记录与意见
    await page.goto('/approvals')
    await page.getByTestId('approvals-filter-all').click()
    const allItem = page.locator(`[data-testid="approval-item-${approvalId}"]`)
    await expect(allItem).toBeVisible()
    await expect(allItem).toHaveAttribute('data-status', 'rejected')
    await expect(allItem).toContainText('审批意见：金额不符')
  })
})

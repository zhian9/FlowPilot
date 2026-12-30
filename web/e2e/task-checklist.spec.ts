import { expect, test, type Page } from '@playwright/test'

import {
  connectNodes,
  deleteEdgeByIndex,
  loginDemo,
  logout,
  navTo,
  registerAccount,
  workflowNode,
} from './helpers'

const TASKS_CODE = [
  "var markdown = ['# 学习计划', '', '- 总览：按天完成任务'].join('\\n');",
  'return {',
  '  markdown: markdown,',
  '  tasks: [',
  "    { id: 'day1-t1', title: '阅读第一章', date: 'Day 1', detail: '完成笔记' },",
  "    { id: 'day1-t2', title: '完成练习', date: 'Day 1' },",
  "    { id: 'day2-t1', title: '复习总结', date: 'Day 2', detail: '整理错题' },",
  "    { id: 'anytime-t1', title: '随时回顾' }",
  '  ]',
  '};',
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

async function expectChecklistGroups(page: Page) {
  const checklist = page.getByTestId('task-checklist')
  await expect(checklist).toBeVisible()
  await expect(page.getByTestId('task-checklist-group-label-0')).toHaveText('Day 1')
  await expect(page.getByTestId('task-checklist-group-label-1')).toHaveText('Day 2')
  await expect(page.getByTestId('task-checklist-group-label-2')).toHaveText('未分组')
  await expect(checklist).toContainText('阅读第一章')
  await expect(checklist).toContainText('完成笔记')
}

test.describe('运行结果任务清单（每日任务勾选）', () => {
  test('调试/已发布/运行详情渲染清单与进度，勾选持久化、取消勾选，非触发者只读', async ({
    page,
  }) => {
    test.setTimeout(180_000)
    await loginDemo(page)
    await navTo(page, '工作流', /\/workflows$/)
    await page.getByTestId('create-workflow').click()
    await page.locator('#create-workflow-name').fill('每日任务清单流程')
    await page.locator('button[form=create-workflow-form]').click()
    await expect(page).toHaveURL(/\/workflows\/1\/edit$/)
    await expect(page.getByTestId('workflow-node-start_1')).toBeVisible()

    const codeNodeId = await addCodeNode(page)
    await deleteEdgeByIndex(page, 0)
    await connectNodes(page, 'start_1', 'out', codeNodeId)
    await connectNodes(page, codeNodeId, 'out', 'end_1')
    await expect(page.locator('.react-flow__edge')).toHaveCount(2)

    // end 输出：answer = markdown 文本，tasks = 任务数组
    await workflowNode(page, 'end_1').click()
    await page.getByTestId('end-output-name-0').fill('answer')
    await page
      .getByTestId('end-output-value-0')
      .fill(`{{ ${codeNodeId}.value.markdown }}`)
    await page.getByTestId('end-add-output').click()
    await expect(page.getByTestId('end-output-name-1')).toBeVisible()
    await page.getByTestId('end-output-name-1').fill('tasks')
    await page
      .getByTestId('end-output-value-1')
      .fill(`{{ ${codeNodeId}.value.tasks }}`)

    await workflowNode(page, codeNodeId).click()
    await page.getByTestId('code-input-picker-toggle').click()
    await page.getByTestId('variable-option-start_1.query').click()
    await page.getByTestId('code-code').fill(TASKS_CODE)

    await page.getByTestId('editor-validate').click()
    await expect(page.getByTestId('validation-valid')).toBeVisible()

    // ---------- 调试面板：渲染 Markdown + 任务清单 ----------
    await page.getByTestId('editor-debug').click()
    await expect(page.getByTestId('debug-panel')).toBeVisible()
    await page.getByTestId('debug-run-input-query').fill('开始学习')
    await page.getByTestId('debug-start').click()
    await expect(page.getByTestId('debug-reset')).toBeVisible({ timeout: 25_000 })

    const debugResult = page.getByTestId('debug-run-output')
    await expect(debugResult.locator('h1')).toHaveText('学习计划')
    await expect(debugResult.getByTestId('debug-run-output-complex')).toHaveCount(0)
    await expectChecklistGroups(page)
    await expect(page.getByTestId('task-checklist-progress')).toHaveText('已完成 0 / 4')
    await expect(page.getByTestId('task-checklist-readonly')).toHaveCount(0)

    const debugRunIdText = await page.getByTestId('debug-run-id').innerText()
    const debugRunId = Number(debugRunIdText.replace('#', '').trim())
    expect(debugRunId).toBeGreaterThan(0)

    // 勾选一项 → 进度更新
    const debugDay1 = page.getByTestId('task-checklist-checkbox-day1-t1')
    await debugDay1.check()
    await expect(page.getByTestId('task-checklist-progress')).toHaveText('已完成 1 / 4')
    await expect(debugDay1).toBeChecked()
    await expect(debugDay1).toBeEnabled()

    // ---------- 运行详情：旧勾选恢复、刷新保持、取消勾选 ----------
    await page.goto(`/runs/${debugRunId}`)
    await expect(page.getByTestId('run-output').locator('h1')).toHaveText('学习计划')
    await expectChecklistGroups(page)
    await expect(page.getByTestId('task-checklist-progress')).toHaveText('已完成 1 / 4')
    await expect(page.getByTestId('task-checklist-checkbox-day1-t1')).toBeChecked()

    const detailDay2 = page.getByTestId('task-checklist-checkbox-day2-t1')
    await detailDay2.check()
    await expect(page.getByTestId('task-checklist-progress')).toHaveText('已完成 2 / 4')
    await expect(detailDay2).toBeEnabled()

    await page.reload()
    await expect(page.getByTestId('run-output').locator('h1')).toHaveText('学习计划')
    await expect(page.getByTestId('task-checklist-progress')).toHaveText('已完成 2 / 4')
    await expect(page.getByTestId('task-checklist-checkbox-day1-t1')).toBeChecked()
    await expect(page.getByTestId('task-checklist-checkbox-day2-t1')).toBeChecked()

    const detailDay1 = page.getByTestId('task-checklist-checkbox-day1-t1')
    await detailDay1.uncheck()
    await expect(page.getByTestId('task-checklist-progress')).toHaveText('已完成 1 / 4')
    await expect(detailDay1).toBeEnabled()
    await page.reload()
    await expect(page.getByTestId('task-checklist-progress')).toHaveText('已完成 1 / 4')
    await expect(page.getByTestId('task-checklist-checkbox-day1-t1')).not.toBeChecked()
    await expect(page.getByTestId('task-checklist-checkbox-day2-t1')).toBeChecked()

    // 结果切换到原始 JSON 再切回，清单仍在
    await page.getByTestId('run-output-toggle-raw').click()
    await expect(page.getByTestId('run-output-raw')).toContainText('day1-t1')
    await page.getByTestId('run-output-toggle-rendered').click()
    await expect(page.getByTestId('task-checklist-progress')).toHaveText('已完成 1 / 4')

    // ---------- 发布后由另一用户运行：实时面板显示清单，可勾选 ----------
    await page.goto('/workflows/1/edit')
    await expect(page.getByTestId('workflow-node-start_1')).toBeVisible()
    await page.getByTestId('editor-publish').click()
    await expect(page.getByTestId('publish-changelog')).toBeVisible()
    await page.getByTestId('publish-changelog').fill('任务清单 E2E')
    await page.getByTestId('publish-confirm').click()
    await expect(page.getByText('已发布 v1').first()).toBeVisible()
    await page.getByTestId('editor-back').click()
    await expect(page).toHaveURL(/\/workflows$/)
    await logout(page)

    const viewerUsername = `viewer_${Date.now().toString(36)}`
    await registerAccount(page, viewerUsername)
    await navTo(page, '已发布', /\/published$/)
    await expect(page.getByTestId('published-card-1')).toBeVisible()
    await page.getByTestId('published-open-1').click()
    await expect(page).toHaveURL(/\/published\/1$/)

    await page.getByTestId('published-run-input-query').fill('查看者运行')
    await page.getByTestId('published-run-submit').click()
    await expect(
      page.locator('[data-testid="run-live-panel"][data-run-status="succeeded"]'),
    ).toBeVisible({ timeout: 25_000 })

    const liveResult = page.getByTestId('live-run-output')
    await expect(liveResult.locator('h1')).toHaveText('学习计划')
    await expectChecklistGroups(page)
    await expect(page.getByTestId('task-checklist-progress')).toHaveText('已完成 0 / 4')

    const liveRunIdText = await page.getByTestId('live-run-id').innerText()
    const viewerRunId = Number(liveRunIdText.replace('#', '').trim())
    expect(viewerRunId).toBeGreaterThan(0)

    // 触发者（查看者）在实时面板勾选
    const liveDay2 = page.getByTestId('task-checklist-checkbox-day2-t1')
    await liveDay2.check()
    await expect(page.getByTestId('task-checklist-progress')).toHaveText('已完成 1 / 4')
    await expect(liveDay2).toBeEnabled()

    // ---------- 工作流所有者查看他人触发的运行：清单只读但显示已有勾选 ----------
    await logout(page)
    await loginDemo(page)
    await page.goto(`/runs/${viewerRunId}`)
    await expect(page.getByTestId('run-output').locator('h1')).toHaveText('学习计划')
    await expectChecklistGroups(page)
    await expect(page.getByTestId('task-checklist-progress')).toHaveText('已完成 1 / 4')
    await expect(page.getByTestId('task-checklist-readonly')).toBeVisible()
    await expect(page.getByTestId('task-checklist-checkbox-day2-t1')).toBeChecked()
    await expect(page.getByTestId('task-checklist-checkbox-day2-t1')).toBeDisabled()
    await expect(page.getByTestId('task-checklist-checkbox-day1-t1')).toBeDisabled()
  })
})

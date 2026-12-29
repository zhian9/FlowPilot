import { expect, test } from '@playwright/test'

import { apiRequest, loginDemo, logout, registerAccount } from './helpers'

test.describe('访问控制', () => {
  test('未登录访问受保护路由重定向到登录页', async ({ page }) => {
    await page.goto('/workflows')
    await expect(page).toHaveURL(/\/login$/)
    await expect(page.locator('#login-username')).toBeVisible()
  })

  test('新用户看不到他人的运行记录与工作流', async ({ page }) => {
    await loginDemo(page)

    // demo 创建工作流并发起一次调试运行
    const created = await apiRequest(page, 'POST', '/api/v1/workflows', { name: '私有工作流' })
    expect(created.status).toBe(201)
    const workflowId = (created.body as { data: { id: number } }).data.id
    const run = await apiRequest(page, 'POST', `/api/v1/workflows/${workflowId}/runs`, {
      mode: 'debug',
      input: { query: 'hello' },
    })
    expect(run.status).toBe(202)
    const runId = (run.body as { data: { id: number } }).data.id

    await logout(page)
    await registerAccount(page, 'bob_e2e')

    // 直接访问他人的运行详情 → 40401 错误页
    await page.goto(`/runs/${runId}`)
    await expect(page.getByText('运行不存在').first()).toBeVisible()

    // 直接访问他人的编辑器 → 无法打开
    await page.goto(`/workflows/${workflowId}/edit`)
    await expect(page.getByText('无法打开工作流')).toBeVisible()

    // 运行记录列表为空（看不到他人运行）
    await page.goto('/runs')
    await expect(page).toHaveURL(/\/runs$/)
    await expect(page.getByText('还没有运行记录')).toBeVisible()
  })
})

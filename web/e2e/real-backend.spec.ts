import path from 'node:path'

import { expect, test, type Page } from '@playwright/test'

import { apiRequest, navTo } from './helpers'

/**
 * 真实后端回归（VITE_USE_MOCK=false）：
 *   E2E_REAL=1 PLAYWRIGHT_CHANNEL=chrome pnpm test:e2e
 *
 * 前置条件：真实后端运行在 http://localhost:8080（/readyz 200），本机无需真实 LLM / Embedding API Key
 * （模型连通性测试与知识库文档处理预期失败并展示可读错误文案；检索测试预期 50301）。
 * 未设置 E2E_REAL=1 时整个文件自动 skip，不影响默认的 Mock E2E。
 *
 * 说明：每次运行会创建唯一用户（rb_a_* / rb_b_*）与唯一命名的资源；结束时清理工作流、知识库、embedding 模型。
 */

const ENABLED = process.env.E2E_REAL === '1'
test.skip(!ENABLED, '真实后端回归需设置 E2E_REAL=1（并确保后端运行在 http://localhost:8080）')

const suffix = `${Date.now().toString(36)}${Math.floor(Math.random() * 900 + 100)}`
const USER_A = `rb_a_${suffix}`.slice(0, 30)
const USER_B = `rb_b_${suffix}`.slice(0, 30)
const PASSWORD = 'secret123'
const WORKFLOW_NAME = `Real 默认流程 ${suffix}`
const KB_NAME = `Real 知识库 ${suffix}`
const FIXTURE = path.resolve(process.cwd(), 'e2e/fixtures/refund-policy.md')

const state = {
  embeddingModelId: 0,
  workflowId: 0,
  debugRunId: 0,
  kbId: 0,
}

async function loginAs(page: Page, username: string, password = PASSWORD): Promise<void> {
  await page.goto('/login')
  await page.fill('#login-username', username)
  await page.fill('#login-password', password)
  await page.click('button[type=submit]')
  await expect(page).toHaveURL(/\/workflows$/)
}

async function logoutUi(page: Page): Promise<void> {
  await page.getByRole('button', { name: '退出登录' }).click()
  await expect(page).toHaveURL(/\/login$/)
}

async function registerUi(page: Page, username: string): Promise<void> {
  await page.goto('/register')
  await page.fill('#register-username', username)
  await page.fill('#register-password', PASSWORD)
  await page.fill('#register-confirm-password', PASSWORD)
  await page.click('button[type=submit]')
  await expect(page).toHaveURL(/\/workflows$/)
}

test.describe.configure({ mode: 'serial' })

test.describe('真实后端回归（VITE_USE_MOCK=false）', () => {
  test('a) 注册 → 自动登录 → 刷新保持 → 退出 → 错误密码 40101 → 重新登录', async ({ page }) => {
    test.setTimeout(90_000)

    await registerUi(page, USER_A)
    await expect(page.getByText(`@${USER_A}`)).toBeVisible()

    // 刷新后登录态保持（Token 存 localStorage，/users/me 校验）
    await page.reload()
    await expect(page.getByText(`@${USER_A}`)).toBeVisible()

    // 退出 → 错误密码 40101 文案
    await logoutUi(page)
    await page.fill('#login-username', USER_A)
    await page.fill('#login-password', 'wrong-password')
    await page.click('button[type=submit]')
    await expect(page.getByText('用户名或密码错误')).toBeVisible()

    // 正确密码重新登录
    await page.fill('#login-password', PASSWORD)
    await page.click('button[type=submit]')
    await expect(page).toHaveURL(/\/workflows$/)
    await expect(page.getByText(`@${USER_A}`)).toBeVisible()
  })

  test('b) 模型配置：创建 chat/embedding、掩码且无明文、测试 ok=false 文案、编辑留空不改 Key、删除', async ({
    page,
  }) => {
    test.setTimeout(150_000)
    await loginAs(page, USER_A)
    await navTo(page, '模型配置', /\/models$/)

    // ---------- chat（deepseek + 真实格式假 Key） ----------
    await page.getByTestId('add-model-config').click()
    await expect(page.locator('#model-config-name')).toBeVisible()
    await page.fill('#model-config-name', 'Real 对话')
    await page.fill('#model-config-model', 'deepseek-chat')
    await page.fill('#model-config-api-key', 'sk-real-fake-chat-abcd')
    await page.locator('#model-config-default').click()
    await page.locator('button[form=model-config-form]').click()

    const chatRow = page.locator('tbody tr').filter({ hasText: 'Real 对话' })
    await expect(chatRow).toBeVisible()
    await expect(chatRow.getByText('sk-****abcd')).toBeVisible()
    await expect(page.getByText('sk-real-fake-chat-abcd')).toHaveCount(0)
    const storageDump = await page.evaluate(() => JSON.stringify({ ...localStorage }))
    expect(storageDump).not.toContain('sk-real-fake-chat-abcd')

    // 连通性测试：真实调用失败 → HTTP 200 + ok=false → 行内展示「失败：{error} · {latencyMs}ms」
    await chatRow.locator('[data-testid^="model-test-"]').click()
    await expect(chatRow.getByText(/失败：/)).toBeVisible({ timeout: 40_000 })
    const chatTestText = await chatRow.innerText()
    expect(chatTestText).toMatch(/失败：.+/)
    await expect(chatRow).toBeVisible() // 页面未崩溃

    // ---------- embedding（openai_compatible + 不可达端口，测试快速失败） ----------
    await page.getByTestId('add-model-config').click()
    await expect(page.locator('#model-config-name')).toBeVisible()
    await page.selectOption('#model-config-kind', 'embedding')
    await page.fill('#model-config-name', 'Real 向量')
    await page.fill('#model-config-model', 'bge-m3')
    await page.fill('#model-config-base-url', 'http://127.0.0.1:9/v1')
    await page.fill('#model-config-api-key', 'sk-real-fake-embed-wxyz')
    await page.fill('#model-config-dimensions', '1024')
    await page.locator('button[form=model-config-form]').click()

    const embedRow = page.locator('tbody tr').filter({ hasText: 'Real 向量' })
    await expect(embedRow).toBeVisible()
    await expect(embedRow.getByText('sk-****wxyz')).toBeVisible()
    await expect(page.getByText('sk-real-fake-embed-wxyz')).toHaveCount(0)

    // 记录 embedding 模型 ID（后续知识库用例使用）
    const editTestId = await embedRow.locator('[data-testid^="model-edit-"]').getAttribute('data-testid')
    state.embeddingModelId = Number((editTestId ?? '').replace('model-edit-', ''))
    expect(state.embeddingModelId).toBeGreaterThan(0)

    await embedRow.locator('[data-testid^="model-test-"]').click()
    await expect(embedRow.getByText(/失败：/)).toBeVisible({ timeout: 30_000 })

    // ---------- 编辑 chat：API Key 留空表示不修改 ----------
    await chatRow.locator('[data-testid^="model-edit-"]').click()
    await expect(page.locator('#model-config-api-key')).toHaveAttribute('placeholder', 'sk-****abcd')
    await page.fill('#model-config-name', 'Real 对话（改）')
    await page.locator('button[form=model-config-form]').click()
    const renamedRow = page.locator('tbody tr').filter({ hasText: 'Real 对话（改）' })
    await expect(renamedRow).toBeVisible()
    await expect(renamedRow.getByText('sk-****abcd')).toBeVisible()

    // ---------- 删除 chat 配置 ----------
    await renamedRow.locator('[data-testid^="model-delete-"]').click()
    await page.getByTestId('delete-model-config-confirm').click()
    await expect(renamedRow).toHaveCount(0)
  })

  test('c) 工作流：校验 → 保存(revision 递增) → 真实 SSE 调试 → 运行记录/详情 → 发布 v1 → 版本历史 → 已发布运行', async ({
    page,
  }) => {
    test.setTimeout(240_000)
    await loginAs(page, USER_A)
    await navTo(page, '工作流', /\/workflows$/)

    // ---------- 创建工作流 → 编辑器默认定义 ----------
    await page.getByTestId('create-workflow').click()
    await page.locator('#create-workflow-name').fill(WORKFLOW_NAME)
    await page.locator('button[form=create-workflow-form]').click()
    await expect(page).toHaveURL(/\/workflows\/\d+\/edit$/)
    state.workflowId = Number(/\/workflows\/(\d+)\/edit/.exec(page.url())?.[1] ?? 0)
    expect(state.workflowId).toBeGreaterThan(0)
    await expect(page.getByTestId('workflow-node-start_1')).toBeVisible()
    await expect(page.getByTestId('workflow-node-end_1')).toBeVisible()

    // 默认定义校验通过（真实校验器）
    await page.getByTestId('editor-validate').click()
    await expect(page.getByTestId('validation-valid')).toBeVisible()

    // 保存：revision 递增
    const header = page.locator('header').first()
    const revBeforeMatch = /[^A-Za-z0-9_]r([0-9]+)(?![0-9])/.exec(await header.innerText())
    const revBefore = revBeforeMatch ? Number(revBeforeMatch[1]) : 0
    expect(revBefore).toBeGreaterThan(0)
    await page.getByTestId('editor-save').click()
    await expect(page.getByTestId('editor-save-status')).toContainText('已保存')
    await expect(header).toContainText(`r${revBefore + 1}`)

    // ---------- 调试运行：真实 SSE（经 Vite 代理，带 Authorization） ----------
    await page.getByTestId('editor-debug').click()
    await expect(page.getByTestId('debug-panel')).toBeVisible()
    await page.getByTestId('debug-run-input-query').fill('真实后端测试')
    const sseResponsePromise = page.waitForResponse(
      (response) => /\/api\/v1\/runs\/\d+\/events$/.test(response.url()),
      { timeout: 20_000 },
    )
    await page.getByTestId('debug-start').click()
    const sseResponse = await sseResponsePromise
    expect(sseResponse.status()).toBe(200)
    expect(sseResponse.headers()['content-type'] ?? '').toContain('text/event-stream')
    expect(sseResponse.request().headers()['authorization'] ?? '').toMatch(/^Bearer /)

    await expect(page.getByTestId('debug-run-id')).toBeVisible()
    await expect(page.getByTestId('debug-reset')).toBeVisible({ timeout: 30_000 })
    await expect(page.getByTestId('debug-node-start_1')).toHaveAttribute('data-status', 'succeeded')
    await expect(page.getByTestId('debug-node-end_1')).toHaveAttribute('data-status', 'succeeded')
    await expect(page.getByTestId('node-status-end_1')).toHaveAttribute('data-status', 'succeeded')
    await expect(page.getByTestId('debug-run-output')).toContainText('真实后端测试')
    const connection = await page.getByTestId('debug-connection').getAttribute('data-connection')
    expect(['sse', 'polling', 'closed']).toContain(connection)

    await page.getByTestId('debug-close').click()
    await expect(page.getByTestId('debug-panel')).toHaveCount(0)

    // 编辑器为全屏布局（无侧边导航）：先返回工作流列表再进入运行记录
    await page.getByTestId('editor-back').click()
    await expect(page).toHaveURL(/\/workflows$/)

    // ---------- 运行记录列表 / 详情 ----------
    await navTo(page, '运行记录', /\/runs$/)
    const debugRow = page
      .locator('tbody tr')
      .filter({ hasText: '调试运行' })
      .filter({ hasText: WORKFLOW_NAME })
    await expect(debugRow).toBeVisible()
    await expect(debugRow).toContainText('成功')
    await debugRow.locator('[data-testid^="run-link-"]').click()
    await expect(page).toHaveURL(/\/runs\/\d+$/)
    state.debugRunId = Number(/\/runs\/(\d+)$/.exec(page.url())?.[1] ?? 0)
    expect(state.debugRunId).toBeGreaterThan(0)

    await expect(page.getByTestId('run-input')).toContainText('真实后端测试')
    await expect(page.getByTestId('run-output')).toContainText('真实后端测试')
    await page.getByTestId('run-node-end_1').click()
    await expect(page.getByTestId('run-node-detail')).toBeVisible()
    await expect(page.getByTestId('run-node-output')).toContainText('真实后端测试')
    await expect(page.locator('section[aria-label="运行日志"]')).toBeVisible()

    // ---------- 发布 v1 → 版本历史 ----------
    await page.goto(`/workflows/${state.workflowId}/edit`)
    await expect(page.getByTestId('workflow-node-start_1')).toBeVisible()
    await page.getByTestId('editor-publish').click()
    await expect(page.getByTestId('publish-changelog')).toBeVisible()
    await page.getByTestId('publish-changelog').fill('真实回归 v1')
    await page.getByTestId('publish-confirm').click()
    await expect(page.getByText('已发布 v1').first()).toBeVisible()
    await expect(page.locator('header').first().getByText('已发布', { exact: true })).toBeVisible()

    await page.getByTestId('editor-versions').click()
    const versionDialog = page.getByTestId('version-history-dialog')
    await expect(versionDialog).toBeVisible()
    const v1Item = page.getByTestId('version-item-1')
    await expect(v1Item).toContainText('v1')
    await expect(v1Item).toContainText('当前线上')
    await expect(v1Item).toContainText('真实回归 v1')
    await expect(page.getByTestId('version-definition')).toContainText('"schemaVersion": 1')
    await expect(page.getByTestId('version-definition')).toContainText('start_1')
    await versionDialog.getByRole('button', { name: '关闭' }).click()
    await expect(versionDialog).toHaveCount(0)

    // ---------- 已发布页运行（同一所有者） ----------
    await page.getByTestId('editor-back').click()
    await expect(page).toHaveURL(/\/workflows$/)
    await navTo(page, '已发布', /\/published$/)
    await page.getByTestId('published-search-input').fill(WORKFLOW_NAME)
    await page.getByTestId('published-search-submit').click()
    await expect(page.getByRole('link', { name: WORKFLOW_NAME })).toBeVisible()
    await page.getByRole('link', { name: WORKFLOW_NAME }).click()
    await expect(page).toHaveURL(new RegExp(`/published/${state.workflowId}$`))

    await page.getByTestId('published-run-input-query').fill('已发布真实运行')
    await page.getByTestId('published-run-submit').click()
    await expect(page.getByTestId('run-live-panel')).toBeVisible()
    await expect(
      page.locator('[data-testid="run-live-panel"][data-run-status="succeeded"]'),
    ).toBeVisible({ timeout: 30_000 })
    await expect(page.getByTestId('live-node-list')).toContainText('成功')
    await expect(page.getByTestId('live-run-output')).toContainText('已发布真实运行')
  })

  test('d) 跨用户权限：第二用户 404；已发布可运行且只见自己的运行；所有者下线后已发布页不可见', async ({
    page,
  }) => {
    test.setTimeout(240_000)

    // ---------- 第二用户注册 ----------
    await registerUi(page, USER_B)
    await expect(page.getByText(`@${USER_B}`)).toBeVisible()

    // 无法访问他人编辑器（40401）
    await page.goto(`/workflows/${state.workflowId}/edit`)
    await expect(page.getByText('无法打开工作流')).toBeVisible()
    // 无法访问他人调试运行（40401）
    await page.goto(`/runs/${state.debugRunId}`)
    await expect(page.getByText('运行不存在').first()).toBeVisible()

    // ---------- 已发布工作流对第二用户可运行 ----------
    await navTo(page, '已发布', /\/published$/)
    await page.getByTestId('published-search-input').fill(WORKFLOW_NAME)
    await page.getByTestId('published-search-submit').click()
    await expect(page.getByRole('link', { name: WORKFLOW_NAME })).toBeVisible()
    await page.getByRole('link', { name: WORKFLOW_NAME }).click()
    await expect(page).toHaveURL(new RegExp(`/published/${state.workflowId}$`))

    await page.getByTestId('published-run-input-query').fill('B 用户真实运行')
    await page.getByTestId('published-run-submit').click()
    await expect(
      page.locator('[data-testid="run-live-panel"][data-run-status="succeeded"]'),
    ).toBeVisible({ timeout: 30_000 })
    await expect(page.getByTestId('live-run-output')).toContainText('B 用户真实运行')

    // 第二用户只看到自己触发的运行（看不到所有者调试/发布运行）
    await navTo(page, '运行记录', /\/runs$/)
    await expect(page.locator('tbody tr')).toHaveCount(1)
    await expect(page.locator('tbody tr').first()).toContainText(WORKFLOW_NAME)
    await expect(page.locator('tbody tr').first()).toContainText('发布运行')

    // ---------- 所有者下线 → 已发布页不可见 ----------
    await logoutUi(page)
    await loginAs(page, USER_A)
    await page.goto(`/workflows/${state.workflowId}/edit`)
    await expect(page.getByTestId('workflow-node-start_1')).toBeVisible()
    await expect(page.getByTestId('editor-offline')).toBeVisible()
    await page.getByTestId('editor-offline').click()
    await expect(page.getByText('下线后工作流回到草稿状态')).toBeVisible()
    await page.getByTestId('offline-confirm').click()
    await expect(page.getByText(/已下线工作流/).first()).toBeVisible()
    await expect(page.locator('header').first().getByText('草稿', { exact: true })).toBeVisible()
    await expect(page.getByTestId('editor-offline')).toHaveCount(0)

    // 已发布页搜索不到该工作流
    await page.goto('/published')
    await page.getByTestId('published-search-input').fill(WORKFLOW_NAME)
    await page.getByTestId('published-search-submit').click()
    await expect(page.getByText('没有找到匹配的已发布工作流')).toBeVisible()

    // 已发布详情直接访问返回 404 错误页
    await page.goto(`/published/${state.workflowId}`)
    await expect(page.getByText('无法打开工作流')).toBeVisible()
  })

  test('e) 知识库：创建 → 上传 md 处理失败（无有效 Embedding Key）→ 检索 50301 文案 → 删除文档/知识库', async ({
    page,
  }) => {
    test.setTimeout(180_000)
    await loginAs(page, USER_A)
    await navTo(page, '知识库', /\/knowledge$/)

    // ---------- 创建知识库（选择 embedding 配置，真实 Qdrant 集合创建） ----------
    await page.getByTestId('create-knowledge-base').click()
    await page.getByTestId('kb-form-name').fill(KB_NAME)
    await expect
      .poll(async () => {
        return page.evaluate(() => {
          const select = document.querySelector<HTMLSelectElement>('[data-testid="kb-form-embedding"]')
          return select && !select.disabled ? select.options.length : 0
        })
      })
      .toBeGreaterThanOrEqual(2)
    await page.getByTestId('kb-form-embedding').selectOption(String(state.embeddingModelId))
    await page.getByTestId('kb-form-submit').click()
    await expect(page).toHaveURL(/\/knowledge\/\d+$/)
    state.kbId = Number(/\/knowledge\/(\d+)$/.exec(page.url())?.[1] ?? 0)
    expect(state.kbId).toBeGreaterThan(0)

    // ---------- 上传 .md → 真实处理因 Embedding 不可用最终 failed ----------
    await page.getByTestId('open-upload-document').click()
    await page.getByTestId('document-file-input').setInputFiles(FIXTURE)
    await page.getByTestId('document-upload-submit').click()

    const row = page
      .locator('tbody tr[data-testid^="document-row-"]')
      .filter({ hasText: 'refund-policy' })
    await expect(row).toBeVisible()
    await expect(row).toHaveAttribute('data-status', 'failed', { timeout: 45_000 })
    await expect(row).toContainText('处理失败')
    const errorBox = row.locator('[data-testid^="document-error-"]')
    await expect(errorBox).toBeVisible()
    expect((await errorBox.innerText()).trim().length).toBeGreaterThan(0)
    await expect(row.locator('[data-testid^="document-reprocess-"]')).toBeVisible()

    // ---------- 检索测试 → 50301 错误文案 ----------
    await page.getByTestId('search-query').fill('退款')
    await page.getByTestId('search-submit').click()
    const searchError = page.getByTestId('search-error')
    await expect(searchError).toBeVisible({ timeout: 30_000 })
    expect((await searchError.innerText()).trim().length).toBeGreaterThan(0)

    // ---------- 删除文档 → 删除知识库 ----------
    await row.locator('[data-testid^="document-delete-"]').click()
    await page.getByTestId('delete-document-confirm').click()
    await expect(page.getByText(/已删除文档/).first()).toBeVisible()
    await expect(row).toHaveCount(0)
    await expect(page.getByText('还没有文档')).toBeVisible()

    await page.getByTestId('kb-detail-back').click()
    await expect(page).toHaveURL(/\/knowledge$/)
    const kbCard = page.getByTestId(`kb-card-${state.kbId}`)
    await expect(kbCard).toBeVisible()
    await kbCard.locator('[data-testid^="kb-delete-"]').click()
    await page.getByTestId('delete-kb-confirm').click()
    await expect(page.getByText(/已删除知识库/).first()).toBeVisible()
    await expect(kbCard).toHaveCount(0)

    // ---------- 清理：删除 embedding 模型与工作流（均为当前用户自己的资源） ----------
    const removedModel = await apiRequest(page, 'DELETE', `/api/v1/model-configs/${state.embeddingModelId}`)
    expect(removedModel.status).toBe(200)
    const removedWorkflow = await apiRequest(page, 'DELETE', `/api/v1/workflows/${state.workflowId}`)
    expect(removedWorkflow.status).toBe(200)
  })
})

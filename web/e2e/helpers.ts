import { expect, type Locator, type Page } from '@playwright/test'

/** 使用 Mock 预置演示账号登录。 */
export async function loginDemo(page: Page): Promise<void> {
  await page.goto('/login')
  await page.fill('#login-username', 'demo')
  await page.fill('#login-password', 'demo1234')
  await page.click('button[type=submit]')
  await expect(page).toHaveURL(/\/workflows$/)
}

/** 通过注册页创建新账号（注册成功后自动登录进入工作流列表）。 */
export async function registerAccount(
  page: Page,
  username: string,
  password = 'secret123',
): Promise<void> {
  await page.goto('/register')
  await page.fill('#register-username', username)
  await page.fill('#register-password', password)
  await page.fill('#register-confirm-password', password)
  await page.click('button[type=submit]')
  await expect(page).toHaveURL(/\/workflows$/)
}

export async function logout(page: Page): Promise<void> {
  await page.getByRole('button', { name: '退出登录' }).click()
  await expect(page).toHaveURL(/\/login$/)
}

export async function navTo(page: Page, label: string, urlPattern: RegExp): Promise<void> {
  await page.getByRole('link', { name: label, exact: true }).click()
  await expect(page).toHaveURL(urlPattern)
}

interface ApiResult {
  status: number
  body: unknown
}

/** 在页面上下文中调用 Mock 接口（携带当前登录用户的 Access Token）。 */
export async function apiRequest(
  page: Page,
  method: 'GET' | 'POST' | 'PATCH' | 'DELETE',
  path: string,
  data?: unknown,
): Promise<ApiResult> {
  return page.evaluate(
    async ({ method, path, data }) => {
      const token = window.localStorage.getItem('flowpilot.accessToken')
      const headers: Record<string, string> = {
        Authorization: `Bearer ${token ?? ''}`,
        'X-Client': 'web',
      }
      if (data !== undefined) headers['Content-Type'] = 'application/json'
      const response = await fetch(path, {
        method,
        headers,
        body: data === undefined ? undefined : JSON.stringify(data),
      })
      let body: unknown = null
      try {
        body = await response.json()
      } catch {
        body = null
      }
      return { status: response.status, body }
    },
    { method, path, data },
  )
}

/** 创建 chat 模型配置（供需要 llm 节点的用例快速准备数据）。 */
export async function createChatModelViaApi(page: Page, name = 'E2E 对话模型'): Promise<number> {
  const result = await apiRequest(page, 'POST', '/api/v1/model-configs', {
    name,
    kind: 'chat',
    provider: 'deepseek',
    model: 'deepseek-chat',
    apiKey: 'sk-e2e-chat-12345678',
  })
  expect(result.status).toBe(201)
  return (result.body as { data: { id: number } }).data.id
}

/** 创建 embedding 模型配置（供知识库用例快速准备数据）。 */
export async function createEmbeddingModelViaApi(
  page: Page,
  name = 'E2E 向量模型',
): Promise<number> {
  const result = await apiRequest(page, 'POST', '/api/v1/model-configs', {
    name,
    kind: 'embedding',
    provider: 'openai_compatible',
    baseUrl: 'https://api.example.com/v1',
    model: 'bge-m3',
    apiKey: 'sk-e2e-embed-12345678',
    dimensions: 1024,
  })
  expect(result.status).toBe(201)
  return (result.body as { data: { id: number } }).data.id
}

// ---------------------------------------------------------------------------
// 编辑器辅助
// ---------------------------------------------------------------------------

export function workflowNode(page: Page, nodeId: string): Locator {
  return page.getByTestId(`workflow-node-${nodeId}`)
}

export function canvasNode(page: Page, nodeId: string): Locator {
  return page.locator(`.react-flow__node[data-id="${nodeId}"]`)
}

export async function listNodeIds(page: Page, prefix?: string): Promise<string[]> {
  return page.evaluate((prefix) => {
    return [...document.querySelectorAll('[data-testid^="workflow-node-"]')]
      .map((element) => element.getAttribute('data-testid')?.replace('workflow-node-', '') ?? '')
      .filter((id) => (prefix ? id.startsWith(prefix) : true))
  }, prefix ?? null)
}

export async function fitView(page: Page): Promise<void> {
  const button = page.locator('.react-flow__controls-fitview')
  if ((await button.count()) > 0) {
    await button.click()
    await page.waitForTimeout(400)
  }
}

/** 从出边 handle 拖拽到目标节点入边 handle 建立连线。 */
export async function connectNodes(
  page: Page,
  sourceId: string,
  sourceHandle: string,
  targetId: string,
): Promise<void> {
  await fitView(page)
  const source = page.locator(
    `.react-flow__handle.source[data-nodeid="${sourceId}"][data-handleid="${sourceHandle}"]`,
  )
  const target = page.locator(`.react-flow__handle.target[data-nodeid="${targetId}"]`)
  const sourceBox = await source.boundingBox()
  const targetBox = await target.boundingBox()
  if (!sourceBox || !targetBox) {
    throw new Error(`连线端点不可见：${sourceId}.${sourceHandle} → ${targetId}`)
  }
  const sx = sourceBox.x + sourceBox.width / 2
  const sy = sourceBox.y + sourceBox.height / 2
  const tx = targetBox.x + targetBox.width / 2
  const ty = targetBox.y + targetBox.height / 2
  await page.mouse.move(sx, sy)
  await page.mouse.down()
  // 先朝目标方向移动一小段再拖到目标 handle：避免指针经过画布边缘触发 React Flow 的连接自动平移（autoPanOnConnect）
  await page.mouse.move(sx + (tx - sx) * 0.1, sy + (ty - sy) * 0.1, { steps: 4 })
  await page.mouse.move(tx, ty, { steps: 16 })
  await page.waitForTimeout(120)
  await page.mouse.up()
  await page.waitForTimeout(300)
}

/** 选中并删除第 index 条边（点击边路径 → 右侧面板「删除连线」）。 */
export async function deleteEdgeByIndex(page: Page, index = 0): Promise<void> {
  await fitView(page)
  const before = await page.locator('.react-flow__edge').count()
  const path = page.locator('.react-flow__edge-path').nth(index)
  if ((await path.count()) > 0) {
    await path.click({ force: true })
    await page.waitForTimeout(250)
  }
  if ((await page.getByTestId('editor-delete-edge').count()) === 0) {
    const interaction = page.locator('.react-flow__edge-interaction').nth(index)
    if ((await interaction.count()) > 0) {
      const box = await interaction.boundingBox()
      if (box) {
        await page.mouse.click(box.x + box.width / 2, box.y + box.height / 2)
        await page.waitForTimeout(250)
      }
    }
  }
  await page.getByTestId('editor-delete-edge').click()
  await page.waitForTimeout(200)
  await expect(page.locator('.react-flow__edge')).toHaveCount(before - 1)
}

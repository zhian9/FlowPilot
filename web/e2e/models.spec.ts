import { expect, test } from '@playwright/test'

import { loginDemo, navTo } from './helpers'

test.describe('模型配置', () => {
  test('创建 chat + embedding 模型配置、连通性测试与密钥掩码', async ({ page }) => {
    await loginDemo(page)
    await navTo(page, '模型配置', /\/models$/)
    await expect(page.getByText('还没有模型配置')).toBeVisible()

    // ---------- chat ----------
    await page.getByTestId('add-model-config').click()
    await expect(page.locator('#model-config-name')).toBeVisible()
    await page.fill('#model-config-name', 'DeepSeek 对话')
    await page.fill('#model-config-model', 'deepseek-chat')
    await page.fill('#model-config-api-key', 'sk-e2e-chat-abcd')
    await page.locator('#model-config-default').click()
    await page.locator('button[form=model-config-form]').click()

    const chatRow = page.locator('tbody tr').filter({ hasText: 'DeepSeek 对话' })
    await expect(chatRow).toBeVisible()
    await expect(chatRow.getByText('sk-****abcd')).toBeVisible()
    await expect(chatRow.getByText('默认')).toBeVisible()
    await expect(page.getByText('sk-e2e-chat-abcd')).toHaveCount(0)

    await chatRow.locator('[data-testid^="model-test-"]').click()
    await expect(chatRow.getByText('连接正常')).toBeVisible()

    // ---------- opencode_go：baseUrl 留空时前端补默认地址 ----------
    await page.getByTestId('add-model-config').click()
    await expect(page.locator('#model-config-name')).toBeVisible()
    await page.selectOption('#model-config-provider', 'opencode_go')
    await expect(
      page.getByText('可留空，默认使用 https://opencode.ai/inference/go/openai/v1'),
    ).toBeVisible()
    await page.fill('#model-config-name', 'OpenCode Go 对话')
    await page.fill('#model-config-model', 'deepseek-v4.1-flash')
    await page.fill('#model-config-api-key', 'sk-e2e-opencode-efgh')
    await page.locator('button[form=model-config-form]').click()

    const opencodeRow = page.locator('tbody tr').filter({ hasText: 'OpenCode Go 对话' })
    await expect(opencodeRow).toBeVisible()
    await expect(opencodeRow.getByText('OpenCode Go', { exact: true })).toBeVisible()
    await expect(opencodeRow.getByText('https://opencode.ai/inference/go/openai/v1')).toBeVisible()

    // ---------- embedding ----------
    await page.getByTestId('add-model-config').click()
    await expect(page.locator('#model-config-name')).toBeVisible()
    await page.selectOption('#model-config-kind', 'embedding')
    await expect(page.locator('#model-config-provider')).toBeEnabled()
    await expect(page.locator('#model-config-provider')).toHaveValue('openai_compatible')
    await page.fill('#model-config-name', 'BGE-M3 向量')
    await page.fill('#model-config-model', 'BAAI/bge-m3')
    await page.fill('#model-config-base-url', 'https://api.siliconflow.cn/v1')
    await page.fill('#model-config-api-key', 'sk-e2e-embed-wxyz')
    await page.fill('#model-config-dimensions', '1024')
    await page.locator('button[form=model-config-form]').click()

    const embedRow = page.locator('tbody tr').filter({ hasText: 'BGE-M3 向量' })
    await expect(embedRow).toBeVisible()
    await expect(embedRow.getByText('sk-****wxyz')).toBeVisible()
    await expect(embedRow.getByText('1024')).toBeVisible()
    await expect(page.getByText('sk-e2e-embed-wxyz')).toHaveCount(0)

    // 按类型筛选
    await page.getByTestId('model-filter-embedding').click()
    await expect(embedRow).toBeVisible()
    await expect(chatRow).toHaveCount(0)
    await page.getByTestId('model-filter-chat').click()
    await expect(chatRow).toBeVisible()
    await expect(embedRow).toHaveCount(0)
    await page.getByTestId('model-filter-all').click()
    await expect(chatRow).toBeVisible()
    await expect(embedRow).toBeVisible()

    // embedding 连通性测试
    await embedRow.locator('[data-testid^="model-test-"]').click()
    await expect(embedRow.getByText('连接正常')).toBeVisible()
  })
})

import path from 'node:path'

import { expect, test } from '@playwright/test'

import { createEmbeddingModelViaApi, loginDemo, navTo } from './helpers'

test.describe('知识库', () => {
  test('创建知识库 → 上传 md 并轮询到 ready → 检索测试命中 → 删除文档', async ({ page }) => {
    await loginDemo(page)
    await createEmbeddingModelViaApi(page)
    await navTo(page, '知识库', /\/knowledge$/)
    await expect(page.getByText('还没有知识库')).toBeVisible()

    // 创建知识库
    await page.getByTestId('create-knowledge-base').click()
    await expect(page.getByTestId('kb-form-name')).toBeVisible()
    await page.getByTestId('kb-form-name').fill('售后政策')
    await page.getByTestId('kb-form-description').fill('退款与售后说明')
    await expect
      .poll(async () => {
        return page.evaluate(() => {
          const select = document.querySelector<HTMLSelectElement>('[data-testid="kb-form-embedding"]')
          return select && !select.disabled ? select.options.length : 0
        })
      })
      .toBeGreaterThanOrEqual(2)
    await page.getByTestId('kb-form-embedding').selectOption({ index: 1 })
    await page.getByTestId('kb-form-submit').click()

    await expect(page).toHaveURL(/\/knowledge\/1$/)
    await expect(page.getByRole('heading', { name: '售后政策' })).toBeVisible()

    // 上传 md
    await page.getByTestId('open-upload-document').click()
    await page
      .getByTestId('document-file-input')
      .setInputFiles(path.resolve(process.cwd(), 'e2e/fixtures/refund-policy.md'))
    await page.getByTestId('document-upload-submit').click()

    const row = page.locator('tbody tr[data-testid^="document-row-"]').filter({ hasText: 'refund-policy' })
    await expect(row).toBeVisible()
    await expect(row).toHaveAttribute('data-status', 'ready', { timeout: 20_000 })
    await expect(row).toContainText('已就绪')

    // 文档处理完成后知识库统计自动刷新
    await expect(page.getByTestId('kb-document-count')).toContainText('文档 1')

    // 检索测试
    await page.getByTestId('search-query').fill('退款多久到账')
    await page.getByTestId('search-submit').click()
    await expect(page.getByTestId('search-result')).toBeVisible()
    await expect(page.getByTestId('search-summary')).toContainText('命中')
    const firstChunk = page.getByTestId('search-chunk-0')
    await expect(firstChunk).toContainText('退款')
    await expect(firstChunk).toContainText('refund-policy')
    await expect(firstChunk).toContainText('score')

    // 删除文档
    await row.locator('[data-testid^="document-delete-"]').click()
    await page.getByTestId('delete-document-confirm').click()
    await expect(page.getByText('已删除文档「refund-policy」')).toBeVisible()
    await expect(row).toHaveCount(0)
    await expect(page.getByText('还没有文档')).toBeVisible()
  })
})

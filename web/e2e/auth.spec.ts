import { expect, test } from '@playwright/test'

import { logout, registerAccount } from './helpers'

test.describe('注册 / 登录 / 退出', () => {
  test('注册后自动登录，退出后可用新账号重新登录', async ({ page }) => {
    await page.goto('/register')
    await page.fill('#register-username', 'e2e_user')
    await page.fill('#register-nickname', 'E2E 用户')
    await page.fill('#register-password', 'secret123')
    await page.fill('#register-confirm-password', 'secret123')
    await page.click('button[type=submit]')

    await expect(page).toHaveURL(/\/workflows$/)
    await expect(page.getByText('@e2e_user')).toBeVisible()
    await expect(page.getByRole('link', { name: '工作流', exact: true })).toBeVisible()

    await logout(page)

    // 错误密码给出 40101 提示
    await page.fill('#login-username', 'e2e_user')
    await page.fill('#login-password', 'wrong-password')
    await page.click('button[type=submit]')
    await expect(page.getByText('用户名或密码错误')).toBeVisible()

    // 正确密码重新登录
    await page.fill('#login-password', 'secret123')
    await page.click('button[type=submit]')
    await expect(page).toHaveURL(/\/workflows$/)
    await expect(page.getByText('@e2e_user')).toBeVisible()

    // 重复注册提示用户名已存在
    await logout(page)
    await registerAccount(page, 'e2e_user2')
    await logout(page)
    await page.goto('/register')
    await page.fill('#register-username', 'e2e_user')
    await page.fill('#register-password', 'secret123')
    await page.fill('#register-confirm-password', 'secret123')
    await page.click('button[type=submit]')
    await expect(page.getByText('用户名已存在')).toBeVisible()
  })
})

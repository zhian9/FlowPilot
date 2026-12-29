import { defineConfig, devices } from '@playwright/test'

const PORT = 5173
const BASE_URL = `http://127.0.0.1:${PORT}`

/**
 * E2E 配置：
 * - webServer 自动启动 Vite dev server，并强制 VITE_USE_MOCK=true（走 MSW Mock，不依赖后端/Docker）；
 * - 每个测试用例使用独立的浏览器上下文（localStorage 隔离 → Mock 数据按用例隔离）；
 * - 默认使用 Playwright 自带 Chromium（首次需执行 `pnpm exec playwright install chromium`）；
 *   也可通过环境变量 PLAYWRIGHT_CHANNEL=chrome 使用本机已安装的 Chrome。
 */
const channel = process.env.PLAYWRIGHT_CHANNEL || undefined

export default defineConfig({
  testDir: './e2e',
  timeout: 120_000,
  expect: { timeout: 10_000 },
  fullyParallel: false,
  workers: 1,
  retries: process.env.CI ? 1 : 0,
  reporter: [['list']],
  use: {
    baseURL: BASE_URL,
    trace: 'retain-on-failure',
    screenshot: 'only-on-failure',
    ...(channel ? { channel } : {}),
  },
  projects: [{ name: 'chromium', use: { ...devices['Desktop Chrome'] } }],
  webServer: {
    command: `pnpm dev --host 127.0.0.1 --port ${PORT} --strictPort`,
    url: `${BASE_URL}/login`,
    reuseExistingServer: !process.env.CI,
    timeout: 120_000,
    env: { VITE_USE_MOCK: 'true' },
  },
})

import { defineConfig, devices } from '@playwright/test'

const PORT = 5173
const BASE_URL = `http://127.0.0.1:${PORT}`

/**
 * E2E 配置：
 * - 默认（Mock 模式）：webServer 自动启动 Vite dev server，并强制 VITE_USE_MOCK=true（走 MSW Mock，不依赖后端/Docker）；
 *   运行 e2e/ 下全部 spec（real-backend*.spec.ts 因未设置 E2E_REAL 自动 skip）。
 * - 真实后端模式：设置 E2E_REAL=1 时，仅运行 e2e/real-backend*.spec.ts，webServer 以 VITE_USE_MOCK=false 启动
 *   （Vite 代理 /api → http://localhost:8080，需要真实后端已在 8080 运行）；不复用已有 dev server，
 *   避免误连到 Mock 模式的 dev server。
 * - 每个测试用例使用独立的浏览器上下文（localStorage 隔离 → Mock 数据 / 登录态按用例隔离）；
 * - 默认使用 Playwright 自带 Chromium（首次需执行 `pnpm exec playwright install chromium`）；
 *   也可通过环境变量 PLAYWRIGHT_CHANNEL=chrome 使用本机已安装的 Chrome。
 */
const channel = process.env.PLAYWRIGHT_CHANNEL || undefined
const realBackend = process.env.E2E_REAL === '1'

export default defineConfig({
  testDir: './e2e',
  ...(realBackend ? { testMatch: /real-backend.*\.spec\.ts/ } : {}),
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
    // 真实后端模式不复用已有 server（避免连到 VITE_USE_MOCK=true 的 dev server）
    reuseExistingServer: realBackend ? false : !process.env.CI,
    timeout: 120_000,
    env: { VITE_USE_MOCK: realBackend ? 'false' : 'true' },
  },
})

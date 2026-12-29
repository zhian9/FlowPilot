/** 运行环境开关。 */

const mockFlag = import.meta.env.VITE_USE_MOCK

/**
 * 是否启用 MSW Mock：
 * - 开发环境默认开启；VITE_USE_MOCK=false 时关闭（改连真实后端 / Vite 代理）。
 * - 生产构建默认关闭；只有显式 VITE_USE_MOCK=true 才开启。
 */
export const IS_MOCK_ENABLED = mockFlag === 'true' || (mockFlag !== 'false' && import.meta.env.DEV)

export const IS_DEV = import.meta.env.DEV

/** MSW Mock 预置演示账号（仅 Mock 使用；见 web/README.md）。 */
export const MOCK_DEMO_ACCOUNT = {
  username: 'demo',
  password: 'demo1234',
  nickname: 'Demo',
} as const

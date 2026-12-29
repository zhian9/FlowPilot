/// <reference types="vite/client" />

interface ImportMetaEnv {
  /** 后端 API 基地址，默认 /api/v1 */
  readonly VITE_API_BASE_URL?: string
  /** 是否启用 MSW Mock：'false' 关闭；'true' 开启；未设置时开发环境开启、生产环境关闭 */
  readonly VITE_USE_MOCK?: string
}

interface ImportMeta {
  readonly env: ImportMetaEnv
}

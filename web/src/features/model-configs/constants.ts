import type { ModelKind, ModelProvider } from '@/api'

/** 模型类型展示文案（枚举值以 docs/api/openapi.yaml 为准）。 */
export const MODEL_KIND_LABEL: Record<ModelKind, string> = {
  chat: '对话模型',
  embedding: '向量模型',
}

/** 模型供应商展示文案。 */
export const MODEL_PROVIDER_LABEL: Record<ModelProvider, string> = {
  deepseek: 'DeepSeek',
  openai_compatible: 'OpenAI 兼容',
  opencode_go: 'OpenCode Go',
}

/** provider=deepseek 且未填写 baseUrl 时后端使用的默认地址（docs/api/README.md 4.3）。 */
export const DEFAULT_DEEPSEEK_BASE_URL = 'https://api.deepseek.com/v1'

/** provider=opencode_go 且未填写 baseUrl 时后端使用的默认地址（docs/api/README.md 4.3）。 */
export const DEFAULT_OPENCODE_GO_BASE_URL = 'https://opencode.ai/inference/go/openai/v1'

/** 可留空 baseUrl 的供应商及其默认地址；其余供应商必须显式填写 baseUrl。 */
export function defaultBaseUrlForProvider(provider: ModelProvider): string {
  if (provider === 'deepseek') return DEFAULT_DEEPSEEK_BASE_URL
  if (provider === 'opencode_go') return DEFAULT_OPENCODE_GO_BASE_URL
  return ''
}

export const NAME_MAX_LENGTH = 64
export const MODEL_MAX_LENGTH = 128
export const BASE_URL_MAX_LENGTH = 255
export const API_KEY_MAX_LENGTH = 512
export const DIMENSIONS_MIN = 1
export const DIMENSIONS_MAX = 8192

/** chat 可选供应商；embedding 支持 openai_compatible 与 opencode_go。 */
export const CHAT_PROVIDERS: readonly ModelProvider[] = ['deepseek', 'openai_compatible', 'opencode_go']
export const EMBEDDING_PROVIDERS: readonly ModelProvider[] = ['openai_compatible', 'opencode_go']

export function providersForKind(kind: ModelKind): readonly ModelProvider[] {
  return kind === 'embedding' ? EMBEDDING_PROVIDERS : CHAT_PROVIDERS
}

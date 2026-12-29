import { del, get, patch, post } from './client'
import type {
  CreateModelConfigRequest,
  ModelConfig,
  ModelConfigTestResult,
  ModelKind,
  UpdateModelConfigRequest,
} from './types'

/** 模型配置（docs/api/openapi.yaml tags: ModelConfigs）。 */
export const modelConfigsApi = {
  /** 列表：不分页，按 createdAt 升序；可按 kind 过滤。 */
  list(kind?: ModelKind, signal?: AbortSignal): Promise<ModelConfig[]> {
    return get<ModelConfig[]>('/model-configs', {
      params: kind ? { kind } : undefined,
      signal,
    })
  },

  getById(id: number): Promise<ModelConfig> {
    return get<ModelConfig>(`/model-configs/${id}`)
  },

  create(body: CreateModelConfigRequest): Promise<ModelConfig> {
    return post<ModelConfig>('/model-configs', body)
  },

  update(id: number, body: UpdateModelConfigRequest): Promise<ModelConfig> {
    return patch<ModelConfig>(`/model-configs/${id}`, body)
  },

  remove(id: number): Promise<null> {
    return del<null>(`/model-configs/${id}`)
  },

  /** 连通性测试：测试失败也是 HTTP 200 且 ok=false。 */
  test(id: number): Promise<ModelConfigTestResult> {
    return post<ModelConfigTestResult>(`/model-configs/${id}/test`)
  },
}

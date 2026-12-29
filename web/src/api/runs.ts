import { get, post } from './client'
import type {
  CancelResult,
  CreateRunRequest,
  RunCreated,
  RunDetail,
  RunListQuery,
  RunLogsQuery,
  RunLogsResult,
  RunSummaryPage,
} from './types'

/** 运行相关接口（docs/api/openapi.yaml tags: Runs）。 */
export const runsApi = {
  /** 创建运行（debug 仅所有者、使用草稿；published 使用线上版本）。成功返回 202 + RunCreated。 */
  create(workflowId: number, body: CreateRunRequest): Promise<RunCreated> {
    return post<RunCreated>(`/workflows/${workflowId}/runs`, body)
  },

  /** 运行列表（按 createdAt 倒序）。 */
  list(query: RunListQuery = {}, signal?: AbortSignal): Promise<RunSummaryPage> {
    return get<RunSummaryPage>('/runs', { params: query, signal })
  },

  /** 运行详情（含 nodeRuns）。 */
  get(id: number, signal?: AbortSignal): Promise<RunDetail> {
    return get<RunDetail>(`/runs/${id}`, { signal })
  },

  /** 日志增量查询（id > afterId，按 id 升序）。 */
  getLogs(id: number, query: RunLogsQuery = {}, signal?: AbortSignal): Promise<RunLogsResult> {
    return get<RunLogsResult>(`/runs/${id}/logs`, { params: query, signal })
  },

  /** 取消运行（已处于终态返回 40901）。 */
  cancel(id: number): Promise<CancelResult> {
    return post<CancelResult>(`/runs/${id}/cancel`)
  },
}

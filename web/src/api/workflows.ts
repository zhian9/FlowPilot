import { del, get, patch, post, put } from './client'
import type {
  CreateWorkflowRequest,
  PublishRequest,
  PublishResult,
  SaveDraftRequest,
  SaveDraftResult,
  UpdateWorkflowRequest,
  ValidateRequest,
  ValidationResult,
  WorkflowDetail,
  WorkflowDraft,
  WorkflowListQuery,
  WorkflowSummaryPage,
  WorkflowVersionDetail,
  WorkflowVersionSummary,
} from './types'

/** 工作流管理（docs/api/openapi.yaml tags: Workflows）。 */
export const workflowsApi = {
  /** 我的工作流列表（按 updatedAt 倒序，分页）。 */
  list(query: WorkflowListQuery = {}, signal?: AbortSignal): Promise<WorkflowSummaryPage> {
    return get<WorkflowSummaryPage>('/workflows', { params: query, signal })
  },

  /** 创建工作流；definition 省略或为 null 时后端生成默认 start_1 → end_1 定义。 */
  create(body: CreateWorkflowRequest): Promise<WorkflowDetail> {
    return post<WorkflowDetail>('/workflows', body)
  },

  /** 工作流详情（含草稿 inputSchema）。 */
  get(id: number, signal?: AbortSignal): Promise<WorkflowDetail> {
    return get<WorkflowDetail>(`/workflows/${id}`, { signal })
  },

  /** 修改名称 / 描述（不影响草稿与 draftRevision）。 */
  update(id: number, body: UpdateWorkflowRequest): Promise<WorkflowDetail> {
    return patch<WorkflowDetail>(`/workflows/${id}`, body)
  },

  /** 删除工作流（软删除，同时下线）。 */
  remove(id: number): Promise<null> {
    return del<null>(`/workflows/${id}`)
  },

  /** 读取草稿。 */
  getDraft(id: number, signal?: AbortSignal): Promise<WorkflowDraft> {
    return get<WorkflowDraft>(`/workflows/${id}/draft`, { signal })
  },

  /** 保存草稿（revision 乐观锁；40902 表示修订冲突）。 */
  saveDraft(id: number, body: SaveDraftRequest): Promise<SaveDraftResult> {
    return put<SaveDraftResult>(`/workflows/${id}/draft`, body)
  },

  /** 校验定义（不落库；校验不通过也是 HTTP 200，valid=false + errors）。 */
  validate(id: number, body: ValidateRequest): Promise<ValidationResult> {
    return post<ValidationResult>(`/workflows/${id}/validate`, body)
  },

  /** 发布：对已保存草稿完整校验，通过后生成不可变版本。校验失败返回 40002 + data.errors。 */
  publish(id: number, body?: PublishRequest): Promise<PublishResult> {
    return post<PublishResult>(`/workflows/${id}/publish`, body ?? {})
  },

  /** 下线：状态回到 draft，版本历史保留。未发布时 40901。 */
  offline(id: number): Promise<WorkflowDetail> {
    return post<WorkflowDetail>(`/workflows/${id}/offline`)
  },

  /** 版本列表（按 version 倒序，不分页）。 */
  listVersions(id: number, signal?: AbortSignal): Promise<WorkflowVersionSummary[]> {
    return get<WorkflowVersionSummary[]>(`/workflows/${id}/versions`, { signal })
  },

  /** 指定版本详情（{version} 为版本号，不是版本表 ID）。 */
  getVersion(id: number, version: number): Promise<WorkflowVersionDetail> {
    return get<WorkflowVersionDetail>(`/workflows/${id}/versions/${version}`)
  },

  /** 复制工作流（以当前草稿为蓝本，名称加「 副本」后缀）。 */
  duplicate(id: number): Promise<WorkflowDetail> {
    return post<WorkflowDetail>(`/workflows/${id}/duplicate`)
  },
}

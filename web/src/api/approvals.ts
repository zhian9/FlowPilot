import { get, post } from './client'
import type {
  Approval,
  ApprovalDecisionRequest,
  ApprovalListQuery,
  ApprovalPage,
} from './types'

/** 人工审批相关接口（docs/api/openapi.yaml tags: Approvals）。 */
export const approvalsApi = {
  /** 当前用户（审批人 = 运行触发者）的审批分页列表，按 createdAt 倒序。 */
  list(query: ApprovalListQuery = {}, signal?: AbortSignal): Promise<ApprovalPage> {
    return get<ApprovalPage>('/approvals', { params: query, signal })
  },

  /** 提交审批决定（approved / rejected），仅审批人且审批处于 pending 且运行未终态时可操作。 */
  decide(id: number, body: ApprovalDecisionRequest): Promise<Approval> {
    return post<Approval>(`/approvals/${id}/decision`, body)
  },
}

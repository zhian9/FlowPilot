import { get } from './client'
import type {
  PublishedWorkflow,
  PublishedWorkflowListQuery,
  PublishedWorkflowPage,
} from './types'

/** 已发布工作流（docs/api/openapi.yaml tags: PublishedWorkflows）。 */
export const publishedWorkflowsApi = {
  list(
    query: PublishedWorkflowListQuery = {},
    signal?: AbortSignal,
  ): Promise<PublishedWorkflowPage> {
    return get<PublishedWorkflowPage>('/published-workflows', { params: query, signal })
  },

  get(id: number, signal?: AbortSignal): Promise<PublishedWorkflow> {
    return get<PublishedWorkflow>(`/published-workflows/${id}`, { signal })
  },
}

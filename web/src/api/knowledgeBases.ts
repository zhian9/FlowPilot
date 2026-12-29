import { get } from './client'
import type { KnowledgeBase } from './types'

/** 知识库（docs/api/openapi.yaml tags: KnowledgeBases）。 */
export const knowledgeBasesApi = {
  /** 知识库列表（不分页，按 createdAt 倒序）。 */
  list(signal?: AbortSignal): Promise<KnowledgeBase[]> {
    return get<KnowledgeBase[]>('/knowledge-bases', { signal })
  },
}

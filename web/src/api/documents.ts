import { del, get, post } from './client'
import type { Document } from './types'

/** 文档接口（docs/api/openapi.yaml：/documents/{id}）。 */
export const documentsApi = {
  /** 文档详情（含处理状态与 errorMessage）；处理中时前端轮询此接口。 */
  get(id: number, signal?: AbortSignal): Promise<Document> {
    return get<Document>(`/documents/${id}`, { signal })
  },

  /** 删除文档（同时清理 Qdrant 点与 MinIO 对象）。 */
  remove(id: number): Promise<null> {
    return del<null>(`/documents/${id}`)
  },

  /** 重新处理失败文档（仅 status=failed 可用，否则 40901）；返回 202 与回到 pending 的文档。 */
  reprocess(id: number): Promise<Document> {
    return post<Document>(`/documents/${id}/reprocess`)
  },
}

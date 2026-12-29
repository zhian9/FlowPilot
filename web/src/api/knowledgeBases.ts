import { del, get, patch, post } from './client'
import type {
  CreateKnowledgeBaseRequest,
  Document,
  DocumentListQuery,
  DocumentPage,
  KnowledgeBase,
  SearchRequest,
  SearchResult,
  TextDocumentRequest,
  UpdateKnowledgeBaseRequest,
} from './types'

/** 知识库相关接口（docs/api/openapi.yaml tags: KnowledgeBases，含其下的 documents 子资源）。 */
export const knowledgeBasesApi = {
  /** 知识库列表（不分页，按 createdAt 倒序）。 */
  list(signal?: AbortSignal): Promise<KnowledgeBase[]> {
    return get<KnowledgeBase[]>('/knowledge-bases', { signal })
  },

  /** 创建知识库（后端同时在 Qdrant 创建集合 kb_{id}）。 */
  create(body: CreateKnowledgeBaseRequest): Promise<KnowledgeBase> {
    return post<KnowledgeBase>('/knowledge-bases', body)
  },

  get(id: number, signal?: AbortSignal): Promise<KnowledgeBase> {
    return get<KnowledgeBase>(`/knowledge-bases/${id}`, { signal })
  },

  /** 修改名称/描述（向量模型与切分参数不可改）。 */
  update(id: number, body: UpdateKnowledgeBaseRequest): Promise<KnowledgeBase> {
    return patch<KnowledgeBase>(`/knowledge-bases/${id}`, body)
  },

  /** 删除知识库（级联删除文档、分片、Qdrant 集合、MinIO 对象）。 */
  remove(id: number): Promise<null> {
    return del<null>(`/knowledge-bases/${id}`)
  },

  /** 检索测试。 */
  search(id: number, body: SearchRequest): Promise<SearchResult> {
    return post<SearchResult>(`/knowledge-bases/${id}/search`, body)
  },

  /** 文档列表（按 createdAt 倒序，分页；可按 status 筛选）。 */
  listDocuments(id: number, query: DocumentListQuery = {}, signal?: AbortSignal): Promise<DocumentPage> {
    return get<DocumentPage>(`/knowledge-bases/${id}/documents`, { params: query, signal })
  },

  /** 上传文件（multipart：file 必填，name 可选；仅 .txt / .md / .pdf，≤ 20MB）。 */
  uploadDocument(id: number, file: File, name?: string): Promise<Document> {
    const formData = new FormData()
    formData.append('file', file)
    if (name && name.trim() !== '') {
      formData.append('name', name.trim())
    }
    return post<Document>(`/knowledge-bases/${id}/documents`, formData)
  },

  /** 粘贴文本创建文档。 */
  createTextDocument(id: number, body: TextDocumentRequest): Promise<Document> {
    return post<Document>(`/knowledge-bases/${id}/documents/text`, body)
  },
}

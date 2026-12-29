package knowledge

import "github.com/flowpilot/flowpilot/backend/internal/response"

// CreateKBRequest is the body of POST /knowledge-bases.
type CreateKBRequest struct {
	Name             string `json:"name"`
	Description      string `json:"description"`
	EmbeddingModelID int64  `json:"embeddingModelId"`
	ChunkSize        *int   `json:"chunkSize"`
	ChunkOverlap     *int   `json:"chunkOverlap"`
}

// UpdateKBRequest is the body of PATCH /knowledge-bases/{id}.
type UpdateKBRequest struct {
	Name        *string `json:"name"`
	Description *string `json:"description"`
}

// SearchRequest is the body of POST /knowledge-bases/{id}/search.
type SearchRequest struct {
	Query          string   `json:"query"`
	TopK           *int     `json:"topK"`
	ScoreThreshold *float64 `json:"scoreThreshold"`
}

// TextDocumentRequest is the body of POST /knowledge-bases/{id}/documents/text.
type TextDocumentRequest struct {
	Name    string `json:"name"`
	Content string `json:"content"`
}

// KnowledgeBaseDTO is the API representation of a knowledge base.
type KnowledgeBaseDTO struct {
	ID                 int64  `json:"id"`
	Name               string `json:"name"`
	Description        string `json:"description"`
	EmbeddingModelID   int64  `json:"embeddingModelId"`
	EmbeddingModelName string `json:"embeddingModelName"`
	Dimensions         int    `json:"dimensions"`
	ChunkSize          int    `json:"chunkSize"`
	ChunkOverlap       int    `json:"chunkOverlap"`
	DocumentCount      int64  `json:"documentCount"`
	ChunkCount         int64  `json:"chunkCount"`
	CreatedAt          string `json:"createdAt"`
	UpdatedAt          string `json:"updatedAt"`
}

// ChunkDTO is one search hit (OpenAPI Chunk).
type ChunkDTO struct {
	ChunkID      int64   `json:"chunkId"`
	DocumentID   int64   `json:"documentId"`
	DocumentName string  `json:"documentName"`
	ChunkIndex   int     `json:"chunkIndex"`
	Content      string  `json:"content"`
	Score        float64 `json:"score"`
}

// SearchResultDTO is the body of search (OpenAPI SearchResult).
type SearchResultDTO struct {
	Chunks    []ChunkDTO `json:"chunks"`
	LatencyMs int64      `json:"latencyMs"`
}

// DocumentDTO is the API representation of a document (OpenAPI Document).
type DocumentDTO struct {
	ID           int64  `json:"id"`
	KBID         int64  `json:"kbId"`
	Name         string `json:"name"`
	SourceType   string `json:"sourceType"`
	FileName     string `json:"fileName"`
	FileSize     int64  `json:"fileSize"`
	MimeType     string `json:"mimeType"`
	Status       string `json:"status"`
	ChunkCount   int    `json:"chunkCount"`
	ErrorMessage string `json:"errorMessage"`
	CreatedAt    string `json:"createdAt"`
	UpdatedAt    string `json:"updatedAt"`
}

// DocumentPageDTO is the paginated document list.
type DocumentPageDTO struct {
	Items    []DocumentDTO `json:"items"`
	Total    int64         `json:"total"`
	Page     int           `json:"page"`
	PageSize int           `json:"pageSize"`
}

// FileUpload is a validated multipart file upload passed to the service.
type FileUpload struct {
	FileName string
	Name     string
	Data     []byte
	MimeType string
}

func toKnowledgeBaseDTO(kb *KnowledgeBase, modelName string, docCount, chunkCount int64) KnowledgeBaseDTO {
	return KnowledgeBaseDTO{
		ID:                 kb.ID,
		Name:               kb.Name,
		Description:        kb.Description,
		EmbeddingModelID:   kb.EmbeddingModelID,
		EmbeddingModelName: modelName,
		Dimensions:         kb.Dimensions,
		ChunkSize:          kb.ChunkSize,
		ChunkOverlap:       kb.ChunkOverlap,
		DocumentCount:      docCount,
		ChunkCount:         chunkCount,
		CreatedAt:          response.FormatTime(kb.CreatedAt),
		UpdatedAt:          response.FormatTime(kb.UpdatedAt),
	}
}

func toDocumentDTO(doc *Document) DocumentDTO {
	return DocumentDTO{
		ID:           doc.ID,
		KBID:         doc.KBID,
		Name:         doc.Name,
		SourceType:   doc.SourceType,
		FileName:     doc.FileName,
		FileSize:     doc.FileSize,
		MimeType:     doc.MimeType,
		Status:       doc.Status,
		ChunkCount:   doc.ChunkCount,
		ErrorMessage: doc.ErrorMessage,
		CreatedAt:    response.FormatTime(doc.CreatedAt),
		UpdatedAt:    response.FormatTime(doc.UpdatedAt),
	}
}

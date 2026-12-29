// Package knowledge implements knowledge bases, documents, chunk storage,
// retrieval and document processing support.
package knowledge

import "time"

// Document statuses.
const (
	DocStatusPending    = "pending"
	DocStatusProcessing = "processing"
	DocStatusReady      = "ready"
	DocStatusFailed     = "failed"
)

// Document source types.
const (
	SourceTypeFile = "file"
	SourceTypeText = "text"
)

// KnowledgeBase maps knowledge_bases (docs/database.md 2.9).
type KnowledgeBase struct {
	ID               int64     `gorm:"column:id;primaryKey;autoIncrement"`
	UserID           int64     `gorm:"column:user_id;not null"`
	Name             string    `gorm:"column:name;type:varchar(100);not null"`
	Description      string    `gorm:"column:description;type:varchar(500);not null"`
	EmbeddingModelID int64     `gorm:"column:embedding_model_id;not null"`
	CollectionName   string    `gorm:"column:collection_name;type:varchar(64);not null"`
	Dimensions       int       `gorm:"column:dimensions;type:int unsigned;not null"`
	ChunkSize        int       `gorm:"column:chunk_size;type:int unsigned;not null"`
	ChunkOverlap     int       `gorm:"column:chunk_overlap;type:int unsigned;not null"`
	CreatedAt        time.Time `gorm:"column:created_at;type:datetime(3);not null;autoCreateTime"`
	UpdatedAt        time.Time `gorm:"column:updated_at;type:datetime(3);not null;autoUpdateTime"`
}

// TableName returns the explicit table name.
func (KnowledgeBase) TableName() string { return "knowledge_bases" }

// Document maps kb_documents (docs/database.md 2.10).
type Document struct {
	ID           int64     `gorm:"column:id;primaryKey;autoIncrement"`
	KBID         int64     `gorm:"column:kb_id;not null"`
	Name         string    `gorm:"column:name;type:varchar(255);not null"`
	SourceType   string    `gorm:"column:source_type;type:varchar(16);not null"`
	ObjectKey    string    `gorm:"column:object_key;type:varchar(512);not null"`
	FileName     string    `gorm:"column:file_name;type:varchar(255);not null"`
	FileSize     int64     `gorm:"column:file_size;type:bigint unsigned;not null"`
	MimeType     string    `gorm:"column:mime_type;type:varchar(100);not null"`
	Status       string    `gorm:"column:status;type:varchar(16);not null"`
	ChunkCount   int       `gorm:"column:chunk_count;type:int unsigned;not null"`
	ErrorMessage string    `gorm:"column:error_message;type:varchar(1000);not null"`
	CreatedAt    time.Time `gorm:"column:created_at;type:datetime(3);not null;autoCreateTime"`
	UpdatedAt    time.Time `gorm:"column:updated_at;type:datetime(3);not null;autoUpdateTime"`
}

// TableName returns the explicit table name.
func (Document) TableName() string { return "kb_documents" }

// Chunk maps kb_chunks (docs/database.md 2.11).
type Chunk struct {
	ID         int64     `gorm:"column:id;primaryKey;autoIncrement"`
	KBID       int64     `gorm:"column:kb_id;not null"`
	DocumentID int64     `gorm:"column:document_id;not null"`
	ChunkIndex int       `gorm:"column:chunk_index;type:int unsigned;not null"`
	Content    string    `gorm:"column:content;type:text;not null"`
	CharCount  int       `gorm:"column:char_count;type:int unsigned;not null"`
	CreatedAt  time.Time `gorm:"column:created_at;type:datetime(3);not null"`
}

// TableName returns the explicit table name.
func (Chunk) TableName() string { return "kb_chunks" }

// ChunkInput is a chunk to be persisted by the document worker.
type ChunkInput struct {
	Content   string
	CharCount int
}

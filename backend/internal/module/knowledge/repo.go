package knowledge

import (
	"context"
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"

	"github.com/flowpilot/flowpilot/backend/internal/platform/mysql"
)

var (
	// ErrNotFound is returned when a knowledge base or document does not
	// exist, is deleted, or belongs to another user.
	ErrNotFound = errors.New("knowledge resource not found")
	// ErrNameTaken is returned when the per-user knowledge base name is taken.
	ErrNameTaken = errors.New("knowledge base name already exists")
)

// Repo persists knowledge bases, documents and chunks.
type Repo struct {
	db *gorm.DB
}

// NewRepo creates a Repo.
func NewRepo(db *gorm.DB) *Repo { return &Repo{db: db} }

// CreateKB inserts kb and assigns its collection_name ("kb_{id}") in the
// same transaction.
func (r *Repo) CreateKB(ctx context.Context, kb *KnowledgeBase) error {
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(kb).Error; err != nil {
			if mysql.IsDuplicateKey(err) {
				return ErrNameTaken
			}
			return fmt.Errorf("insert knowledge base: %w", err)
		}
		collection := fmt.Sprintf("kb_%d", kb.ID)
		if err := tx.Model(&KnowledgeBase{}).
			Where("id = ?", kb.ID).
			Update("collection_name", collection).Error; err != nil {
			return fmt.Errorf("set collection name: %w", err)
		}
		kb.CollectionName = collection
		return nil
	})
	if err != nil {
		return fmt.Errorf("create knowledge base: %w", err)
	}
	return nil
}

// FindOwnedKB returns a knowledge base owned by userID.
func (r *Repo) FindOwnedKB(ctx context.Context, userID, id int64) (*KnowledgeBase, error) {
	var kb KnowledgeBase
	err := r.db.WithContext(ctx).Where("id = ? AND user_id = ?", id, userID).First(&kb).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("find knowledge base: %w", err)
	}
	return &kb, nil
}

// FindKBByID returns a knowledge base regardless of owner (used by runtime
// resolution after ownership checks).
func (r *Repo) FindKBByID(ctx context.Context, id int64) (*KnowledgeBase, error) {
	var kb KnowledgeBase
	err := r.db.WithContext(ctx).Where("id = ?", id).First(&kb).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("find knowledge base: %w", err)
	}
	return &kb, nil
}

// ListKBByUser returns the user's knowledge bases ordered by createdAt desc.
func (r *Repo) ListKBByUser(ctx context.Context, userID int64) ([]KnowledgeBase, error) {
	var rows []KnowledgeBase
	if err := r.db.WithContext(ctx).
		Where("user_id = ?", userID).
		Order("created_at DESC, id DESC").
		Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("list knowledge bases: %w", err)
	}
	return rows, nil
}

// UpdateKB updates mutable fields of an owned knowledge base.
func (r *Repo) UpdateKB(ctx context.Context, userID, id int64, updates map[string]any) error {
	res := r.db.WithContext(ctx).Model(&KnowledgeBase{}).
		Where("id = ? AND user_id = ?", id, userID).
		Updates(updates)
	if res.Error != nil {
		if mysql.IsDuplicateKey(res.Error) {
			return ErrNameTaken
		}
		return fmt.Errorf("update knowledge base: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		var count int64
		if err := r.db.WithContext(ctx).Model(&KnowledgeBase{}).
			Where("id = ? AND user_id = ?", id, userID).Count(&count).Error; err != nil {
			return fmt.Errorf("check knowledge base existence: %w", err)
		}
		if count == 0 {
			return ErrNotFound
		}
	}
	return nil
}

// DeleteKB hard-deletes an owned knowledge base (documents and chunks are
// removed by FK cascade).
func (r *Repo) DeleteKB(ctx context.Context, userID, id int64) error {
	res := r.db.WithContext(ctx).Where("id = ? AND user_id = ?", id, userID).Delete(&KnowledgeBase{})
	if res.Error != nil {
		return fmt.Errorf("delete knowledge base: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

// DeleteKBByID removes a knowledge base by ID (used to roll back a failed
// Qdrant collection creation).
func (r *Repo) DeleteKBByID(ctx context.Context, id int64) error {
	if err := r.db.WithContext(ctx).Where("id = ?", id).Delete(&KnowledgeBase{}).Error; err != nil {
		return fmt.Errorf("delete knowledge base by id: %w", err)
	}
	return nil
}

// KBStats returns document and chunk counts grouped by knowledge base ID.
func (r *Repo) KBStats(ctx context.Context, kbIDs []int64) (map[int64]int64, map[int64]int64, error) {
	docCounts := make(map[int64]int64, len(kbIDs))
	chunkCounts := make(map[int64]int64, len(kbIDs))
	if len(kbIDs) == 0 {
		return docCounts, chunkCounts, nil
	}
	type countRow struct {
		KBID  int64 `gorm:"column:kb_id"`
		Count int64 `gorm:"column:count"`
	}
	var docRows []countRow
	if err := r.db.WithContext(ctx).Model(&Document{}).
		Select("kb_id, COUNT(*) AS count").
		Where("kb_id IN ?", kbIDs).
		Group("kb_id").
		Scan(&docRows).Error; err != nil {
		return nil, nil, fmt.Errorf("count documents by kb: %w", err)
	}
	for _, row := range docRows {
		docCounts[row.KBID] = row.Count
	}
	var chunkRows []countRow
	if err := r.db.WithContext(ctx).Model(&Chunk{}).
		Select("kb_id, COUNT(*) AS count").
		Where("kb_id IN ?", kbIDs).
		Group("kb_id").
		Scan(&chunkRows).Error; err != nil {
		return nil, nil, fmt.Errorf("count chunks by kb: %w", err)
	}
	for _, row := range chunkRows {
		chunkCounts[row.KBID] = row.Count
	}
	return docCounts, chunkCounts, nil
}

// IsEmbeddingModelInUse reports whether any knowledge base references the
// model config.
func (r *Repo) IsEmbeddingModelInUse(ctx context.Context, modelConfigID int64) (bool, error) {
	var count int64
	if err := r.db.WithContext(ctx).Model(&KnowledgeBase{}).
		Where("embedding_model_id = ?", modelConfigID).
		Limit(1).
		Count(&count).Error; err != nil {
		return false, fmt.Errorf("check embedding model usage: %w", err)
	}
	return count > 0, nil
}

// KnowledgeBaseIDsByUser returns all knowledge base IDs owned by userID.
func (r *Repo) KnowledgeBaseIDsByUser(ctx context.Context, userID int64) ([]int64, error) {
	var ids []int64
	if err := r.db.WithContext(ctx).Model(&KnowledgeBase{}).
		Where("user_id = ?", userID).
		Pluck("id", &ids).Error; err != nil {
		return nil, fmt.Errorf("list knowledge base ids: %w", err)
	}
	return ids, nil
}

// CreateDocument inserts doc and fills its ID.
func (r *Repo) CreateDocument(ctx context.Context, doc *Document) error {
	if err := r.db.WithContext(ctx).Create(doc).Error; err != nil {
		return fmt.Errorf("insert document: %w", err)
	}
	return nil
}

// FindDocumentOwned returns a document whose knowledge base belongs to userID.
func (r *Repo) FindDocumentOwned(ctx context.Context, userID, docID int64) (*Document, error) {
	var doc Document
	err := r.db.WithContext(ctx).Model(&Document{}).
		Select("kb_documents.*").
		Joins("JOIN knowledge_bases ON knowledge_bases.id = kb_documents.kb_id").
		Where("kb_documents.id = ? AND knowledge_bases.user_id = ?", docID, userID).
		First(&doc).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("find document: %w", err)
	}
	return &doc, nil
}

// FindDocumentByID returns a document regardless of owner (worker path).
func (r *Repo) FindDocumentByID(ctx context.Context, docID int64) (*Document, error) {
	var doc Document
	err := r.db.WithContext(ctx).Where("id = ?", docID).First(&doc).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("find document by id: %w", err)
	}
	return &doc, nil
}

// ListDocuments returns one page of documents in a knowledge base ordered by
// createdAt desc.
func (r *Repo) ListDocuments(ctx context.Context, kbID int64, status string, page, pageSize int) ([]Document, int64, error) {
	base := func() *gorm.DB {
		q := r.db.WithContext(ctx).Model(&Document{}).Where("kb_id = ?", kbID)
		if status != "" {
			q = q.Where("status = ?", status)
		}
		return q
	}
	var total int64
	if err := base().Count(&total).Error; err != nil {
		return nil, 0, fmt.Errorf("count documents: %w", err)
	}
	offset := (page - 1) * pageSize
	var rows []Document
	if err := base().
		Order("created_at DESC, id DESC").
		Offset(offset).
		Limit(pageSize).
		Find(&rows).Error; err != nil {
		return nil, 0, fmt.Errorf("list documents: %w", err)
	}
	return rows, total, nil
}

// DeleteDocument hard-deletes a document (chunks are removed by FK cascade).
func (r *Repo) DeleteDocument(ctx context.Context, docID int64) error {
	res := r.db.WithContext(ctx).Where("id = ?", docID).Delete(&Document{})
	if res.Error != nil {
		return fmt.Errorf("delete document: %w", res.Error)
	}
	return nil
}

// ResetDocumentForReprocess moves a failed document back to pending.
func (r *Repo) ResetDocumentForReprocess(ctx context.Context, docID int64, now time.Time) (bool, error) {
	res := r.db.WithContext(ctx).Model(&Document{}).
		Where("id = ? AND status = ?", docID, DocStatusFailed).
		Updates(map[string]any{
			"status":        DocStatusPending,
			"error_message": "",
			"chunk_count":   0,
			"updated_at":    now,
		})
	if res.Error != nil {
		return false, fmt.Errorf("reset document for reprocess: %w", res.Error)
	}
	return res.RowsAffected > 0, nil
}

// ClaimDocument moves a pending (or interrupted processing) document to
// processing. It returns false when the document is ready/failed/deleted.
func (r *Repo) ClaimDocument(ctx context.Context, docID int64, now time.Time) (bool, error) {
	res := r.db.WithContext(ctx).Model(&Document{}).
		Where("id = ? AND status IN ?", docID, []string{DocStatusPending, DocStatusProcessing}).
		Updates(map[string]any{
			"status":        DocStatusProcessing,
			"error_message": "",
			"updated_at":    now,
		})
	if res.Error != nil {
		return false, fmt.Errorf("claim document: %w", res.Error)
	}
	return res.RowsAffected > 0, nil
}

// ReplaceChunks deletes existing chunks of docID and inserts the new chunks
// in one transaction, returning rows with generated IDs.
func (r *Repo) ReplaceChunks(ctx context.Context, docID, kbID int64, chunks []ChunkInput, now time.Time) ([]Chunk, error) {
	out := make([]Chunk, 0, len(chunks))
	if len(chunks) == 0 {
		return out, nil
	}
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("document_id = ?", docID).Delete(&Chunk{}).Error; err != nil {
			return fmt.Errorf("delete old chunks: %w", err)
		}
		rows := make([]Chunk, 0, len(chunks))
		for i, c := range chunks {
			rows = append(rows, Chunk{
				KBID:       kbID,
				DocumentID: docID,
				ChunkIndex: i,
				Content:    c.Content,
				CharCount:  c.CharCount,
				CreatedAt:  now,
			})
		}
		if err := tx.Create(&rows).Error; err != nil {
			return fmt.Errorf("insert chunks: %w", err)
		}
		out = rows
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("replace chunks: %w", err)
	}
	return out, nil
}

// DeleteChunksByDocument removes all chunks of a document.
func (r *Repo) DeleteChunksByDocument(ctx context.Context, docID int64) error {
	if err := r.db.WithContext(ctx).Where("document_id = ?", docID).Delete(&Chunk{}).Error; err != nil {
		return fmt.Errorf("delete chunks: %w", err)
	}
	return nil
}

// MarkDocumentReady finalizes a processing document as ready.
func (r *Repo) MarkDocumentReady(ctx context.Context, docID int64, chunkCount int, now time.Time) (bool, error) {
	res := r.db.WithContext(ctx).Model(&Document{}).
		Where("id = ? AND status = ?", docID, DocStatusProcessing).
		Updates(map[string]any{
			"status":        DocStatusReady,
			"chunk_count":   chunkCount,
			"error_message": "",
			"updated_at":    now,
		})
	if res.Error != nil {
		return false, fmt.Errorf("mark document ready: %w", res.Error)
	}
	return res.RowsAffected > 0, nil
}

// MarkDocumentFailed finalizes a processing document as failed.
func (r *Repo) MarkDocumentFailed(ctx context.Context, docID int64, message string, now time.Time) (bool, error) {
	res := r.db.WithContext(ctx).Model(&Document{}).
		Where("id = ? AND status = ?", docID, DocStatusProcessing).
		Updates(map[string]any{
			"status":        DocStatusFailed,
			"error_message": message,
			"updated_at":    now,
		})
	if res.Error != nil {
		return false, fmt.Errorf("mark document failed: %w", res.Error)
	}
	return res.RowsAffected > 0, nil
}

// ListOrphanPendingDocuments returns pending documents not updated since
// before cutoff (used for orphan re-enqueue).
func (r *Repo) ListOrphanPendingDocuments(ctx context.Context, cutoff time.Time, limit int) ([]int64, error) {
	var ids []int64
	if err := r.db.WithContext(ctx).Model(&Document{}).
		Where("status = ? AND updated_at < ?", DocStatusPending, cutoff).
		Order("updated_at ASC, id ASC").
		Limit(limit).
		Pluck("id", &ids).Error; err != nil {
		return nil, fmt.Errorf("scan orphan pending documents: %w", err)
	}
	return ids, nil
}

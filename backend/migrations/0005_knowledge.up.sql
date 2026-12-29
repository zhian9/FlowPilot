-- 0005: P4 知识库、文档与分片（docs/database.md 2.9、2.10、2.11）

CREATE TABLE knowledge_bases (
    id                 BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
    user_id            BIGINT UNSIGNED NOT NULL,
    name               VARCHAR(100)    NOT NULL,
    description        VARCHAR(500)    NOT NULL DEFAULT '',
    embedding_model_id BIGINT UNSIGNED NOT NULL,
    collection_name    VARCHAR(64)     NOT NULL,
    dimensions         INT UNSIGNED    NOT NULL,
    chunk_size         INT UNSIGNED    NOT NULL DEFAULT 500,
    chunk_overlap      INT UNSIGNED    NOT NULL DEFAULT 80,
    created_at         DATETIME(3)     NOT NULL,
    updated_at         DATETIME(3)     NOT NULL,
    PRIMARY KEY (id),
    UNIQUE KEY uk_user_name (user_id, name),
    INDEX idx_embedding_model (embedding_model_id),
    CONSTRAINT fk_knowledge_bases_user FOREIGN KEY (user_id) REFERENCES users (id) ON DELETE CASCADE,
    CONSTRAINT fk_knowledge_bases_embedding_model FOREIGN KEY (embedding_model_id) REFERENCES model_configs (id) ON DELETE RESTRICT
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE kb_documents (
    id            BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
    kb_id         BIGINT UNSIGNED NOT NULL,
    name          VARCHAR(255)    NOT NULL,
    source_type   VARCHAR(16)     NOT NULL,
    object_key    VARCHAR(512)    NOT NULL DEFAULT '',
    file_name     VARCHAR(255)    NOT NULL DEFAULT '',
    file_size     BIGINT UNSIGNED NOT NULL DEFAULT 0,
    mime_type     VARCHAR(100)    NOT NULL DEFAULT '',
    status        VARCHAR(16)     NOT NULL DEFAULT 'pending',
    chunk_count   INT UNSIGNED    NOT NULL DEFAULT 0,
    error_message VARCHAR(1000)   NOT NULL DEFAULT '',
    created_at    DATETIME(3)     NOT NULL,
    updated_at    DATETIME(3)     NOT NULL,
    PRIMARY KEY (id),
    INDEX idx_kb_created (kb_id, created_at),
    INDEX idx_status (status),
    CONSTRAINT fk_kb_documents_kb FOREIGN KEY (kb_id) REFERENCES knowledge_bases (id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE kb_chunks (
    id          BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
    kb_id       BIGINT UNSIGNED NOT NULL,
    document_id BIGINT UNSIGNED NOT NULL,
    chunk_index INT UNSIGNED    NOT NULL,
    content     TEXT            NOT NULL,
    char_count  INT UNSIGNED    NOT NULL,
    created_at  DATETIME(3)     NOT NULL,
    PRIMARY KEY (id),
    UNIQUE KEY uk_doc_chunk (document_id, chunk_index),
    INDEX idx_kb (kb_id),
    CONSTRAINT fk_kb_chunks_document FOREIGN KEY (document_id) REFERENCES kb_documents (id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

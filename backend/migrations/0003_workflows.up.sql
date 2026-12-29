-- 0003: P2 工作流与发布版本（docs/database.md 2.4、2.5）

CREATE TABLE workflows (
    id                   BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
    user_id              BIGINT UNSIGNED NOT NULL,
    name                 VARCHAR(100)    NOT NULL,
    description          VARCHAR(500)    NOT NULL DEFAULT '',
    status               VARCHAR(16)     NOT NULL DEFAULT 'draft',
    draft_definition     JSON            NOT NULL,
    draft_revision       INT UNSIGNED    NOT NULL DEFAULT 1,
    published_version_id BIGINT UNSIGNED NULL,
    deleted_at           DATETIME(3)     NULL,
    created_at           DATETIME(3)     NOT NULL,
    updated_at           DATETIME(3)     NOT NULL,
    PRIMARY KEY (id),
    INDEX idx_user_updated (user_id, deleted_at, updated_at),
    INDEX idx_status_updated (status, deleted_at, updated_at),
    INDEX idx_published_version (published_version_id),
    CONSTRAINT fk_workflows_user FOREIGN KEY (user_id) REFERENCES users (id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE workflow_versions (
    id          BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
    workflow_id BIGINT UNSIGNED NOT NULL,
    version     INT UNSIGNED    NOT NULL,
    definition  JSON            NOT NULL,
    changelog   VARCHAR(500)    NOT NULL DEFAULT '',
    created_by  BIGINT UNSIGNED NOT NULL,
    created_at  DATETIME(3)     NOT NULL,
    PRIMARY KEY (id),
    UNIQUE KEY uk_workflow_version (workflow_id, version),
    INDEX idx_workflow (workflow_id),
    CONSTRAINT fk_workflow_versions_workflow FOREIGN KEY (workflow_id) REFERENCES workflows (id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

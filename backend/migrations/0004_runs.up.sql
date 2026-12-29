-- 0004: P3 运行、节点运行与运行日志（docs/database.md 2.6、2.7、2.8）

CREATE TABLE workflow_runs (
    id                   BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
    workflow_id          BIGINT UNSIGNED NOT NULL,
    workflow_version_id  BIGINT UNSIGNED NULL,
    run_mode             VARCHAR(16)     NOT NULL,
    trigger_source       VARCHAR(16)     NOT NULL,
    triggered_by         BIGINT UNSIGNED NOT NULL,
    definition_snapshot  JSON            NOT NULL,
    status               VARCHAR(16)     NOT NULL DEFAULT 'pending',
    input                JSON            NOT NULL,
    output               JSON            NULL,
    error_code           VARCHAR(64)     NULL,
    error_message        VARCHAR(1000)   NULL,
    cancel_requested_at  DATETIME(3)     NULL,
    started_at           DATETIME(3)     NULL,
    finished_at          DATETIME(3)     NULL,
    duration_ms          INT UNSIGNED    NULL,
    created_at           DATETIME(3)     NOT NULL,
    updated_at           DATETIME(3)     NOT NULL,
    PRIMARY KEY (id),
    INDEX idx_workflow_created (workflow_id, created_at),
    INDEX idx_triggered_by_created (triggered_by, created_at),
    INDEX idx_status_created (status, created_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE node_runs (
    id               BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
    run_id           BIGINT UNSIGNED NOT NULL,
    node_id          VARCHAR(32)     NOT NULL,
    node_type        VARCHAR(32)     NOT NULL,
    node_name        VARCHAR(100)    NOT NULL DEFAULT '',
    status           VARCHAR(16)     NOT NULL DEFAULT 'pending',
    attempt          TINYINT UNSIGNED NOT NULL DEFAULT 0,
    input            JSON            NULL,
    output           JSON            NULL,
    output_truncated TINYINT(1)      NOT NULL DEFAULT 0,
    error_code       VARCHAR(64)     NULL,
    error_message    VARCHAR(1000)   NULL,
    started_at       DATETIME(3)     NULL,
    finished_at      DATETIME(3)     NULL,
    duration_ms      INT UNSIGNED    NULL,
    created_at       DATETIME(3)     NOT NULL,
    updated_at       DATETIME(3)     NOT NULL,
    PRIMARY KEY (id),
    UNIQUE KEY uk_run_node (run_id, node_id),
    INDEX idx_run_status (run_id, status),
    CONSTRAINT fk_node_runs_run FOREIGN KEY (run_id) REFERENCES workflow_runs (id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE run_logs (
    id          BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
    run_id      BIGINT UNSIGNED NOT NULL,
    node_run_id BIGINT UNSIGNED NULL,
    node_id     VARCHAR(32)     NOT NULL DEFAULT '',
    level       VARCHAR(8)      NOT NULL DEFAULT 'info',
    message     VARCHAR(1000)   NOT NULL,
    fields      JSON            NULL,
    created_at  DATETIME(3)     NOT NULL,
    PRIMARY KEY (id),
    INDEX idx_run_id_id (run_id, id),
    CONSTRAINT fk_run_logs_run FOREIGN KEY (run_id) REFERENCES workflow_runs (id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

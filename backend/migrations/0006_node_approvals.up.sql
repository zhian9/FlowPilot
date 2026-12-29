-- 0006: 人工审批记录（docs/database.md 2.12，V2-R3）

CREATE TABLE node_approvals (
    id               BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
    run_id           BIGINT UNSIGNED NOT NULL,
    node_id          VARCHAR(32)     NOT NULL,
    approver_user_id BIGINT UNSIGNED NOT NULL,
    status           VARCHAR(16)     NOT NULL DEFAULT 'pending',
    title            VARCHAR(200)    NOT NULL,
    description      VARCHAR(2000)   NOT NULL DEFAULT '',
    decision_comment VARCHAR(500)    NOT NULL DEFAULT '',
    decided_at       DATETIME(3)     NULL,
    created_at       DATETIME(3)     NOT NULL,
    updated_at       DATETIME(3)     NOT NULL,
    PRIMARY KEY (id),
    UNIQUE KEY uk_run_node (run_id, node_id),
    INDEX idx_approver_status (approver_user_id, status, created_at),
    INDEX idx_run_status (run_id, status),
    CONSTRAINT fk_node_approvals_run FOREIGN KEY (run_id) REFERENCES workflow_runs (id) ON DELETE CASCADE,
    CONSTRAINT fk_node_approvals_approver FOREIGN KEY (approver_user_id) REFERENCES users (id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

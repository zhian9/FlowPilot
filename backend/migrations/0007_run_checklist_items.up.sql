-- 0007: 运行结果任务清单勾选状态（docs/database.md 2.13，V2-R8）

CREATE TABLE run_checklist_items (
    id          BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
    run_id      BIGINT UNSIGNED NOT NULL,
    task_id     VARCHAR(64)     NOT NULL,
    checked_at  DATETIME(3)     NOT NULL,
    created_at  DATETIME(3)     NOT NULL,
    updated_at  DATETIME(3)     NOT NULL,
    PRIMARY KEY (id),
    UNIQUE KEY uk_run_task (run_id, task_id),
    INDEX idx_run_id (run_id),
    CONSTRAINT fk_run_checklist_items_run FOREIGN KEY (run_id) REFERENCES workflow_runs (id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

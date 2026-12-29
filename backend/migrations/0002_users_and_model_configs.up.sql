-- 0002: P1 用户、第三方身份与模型配置（docs/database.md 2.1、2.2、2.3）

CREATE TABLE users (
    id            BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
    username      VARCHAR(32)     NOT NULL,
    email         VARCHAR(128)    NULL,
    password_hash VARCHAR(100)    NULL,
    nickname      VARCHAR(64)     NOT NULL DEFAULT '',
    avatar_url    VARCHAR(512)    NOT NULL DEFAULT '',
    role          VARCHAR(16)     NOT NULL DEFAULT 'user',
    status        TINYINT         NOT NULL DEFAULT 1,
    created_at    DATETIME(3)     NOT NULL,
    updated_at    DATETIME(3)     NOT NULL,
    PRIMARY KEY (id),
    UNIQUE KEY uk_username (username),
    UNIQUE KEY uk_email (email)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE user_identities (
    id         BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
    user_id    BIGINT UNSIGNED NOT NULL,
    provider   VARCHAR(32)     NOT NULL,
    open_id    VARCHAR(128)    NOT NULL,
    union_id   VARCHAR(128)    NULL,
    created_at DATETIME(3)     NOT NULL,
    updated_at DATETIME(3)     NOT NULL,
    PRIMARY KEY (id),
    UNIQUE KEY uk_provider_openid (provider, open_id),
    KEY idx_user_id (user_id),
    CONSTRAINT fk_user_identities_user FOREIGN KEY (user_id) REFERENCES users (id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE model_configs (
    id             BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
    user_id        BIGINT UNSIGNED NOT NULL,
    name           VARCHAR(64)     NOT NULL,
    kind           VARCHAR(16)     NOT NULL,
    provider       VARCHAR(32)     NOT NULL,
    base_url       VARCHAR(255)    NOT NULL,
    model          VARCHAR(128)    NOT NULL,
    api_key_cipher VARBINARY(1024) NOT NULL,
    api_key_last4  VARCHAR(4)      NOT NULL DEFAULT '',
    dimensions     INT UNSIGNED    NULL,
    extra          JSON            NULL,
    is_default     TINYINT(1)      NOT NULL DEFAULT 0,
    created_at     DATETIME(3)     NOT NULL,
    updated_at     DATETIME(3)     NOT NULL,
    PRIMARY KEY (id),
    UNIQUE KEY uk_user_name (user_id, name),
    KEY idx_user_kind (user_id, kind),
    CONSTRAINT fk_model_configs_user FOREIGN KEY (user_id) REFERENCES users (id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

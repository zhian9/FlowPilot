# 03 数据库初步设计

## 1. 概览与约定

- 数据库：MySQL 8.0，`utf8mb4` / `utf8mb4_0900_ai_ci`，全部表 `InnoDB`。
- 命名：表名小写复数蛇形；字段蛇形；外键 `<表名单数>_id`；时间字段 `created_at` / `updated_at`。
- 主键：`id BIGINT UNSIGNED AUTO_INCREMENT`。不使用 UUID 主键（索引友好、GORM 简单）；对外暴露数字 ID，安全性由归属校验保证。
- 时间：`DATETIME(3)`，统一存 UTC；由应用层写入（GORM `autoCreateTime` / `autoUpdateTime`），不依赖数据库默认值，便于测试。
- 布尔：`TINYINT(1)`；枚举：`VARCHAR(16/32)` + 应用层常量校验（不用 MySQL ENUM，便于扩展）。
- JSON：`JSON` 类型，只存结构灵活的负载（定义、输入输出、配置），不依赖 MySQL JSON 函数做业务查询。
- 字符集排序规则统一，所有 VARCHAR 索引长度均在 3072 字节限制内。
- 迁移：`backend/migrations/NNNN_name.up.sql` / `.down.sql`，由 `cmd/migrate` 使用 `golang-migrate` 执行；GORM 模型仅映射，不使用 `AutoMigrate`。

实体关系（文字版）：

```
users 1─N user_identities
users 1─N model_configs
users 1─N workflows 1─N workflow_versions
                     1─N workflow_runs 1─N node_runs
                                       1─N run_logs
                                       1─N node_approvals（唯一 (run_id, node_id)）
users 1─N knowledge_bases 1─N kb_documents 1─N kb_chunks
knowledge_bases N─1 model_configs (embedding 类型)
workflow_runs N─1 workflow_versions (可空，debug 运行无版本)
workflow_runs 1─N run_checklist_items（唯一 (run_id, task_id)）
```

## 2. 表设计

### 2.1 users — 用户

| 字段 | 类型 | 可空 | 默认 | 说明 |
| --- | --- | --- | --- | --- |
| id | BIGINT UNSIGNED | N | AI | 主键 |
| username | VARCHAR(32) | N | — | 登录名，唯一 |
| email | VARCHAR(128) | Y | NULL | 预留，第一版不用于登录 |
| password_hash | VARCHAR(100) | Y | NULL | bcrypt；微信创建的用户为 NULL |
| nickname | VARCHAR(64) | N | '' | 昵称 |
| avatar_url | VARCHAR(512) | N | '' | 头像地址 |
| role | VARCHAR(16) | N | 'user' | 预留：user / admin |
| status | TINYINT | N | 1 | 1 正常，0 禁用 |
| created_at | DATETIME(3) | N | — | |
| updated_at | DATETIME(3) | N | — | |

索引：`UNIQUE uk_username(username)`，`UNIQUE uk_email(email)`（MySQL 唯一索引允许多个 NULL，微信用户 email 为 NULL 不冲突）。

### 2.2 user_identities — 第三方身份绑定

| 字段 | 类型 | 可空 | 默认 | 说明 |
| --- | --- | --- | --- | --- |
| id | BIGINT UNSIGNED | N | AI | 主键 |
| user_id | BIGINT UNSIGNED | N | — | FK → users.id |
| provider | VARCHAR(32) | N | — | 第一版仅 `wechat_mini` |
| open_id | VARCHAR(128) | N | — | 微信 openid |
| union_id | VARCHAR(128) | Y | NULL | 预留 |
| created_at | DATETIME(3) | N | — | |
| updated_at | DATETIME(3) | N | — | |

索引：`UNIQUE uk_provider_openid(provider, open_id)`，`INDEX idx_user_id(user_id)`。FK `user_id` → `users(id)` ON DELETE CASCADE。

### 2.3 model_configs — 模型配置

| 字段 | 类型 | 可空 | 默认 | 说明 |
| --- | --- | --- | --- | --- |
| id | BIGINT UNSIGNED | N | AI | 主键 |
| user_id | BIGINT UNSIGNED | N | — | 归属用户 |
| name | VARCHAR(64) | N | — | 显示名，用户内唯一 |
| kind | VARCHAR(16) | N | — | `chat` / `embedding` |
| provider | VARCHAR(32) | N | — | `deepseek` / `openai_compatible` / `opencode_go` |
| base_url | VARCHAR(255) | N | — | 例如 `https://api.deepseek.com/v1` |
| model | VARCHAR(128) | N | — | 模型名，例如 `deepseek-chat`、`BAAI/bge-m3` |
| api_key_cipher | VARBINARY(1024) | N | — | AES-256-GCM 加密后的 base64 文本（含 nonce 前缀） |
| api_key_last4 | VARCHAR(4) | N | '' | 明文末 4 位，仅用于展示 |
| dimensions | INT UNSIGNED | Y | NULL | 向量维度；`kind=embedding` 时必填（1～8192） |
| extra | JSON | Y | NULL | 预留：温度默认值、额外请求头等（第一版不使用） |
| is_default | TINYINT(1) | N | 0 | 同用户同 kind 最多一个默认（应用层事务内保证） |
| created_at | DATETIME(3) | N | — | |
| updated_at | DATETIME(3) | N | — | |

索引：`UNIQUE uk_user_name(user_id, name)`，`INDEX idx_user_kind(user_id, kind)`。FK `user_id` → `users(id)` ON DELETE CASCADE。

说明：`api_key_cipher` 用 `VARBINARY` 存文本形式（base64(nonce||ciphertext||tag) 的 ASCII 字节），避免字符集问题；长度 1024 足够（常见 Key < 200 字节，密文膨胀有限）。

### 2.4 workflows — 工作流（含草稿）

| 字段 | 类型 | 可空 | 默认 | 说明 |
| --- | --- | --- | --- | --- |
| id | BIGINT UNSIGNED | N | AI | 主键 |
| user_id | BIGINT UNSIGNED | N | — | 作者 |
| name | VARCHAR(100) | N | — | 名称 |
| description | VARCHAR(500) | N | '' | 描述 |
| status | VARCHAR(16) | N | 'draft' | `draft` / `published` |
| draft_definition | JSON | N | — | 当前草稿定义（结构见 workflow-engine.md） |
| draft_revision | INT UNSIGNED | N | 1 | 每次保存草稿 +1，乐观锁 |
| published_version_id | BIGINT UNSIGNED | Y | NULL | 当前线上版本；下线时置 NULL |
| deleted_at | DATETIME(3) | Y | NULL | 软删除（GORM `gorm.DeletedAt`） |
| created_at | DATETIME(3) | N | — | |
| updated_at | DATETIME(3) | N | — | |

索引：`INDEX idx_user_updated(user_id, deleted_at, updated_at)`，`INDEX idx_status_updated(status, deleted_at, updated_at)`（已发布列表），`INDEX idx_published_version(published_version_id)`。FK `user_id` → `users(id)` ON DELETE CASCADE。

说明：
- 不建 `published_version_id` 的 FK（与 `workflow_versions` 互相引用易产生循环约束）；由 service 保证一致性：发布时在同一事务中插入版本并更新本表。
- 删除为软删除：运行记录仍可通过 `workflow_id` 查到，工作流详情接口对已删除工作流返回 404。
- 草稿大小上限 512KB 在应用层校验（MySQL JSON 列本身支持更大）。

### 2.5 workflow_versions — 发布版本（不可变）

| 字段 | 类型 | 可空 | 默认 | 说明 |
| --- | --- | --- | --- | --- |
| id | BIGINT UNSIGNED | N | AI | 主键 |
| workflow_id | BIGINT UNSIGNED | N | — | FK → workflows.id |
| version | INT UNSIGNED | N | — | 工作流内递增，从 1 开始 |
| definition | JSON | N | — | 发布时的定义快照（已通过校验） |
| changelog | VARCHAR(500) | N | '' | 变更说明 |
| created_by | BIGINT UNSIGNED | N | — | 发布人 user_id |
| created_at | DATETIME(3) | N | — | |

索引：`UNIQUE uk_workflow_version(workflow_id, version)`，`INDEX idx_workflow(workflow_id)`。FK `workflow_id` → `workflows(id)` ON DELETE CASCADE（软删除不会触发）。

版本号生成：`SELECT COALESCE(MAX(version),0)+1 FROM workflow_versions WHERE workflow_id=? FOR UPDATE` 在同一事务内完成，保证并发发布只有一个成功。

### 2.6 workflow_runs — 运行记录

| 字段 | 类型 | 可空 | 默认 | 说明 |
| --- | --- | --- | --- | --- |
| id | BIGINT UNSIGNED | N | AI | 主键 |
| workflow_id | BIGINT UNSIGNED | N | — | 所属工作流（不设 FK：支持软删除后保留；由应用保证） |
| workflow_version_id | BIGINT UNSIGNED | Y | NULL | `published` 模式指向版本；`debug` 模式为 NULL |
| run_mode | VARCHAR(16) | N | — | `debug` / `published` |
| trigger_source | VARCHAR(16) | N | — | `web_debug` / `web_published` / `miniprogram`（暂缓，保留枚举值） |
| triggered_by | BIGINT UNSIGNED | N | — | 触发用户 |
| definition_snapshot | JSON | N | — | 本次运行使用的完整定义快照 |
| status | VARCHAR(16) | N | 'pending' | `pending` / `running` / `succeeded` / `failed` / `canceled` / `timed_out` |
| input | JSON | N | — | 运行输入（已按 start.inputs 校验/补默认） |
| output | JSON | Y | NULL | 运行输出（end 节点输出） |
| error_code | VARCHAR(64) | Y | NULL | 引擎错误码（见 workflow-engine.md 7.3） |
| error_message | VARCHAR(1000) | Y | NULL | 面向用户的错误描述 |
| cancel_requested_at | DATETIME(3) | Y | NULL | 非空表示已请求取消 |
| started_at | DATETIME(3) | Y | NULL | 开始执行时间 |
| finished_at | DATETIME(3) | Y | NULL | 终态时间 |
| duration_ms | INT UNSIGNED | Y | NULL | `finished_at - started_at` |
| created_at | DATETIME(3) | N | — | |
| updated_at | DATETIME(3) | N | — | |

索引：`INDEX idx_workflow_created(workflow_id, created_at)`，`INDEX idx_triggered_by_created(triggered_by, created_at)`，`INDEX idx_status_created(status, created_at)`（Worker 恢复扫描）。

状态机（只允许以下转换，更新时 `WHERE status = 期望旧状态` 条件更新，影响行数 0 视为并发冲突）：

```
pending → running → succeeded
                  → failed
                  → canceled
                  → timed_out
pending → canceled（尚未被 Worker 领取时取消）
```

### 2.7 node_runs — 节点运行记录

| 字段 | 类型 | 可空 | 默认 | 说明 |
| --- | --- | --- | --- | --- |
| id | BIGINT UNSIGNED | N | AI | 主键 |
| run_id | BIGINT UNSIGNED | N | — | FK → workflow_runs.id |
| node_id | VARCHAR(32) | N | — | 定义中的节点 ID |
| node_type | VARCHAR(32) | N | — | 节点类型（冗余，便于查询展示） |
| node_name | VARCHAR(100) | N | '' | 节点显示名（冗余快照） |
| status | VARCHAR(16) | N | 'pending' | `pending` / `running` / `succeeded` / `failed` / `skipped` / `canceled` |
| attempt | TINYINT UNSIGNED | N | 0 | 当前/最终尝试次数（从 1 开始写） |
| input | JSON | Y | NULL | 节点实际输入（解析后的值，如最终 prompt、URL） |
| output | JSON | Y | NULL | 节点输出对象；超 64KB 截断为 `{"truncated":true,"preview":"..."}` 并置 `output_truncated` |
| output_truncated | TINYINT(1) | N | 0 | 是否截断 |
| error_code | VARCHAR(64) | Y | NULL | 失败时的节点错误码 |
| error_message | VARCHAR(1000) | Y | NULL | 失败原因 |
| started_at | DATETIME(3) | Y | NULL | |
| finished_at | DATETIME(3) | Y | NULL | |
| duration_ms | INT UNSIGNED | Y | NULL | 最后一次尝试耗时 |
| created_at | DATETIME(3) | N | — | |
| updated_at | DATETIME(3) | N | — | |

索引：`UNIQUE uk_run_node(run_id, node_id)`，`INDEX idx_run_status(run_id, status)`。FK `run_id` → `workflow_runs(id)` ON DELETE CASCADE。

说明：
- 一次运行中每个节点最多一行（第一版不支持循环，节点只执行一次）；重试在行内累加 `attempt`。
- `input` 记录的是"最后一次尝试"实际使用的输入。不存在 `input_truncated` 字段：节点输入由模板求值产生，统一按 64KB 截断为 `{"truncated":true,"preview":"..."}` 存入。
- 调度器在节点状态变化时立即持久化，崩溃恢复依赖此表。

### 2.8 run_logs — 运行日志

| 字段 | 类型 | 可空 | 默认 | 说明 |
| --- | --- | --- | --- | --- |
| id | BIGINT UNSIGNED | N | AI | 主键，同时作为增量拉取游标 |
| run_id | BIGINT UNSIGNED | N | — | FK → workflow_runs.id |
| node_run_id | BIGINT UNSIGNED | Y | NULL | 所属节点运行，运行级日志为 NULL |
| node_id | VARCHAR(32) | N | '' | 冗余节点 ID |
| level | VARCHAR(8) | N | 'info' | `debug` / `info` / `warn` / `error` |
| message | VARCHAR(1000) | N | — | 日志文本 |
| fields | JSON | Y | NULL | 结构化字段（如 `{"attempt":2,"statusCode":502}`） |
| created_at | DATETIME(3) | N | — | |

索引：`INDEX idx_run_id_id(run_id, id)`。FK `run_id` → `workflow_runs(id)` ON DELETE CASCADE。

说明：单次运行日志上限 2000 条（应用层计数/累计写入条数控制），超出后丢弃并写一条 warn（`{"dropped":true}`）。

### 2.9 knowledge_bases — 知识库

| 字段 | 类型 | 可空 | 默认 | 说明 |
| --- | --- | --- | --- | --- |
| id | BIGINT UNSIGNED | N | AI | 主键 |
| user_id | BIGINT UNSIGNED | N | — | 归属用户 |
| name | VARCHAR(100) | N | — | 名称，用户内唯一 |
| description | VARCHAR(500) | N | '' | 描述 |
| embedding_model_id | BIGINT UNSIGNED | N | — | FK → model_configs.id，必须 `kind=embedding` |
| collection_name | VARCHAR(64) | N | — | Qdrant 集合名，固定 `kb_{id}` |
| dimensions | INT UNSIGNED | N | — | 集合维度（创建时从模型配置拷贝，不可变） |
| chunk_size | INT UNSIGNED | N | 500 | 分片长度（字符数），范围 100～2000 |
| chunk_overlap | INT UNSIGNED | N | 80 | 重叠字符数，范围 0～`chunk_size/2` |
| created_at | DATETIME(3) | N | — | |
| updated_at | DATETIME(3) | N | — | |

索引：`UNIQUE uk_user_name(user_id, name)`，`INDEX idx_embedding_model(embedding_model_id)`。FK `user_id` → `users(id)` ON DELETE CASCADE；FK `embedding_model_id` → `model_configs(id)` ON DELETE RESTRICT（被知识库引用的模型配置不允许删除，接口返回 40901）。

说明：`collection_name` 在插入拿到自增 `id` 后于同一事务内 `UPDATE` 为 `kb_{id}`，随后再创建 Qdrant 集合（若 Qdrant 创建失败则事务回滚）。

### 2.10 kb_documents — 知识库文档

| 字段 | 类型 | 可空 | 默认 | 说明 |
| --- | --- | --- | --- | --- |
| id | BIGINT UNSIGNED | N | AI | 主键 |
| kb_id | BIGINT UNSIGNED | N | — | FK → knowledge_bases.id |
| name | VARCHAR(255) | N | — | 文档显示名（用户文件名去掉扩展名或文本标题） |
| source_type | VARCHAR(16) | N | — | `file` / `text` |
| object_key | VARCHAR(512) | N | '' | MinIO 对象键（见本节末说明） |
| file_name | VARCHAR(255) | N | '' | 原始文件名（仅 `source_type=file`） |
| file_size | BIGINT UNSIGNED | N | 0 | 字节 |
| mime_type | VARCHAR(100) | N | '' | |
| status | VARCHAR(16) | N | 'pending' | `pending` / `processing` / `ready` / `failed` |
| chunk_count | INT UNSIGNED | N | 0 | 已生成分片数 |
| error_message | VARCHAR(1000) | N | '' | 失败原因 |
| created_at | DATETIME(3) | N | — | |
| updated_at | DATETIME(3) | N | — | |

索引：`INDEX idx_kb_created(kb_id, created_at)`，`INDEX idx_status(status)`（失败恢复扫描）。FK `kb_id` → `knowledge_bases(id)` ON DELETE CASCADE。

`text` 类型文档的内容存储：直接写入 MinIO（同一桶，键 `kb/{kbId}/text/{uuid}.txt`），保证两种来源后续处理路径一致（对象键非空）。因此 `source_type=text` 时 `object_key` 也有值，`file_name` 为空。

### 2.11 kb_chunks — 知识库分片

| 字段 | 类型 | 可空 | 默认 | 说明 |
| --- | --- | --- | --- | --- |
| id | BIGINT UNSIGNED | N | AI | 主键，同时作为 Qdrant point id |
| kb_id | BIGINT UNSIGNED | N | — | 冗余，便于按库查询/删除 |
| document_id | BIGINT UNSIGNED | N | — | FK → kb_documents.id |
| chunk_index | INT UNSIGNED | N | — | 文档内序号，从 0 开始 |
| content | TEXT | N | — | 分片文本（≤ 2000 字符） |
| char_count | INT UNSIGNED | N | — | 字符数（按 rune 计） |
| created_at | DATETIME(3) | N | — | |

索引：`UNIQUE uk_doc_chunk(document_id, chunk_index)`，`INDEX idx_kb(kb_id)`。FK `document_id` → `kb_documents(id)` ON DELETE CASCADE。

说明：向量只存 Qdrant；`kb_chunks` 是分片文本的事实来源。检索结果以 Qdrant payload 返回内容，`chunk_id` 可回查本表。

### 2.12 node_approvals — 人工审批记录（第二版 V2-R3）

| 字段 | 类型 | 可空 | 默认 | 说明 |
| --- | --- | --- | --- | --- |
| id | BIGINT UNSIGNED | N | AI | 主键 |
| run_id | BIGINT UNSIGNED | N | — | FK → workflow_runs.id |
| node_id | VARCHAR(32) | N | — | human_approval 节点 ID |
| approver_user_id | BIGINT UNSIGNED | N | — | 审批人 = 运行触发者 `workflow_runs.triggered_by` |
| status | VARCHAR(16) | N | 'pending' | `pending` / `approved` / `rejected` / `canceled` |
| title | VARCHAR(200) | N | — | 求值后的审批标题 |
| description | VARCHAR(2000) | N | '' | 求值后的审批说明 |
| decision_comment | VARCHAR(500) | N | '' | 审批意见 |
| decided_at | DATETIME(3) | Y | NULL | 审批/取消时间 |
| created_at | DATETIME(3) | N | — | |
| updated_at | DATETIME(3) | N | — | |

索引：`UNIQUE uk_run_node(run_id, node_id)`，`INDEX idx_approver_status(approver_user_id, status, created_at)`，`INDEX idx_run_status(run_id, status)`。FK `run_id` → `workflow_runs(id)` ON DELETE CASCADE；FK `approver_user_id` → `users(id)` ON DELETE CASCADE。

说明：迁移文件 `backend/migrations/0006_node_approvals.{up,down}.sql`。状态更新使用条件更新 `WHERE id=? AND status='pending'` 并检查 `RowsAffected`；节点等待因超时/取消结束时把仍为 `pending` 的记录更新为 `canceled`。运行删除/用户删除级联清理。

### 2.13 run_checklist_items — 运行结果任务清单勾选状态（第二版 V2-R8）

| 字段 | 类型 | 可空 | 默认 | 说明 |
| --- | --- | --- | --- | --- |
| id | BIGINT UNSIGNED | N | AI | 主键 |
| run_id | BIGINT UNSIGNED | N | — | FK → workflow_runs.id |
| task_id | VARCHAR(64) | N | — | 运行输出 `tasks[].id`（`workflow-engine.md` 7.6） |
| checked_at | DATETIME(3) | N | — | 勾选时间（取消勾选时删除该行） |
| created_at | DATETIME(3) | N | — | |
| updated_at | DATETIME(3) | N | — | |

索引：`UNIQUE uk_run_task(run_id, task_id)`，`INDEX idx_run_id(run_id)`。FK `run_id` → `workflow_runs(id)` ON DELETE CASCADE。

说明：迁移文件 `backend/migrations/0007_run_checklist_items.{up,down}.sql`。只存储已勾选项；勾选使用幂等 upsert/条件写入，取消勾选幂等删除；`GET /runs/{id}/checklist` 只返回存在行（checkedTaskIds）。

## 3. Qdrant 数据设计

- 集合：每个知识库一个，名称 `kb_{kbId}`（与 `knowledge_bases.collection_name` 一致）。
- 向量：单向量 `default`（未命名向量），维度 = `knowledge_bases.dimensions`，距离 `Cosine`。
- Point ID：`kb_chunks.id`（uint64）。
- Payload：

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| kb_id | integer | 知识库 ID（过滤条件） |
| document_id | integer | 文档 ID（按文档删除用 `Filter must match document_id`） |
| chunk_id | integer | 分片 ID |
| chunk_index | integer | 分片序号 |
| document_name | string | 文档名（展示来源） |
| content | string | 分片文本 |
| char_count | integer | 字符数 |

- 创建集合时显式创建 `kb_id`（integer）与 `document_id`（integer）的 payload 索引（keyword/integer），保证过滤检索性能。
- 检索：`Search(collection=kb_{id}, vector=queryVec, limit=topK, filter=kb_id == X, score_threshold=阈值或 0)`。
- 维度变更不允许：更换 embedding 模型需新建知识库；第一版不提供"重建集合"功能。

## 4. MinIO 数据设计

- 桶：`flowpilot-kb`（启动时不存在则创建，私有读写；不配置公开访问策略）。
- 对象键规则：
  - 上传文件：`kb/{kbId}/{uuid}{ext}`（ext 小写，白名单 `.txt/.md/.pdf`）
  - 粘贴文本：`kb/{kbId}/text/{uuid}.txt`
- 后端通过 SDK 读写，不暴露 MinIO 地址给前端；下载原始文件仅由后端代理（第一版不提供下载接口，仅用于重新处理）。
- 删除文档/知识库时同步删除对象（失败记 warn 日志，不影响 DB 删除）。

## 5. 一致性与事务边界

| 操作 | 事务内 | 事务外（失败时补偿/容忍） |
| --- | --- | --- |
| 创建工作流 | 插入 workflows | 无 |
| 保存草稿 | `UPDATE workflows SET draft_definition=?, draft_revision=revision+1 WHERE id=? AND user_id=? AND draft_revision=?`，影响行 0 → 40902 | 无 |
| 发布 | 校验通过 → 锁行 `SELECT ... FOR UPDATE` 取最大版本号 → 插入 workflow_versions → 更新 workflows(status, published_version_id) | 无（纯 DB） |
| 创建运行 | 插入 workflow_runs(pending) | `XADD` 失败：运行保持 pending，由"孤儿扫描"（每 30s 扫描 pending 超过 60s 的记录重新 XADD）补偿 |
| 节点状态更新 | 单行更新 node_runs + 事件发布 | 事件发布失败只影响实时性，轮询/SSE 重连可补齐 |
| 人工审批 | 插入/复用 node_approvals(pending)；决定时条件更新 `WHERE id=? AND status='pending'`，影响行 0 → 40901 | 节点超时/取消时条件更新 pending → canceled；决定与节点等待通过 DB 轮询协作 |
| 任务清单勾选 | 单行幂等 upsert（勾选）或删除（取消勾选），不修改 run.output | 重叠请求按最终一次写入/删除为准（幂等） |
| 创建知识库 | 插入 knowledge_bases → 更新 collection_name → 提交后创建 Qdrant 集合 | Qdrant 集合创建失败：删除刚插入的行并返回错误（先建集合再提交也可，二选一，实现阶段定为"提交后建集合，失败补偿删除"） |
| 文档处理完成 | `INSERT kb_chunks` + `UPDATE kb_documents(status=ready, chunk_count)` | Qdrant upsert 分两阶段：先写 Qdrant 再提交 DB（Qdrant 成功而 DB 失败时重新处理会通过 `document_id` 过滤先删后插，幂等） |
| 删除文档 | 删除 kb_documents（级联 kb_chunks） | 先删 Qdrant 点、再删 MinIO 对象、再删 DB；Qdrant/MinIO 删除失败只记日志（残留向量通过 kb_id/document_id 过滤，不会被其他库检索影响，重新建文档 ID 不同不会误命中） |
| 删除知识库 | 删除 knowledge_bases（级联文档、分片） | 依次删 Qdrant 集合、MinIO 前缀对象、DB；中间失败记日志并尽力继续 |

## 6. GORM 使用约定

- 模型放各模块 `model.go`，字段用显式 `gorm:"column:...;type:..."` 标注；`TableName()` 显式返回表名。
- 软删除只用于 `workflows`（`gorm.DeletedAt`）；其余表物理删除。
- 列表查询禁止 `Preload` 大字段（`definition`、`definition_snapshot`、`input/output`）；需要时单独查询。
- 运行列表/详情接口的 `node_runs` 查询用 `Select` 排除过大的 `input/output` 的列表视图场景（详情才返回）。
- 不使用 GORM 钩子做业务逻辑；状态条件更新用 `db.Model(&Run{}).Where("id=? AND status=?", id, old).Updates(...)` 并检查 `RowsAffected`。
- 事务用 `db.Transaction(func(tx *gorm.DB) error {...})`，事务内不调用外部服务（LLM/HTTP/Qdrant/MinIO）。

## 7. 数据量与增长预估（毕业设计规模）

| 表 | 预估量级 | 说明 |
| --- | --- | --- |
| users | 10² | |
| workflows / versions | 10²～10³ | 定义 JSON 平均 10～50KB |
| workflow_runs | 10⁴ | 保留全量；按 `created_at` 可归档 |
| node_runs | 10⁵ | 每次运行 3～10 节点 |
| run_logs | 10⁶ 以内 | 单运行上限 2000 条 |
| node_approvals | 10³～10⁴ | 仅 human_approval 节点 |
| run_checklist_items | 10⁴～10⁵ | 仅含已勾选任务项 |
| kb_chunks | 10⁵ | 每文档数百片 |

不需要分库分表与冷数据归档；若 `run_logs` 增长过快，可在配置中加保留天数清理任务（非第一版必须）。

## 8. 初始化数据

- 不预置管理员账号；演示数据通过注册脚本或手工创建。
- 迁移完成后无需种子数据即可启动（默认节点模板由后端创建默认工作流时生成，见 api/README.md `POST /workflows`）。

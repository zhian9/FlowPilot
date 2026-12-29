# backend — Go 后端

目录结构与分层以 [`docs/architecture.md`](../docs/architecture.md) 第 3 节为准，接口契约见 [`docs/api/openapi.yaml`](../docs/api/openapi.yaml)，工作流定义见 [`docs/workflow-engine.md`](../docs/workflow-engine.md)。

当前进度：**P0、P1、P2、P3、P4 已完成（第一版后端全部阶段）**。P0：工程脚手架、配置、基础设施适配、迁移管道、健康检查、统一响应与中间件。P1：用户/认证、模型配置。P2：工作流管理与引擎基础（定义解析、校验器、模板、条件、图）。P3：执行引擎（调度器、重试/超时/取消/并行、start/end/condition/http 节点与 SSRF 防护）、运行创建/列表/详情/日志/取消/SSE、Redis Streams RunWorker（租约、XAUTOCLAIM 恢复、孤儿扫描）、已发布工作流查询接口。P4：Eino 版 LLM/Embedding 客户端（DeepSeek / OpenAI 兼容）、LLM 节点、知识库/文档/分片全链路（知识库 CRUD、上传/粘贴文档、检索测试、Qdrant REST 向量操作、MinIO 对象存储）、DocWorker 异步文档处理（解析/切分/嵌入/写入 Qdrant）、knowledge 节点与运行期检索。

## 目录

```
backend/
├── cmd/server/        # HTTP 服务入口（组装依赖、优雅退出）
├── cmd/migrate/       # 数据库迁移入口：go run ./cmd/migrate up | down [steps]
├── configs/           # .env.example（模板；.env 不入库）
├── migrations/        # NNNN_name.up.sql / .down.sql（embed 进 migrate 二进制）
└── internal/
    ├── config/        # 环境变量加载与校验（含密钥长度、DSN、URL、CORS、限流等）
    ├── platform/      # mysql / redis / qdrant(REST) / minio / logger / crypto / aiclient(Eino)
    ├── response/      # 统一信封、业务错误码、AppError、OK/OKNull/Fail、时间格式化
    ├── server/        # Gin 路由、中间件（requestId/recovery/accessLog/cors/bodyLimit）、健康检查
    ├── module/
    │   ├── user/          # 注册/登录/刷新/登出/资料、JWT + 轮换 Refresh Token、登录失败限流
    │   ├── modelconfig/   # 模型配置 CRUD、API Key 加密与掩码、连通性测试、运行期解析、删除引用保护
    │   ├── workflow/      # 工作流 CRUD、草稿乐观锁、校验、发布/版本、下线、复制、已发布列表
    │   ├── execution/     # 运行创建/列表/详情/日志/取消、SSE、事件总线、运行仓储
    │   └── knowledge/     # 知识库、文档、分片、检索、文本归一化/PDF 解析/切分、文档队列
    ├── engine/            # 纯逻辑，无 IO（节点执行器通过 context 访问外部服务）
    │   ├── definition/    # 定义结构、严格 JSON 解析、默认值填充、错误码
    │   ├── validator/     # workflow-engine.md 第 8 节全部校验规则（end 引用支配规则）
    │   ├── template/      # {{ 路径 }} 解析与求值
    │   ├── condition/     # 条件表达式解析校验与求值（含已求值表达式树）
    │   ├── graph/         # 拓扑排序、环、可达性、祖先、支配（dominators）、handle 派生
    │   ├── scheduler/     # 就绪调度、AND/OR 汇合、跳过传播、并行、重试/超时/取消
    │   ├── nodes/         # start / end / condition / http / llm / knowledge 节点执行器
    │   ├── executor.go / registry.go / truncate.go
    └── worker/            # run_worker（运行消费/租约/XAUTOCLAIM/孤儿扫描）+ doc_worker（文档处理）
    └── platform/httpx    # SSRF 安全 HTTP 客户端（IP 校验、DialContext 绑定、重定向复验）
```

## 快速开始（本地开发）

前置：Go 1.24.x；Docker Desktop（或兼容引擎）；在仓库根目录已执行 `cp deploy/.env.example deploy/.env`。

1. 启动中间件（仓库根目录）：

   ```bash
   make up      # MySQL 3306 / Redis 6379 / Qdrant 6333 / MinIO 9000（控制台 9001）
   make ps      # 四个服务均为 healthy
   ```

2. 准备后端配置：

   ```bash
   cd backend
   cp configs/.env.example .env
   # 生成并填入两个必填密钥（占位值 CHANGE_ME 无法通过启动校验）：
   openssl rand -hex 32      # JWT_SECRET（≥32 字节）
   openssl rand -base64 32   # MODEL_CONFIG_ENC_KEY（base64 编码的 32 字节）
   ```

   `.env` 已被根目录 `.gitignore` 忽略；`cmd/server` 与 `cmd/migrate` 启动时自动加载当前目录的 `.env`（已设置的环境变量优先）。生产环境直接注入环境变量。

3. 执行数据库迁移：

   ```bash
   go run ./cmd/migrate up          # 应用全部未执行迁移（幂等），或仓库根目录 make migrate
   go run ./cmd/migrate down        # 仅回滚最近 1 个迁移
   go run ./cmd/migrate down 3      # 回滚最近 3 个迁移（steps 必须为正整数）
   ```

   `down` 不带参数时只回滚最近 1 个迁移，不再一次性回滚全部；`steps` 非法（0、负数、非数字、多余参数）会输出 usage 并以非 0 退出；已无迁移可回滚（`ErrNoChange` / `ErrNilVersion` / 已到基线）时正常退出并记录日志。迁移文件通过 `go:embed` 内嵌，重复执行幂等（`no migration changes`）。`0001_init` 为占位基线；`0002` 创建 users/user_identities/model_configs；`0003` 创建 workflows/workflow_versions；`0004` 创建 workflow_runs/node_runs/run_logs；`0005` 创建 knowledge_bases/kb_documents/kb_chunks（含 `embedding_model_id` RESTRICT 外键、`UNIQUE(document_id, chunk_index)` 与文档级联删除）；`0006` 创建 node_approvals。

4. 启动后端（仓库根目录 `make run-backend` 等价于 `cd backend && go run ./cmd/server`）：

   ```bash
   go run ./cmd/server         # 默认监听 :8080
   curl http://localhost:8080/healthz   # {"status":"ok"}
   curl http://localhost:8080/readyz    # 逐项检查 mysql/redis/qdrant/minio
   ```

   启动时会连接并探测四个依赖（失败即退出）；`/readyz` 每次实时探测，任一失败返回 503，`checks` 中给出错误摘要。MinIO 桶不存在时启动自动创建。同时启动 RunWorker 与 DocWorker（`DOC_WORKERS` 个消费协程，消费 `flowpilot:stream:docs`），收到 Ctrl+C / SIGTERM 后在 5 秒内优雅退出（后台 worker 最长等待 30 秒）。

## 容器构建（Dockerfile）

> 说明：开发机当前未安装 Docker，**以下镜像构建与运行命令尚未实际构建验证**（仅完成 Dockerfile 编写与 `CGO_ENABLED=0 GOOS=linux` 静态编译检查）；待 Docker 就绪后执行验证。

- 文件：`backend/Dockerfile`（多阶段构建）、`backend/.dockerignore`（排除 `.env*`、本地构建产物、缓存、日志等；`.env` 不进入镜像）。
- 构建阶段：`golang:1.24-alpine`（官方标签跟随 `1.24.x` 最新补丁，满足 `go.mod` 的 `go 1.24.1`；构建时 `GOTOOLCHAIN=local`、`CGO_ENABLED=0`，若基础镜像 Go 版本低于 1.24.1 会直接构建失败而不会联网下载 toolchain；如需固定版本可改用精确 tag 如 `golang:1.24.2-alpine`）。`-trimpath -ldflags="-s -w"` 分别产出静态二进制 `/app/server`（`./cmd/server`）与 `/app/migrate`（`./cmd/migrate`；迁移 SQL 已通过 `go:embed` 内嵌，无需单独复制 `migrations/`）。
- 运行阶段：`alpine:3.20`，安装 `ca-certificates`（HTTPS 调用 LLM/Embedding/Qdrant/MinIO 所需）与 `tzdata`；非 root 用户 `flowpilot`（UID/GID 10001）运行；工作目录 `/app`；`EXPOSE 8080`；`HEALTHCHECK` 使用 busybox `wget -q -O /dev/null http://127.0.0.1:8080/healthz`；`ENTRYPOINT ["/app/server"]`。镜像内不含 `.env` 与 `configs/`，所有配置在运行时通过环境变量注入（变量清单与含义见 [`docs/architecture.md`](../docs/architecture.md) 第 10 节）。

在仓库根目录构建：

```bash
docker build -f backend/Dockerfile -t flowpilot-backend ./backend
```

运行（环境变量通过 `--env-file` 或 `-e` 注入；`HTTP_ADDR` 默认为 `:8080`，容器内监听 8080 需映射端口）：

```bash
docker run --rm -p 8080:8080 --env-file backend/.env flowpilot-backend
curl http://localhost:8080/healthz
```

数据库迁移（二选一）：

1. 独立一次性容器执行迁移（推荐，镜像 `ENTRYPOINT` 为 `/app/server`，需用 `--entrypoint` 覆盖）：

   ```bash
   docker run --rm --env-file backend/.env --entrypoint /app/migrate flowpilot-backend up
   # 回滚最近 1 个迁移（默认）；回滚最近 N 个迁移：down N
   docker run --rm --env-file backend/.env --entrypoint /app/migrate flowpilot-backend down
   docker run --rm --env-file backend/.env --entrypoint /app/migrate flowpilot-backend down 2
   ```

   在 `docker compose` 中可作为一次性 service：

   ```yaml
   migrate:
     image: flowpilot-backend
     entrypoint: ["/app/migrate"]
     command: ["up"]
   ```

2. 启动前执行迁移并启动服务（compose 中覆盖 `entrypoint` 与 `command`；注意 Docker 的 `command` 只覆盖 `CMD`，不会覆盖 `ENTRYPOINT`，因此需同时把 `entrypoint` 设为 `/bin/sh -c`）：

   ```yaml
   backend:
     image: flowpilot-backend
     entrypoint: ["/bin/sh", "-c"]
     command: ["/app/migrate up && exec /app/server"]
   ```

   若希望镜像默认就能在启动前迁移，可在后续迭代改为 entrypoint 分发脚本；当前镜像按约定保持 `ENTRYPOINT ["/app/server"]`。

## 环境变量

完整清单与含义见 [`docs/architecture.md`](../docs/architecture.md) 第 10 节，模板见 [`configs/.env.example`](configs/.env.example)。启动时 `internal/config` 一次性收集并报告所有配置错误，只输出变量名与原因，不输出密钥值。

- 必填：`MYSQL_DSN`、`REDIS_ADDR`、`JWT_SECRET`（≥32 字节）、`MODEL_CONFIG_ENC_KEY`（base64 编码的 32 字节）、`MINIO_ACCESS_KEY`、`MINIO_SECRET_KEY`。
  - MinIO 凭据不设代码内默认值（避免硬编码凭据）；与 `deploy/.env` 的 `MINIO_ROOT_USER` / `MINIO_ROOT_PASSWORD` 保持一致。
- 默认值：`APP_ENV=development`、`HTTP_ADDR=:8080`、`REDIS_DB=0`、`QDRANT_URL=http://127.0.0.1:6333`、`MINIO_ENDPOINT=127.0.0.1:9000`、`MINIO_BUCKET=flowpilot-kb`、`MINIO_USE_SSL=false`、`ACCESS_TOKEN_TTL=30m`、`REFRESH_TOKEN_TTL=336h`、`ENGINE_WORKERS=4`、`ENGINE_RUN_PARALLELISM=4`、`ENGINE_RUN_TIMEOUT_MS=600000`、`DOC_WORKERS=2`、`HTTP_NODE_ALLOW_PRIVATE=false`、`CORS_ALLOWED_ORIGINS=http://localhost:5173`、`RATE_LIMIT_LOGIN_MAX_ATTEMPTS=5`、`RATE_LIMIT_LOGIN_WINDOW=5m`、`RATE_LIMIT_MAX_CONCURRENT_RUNS=2`、`RATE_LIMIT_DAILY_RUNS=200`（`RATE_LIMIT_MAX_CONCURRENT_RUNS` / `RATE_LIMIT_DAILY_RUNS` 供 P3 运行限流使用）。
- `MYSQL_DSN` 会被规范化：解析校验后强制 `parseTime=true`、UTC 时区并保留库名。
- `WECHAT_APPID` / `WECHAT_SECRET` 可留空，但必须成对配置。

## 健康检查（不套统一信封）

| 接口 | 说明 |
| --- | --- |
| `GET /healthz` | 进程存活：`200 {"status":"ok"}` |
| `GET /readyz` | 并发探测 MySQL（Ping）、Redis（PING）、Qdrant（`/healthz`）、MinIO（桶存在）；全部正常 `200 {"status":"ok","checks":{"mysql":"ok",...}}`，任一失败 `503 {"status":"unavailable","checks":{...错误摘要}}`；单项超时 3s |

## 已实现接口（P1～P4，`/api/v1`）

| 模块 | 接口 | 说明 |
| --- | --- | --- |
| Auth | `POST /auth/register`、`POST /auth/login`、`POST /auth/refresh`、`POST /auth/logout`、`POST /auth/wechat/login` | 注册 201；登录/刷新返回 TokenPair（JWT 30m + 32 字节不透明 Refresh Token 14 天，Redis 仅存 `sha256(token)` 键，单次消费轮换）；登录失败按用户名计数（大小写不敏感）达到 `RATE_LIMIT_LOGIN_MAX_ATTEMPTS` 后 42901；`/auth/wechat/login` 暂缓，固定返回 50301 |
| Users | `GET /users/me`、`PATCH /users/me` | 需 Bearer Access Token；`40101` 未认证/无效，`40102` 过期，`40301` 账号禁用；PATCH 可改 nickname（1～64）/avatarUrl（≤512） |
| ModelConfigs | `GET/POST /model-configs`、`GET/PATCH/DELETE /model-configs/{id}`、`POST /model-configs/{id}/test` | 列表按 `createdAt` 升序、可按 `kind` 过滤；删除属主校验（他人资源 40401）；`isDefault` 同用户同 kind 唯一（事务内先锁范围再切换）；API Key AES-256-GCM 加密入库，仅返回 `apiKeyMasked`/`apiKeyLast4`，PATCH 省略/null apiKey 不变；连通性测试（OpenAI 兼容 `/chat/completions` max_tokens=1 或 `/embeddings` 校验维度）失败也返回 HTTP 200 `ok=false` |

| Runs | `POST /workflows/{id}/runs`（202）、`GET /runs`、`GET /runs/{id}`、`GET /runs/{id}/logs`、`GET /runs/{id}/events`（SSE）、`POST /runs/{id}/cancel` | `debug` 仅所有者用当前草稿并需完整校验；`published` 任何登录用户用线上版本（`X-Client: miniprogram` → `miniprogram` 否则 `web_published`）；input 按 start.inputs 校验/补默认（40001）；并发 `RATE_LIMIT_MAX_CONCURRENT_RUNS` 与每日 `RATE_LIMIT_DAILY_RUNS` 限流（42901）；可见性=工作流所有者或触发者；取消仅触发者、终态 40901 |
| PublishedWorkflows | `GET /published-workflows`、`GET /published-workflows/{id}` | 跨用户已发布工作流（按发布时间倒序、keyword 匹配名称/描述），仅返回 inputs，不暴露定义/提示词 |
| Workflows | `GET/POST /workflows`、`GET/PATCH/DELETE /workflows/{id}`、`GET/PUT /workflows/{id}/draft`、`POST /workflows/{id}/validate`、`POST /workflows/{id}/publish`、`POST /workflows/{id}/offline`、`GET /workflows/{id}/versions[/{version}]`、`POST /workflows/{id}/duplicate` | 仅本人且未软删除（否则 40401）；列表 `keyword/status/page/pageSize` 按 `updatedAt` 倒序；创建时 `definition` 省略/null 生成默认 start_1→end_1 定义，否则仅做结构解析（失败 40002）；草稿 `PUT` 结构非法 40002、`revision` 不匹配 40902、成功 revision+1 并返回完整校验结果（允许保存业务无效半成品）；`validate` 始终 HTTP 200 返回 `{valid, errors}`；`publish` 校验已保存草稿（失败 40002），事务内锁工作流行后 `max(version)+1` 生成不可变版本；`offline` 未发布 40901、保留版本历史；`duplicate` 复制草稿、名称加 " 副本"（总长 ≤100，保留后缀）；`GET /workflows/{id}` 的 `inputSchema` 从草稿 start 节点提取；校验器已接入用户知识库 ID 集合（knowledge 节点 `KNOWLEDGE_BASE_NOT_FOUND`） |
| KnowledgeBases | `GET/POST /knowledge-bases`、`GET/PATCH/DELETE /knowledge-bases/{id}`、`POST /knowledge-bases/{id}/search`、`GET/POST /knowledge-bases/{id}/documents`、`POST /knowledge-bases/{id}/documents/text` | 全部按 `user_id` 归属校验（越权/不存在 40401）；列表不分页按 `createdAt` 倒序，详情含 `embeddingModelName/documentCount/chunkCount`；创建校验嵌入模型（本人 `kind=embedding` 且有维度）、`chunkSize` 100～2000（默认 500）、`chunkOverlap` 0～chunkSize/2（默认 80，随 chunkSize 收敛）、同用户重名 40901，并创建 Qdrant 集合 `kb_{id}`（Cosine，`kb_id`/`document_id` 整型 payload 索引；Qdrant 失败返回 50301 并回滚记录）；PATCH 仅允许名称/描述；DELETE 级联删除 Qdrant 集合、MinIO 前缀 `kb/{id}/` 与数据库（外部失败记录日志继续）；search 校验 `query` 1～1000、`topK` 1～10（默认 4）、`scoreThreshold` 0～1（默认 0），返回 `{chunks, latencyMs}`，嵌入/向量服务失败 50301；文档上传仅 `.txt/.md/.pdf` ≤20MB（multipart `file` 必填、`name` 可选默认文件名去扩展名），或粘贴文本 `{name, content}`（content 1～1,000,000 字符），文件存 MinIO `kb/{kbId}/{uuid}{ext}` / `kb/{kbId}/text/{uuid}.txt`，创建 `pending` 文档并入队，返回 201；模型配置删除受知识库引用保护（被引用返回 40901） |
| Documents | `GET/DELETE /documents/{id}`、`POST /documents/{id}/reprocess` | 归属经知识库 `user_id` 校验（越权/不存在 40401）；DELETE 清理 Qdrant 点、MinIO 对象与数据库（外部失败记录日志继续）；reprocess 仅 `failed` 文档可用（否则 40901），重置为 `pending`、清空 `errorMessage/chunkCount` 并重新入队，202 返回更新后的文档 |

认证细节：用户名/密码错误统一 40101；禁用账号密码正确时 40301；Refresh Token 被重放、伪造或已吊销返回 40101；登出只吊销属于当前用户的 Refresh Token。Access Token 为 HS256 JWT（`sub`、`exp`、`iat`、`jti`、`iss`）。字段与错误码以 `docs/api/openapi.yaml` 与 `docs/api/README.md` 第 4 节为准。

## 统一响应与中间件

- 信封：`{ code, message, data, requestId }`；成功 `code=0`、`message="ok"`；`data` 为空时省略。
- `response.AppError{HTTPStatus, Code, Message, Details}` + `response.Fail(c, err)`：业务错误按其字段输出；未识别错误记录 `slog` error 日志并返回 `50001`，不向客户端泄露细节。错误码常量见 `internal/response/codes.go`（与 `docs/api/README.md` 2.1 一致）。
- 中间件顺序：`RequestID`（透传合法 `X-Request-ID` 或生成 `req_<32hex>`）→ `AccessLog`（slog JSON：method/path/status/durationMs/requestId/clientIp，已认证时含 userId）→ `Recovery`（panic → 50001 信封 + 堆栈日志）→ `CORS`（按 `CORS_ALLOWED_ORIGINS` 白名单）。`/api/v1` 组额外应用 `JSONBodyLimit`（`Content-Type: application/json` 请求体上限 1MB，multipart 留给上传接口自行限制）。
- 日志：`log/slog` JSON 输出到 stdout。GORM 日志适配为 slog，**不打印 SQL 文本与绑定参数**（避免泄露密文/哈希/Token）。

## 测试与质量门禁

```bash
go build ./...
go vet ./...
go test ./...
go test -race ./...   # Windows 需要 C 编译器（MinGW-w64 gcc）并启用 CGO
```

已覆盖的单元测试（默认 `go test ./...` 不依赖 MySQL/Redis）：配置加载与逐项校验（默认值、必填项、密钥长度、DSN/URL/CORS/bucket/数值/限流范围）、AES-256-GCM 加解密往返/随机 nonce/篡改/错误密钥、统一响应信封与错误映射、中间件（requestId、access log、recovery、CORS、JSON body limit）、健康检查路由（200/503/超时）、GORM 日志适配不泄露 SQL、Qdrant 健康检查（httptest）；P1：bcrypt 哈希/校验、JWT 签发/过期/伪造/alg=none/错 issuer、Refresh Token 哈希存储/单次消费/轮换/吊销（miniredis）、登录失败限流与窗口（miniredis）、注册/登录/刷新/登出/资料/认证矩阵（service + HTTP 路由级）、模型配置校验矩阵/加密与掩码/isDefault 事务语义/属主隔离/连通性测试（假 ChatClient/Embedder）、aiclient HTTP 协议与错误映射（httptest）。`internal/module/user` 语句覆盖率约 81%。

P2 引擎与工作流：`definition` 严格解析、默认值（节点名、position、timeoutMs、retry、各 config 默认值）、未知字段拒绝、大小限制；`validator` 覆盖 workflow-engine.md 第 8 节全部错误码（含 end 节点引用必须为祖先且无 condition 祖先、资源归属经注入的 `ValidateContext`）；`template` 语法/整串保类型/插值/null/对象数组紧凑 JSON/run 根/错误定位；`condition` 结构校验与全部运算符 × 类型规则求值；`graph` 拓扑/环/可达/祖先/condition 祖先/handle 派生；`module/workflow` 全接口 service + HTTP 路由测试（含并发保存草稿 1 成功 1 冲突、并发发布版本不重复、越权 404 矩阵）。

P3 执行引擎：`engine/scheduler` 确定性单测（线性/菱形并行/并行上限/条件分支与嵌套/跳过传播/多 end 取字典序最小/失败快速终止/取消（ctx 与 CancelCheck）/运行超时/节点超时/重试次数与指数退避/不可重试错误/未注册执行器/崩溃恢复已成功节点不重跑）；`engine/nodes` + `platform/httpx`（start/end/condition/http：JSON/文本/form 请求体与模板求值、404 failOnHttpError、500/429 可重试、响应 1MB 截断、重定向上限与逐跳校验、SSRF IP 分类与 127.0.0.1/10.x/169.254.169.254/IPv6 回环等拦截）；`worker`（Redis Streams 消费、租约、XAUTOCLAIM 恢复、孤儿扫描、取消消息中断、失败/重试落库、输出截断、2000 条日志上限、事件载荷与 ID）；`module/execution`（创建运行输入校验/权限/限流、列表可见性/筛选/分页、详情与 nodeRuns 排序、日志增量、取消、SSE 快照/增量/心跳/断开与终态关闭）；workflow 已发布工作流查询。

P4 LLM 与知识库：`platform/aiclient`（Eino Chat/Embedding 客户端：deepseek/openai_compatible 请求协议、系统/用户消息、token 用量、401/400 不可重试与 429/5xx/网络/超时重试分类、错误文案不泄露 Key、嵌入维度校验，全部 httptest）；`engine/nodes`（llm：模板求值、input 记录、token 日志字段、`MODEL_CONFIG_NOT_FOUND`/`LLM_CALL_FAILED` 重试分类；knowledge：query 模板、上下文 `[i] (来源: 文档#序号)` 组装与 8000 字符截断、score 截断排序、`KNOWLEDGE_BASE_NOT_FOUND`/`KNOWLEDGE_RETRIEVE_FAILED`）；`module/knowledge`（文本归一化、PDF 文本提取/页数与大小限制/空文本与损坏文件、切分算法表驱动（中英混合、段落/句子/空白边界、长段落硬切、overlap 与边界值）、知识库/文档/检索 service 校验矩阵与越权 40401/重名 40901/Qdrant 失败 50301 回滚、文档创建与重处理、HTTP 路由含 multipart 上传、Redis 文档队列）；`worker` DocWorker（成功流水线、分批嵌入、失败状态与错误信息截断/部分数据清理、幂等重跑、仅 failed 可重处理、租约冲突、Redis Streams 消费/XACK、XAUTOCLAIM 恢复、孤儿扫描）；`platform/qdrant`（集合创建/删除/写入/按文档删除/检索 REST 请求体与响应解析、404 容错）；`platform/minio`（假 S3 服务验证 bucket 检查、对象读写删、前缀删除与错误处理）；`engine/scheduler` 场景 A（start→knowledge→llm→end 成功、429 重试成功、401/404 不可重试失败、知识库缺失/检索失败），以及 `modelconfig` 运行期解析与删除引用保护。

需要真实 MySQL 的仓储层集成测试使用 `integration` build tag（依赖 `make up && make migrate`，默认跳过）：

```bash
go vet -tags=integration ./...
go test -tags=integration -count=1 ./internal/module/user ./internal/module/modelconfig ./internal/module/workflow ./internal/module/execution
```

真实 LLM / Embedding 服务调用同样放在 `integration` tag 下并按环境变量跳过（`internal/platform/aiclient/aiclient_integration_test.go`）：

```bash
# Chat（可选 AICLIENT_TEST_CHAT_PROVIDER，默认 deepseek）
AICLIENT_TEST_CHAT_BASE_URL=... AICLIENT_TEST_CHAT_API_KEY=... AICLIENT_TEST_CHAT_MODEL=... \
AICLIENT_TEST_EMBED_BASE_URL=... AICLIENT_TEST_EMBED_API_KEY=... AICLIENT_TEST_EMBED_MODEL=... \
AICLIENT_TEST_EMBED_DIMENSIONS=1024 \
go test -tags=integration -count=1 -run TestIntegration ./internal/platform/aiclient
```

未设置对应环境变量时用例自动跳过；Key 不写入仓库或日志。

集成用例覆盖：users 唯一索引/大小写不敏感冲突、NULL email 多行、资料更新；model_configs 的 `is_default` 事务切换与按用户/kind 隔离、列表排序与过滤、属主隔离、唯一名称、删除、并发创建默认配置后仍至多一个默认；workflows/workflow_versions 的 JSON 存取、软删除同时下线、乐观锁并发、发布版本事务与并发发布版本号唯一、版本查询与版本历史保留、列表过滤分页；execution 的运行状态机条件更新、node_runs 初始化/重置与 JSON 往返、日志增量、取消标记、终态保护、可见性列表与孤儿 pending 扫描；已发布工作流联表查询。

`go test -race` 需要本机有可用的 C 编译器（Windows 上为 MinGW-w64 `gcc`，且 `CGO_ENABLED=1`）。开发机已通过 winget 安装 `BrechtSanders.WinLibs.POSIX.UCRT`，执行示例：

```bash
export PATH="/c/Users/<user>/AppData/Local/Microsoft/WinGet/Packages/BrechtSanders.WinLibs.POSIX.UCRT_*/mingw64/bin:$PATH"
CGO_ENABLED=1 go test -race ./...
```

`.golangci.yml` 为可选的 lint 配置（golangci-lint v2），未安装时 `go vet` 作为最低门禁。

## 依赖版本说明

按技术栈约定使用 Go 1.24 兼容的最新稳定版本（`go.mod` 中 `go 1.24.1`，`toolchain go1.24.2`；`ledongthuc/pdf` 要求 Go ≥ 1.24.1）：

- `github.com/gin-gonic/gin v1.11.0`、`gorm.io/gorm v1.31.2` + `gorm.io/driver/mysql v1.6.1`
- `github.com/redis/go-redis/v9 v9.22.0`、`github.com/minio/minio-go/v7 v7.0.98`
- `github.com/golang-migrate/migrate/v4 v4.19.1`、`github.com/go-sql-driver/mysql v1.10.2`、`github.com/joho/godotenv v1.5.1`
- P1 新增：`github.com/golang-jwt/jwt/v5 v5.4.0`、`golang.org/x/crypto`（bcrypt）；测试依赖 `github.com/alicebob/miniredis/v2 v2.41.0`
- P4 新增：`github.com/cloudwego/eino v0.9.24`、`github.com/cloudwego/eino-ext/components/model/openai v0.1.13`、`.../model/deepseek v0.1.7`、`.../embedding/openai v0.0.0-20261130133737-03db0f5c5bdf`（Eino 仅封装在 `internal/platform/aiclient` 内，不泄漏到 engine/handler）；纯 Go PDF 文本提取 `github.com/ledongthuc/pdf v0.0.0-20261209143936-5d80f2d4399e`

Qdrant 使用 HTTP REST（`QDRANT_URL`，不新增环境变量）：集合 `kb_{id}` 使用 Cosine 距离并创建 `kb_id`/`document_id` 整型 payload 索引；检索与删除均带 `kb_id`/`document_id` 过滤条件。

文档处理与切分：DocWorker 消费 Redis Stream `flowpilot:stream:docs`（消费组 `doc-workers`，独立租约 `flowpilot:lease:doc:{id}`、XAUTOCLAIM 与孤儿 pending 扫描）——`pending→processing→ready/failed`；从 MinIO 读取原文件，`.txt/.md` 直接解码、`.pdf` 用 `ledongthuc/pdf` 逐页提取（≤200 页、文本 ≤2,000,000 字符、扫描版/无文本报「未提取到文本」，解析异常 recover 并标记失败），统一换行并去除控制字符后切分。切分按字符（rune）进行：每块 ≤ `chunkSize`、重叠 `chunkOverlap` 字符，优先在 `\n\n` 段落边界断开，其次句末标点（`。！？.!?；;`）、换行、空白，最后硬切；按 16 条一批调用 Embeddings，分片写库（先事务删除旧分片再批量插入）后以分片 ID 为 point ID 写入 Qdrant（payload 含 `kb_id/document_id/chunk_id/chunk_index/document_name/content/char_count`），任一步失败标记 `failed`（错误信息 ≤1000 字符且清理已写入的分片/Qdrant 点），重复处理前先按 `document_id` 删除旧向量保证幂等。

（更新的 gin v1.12+/go-redis v9.23+/minio v7.0.99+ 要求 Go 1.25/1.26，不适用于当前 Go 1.24。）

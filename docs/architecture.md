# 02 系统架构设计

## 1. 架构总览

第一版采用**模块化单体**（Modular Monolith）：一个 Go 后端进程，内部按业务模块划分包边界；Web（以及后续的小程序）与后端共享 API 契约；第一版只交付 Web 端，**微信小程序暂缓**（下图中小程序部分为暂缓内容，契约与数据结构保留）；MySQL 存业务与执行数据，Redis 负责运行队列、事件与控制信号、Refresh Token、限流，Qdrant 存向量，MinIO 存原始文件。

```
┌──────────────────────┐        ┌──────────────────────┐
│   Web (React SPA)    │        │  微信小程序 (Taro)    │
│  React Flow 编排      │        │  列表/表单/轮询       │
└──────────┬───────────┘        └──────────┬───────────┘
           │ HTTPS /api/v1 (JWT)            │ HTTPS /api/v1 (JWT)  ← 暂缓
           └───────────────┬────────────────┘
                           ▼
┌──────────────────────────────────────────────────────────────────┐
│                     Go 后端（单进程 flowpilot-server）              │
│                                                                  │
│  Gin Router ── Middleware(requestId / recovery / logger / cors /  │
│               auth / rate limit)                                  │
│      │                                                           │
│      ├─ module/user        认证、用户                              │
│      ├─ module/modelconfig 模型配置（Key 加密）                    │
│      ├─ module/workflow    工作流 CRUD、草稿、版本、发布            │
│      ├─ module/knowledge   知识库、文档、检索                      │
│      ├─ module/execution   运行记录查询、SSE、取消                  │
│      │                                                            │
│      ├─ engine             定义校验、模板、调度器、节点执行器注册表   │
│      │    └─ nodes/        start / end / llm / condition / http / │
│      │                     knowledge                              │
│      ├─ worker             RunWorker（消费 Redis Streams）         │
│      │                     DocWorker（文档处理流水线）              │
│      └─ platform           MySQL / Redis / Qdrant / MinIO /       │
│                            Crypto / Logger / LLM 适配(Eino)        │
└──────┬──────────────┬───────────────┬───────────────┬────────────┘
       ▼              ▼               ▼               ▼
   MySQL 8         Redis 7         Qdrant          MinIO
  业务+运行数据    Streams/PubSub  向量集合         原始文件
                  Token/限流/锁
```

**为什么不是微服务**：个人独立开发，单进程即可完成全部功能；模块边界通过 Go 包与依赖方向约束，而非网络边界；部署、调试、事务一致性成本最低。详见 ADR-0001。

## 2. 技术栈与职责

| 层 | 选型 | 职责 |
| --- | --- | --- |
| 后端语言 | Go 1.24 | — |
| HTTP 框架 | Gin | 路由、中间件、参数绑定 |
| ORM | GORM | MySQL 访问；复杂查询用原生 SQL / Select |
| 配置 | 环境变量 + `.env`（godotenv 仅开发期） | 12-Factor；不用配置中心 |
| 日志 | 标准库 `log/slog`（JSON Handler） | 结构化日志 |
| 迁移 | `golang-migrate`（SQL 文件，embed 到 `cmd/migrate`） | 版本化 DDL |
| 缓存/队列 | Redis 7（`go-redis/v9`） | Streams 队列、Pub/Sub、Refresh Token、限流、分布式锁 |
| 向量库 | Qdrant（官方 Go client） | 知识库向量存取与检索 |
| 对象存储 | MinIO（`minio-go/v7`） | 知识库原始文件 |
| AI 能力 | Eino（`eino` + `eino-ext` 组件，版本开发时锁定） | 对话模型调用、Embedding、向量检索，后续 Agent/Tool Calling |
| 认证 | `golang-jwt/jwt/v5` + bcrypt | Access Token；Refresh Token 为不透明随机串 |
| Web | React + TypeScript + Vite + Tailwind + shadcn/ui + React Flow（`@xyflow/react`） | 编排与调试 |
| 小程序（暂缓） | Taro + React + TypeScript | 运行端，不纳入第一版 |

## 3. 仓库目录结构

仓库为多端单仓库（monorepo）。**前后端可以独立开发，但 API 契约、数据结构、业务规则必须统一**——唯一来源是 `docs/`，其中 `docs/api/openapi.yaml` 是接口字段级契约，`docs/workflow-engine.md` 是工作流数据结构与执行语义，`AGENTS.md` 是前后端共同遵守的总规范。

```
FlowPilot/
├── AGENTS.md                        # 项目总规范，前后端共同遵守
├── README.md                        # 项目介绍、快速开始、文档导航
├── docs/
│   ├── requirements.md              # 产品需求文档
│   ├── architecture.md              # 系统架构
│   ├── database.md                  # 数据库设计
│   ├── workflow-engine.md           # 工作流引擎设计（定义 Schema / 模板 / 条件 / 调度语义 / 校验规则）
│   ├── api/
│   │   ├── openapi.yaml             # API 契约（OpenAPI 3.0，字段级唯一来源）
│   │   └── README.md                # API 约定、业务错误码、SSE 事件、权限矩阵、前端消费约定
│   ├── adr/                         # 架构决策记录（ADR-0001 ~ 0006）
│   ├── roadmap.md                   # 开发阶段划分与验收
│   └── risks.md                     # 风险分析
│
├── backend/                         # Go 后端
│   ├── go.mod                       # module github.com/zhian9/FlowPilot/backend（与 GitHub 仓库地址一致）
│   ├── cmd/
│   │   ├── server/main.go           # 组装依赖，启动 HTTP + Worker，优雅退出
│   │   └── migrate/main.go          # 执行 SQL 迁移
│   ├── configs/                     # 配置模板：.env.example（开发期可复制为 .env；生产由环境变量注入）
│   ├── migrations/                  # 0001_init.up.sql / .down.sql ...
│   └── internal/
│       ├── config/                  # 配置结构与加载校验（环境变量优先）
│       ├── platform/                # 基础设施适配
│       │   ├── mysql/  redis/  qdrant/  minio/
│       │   ├── crypto/              # AES-256-GCM 加解密
│       │   ├── logger/  httpx/      # slog 初始化；出站 HTTP 客户端（超时/SSRF）
│       │   └── aiclient/            # Eino 适配层：ChatModel / Embedder
│       ├── server/                  # Gin engine 构建、路由注册、中间件
│       ├── response/                # 统一响应包、业务错误类型与错误码
│       ├── module/
│       │   ├── user/                # handler / service / repo / model
│       │   ├── modelconfig/
│       │   ├── workflow/
│       │   ├── knowledge/
│       │   └── execution/           # 运行查询、SSE、取消
│       ├── engine/
│       │   ├── definition/          # 定义结构、解析、校验（纯函数，无 IO）
│       │   ├── template/            # 模板解析与求值（纯函数）
│       │   ├── condition/           # 条件表达式求值（纯函数）
│       │   ├── graph/               # 拓扑、祖先判定、边状态机（纯函数）
│       │   ├── registry.go          # 节点类型 → Executor 注册表
│       │   ├── executor.go          # Executor 接口、NodeRequest / NodeResult
│       │   ├── scheduler.go         # 单次运行调度循环
│       │   └── nodes/               # start end llm condition http knowledge
│       └── worker/
│           ├── run_worker.go        # Redis Streams 消费 + 运行执行
│           └── doc_worker.go        # 文档解析/切分/向量化
│
├── web/                             # Web 管理平台（React + Vite + TypeScript）
│   ├── src/
│   └── ...
│
├── miniprogram/                     # 微信小程序（Taro + React + TypeScript，暂缓，仅保留占位）
│   ├── src/
│   └── ...
│
├── deploy/                          # Docker Compose 等部署配置
│   ├── docker-compose.yml           # mysql redis qdrant minio（可选 backend/web）
│   └── .env.example
│
└── Makefile
```

说明：

- `backend/configs/` 只放模板与开发期本地配置，**不存放任何真实密钥**；`.env` 被 `.gitignore` 忽略。配置一律通过环境变量注入（12-Factor），代码中不出现配置文件解析分支。
- `docs/` 下除 `api/openapi.yaml` 外的 Markdown 文档是"为什么这样做"与业务规则的说明；接口字段以 `openapi.yaml` 为准，两者冲突时先修文档再改代码。
- `web/`、`miniprogram/`、`backend/` 的代码目录在 P0 阶段创建（`roadmap.md` P0），本阶段只确定结构与契约。

### 3.1 模块内部结构

每个业务模块保持薄三层，不为了分层而分层：

```
module/workflow/
  handler.go    # HTTP 绑定、参数校验、调用 service、组装响应
  service.go    # 业务规则、事务边界、权限校验、调用 engine 校验器
  repo.go       # GORM 查询（只在本包可见的接口）
  model.go      # GORM 模型（与 DB 一一对应）
  dto.go        # 请求/响应结构
```

依赖方向（只允许自上而下，禁止反向与跨模块直接访问 repo）：

```
handler → service → repo → GORM
                ↘ engine（纯函数）/ platform/aiclient / platform/redis
module A 需要 module B 的能力时：通过构造注入 B 导出的 Service 接口，禁止直接读 B 的表
```

- 不引入 DI 框架：在 `cmd/server/main.go` 中**手动构造函数注入**（`NewRepo → NewService → NewHandler`），依赖关系一眼可见，符合"显式优于隐式"。
- 不引入 `pkg/` 目录：没有对外复用的库。
- 接口只在**需要替换实现或测试替身**处定义（如 `Executor`、`ChatClient`、`Embedder`），不为每个 service 生成接口。

## 4. 请求处理链路

```
HTTP Request
 → RequestID 中间件（生成/透传 X-Request-ID，写入 context 与日志）
 → Recovery（panic → 500 统一响应 + 堆栈日志）
 → Access Log（方法、路径、状态码、耗时、userId、requestId）
 → CORS（白名单）
 → Auth（解析 Bearer JWT → userId 入 context；公开路由跳过）
 → RateLimit（仅登录/注册/重发等敏感接口）
 → Handler → Service → Repo
 → response.OK / response.Error（统一信封，见 api/README.md）
```

- 错误统一用 `*response.AppError{HTTPStatus, Code, Message, Details}`，service 返回它或包装后的 error，handler 用 `response.Error(c, err)` 转换；未识别错误记 error 日志并返回 `50001`，不泄露 SQL/堆栈。
- 优雅退出：监听 `SIGINT/SIGTERM` → 停止接收新请求（`http.Server.Shutdown`）→ 通知 Worker 停止领取新任务并等待在途任务完成（上限 30s）→ 关闭连接。

## 5. 执行引擎设计

### 5.1 运行生命周期

```
POST /workflows/:id/runs
  1. 鉴权 + 校验 mode 权限（debug=所有者；published=已发布）
  2. 选定 definition 快照（debug=当前草稿；published=published_version）
  3. 校验运行输入（start.inputs：必填、类型、默认值）
  4. 事务：插入 workflow_runs(status=pending, definition_snapshot, input)
  5. XADD flowpilot:stream:runs {runId}
  6. 返回 202 + run

RunWorker（N 个 goroutine，XREADGROUP GROUP engine-workers）
  7. 读取消息 → 加载 run；条件更新 status pending→running（被取消则直接终结）
  8. 初始化调度器：加载 definition、已有 node_runs（崩溃恢复时）
  9. 调度循环（见 5.3）→ 终结 run（succeeded/failed/canceled/timed_out）
  10. 写终态（条件更新）→ 发布 run.finished 事件 → XACK
```

- **为什么队列用 Redis Streams 而不是 List**：消费组 + `XACK` + `XAUTOCLAIM` 原生支持"已投递未确认"回收，崩溃恢复不需要自己造轮子。Redis 5.0+ 内置，不引入新中间件。详见 ADR-0003。
- **租约与恢复**：Worker 每 10s 刷新 `flowpilot:lease:run:{runId}`（TTL 30s）。启动时及每 30s 执行一次 `XAUTOCLAIM`（min-idle-time 90s）回收失联消息；恢复运行时，已 `succeeded` 的 node_run 不重跑（输出从 DB 读取），`running` 的 node_run 重置为 `pending` 并清空本次尝试，从调度循环继续。语义为**节点级至少一次**：有副作用的 HTTP 节点可能被重复调用，文档中明确提示。
- **取消**：`POST /runs/:id/cancel` 先把 `cancel_requested_at` 写入 DB（条件：status ∈ pending/running），再 `PUBLISH flowpilot:run:control:{runId} {"action":"cancel"}`。Worker 执行运行期间订阅该频道，收到后调用运行 context 的 `cancel()`；若运行仍在队列中未开始，Worker 领取后发现 `cancel_requested_at` 非空直接终结为 `canceled`。订阅丢失也没关系：调度器在每次节点状态变化时检查 DB 中的取消标记作为兜底。

### 5.2 节点执行器接口

```go
// engine/executor.go（示意，实际字段以 workflow-engine.md为准）
type NodeRequest struct {
    RunID    int64
    Node     definition.Node          // 已解析的节点定义
    Inputs   map[string]any           // start 节点：运行输入；其他节点：保留
    Scope    *template.Scope          // 可引用的上游输出（只读快照）
    Log      func(level, msg string, fields map[string]any)
    Emit     func(event string, data any) // 进度事件（如 LLM 开始/结束）
}

type NodeResult struct {
    Output    map[string]any
    Truncated bool
}

type Executor interface {
    Type() string
    DefaultTimeout() time.Duration
    // Validate 校验节点 config 的结构与语义；返回带字段路径的错误列表
    Validate(node definition.Node, vc *ValidateContext) []definition.ValidationError
    // Execute 执行节点；返回 error 时由调度器按错误类型判断是否可重试
    Execute(ctx context.Context, req NodeRequest) (NodeResult, error)
}
```

- 调度器统一负责：超时（`context.WithTimeout`）、重试（指数退避）、状态落库、日志、事件发布；执行器只关心"给我输入和 ctx，返回输出或错误"。
- 错误分类：执行器返回 `*engine.NodeError{Code, Message, Retryable bool, Cause error}`。调度器仅对 `Retryable=true` 且 `attempt < maxAttempts` 重试。
- 节点通过 `registry.go` 注册：`engine.Register(nodes.NewStart())` 等。新增节点类型 = 新增一个执行器 + 注册 + 前端配置面板，不改调度器。第二版的 Agent/Human Approval/Code 即通过此机制接入。

### 5.3 调度语义（摘要，完整定义见 workflow-engine.md第 6 节）

- 边的状态只有两种：`fired`（已触发）或 `skipped`（已跳过）。
- 节点**可执行**：所有入边都已解析，且全部为 `fired`。
- 节点**跳过**：所有入边都已解析，且至少一条为 `skipped`；该节点的所有出边随即标为 `skipped`，继续传播。
- 普通节点成功 → 所有出边 `fired`；`condition` 节点 → 只有 `sourceHandle` 等于结果（`"true"`/`"false"`）的出边 `fired`，其余 `skipped`。
- `start` 无入边、创建运行后直接可执行；普通节点为严格 AND 汇合（全部入边 `fired` 才执行）；`end` 为 OR 汇合（全部入边解析且至少一条 `fired` 即执行），支持条件分支各自连到不同的 `end`。运行输出取第一个成功执行的 `end`（按 `end.id` 字典序最小者）。完整规则见 workflow-engine.md 7.2。
- 就绪节点进入 ready 队列，由调度器并发执行（上限 `runParallelism`，默认 4，配置项 `ENGINE_RUN_PARALLELISM`）；每个节点完成后向调度器回报，重新计算就绪集合；直到没有可执行节点且没有在途节点，或首个节点最终失败。
- 失败处理：节点重试耗尽或返回不可重试错误 → 运行立即标记 `failed`（记录失败 node_run 的错误码与信息），取消所有在途节点的 context，不再触发新节点；未开始节点保持 `pending`（不写成 skipped，便于区分"未执行"与"分支跳过"）。
- 取消处理：行为与失败相同，运行终态为 `canceled`，运行 `errorCode=RUN_CANCELED`；未开始节点保持 `pending`。
- 运行超时：运行 context 带整体超时（`ENGINE_RUN_TIMEOUT_MS`，默认 600000）；到期后运行终态 `timed_out`、`errorCode=RUN_TIMEOUT`。

### 5.4 事件发布

- 状态落库后发布事件：`PUBLISH flowpilot:run:events:{runId}` 负载为 JSON 事件（与 SSE 的 `data` 一致）。
- Web 端 SSE Handler：`GET /runs/:id/events` → 校验权限 → 先发送当前运行快照事件（`run.snapshot`）→ `SUBSCRIBE` 对应频道 → 原样转发 → 收到 `run.finished` 或客户端断开后结束；每 15s 发送注释行心跳。
- 事件是**尽力而为**的实时通知，不是事实来源：断线后前端调用 `GET /runs/:id` 与 `GET /runs/:id/logs?afterId=` 补齐。SSE 使用 `fetch` + `ReadableStream` 实现（`EventSource` 无法携带 `Authorization` 头）。
- （暂缓）小程序不支持 SSE，使用轮询 `GET /runs/:id`（返回 nodeRuns 摘要）。

## 6. AI 能力边界（Eino 的职责）

**原则**：工作流定义、DAG 解析、节点调度、状态持久化、模板与条件求值全部由项目自己实现；Eino 只出现在 `platform/aiclient` 适配层内部，对上暴露项目自己的窄接口：

```go
// platform/aiclient（示意）
type ChatRequest struct {
    BaseURL, APIKey, Model string
    System, User           string
    Temperature            float64
    MaxTokens              int
}
type ChatResponse struct{ Text string; PromptTokens, CompletionTokens int }

type ChatClient interface {
    Chat(ctx context.Context, req ChatRequest) (ChatResponse, error)
}

type Embedder interface {
    Embed(ctx context.Context, cfg EmbedConfig, texts []string) ([][]float32, error)
}
```

- `llm` 节点执行器：模板求值出 system/user prompt → `ChatClient.Chat` → 输出 `{"text": "..."}`。内部用 Eino 的 ChatModel 组件（`eino-ext` 的 deepseek / openai 组件，按开发时锁定的版本为准）；DeepSeek 与 OpenAI 兼容服务统一走 OpenAI 兼容组件，DeepSeek 亦可使用官方组件（如存在）。
- `knowledge` 节点执行器：模板求值出 query → `Embedder.Embed` → Qdrant 检索（按 `kb_id` 过滤）→ 输出 `{chunks, context}`。第一版检索直接查 Qdrant（带 payload），不强依赖 Eino Retriever；Eino 的 embedding/retriever 组件作为可选实现，接口不变。
- 这样隔离的好处：Eino 版本升级或 API 变动只影响 `aiclient` 一个包；单元测试可以注入假实现；第二版 Agent 节点（Eino ReAct + Tool Calling）也作为新的节点执行器加入，不侵入引擎。
- **不在第一版**：Eino Graph/Chain 编排、Eino 的 Checkpoint/State、流式回调。原因：工作流编排是自己的卖点，且 Eino 的编排抽象与我们的持久化/取消/分支语义并不完全一致。

## 7. 知识库流水线

```
上传（≤20MB，.txt/.md/.pdf）或粘贴文本
  → 校验扩展名、大小、名称/内容非空
  → MinIO PutObject：文件 kb/{kbId}/{uuid}{ext}；文本 kb/{kbId}/text/{uuid}.txt
  → INSERT kb_documents(status=pending) → XADD flowpilot:stream:docs {documentId}
  → 返回 201

DocWorker（消费组 doc-workers，租约 flowpilot:lease:doc:{id}）
  → pending→processing
  → 读取 MinIO 对象 → 解析（txt/md 直接读；pdf 见 7.1）→ 规范化
  → 切分（7.2）→ 16 片/批调用 Embedder
  → 先按 document_id 删除旧 Qdrant 点 → 事务内删旧分片 + 插入 kb_chunks
  → Qdrant Upsert（point id = chunk_id，payload 见 7.3）
  → status=ready，chunk_count=N；任一环节失败 → 清理已写数据、status=failed + error_message
```

### 7.1 解析与规范化

- `.txt` / `.md` 直接读取；`.pdf` 使用纯 Go 库 `github.com/ledongthuc/pdf`（无 CGO，要求 Go ≥ 1.24.1）。限制 ≤200 页、提取文本 ≤2,000,000 字符；扫描版或无文本 →「未提取到文本（可能是扫描版 PDF）」；解析器 panic 用 `recover` 转为「PDF 解析失败：文件格式异常」。
- 规范化：非法 UTF-8 字节替换为空；`
` / `` → `
`；去控制字符（保留 `
`、`	`）与 BOM/零宽空格；去首尾空白；空文本报错。

### 7.2 切分算法

- 按 Unicode 字符（rune）切分：每片 ≤ `chunkSize` rune，相邻片重叠 `overlap` rune（`100 ≤ chunkSize ≤ 2000`，`0 ≤ overlap ≤ chunkSize/2`）。
- 从 `pos` 取窗口 `[pos, pos+chunkSize)`；若未到文本末尾，在 `[pos+minChunk, pos+chunkSize)` 内从后向前找最佳断点，优先级：① 段落边界 `

`（在第二个 `
` 之后断开）；② 句末标点 `。！？.!?；;`（标点之后）；③ 换行 `
`；④ 任意空白；⑤ 都没有则硬切到 `chunkSize`。其中 `minChunk = max(chunkSize/4, overlap+1, 1)`。
- 每片 `TrimSpace`，空片丢弃；下一片起点 `next = max(end - overlap, pos + 1)`（`overlap=0` 时不重叠）。
- 分片文本写 `kb_chunks`（`char_count` 按 rune 计，为分片文本事实来源）；向量按每批 16 片调用 Embedder（不向上游传 `dimensions`，本地校验返回维度等于知识库 `dimensions`）。

### 7.3 向量存取（Qdrant HTTP REST，复用 `QDRANT_URL`）

- 集合 `kb_{id}`：`PUT /collections/{name}`（`vectors: {size, distance: Cosine}`）；为 `kb_id`、`document_id` 建立 integer payload 索引（`PUT /collections/{name}/index?wait=true`）。Qdrant 创建失败返回 `50301` 并删除已插入的知识库记录。
- Upsert：`PUT /collections/{name}/points?wait=true`，point id = `kb_chunks.id`，payload：`kb_id / document_id / chunk_id / chunk_index / document_name / content / char_count`。
- 删除文档：`POST /collections/{name}/points/delete?wait=true`（filter `must match document_id`）；删除知识库：`DELETE /collections/{name}`（404 视为已删除）。
- 检索：`POST /collections/{name}/points/search`（vector、limit=topK、with_payload、score_threshold、filter `must match kb_id`）。
- 第一版不引入 gRPC 客户端，不新增环境变量。

### 7.4 失败处理、幂等与输出

- 处理前先按 `document_id` 删除旧点（重跑幂等）；`kb_chunks` 删旧插新在 DB 事务内，Qdrant upsert 在事务外（不在事务内调用外部服务）。失败时尽力清理已写分片与 Qdrant 点，文档置 `failed`，`error_message` 为中文可读原因（≤1000 字符，不含密钥）。
- 删除文档：Qdrant 点 → MinIO 对象 → DB（级联 chunks）；删除知识库：Qdrant 集合 → MinIO 前缀 `kb/{id}/` → DB。外部删除失败记日志并尽力继续。
- 检索输出 `context`：`[{i}] (来源: {documentName}#{chunkIndex})
{content}`，条目间以 `

` 分隔，总长超过 8000 字符截断并追加 `
...(已截断)`，便于直接注入 LLM 提示词。

## 8. 数据存储职责划分

| 存储 | 存什么 | 不存什么 |
| --- | --- | --- |
| MySQL 8 | 用户、模型配置（密文 Key）、工作流草稿与版本、运行与节点运行记录、日志、知识库元数据、文档元数据、分片文本 | 向量、原始文件 |
| Redis 7 | Stream：`flowpilot:stream:runs`、`flowpilot:stream:docs`；Pub/Sub：`flowpilot:run:events:{runId}`、`flowpilot:run:control:{runId}`；Refresh Token（键存哈希）；租约 `flowpilot:lease:run:{runId}`；限流计数；迁移锁 | 业务事实数据（可丢，丢了可从 MySQL 恢复/重建） |
| Qdrant | 每个知识库一个集合 `kb_{kbId}`，向量 + payload（含分片内容与来源） | 业务主数据 |
| MinIO | 原始上传文件，桶 `flowpilot-kb` | 结构化数据 |

## 9. 鉴权与安全设计

- **认证**：Access Token = JWT HS256，`sub=userId`，`exp=30min`，`jti`，密钥来自 `JWT_SECRET`（≥32 字节）。Refresh Token = 32 字节随机数的 base64url，Redis 键 `auth:refresh:{sha256(token)}` → `{userId}`，TTL 14 天；刷新时删除旧键并签发新对（轮换）；登出删除当前键。
- **微信登录（暂缓，第一版不实现）**：接口契约保留，后端固定返回 `50301`（"微信小程序登录暂缓/未配置"）。恢复实现时：`POST /auth/wechat/login {code}` → 后端用 `WECHAT_APPID/WECHAT_SECRET` 调 `jscode2session` → `openid` → 查 `user_identities(provider='wechat_mini', open_id)` → 不存在则创建 `users`（随机用户名 `wx_xxxx`，无密码）+ 绑定 → 签发与服务端账号相同的 Token。
- **授权**：每个查询按 `user_id` 过滤归属；跨用户访问返回 404（不泄露资源是否存在）或 403（仅对已发布工作流运行等确知存在的场景）。权限矩阵见 api/README.md 第 7 节。
- **API Key 加密**：`MODEL_CONFIG_ENC_KEY` = 32 字节密钥（base64），AES-256-GCM，随机 12 字节 nonce 前置；存储格式 `base64(nonce || ciphertext || tag)`；`api_key_last4` 明文存末 4 位用于展示。密钥丢失即无法解密，文档提示备份。
- **SSRF 防护（http 节点）**：仅允许 `http/https`；解析目标主机全部 IP，任一落在回环、私网、链路本地、CGNAT、组播、未指定地址（含 `169.254.169.254`）即拒绝（错误码 `SSRF_BLOCKED`）；自定义 `DialContext` 绑定已校验的 IP 防 DNS Rebinding；最多 3 次重定向且每次跳转重新校验；不自动附带任何凭证；响应体读取上限 1MB（超出截断并标记）；连接超时 5s、总超时取节点超时。提供配置开关 `HTTP_NODE_ALLOW_PRIVATE=false` 仅用于本地演示调试，默认关闭。
- **上传安全**：扩展名白名单 + 大小上限 + MIME 嗅探；PDF 解析限制页数/文本长度（防止解析炸弹）；对象键使用随机 UUID，不使用用户文件名作为路径。
- **其他**：CORS 允许来源来自 `CORS_ALLOWED_ORIGINS`；Gin `MaxBytesReader` 限制请求体（JSON ≤ 1MB，上传 ≤ 20MB）；不在日志中打印 Token、密码、API Key。

## 10. 配置项清单（环境变量）

| 变量 | 说明 | 示例/默认 |
| --- | --- | --- |
| `APP_ENV` | 运行环境 | `development` / `production` |
| `HTTP_ADDR` | 监听地址 | `:8080` |
| `MYSQL_DSN` | MySQL DSN | `flowpilot:flowpilot@tcp(127.0.0.1:3306)/flowpilot?parseTime=true&loc=UTC&charset=utf8mb4` |
| `REDIS_ADDR` / `REDIS_PASSWORD` / `REDIS_DB` | Redis | `127.0.0.1:6379` |
| `QDRANT_URL` / `QDRANT_API_KEY` | Qdrant | `http://127.0.0.1:6333` |
| `MINIO_ENDPOINT` / `MINIO_ACCESS_KEY` / `MINIO_SECRET_KEY` / `MINIO_BUCKET` / `MINIO_USE_SSL` | MinIO | `127.0.0.1:9000` / `flowpilot-kb` / `false` |
| `JWT_SECRET` | JWT 签名密钥（≥32 字节） | 无默认，必填 |
| `ACCESS_TOKEN_TTL` / `REFRESH_TOKEN_TTL` | Token 有效期 | `30m` / `336h` |
| `MODEL_CONFIG_ENC_KEY` | API Key 加密主密钥（base64，32 字节） | 无默认，必填 |
| `WECHAT_APPID` / `WECHAT_SECRET` | （暂缓）小程序凭据；第一版不使用，可留空 | 空 |
| `ENGINE_WORKERS` | RunWorker 并发运行数 | `4` |
| `ENGINE_RUN_PARALLELISM` | 单运行节点并发上限 | `4` |
| `ENGINE_RUN_TIMEOUT_MS` | 运行整体超时 | `600000` |
| `DOC_WORKERS` | DocWorker 并发数 | `2` |
| `HTTP_NODE_ALLOW_PRIVATE` | 允许 http 节点访问内网（仅本地调试） | `false` |
| `CORS_ALLOWED_ORIGINS` | 逗号分隔 | `http://localhost:5173` |
| `RATE_LIMIT_LOGIN_MAX_ATTEMPTS` / `RATE_LIMIT_LOGIN_WINDOW` | 同一用户名连续登录失败上限 / 窗口 | `5` / `5m` |
| `RATE_LIMIT_MAX_CONCURRENT_RUNS` | 单用户同时 `pending`/`running` 的运行数上限 | `2` |
| `RATE_LIMIT_DAILY_RUNS` | 单用户每日创建运行数上限 | `200` |

启动时 `config.Load()` 校验必填项与密钥长度，缺失即失败退出并打印明确提示。

说明：`MINIO_ACCESS_KEY` / `MINIO_SECRET_KEY` 为必填（不设代码内默认值，避免硬编码凭据；与 `deploy/.env` 的 `MINIO_ROOT_USER` / `MINIO_ROOT_PASSWORD` 保持一致）。Qdrant 在 P0 的健康检查使用 HTTP `QDRANT_URL` 的 `/healthz`；P4 实现向量检索时再确定使用 REST 还是 gRPC 官方客户端（若用 gRPC 需新增 `QDRANT_GRPC_ADDR` 并同步本节）。

## 11. 部署拓扑（Docker Compose）

- `deploy/docker-compose.yml` 包含：`mysql:8.0`（挂载数据卷、初始化库 `flowpilot`）、`redis:7`（AOF 可选）、`qdrant/qdrant`（卷）、`minio/minio`（卷，控制台 9001 端口）。
- 开发模式：仅用 Compose 起 4 个中间件，后端 `go run ./cmd/server`，Web `pnpm dev`（代理 `/api` 到 `:8080`）。
- 演示/部署模式（可选）：Compose 追加 `backend`（多阶段 Dockerfile）与 `web`（Nginx 静态托管 + 反代 `/api`）；SSE 需关闭 Nginx 对 `/api/v1/runs/*/events` 的缓冲（`proxy_buffering off`）。
- 健康检查：Compose 中为 mysql/redis/qdrant/minio 配置 healthcheck；后端 `/readyz` 逐项探测。

## 12. 可观测性

- 日志字段约定：`ts`、`level`、`msg`、`requestId`、`userId`、`runId`、`nodeId`、`module`、`err`、`durationMs`。
- 每个节点执行完成记录一条 info 日志（节点、状态、耗时、尝试次数）；失败记录 error 日志（错误码、原因）。
- 运行日志（用户可见）存 `run_logs`，与系统日志分离：前者面向调试展示，后者面向开发者排查。
- 第一版不引入 Prometheus/Tracing；`/readyz` 返回各依赖状态即可。可作为论文"后续工作"。

## 13. 关键设计决策索引

- ADR-0001：模块化单体 + 按业务模块组织目录（本文件第 1、3 节）
- ADR-0002：自研 DAG 引擎，Eino 只负责 AI 能力（第 5、6 节）
- ADR-0003：Redis Streams 异步执行 + SSE/轮询通知（第 5.1、5.4 节）
- ADR-0004：草稿 + 不可变发布版本（requirements.md FR-WF，api/README.md 接口）
- ADR-0005：双端认证（第 9 节）
- ADR-0006：受限模板与条件表达式，不引入通用脚本引擎（workflow-engine.md）

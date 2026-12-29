# FlowPilot 项目总规范（AGENTS.md）

本文件是 FlowPilot 的项目总规范，**后端、Web（以及后续的小程序）所有参与者（包括 AI 编码助手）共同遵守**。

> 范围说明：第一版只交付 Web 端（后端 + Web）；**微信小程序暂缓**，不纳入当前排期，但相关 API 契约（`/auth/wechat/login`、`X-Client: miniprogram`、`trigger_source=miniprogram`、`/published-workflows`）与 `miniprogram/` 目录保留。
更细的规则在 `docs/` 各文档中，本文件规定"什么必须统一、去哪里查、按什么顺序改"。

## 1. 项目定位

FlowPilot 是一个基于大语言模型的 Agent 工作流平台：用户在 Web 端用 React Flow 可视化编排工作流（组合 LLM、条件判断、HTTP 请求、知识库检索等节点），发布后可通过 Web 触发执行，并查看完整的执行过程与结果（微信小程序暂缓到后续版本，契约保留）。

- 不是通用聊天网站，也不是固定流程管理系统。
- 核心价值：可视化编排 → 自研引擎解析调度 → 集成 LLM / RAG → 执行过程可观测 → 后端 API 与前端解耦（第一版交付 Web，后续接入小程序时共享同一套 API 与数据）。

## 2. 技术栈（不得随意增加）

| 端 | 技术栈 |
| --- | --- |
| 后端 | Go 1.24、Gin、GORM、MySQL 8、Redis 7、Eino、Qdrant、MinIO、Docker Compose |
| Web | React、TypeScript、Vite、Tailwind CSS、shadcn/ui、React Flow（`@xyflow/react`） |
| 小程序（暂缓） | Taro + React + TypeScript（`miniprogram/`），不纳入第一版 |
| AI | DeepSeek（对话）、OpenAI 兼容 Embedding 服务、Eino、Tool Calling、RAG（第一版用到对话与向量） |

## 3. 仓库结构

```
FlowPilot/
├── AGENTS.md                  # 本文件：项目总规范
├── README.md                  # 项目介绍与快速开始
├── docs/                      # 设计的唯一来源（契约、数据结构、业务规则）
│   ├── requirements.md        # 产品需求（含第一版范围与"明确不做"）
│   ├── architecture.md        # 系统架构
│   ├── database.md            # 数据库设计
│   ├── workflow-engine.md     # 工作流定义 Schema、模板/条件、调度语义、校验规则
│   ├── api/openapi.yaml       # API 契约（字段级唯一来源）
│   ├── api/README.md          # API 约定、错误码、SSE、权限矩阵、前端消费约定
│   ├── adr/                   # 架构决策记录
│   ├── roadmap.md             # 开发阶段与验收标准
│   └── risks.md               # 风险与应对
├── backend/                   # Go 后端（cmd / internal / configs / migrations）
├── web/                       # Web 管理平台（React SPA）
├── miniprogram/               # 微信小程序（Taro，暂缓，仅保留占位）
└── deploy/                    # Docker Compose 等部署配置
```

## 4. 第一原则：前后端独立开发，但契约必须统一

前后端可以并行、独立开发，但以下内容**只有一个来源**，任何一端不得自行发明或偏离：

| 统一内容 | 唯一来源 | 说明 |
| --- | --- | --- |
| API 路径、方法、请求/响应字段、类型、枚举 | `docs/api/openapi.yaml` | 字段级契约；后端 JSON tag 与前端类型都必须与之一致 |
| 响应信封、业务错误码、分页、SSE 事件、权限矩阵 | `docs/api/README.md` | |
| 工作流定义 JSON、节点配置与输出、模板/条件语法、执行语义、校验错误码 | `docs/workflow-engine.md` | 后端校验器/引擎与 Web 编辑器的共同契约 |
| 数据库表结构 | `docs/database.md` | 只允许后端访问；前端不得假设数据库字段 |
| 业务规则、范围、优先级 | `docs/requirements.md` | 需求编号 `FR-*` |
| 环境变量与部署 | `docs/architecture.md` 第 10、11 节 | |

**变更顺序（硬性）**：

1. 先改 `docs/`（契约/规则）并在提交说明中注明影响的端。
2. 再改后端实现与迁移。
3. 再改 Web（以及后续的小程序）消费代码。
4. 不允许"代码先改、文档后补"；不允许前端依赖未写入 `openapi.yaml` 的字段；不允许后端返回契约外的字段名。

**未知即提问/查文档**：不得虚构 API、数据库字段、错误码、节点类型或业务规则。文档没有的，先补文档再实现。

## 5. 核心架构原则

1. 第一版为**模块化单体**，不做微服务，不引入 Kafka/RabbitMQ/Kubernetes 等额外中间件。
2. 工作流定义、DAG 解析、节点调度、状态持久化由项目自行实现（`backend/internal/engine`）。
3. Eino 只负责 LLM、Embedding、后续的 Agent / Tool Calling / RAG 能力，且只能出现在 `backend/internal/platform/aiclient` 内部；引擎与节点执行器依赖项目自定义的 `ChatClient` / `Embedder` 接口。
4. 所有节点有统一的输入、输出、执行状态定义（见 `workflow-engine.md` 第 3、4、7 节）。
5. 执行必须支持日志、异常处理（失败快速终止 + 可重试错误重试）、超时控制与取消。
6. 后端 API 与前端解耦：第一版只交付 Web；后续接入微信小程序时共用同一套 `/api/v1`，不按端复制接口。
7. 后端契约先定义、前端再消费（见第 4 节）。
8. **任何角色（包括 AI 助手）不得直接操作数据库**：数据只能通过后端业务模块（`internal/module/*` 的 service）访问，不允许写脚本绕过业务层改库。
9. 所有用户数据必须做身份与归属校验：查询带 `user_id` 条件；越权访问不可见资源返回 `40401`。

## 6. 第一版范围

第一版必须实现 6 种节点：`start`、`end`、`llm`、`condition`、`http`、`knowledge`。
第二版（进行中）新增 `agent` 节点（受限 Tool Calling，契约见 `docs/workflow-engine.md` 4.7 与 ADR-0007）、`json_parse` 节点（4.8）、`human_approval` 节点（4.9 与 ADR-0008）与受限 `code` 节点（4.10 与 ADR-0009）；未定义节点类型仍以 `UNKNOWN_NODE_TYPE` 拒绝。
其余"明确不做"的内容见 `docs/requirements.md` 第 3.2 节。新增想法先记录、不改当期范围。

## 7. 跨端共享约定

| 约定 | 规则 |
| --- | --- |
| Base Path | `/api/v1`；健康检查 `/healthz`、`/readyz` 例外 |
| 认证 | `Authorization: Bearer <accessToken>`；Access Token + Refresh Token（刷新时轮换）；Web 与后续小程序共用 |
| 客户端标识 | `X-Client: web \| miniprogram` |
| 响应信封 | `{ code, message, data, requestId }`；成功 `code=0`；错误码表见 `docs/api/README.md` 2.1 |
| 工作流校验错误 | `data.errors[] = { code, nodeId, edgeId, path, message }`；`code` 见 `workflow-engine.md` 第 8 节 |
| 运行/节点错误 | 字符串错误码（如 `LLM_CALL_FAILED`、`RUN_TIMEOUT`），见 `workflow-engine.md` 7.5 |
| 时间 | UTC，ISO 8601 毫秒，例如 `2026-12-29T10:00:00.000Z`；数据库统一存 UTC |
| ID | `int64` 正整数；JSON 中为 number |
| 命名 | JSON：lowerCamelCase；数据库：snake_case；Go：导出 PascalCase / 未导出 camelCase；React 组件 PascalCase |
| 枚举 | 以后端文档/OpenAPI 的定义为准，前端不得自造新枚举值；展示文案可本地化 |
| 分页 | `page`（从 1）、`pageSize`（1～100，默认 20）；响应 `{ items, total, page, pageSize }` |
| 404 还是 403 | 不可见资源（他人未发布工作流、他人模型配置/知识库）→ `40401`；已发布但明确无权限的操作 → `40401`/`40301`，以 `api/README.md` 第 7 节权限矩阵为准 |
| 实时性 | Web 用 SSE（`fetch` + `ReadableStream`，不能带 `EventSource`）；后续小程序用轮询 `GET /runs/{id}`（暂缓）；事实来源始终是 REST 查询 |
| 时间与状态口径 | 运行非终态 `pending`/`running`；终态 `succeeded`/`failed`/`canceled`/`timed_out`。节点状态 `pending`/`running`/`succeeded`/`failed`/`skipped`/`canceled` |

## 8. 后端规范（Go）

- 涉及任何 Go 代码的编写、评审、重构、测试、调试、依赖选择前，先调用 `golang-how-to` 及对应 `golang-*` 技能（全局偏好，不因本文件而省略）。
- 目录与分层以 `docs/architecture.md` 第 3 节为准：
  - `internal/module/<module>/{handler,service,repo,model,dto}.go`；模块间只通过导出的 Service 方法协作，不跨模块读表。
  - `internal/engine/*` 为纯逻辑（定义、校验、模板、条件、图、调度器）；`internal/engine/nodes/*` 为节点执行器。
  - `internal/platform/*` 为基础设施适配（mysql/redis/qdrant/minio/crypto/logger/httpx/aiclient）。
  - `cmd/server`、`cmd/migrate` 只做组装与启动；依赖手动构造函数注入，不引入 DI 框架。
- 配置：一律环境变量（12-Factor）；`backend/configs/.env.example` 是模板，`.env` 不入库；启动时校验必填项与密钥长度，失败即退出。
- 错误：业务错误用 `response.AppError{HTTPStatus, Code, Message}`；未识别错误记 error 日志并返回 `50001`，不泄露 SQL/堆栈；错误用 `%w` 包装，判断用 `errors.Is/As`。
- 并发与上下文：所有 I/O、LLM、HTTP、Qdrant、MinIO 调用必须接收并传递 `context.Context`；不在事务内调用外部服务；调度器共享状态只由调度循环单 goroutine 修改，执行结果经 channel 回报。
- 数据库：结构变更必须新增 `backend/migrations/NNNN_*.up.sql` 与 `.down.sql`；不用 GORM `AutoMigrate`；状态机更新用 `WHERE status = 期望旧状态` 条件更新并检查 `RowsAffected`。
- 安全：密码 bcrypt；API Key AES-256-GCM 加密后入库、接口只返回掩码；日志不打印 Token/密码/API Key；HTTP 节点强制 SSRF 校验；上传校验类型与大小。
- 测试：纯逻辑（校验、模板、条件、图、调度器、SSRF 校验、加密）必须有单元测试；`go test ./...` 与 `go test -race ./...` 必须通过；外部服务测试用 `httptest` 或带 `integration` build tag。
- 日志：`log/slog` JSON；字段含 `requestId`、`userId`、`runId`、`nodeId`、`module`、`durationMs`、`err`（按需）。

## 9. Web 规范（`web/`）

- 技术栈：React + TypeScript + Vite + Tailwind CSS + shadcn/ui + `@xyflow/react`；不引入额外状态管理大库（必要时 Zustand），不引入其他 UI 框架。
- 所有 HTTP 调用只能经过 `web/src/api/`（统一注入 `Authorization`、`X-Client: web`，解析信封，`40102` 刷新一次并重放，失败跳登录页）；不得在组件里直接 `fetch`。
- 请求/响应 TypeScript 类型必须与 `docs/api/openapi.yaml` 一致；后端改契约时同步修改前端类型。
- 工作流定义的类型与常量（节点类型、handle、错误码）放在 `web/src/features/workflow/definition/`，与 `docs/workflow-engine.md` 保持一致，不得自造节点类型。
- 校验错误（`40002` / 校验接口）按 `nodeId`/`path` 映射到画布高亮与错误面板。
- 草稿保存必须携带 `revision`；收到 `40902` 停止自动保存并提示刷新，不得强行覆盖。
- 调试运行使用 SSE，离开页面或运行结束必须 `AbortController.abort()`；SSE 不可用时降级为轮询。
- 密钥类信息只在模型配置页面提交给后端，前端不持久化、不打印。

## 10. 小程序规范（`miniprogram/`）——暂缓

> 当前状态：**暂缓**，不纳入第一版。以下规则在恢复小程序开发时生效；`/auth/wechat/login` 后端暂以 `50301` 响应。

- 技术栈：Taro + React + TypeScript；第一版不做拖拽编排。
- 所有请求经过 `miniprogram/src/services/request.ts`：同样的信封解析、Token 存储与刷新、`X-Client: miniprogram`。
- 运行状态用轮询（见 `docs/api/README.md` 8.2），不实现 SSE。
- 只使用"已发布工作流"接口（`/published-workflows*`）与运行接口，不依赖未发布的定义内容。
- 代码中不出现任何密钥、AppSecret；微信登录只传 `code`。

## 11. 变更流程

| 场景 | 必须做的步骤 |
| --- | --- |
| 新增/修改接口 | 改 `docs/api/openapi.yaml`（与必要时的 `api/README.md`）→ 改后端 handler/service → 改 Web/小程序调用 |
| 新增节点类型（第二版） | 先在 `workflow-engine.md` 定义 config/输出/handle/校验/错误码 → `engine/nodes` 新执行器 + 注册 → 前端节点面板与配置表单 |
| 修改工作流定义结构 | 按 `workflow-engine.md` 第 11 节：兼容性新增字段不升 `schemaVersion`；不兼容变更必须升版本并写兼容/迁移方案 |
| 修改数据库 | 先改 `docs/database.md` → 新增迁移文件（含 down）→ 改 model/repo → 测试 |
| 重要架构决策 | 新增 `docs/adr/NNNN-*.md`（背景、决策、理由、后果），再实现 |
| 新增环境变量 | 更新 `architecture.md` 第 10 节、`backend/configs/.env.example`、`deploy/.env.example` |

## 12. 质量门禁与完成定义

一个功能算"完成"必须同时满足：

- [ ] 行为符合 `docs/requirements.md` 对应 `FR-*` 与 `docs/api/openapi.yaml`、`workflow-engine.md`。
- [ ] 后端：`go build ./...`、`go vet ./...`、`go test ./...`、`go test -race ./...` 通过；新增逻辑有测试。
- [ ] Web：`tsc --noEmit`、构建通过；涉及画布的改动手工走通"编辑 → 校验 → 保存 → 调试"。
- [ ] （暂缓，不纳入当前交付）小程序：开发者工具编译通过，相关页面手工走通。
- [ ] 涉及权限的接口有越权测试（A 访问 B 的资源 → 404）。
- [ ] 文档已同步（契约、规则、环境变量、迁移说明）。
- [ ] 阶段验收按 `docs/roadmap.md` 对应阶段的"测试方法 / 验收标准"执行。

## 13. 禁止事项

- 禁止虚构 API、字段、错误码、节点类型、枚举与业务规则。
- 禁止为了赶进度破坏已有架构：绕过模块边界直接读他人表、在 handler 里写业务逻辑、把调度逻辑塞进节点执行器。
- 禁止引入与技术栈无关的依赖或中间件；新增 Go 依赖前先按 `golang-dependency-management` / `golang-popular-libraries` 技能评估。
- 禁止硬编码密钥、Token、密码、个人 API Key；禁止把 `.env` 提交到仓库。
- 禁止把 Eino 类型泄漏到 `engine` 包或 handler 层。
- 禁止让工作流配置中的字符串进入任何可执行代码路径（模板与条件只能用 `workflow-engine.md` 定义的受限语法）。
- 禁止跳过文档先改代码；禁止让前端依赖契约外字段。
- 禁止在一次提交/阶段里同时做多件不相关的大改动。

## 14. 当前阶段与下一步

- 当前：第一阶段（需求分析、架构、数据库、工作流数据结构、API 契约、阶段划分、风险分析）已完成，文档见 `docs/`。
- 下一步：按 `docs/roadmap.md` 进入 P0（工程脚手架、Docker Compose 基础设施、配置、迁移、健康检查；Web 工程初始化并行）。三 Agent 并行分工与 Git 约定见 `docs/roadmap.md` 第 1、2 节。

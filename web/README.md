# web — FlowPilot Web 管理平台

React + TypeScript + Vite + Tailwind CSS + shadcn/ui（画布编辑器使用 `@xyflow/react`；运行结果 Markdown 渲染使用锁定版本的 `react-markdown` 10.1.0 + `remark-gfm` 4.0.1，不渲染原始 HTML）。
Web 端支持第一版 6 种节点（start / end / llm / condition / http / knowledge）与第二版新增节点（agent / json_parse / human_approval / code）；后端接口未就绪时使用 MSW Mock 按 `docs/api/openapi.yaml` 开发，接口上线后切换真实联调。

规范与契约见：根目录 [`AGENTS.md`](../AGENTS.md) 第 9 节、[`docs/api/openapi.yaml`](../docs/api/openapi.yaml)、[`docs/api/README.md`](../docs/api/README.md)、[`docs/workflow-engine.md`](../docs/workflow-engine.md)。

## 环境要求

- Node.js 22+（当前验证环境：Node v26.13.0）
- pnpm 11+（当前验证环境：pnpm 11.10.0）

## 快速开始

```bash
cd web
pnpm install
pnpm dev          # http://localhost:5173
```

默认开发模式下 **MSW Mock 开启**，不需要启动后端：

- Mock 预置演示账号：`demo` / `demo1234`（存于浏览器 localStorage，按需在登录页直接注册新账号）。
- 也可用 `pnpm dev` 启动后在 `/register` 注册新用户：注册成功会自动调用登录接口并进入主布局。
- 验证点：未登录访问任意受保护路由 → 跳转 `/login`；登录后进入主布局（侧边导航：工作流 / 已发布 / 运行记录 / 审批 / 知识库 / 模型配置）；刷新页面登录态保持；Access Token 过期会自动刷新并重放请求；退出登录清除本地 Token。

> 说明：pnpm 10+ 默认不执行依赖的构建脚本；`pnpm-workspace.yaml` 中已通过 `allowBuilds` 允许 `msw` 的 postinstall（仅打印提示），因此 `pnpm install` / `pnpm run` 可直接执行。

### 连接真实后端

后端按 `docs/roadmap.md` P0 启动在 `http://localhost:8080` 后：

1. 关闭 Mock：在 `web/.env.local`（或 `.env`）中设置 `VITE_USE_MOCK=false`。
   - `vite.config.ts` 已把 `/api` 代理到 `http://localhost:8080`，默认 `VITE_API_BASE_URL=/api/v1`。
2. 或直接指定后端地址：`VITE_API_BASE_URL=http://localhost:8080/api/v1`（此时需后端 CORS 白名单包含 `http://localhost:5173`）。
3. 重启 `pnpm dev`。`web/src/api/` 之外的代码无需改动。

## 脚本

| 命令 | 说明 |
| --- | --- |
| `pnpm dev` | 启动开发服务器（默认端口 5173，Mock 默认开启） |
| `pnpm typecheck` | `tsc --noEmit` 类型检查 |
| `pnpm build` | 类型检查 + 生产构建（输出 `dist/`） |
| `pnpm preview` | 预览生产构建产物 |
| `pnpm test` | 运行 Vitest 单元测试（一次） |
| `pnpm test:watch` | 运行 Vitest 单元测试（监听模式） |
| `pnpm test:e2e` | 运行 Playwright E2E（自动启动 dev server，默认 `VITE_USE_MOCK=true` 走 MSW Mock；设置 `E2E_REAL=1` 时仅运行真实后端用例并以 `VITE_USE_MOCK=false` 启动） |

质量门禁：`pnpm typecheck`、`pnpm build`、`pnpm test` 必须通过。

## 环境变量

模板见 [`.env.example`](./.env.example)；`.env` / `.env.local` 不入库。

| 变量 | 默认值 | 说明 |
| --- | --- | --- |
| `VITE_API_BASE_URL` | `/api/v1` | 后端 API 基地址；开发期默认由 Vite 代理 `/api` → `http://localhost:8080` |
| `VITE_USE_MOCK` | 开发 `true` / 生产 `false` | 是否启用 MSW Mock；`false` 关闭并连接真实后端 |

## 目录结构

```
web/
├── public/mockServiceWorker.js   # MSW Service Worker（由 msw init 生成，勿手改）
├── src/
│   ├── main.tsx / App.tsx
│   ├── index.css                 # Tailwind + 设计 token（CSS 变量）
│   ├── api/                      # 唯一 HTTP 出口（组件内不得直接 fetch/axios）
│   │   ├── client.ts             # 信封解析、Authorization、X-Client: web、40102 刷新重放、ApiError
│   │   ├── errors.ts             # ApiError 与错误信息提取
│   │   ├── tokens.ts             # Token 存储（localStorage + 跨标签页同步）
│   │   ├── types.ts              # openapi.yaml 对应的全部请求/响应类型与枚举
│   │   ├── sse.ts                # fetch 事件流（带 Authorization、40102 刷新重连）+ parseSseStream 解析器
│   │   ├── auth.ts / users.ts / modelConfigs.ts / workflows.ts / runs.ts / approvals.ts / checklist.ts
│   │   ├── publishedWorkflows.ts / knowledgeBases.ts / documents.ts
│   │   └── index.ts
│   ├── mocks/                    # MSW Mock（仅开发/演示）
│   │   ├── db.ts                 # localStorage 持久化的最小 Mock 数据（用户、模型配置、工作流、版本、运行、日志、审批、任务勾选）
│   │   ├── handlers.ts           # 健康检查、认证、用户、模型配置处理器（汇总各模块）
│   │   ├── workflowHandlers.ts   # 工作流、草稿、校验、发布、下线、版本、复制
│   │   ├── workflow-validator.ts # Mock 专用轻量校验器（结构/图/模板引用/支配关系/模型与知识库引用，含 V2 节点）
│   │   ├── runHandlers.ts        # 运行创建/列表/详情/日志/取消、SSE 事件流、已发布工作流、知识库列表
│   │   ├── run-simulator.ts      # Mock 运行模拟器（执行计划、按时间推进、模板/条件求值、V2 节点与审批等待、事件生成）
│   │   ├── approvalHandlers.ts   # Mock 人工审批列表与决定接口（GET /approvals、POST /approvals/{id}/decision）
│   │   ├── checklistHandlers.ts  # Mock 运行结果任务清单接口（GET /runs/{id}/checklist、PUT /runs/{id}/checklist/{taskId}）
│   │   ├── runEvents.ts          # Mock 运行事件总线（SSE 订阅/广播）
│   │   ├── knowledgeHandlers.ts  # 知识库 CRUD、文档上传/文本/详情/删除/重新处理、检索测试（含处理流水线模拟）
│   │   └── utils.ts              # 信封、Mock Token、鉴权、序列化
│   ├── stores/auth.ts            # 登录态（Zustand）
│   ├── router/                   # 路由表与守卫（ProtectedRoute / GuestRoute）
│   ├── layouts/                  # AppLayout（侧边导航 + 顶栏）、AuthLayout
│   ├── components/ui/            # shadcn/ui 组件（new-york 风格）
│   ├── components/common/        # PageHeader、EmptyState、ModulePlaceholder、FullPageLoading、ConfirmDialog、Pagination
│   ├── features/
│   │   ├── auth/                 # 登录、注册页
│   │   ├── workflows/            # 工作流列表页（搜索/筛选/分页/创建/复制/删除）
│   │   ├── execution/            # 执行相关：状态徽标、JsonView、ResultView/resultPresentation（Markdown 结果展示与导出）、TaskChecklist/checklistTasks（每日任务清单解析与勾选）、RunLogList、RunInputForm、useRunStream、useRunApprovals、AgentOutputSummary、RunLivePanel、RunsPage、RunDetailPage
│   │   ├── approvals/            # 审批页 ApprovalsPage（/approvals）、ApprovalCard、ApprovalDecisionForm、状态徽标
│   │   ├── published/            # 已发布工作流列表（/published）与详情/运行页（/published/:id）
│   │   ├── knowledge/            # 知识库列表/详情、创建/编辑对话框、上传/粘贴文本对话框、文档轮询 Hook、上传与轮询纯函数
│   │   ├── model-configs/        # 模型配置（列表、筛选、表单对话框、删除确认、连通性测试）
│   │   ├── not-found/
│   │   └── workflow/
│   │       ├── definition/       # 定义类型、常量、默认定义、↔ React Flow 转换、校验映射、连线规则、模板检查、运行输入、条件树、变量候选、支配关系（纯函数 + Vitest）
│   │       └── editor/           # React Flow 编辑器：store、画布、节点/边、节点面板、配置面板与 forms/*（含 Agent/JsonParse/HumanApproval/Code 表单）、TemplateField（变量选择器）、DebugPanel、校验面板、工具栏、自动保存
│   ├── lib/                      # cn、运行环境开关、时间/耗时格式化
│   └── vite-env.d.ts
├── components.json               # shadcn/ui 配置
├── tailwind.config.ts / postcss.config.js
├── tsconfig.json / tsconfig.node.json
├── e2e/                          # Playwright E2E 冒烟（specs、helpers.ts、fixtures/）
├── vite.config.ts / vitest.config.ts / playwright.config.ts
└── package.json
```

## 路由

| 路径 | 页面 | 访问 |
| --- | --- | --- |
| `/login` | 登录 | 未登录可见；已登录跳 `/workflows` |
| `/register` | 注册 | 未登录可见 |
| `/` | 重定向到 `/workflows` | 需登录 |
| `/workflows` | 我的工作流（搜索、状态筛选、分页、创建/复制/删除、进入编辑器） | 需登录 |
| `/workflows/:id/edit` | 工作流编辑器（全屏布局，React Flow 画布） | 需登录（仅所有者，越权返回 40401） |
| `/published` | 已发布工作流列表（关键字搜索、分页） | 需登录 |
| `/published/:id` | 已发布工作流详情与运行（动态参数表单 + 实时进度/结果） | 需登录 |
| `/runs` | 运行记录（按工作流/状态/范围筛选、分页） | 需登录 |
| `/runs/:id` | 运行详情（节点时间线、输入输出、日志、取消、运行中实时刷新、触发者待审批卡片） | 需登录（所有者或触发者，否则 40401） |
| `/approvals` | 审批页面（待审批/全部切换、分页、通过/拒绝并填写审批意见 ≤500、运行详情链接） | 需登录（仅当前用户的审批记录） |
| `/knowledge` | 知识库列表（创建/编辑/删除/进入详情） | 需登录 |
| `/knowledge/:id` | 知识库详情（文档上传/粘贴/状态轮询/重处理/删除、检索测试） | 需登录（仅所有者，越权 40401） |
| `/models` | 模型配置（列表、按 kind 筛选、创建/编辑、删除、连通性测试） | 需登录 |
| `*` | 404 | 公开 |

## API 层约定

- 所有接口调用必须经过 `src/api/`；组件与 feature 代码不得直接使用 `fetch`/`axios`。
- 请求自动注入：`Authorization: Bearer <accessToken>`（公开接口除外）、`X-Client: web`、`X-Request-ID`。
- 响应统一信封 `{ code, message, data, requestId }`：`code === 0` 时返回 `data`；否则抛出 `ApiError{ code, message, data, requestId, httpStatus }`。
- `40102`（TOKEN_EXPIRED）：用 `refreshToken` 调用 `POST /auth/refresh`（并发请求共享同一次刷新），成功后更新 Token 对并重放原请求一次。
- 刷新失败或收到 `40101`：清除本地 Token，登录态变为未登录，受保护路由自动跳转 `/login`（并记住来源页面，登录后返回）。
- 网络不可达等客户端错误使用负值内部错误码（见 `api/errors.ts`），不属于后端业务错误码。
- `POST /auth/register` 只返回 `User`：前端注册成功后自动调用 `POST /auth/login` 完成登录。
- 人工审批接口封装在 `src/api/approvals.ts`：`approvalsApi.list(query, signal)` / `approvalsApi.decide(id, body)`；运行内待审批轮询由 `features/execution/useRunApprovals.ts` 管理。
- 运行结果任务清单接口封装在 `src/api/checklist.ts`：`getRunChecklist(runId, signal?)` / `setRunChecklistItem(runId, taskId, checked)`（taskId 经 `encodeURIComponent` 编码）。

## MSW Mock 说明

- 仅在 `VITE_USE_MOCK` 开启时启动（开发默认开启）；启动入口在 `src/main.tsx`，Service Worker 文件为 `public/mockServiceWorker.js`。
- Mock 数据保存在 localStorage 的 `flowpilot.mock.db.v1`（含明文 Mock 密码/API Key，仅用于本地开发；清除该键即可重置）。
- 已覆盖接口：
  - 健康检查：`GET /healthz`、`GET /readyz`；
  - 认证与用户：`POST /auth/register`、`POST /auth/login`、`POST /auth/refresh`、`POST /auth/logout`、`POST /auth/wechat/login`（固定 50301）、`GET/PATCH /users/me`；
  - 模型配置：`GET/POST /model-configs`、`GET/PATCH/DELETE /model-configs/{id}`、`POST /model-configs/{id}/test`；
  - 工作流：`GET/POST /workflows`、`GET/PATCH/DELETE /workflows/{id}`、`GET/PUT /workflows/{id}/draft`、`POST /workflows/{id}/validate`、`POST /workflows/{id}/publish`、`POST /workflows/{id}/offline`、`GET /workflows/{id}/versions`、`GET /workflows/{id}/versions/{version}`、`POST /workflows/{id}/duplicate`；
  - 运行：`POST /workflows/{id}/runs`、`GET /runs`、`GET /runs/{id}`、`GET /runs/{id}/logs`、`GET /runs/{id}/events`（SSE 流式响应）、`POST /runs/{id}/cancel`、`GET /runs/{id}/checklist`、`PUT /runs/{id}/checklist/{taskId}`；
  - 人工审批：`GET /approvals`（当前用户审批列表，`status=pending|all`、`runId`、分页、createdAt 倒序）、`POST /approvals/{id}/decision`（通过/拒绝 + 意见 ≤500，仅审批人，40401/40901 语义）；
  - 已发布：`GET /published-workflows`、`GET /published-workflows/{id}`；
  - 知识库：`GET/POST /knowledge-bases`、`GET/PATCH/DELETE /knowledge-bases/{id}`、`POST /knowledge-bases/{id}/search`、`GET/POST /knowledge-bases/{id}/documents`（multipart 上传）、`POST /knowledge-bases/{id}/documents/text`、`GET/DELETE /documents/{id}`、`POST /documents/{id}/reprocess`。
- Mock 响应遵循契约：信封格式、HTTP 状态码与业务错误码（40001/40002/40101/40102/40401/40901/40902/50301）。
- 工作流 Mock 的校验器（`src/mocks/workflow-validator.ts`）是**轻量实现**，用于在真实后端校验器就绪前演示错误结构：覆盖结构、节点/边基础规则、start/end 数量、连通性、环、条件句柄计数、模板引用（祖先 / end 必然执行）、llm/agent 模型引用、agent 工具与知识库引用、json_parse 静态路径、human_approval 配置、code 配置（含 code trim 非空）、retry 支持范围等；后端校验器是最终权威。
- 草稿保存 Mock 按乐观锁校验 `revision`，不一致返回 `40902`；发布前对草稿做校验，不通过返回 `40002` 且 `data.errors` 为校验错误列表。
- 知识库 Mock：文档处理流水线按时间模拟（创建后约 0.9s 进入 `processing`，1.8s 进入终态 `ready` / `failed`，读取接口时推进）；文档名称或文件名包含 `fail` 时模拟 `failed` 并给出 `errorMessage`；`reprocess` 仅 `failed` 可用（否则 40901）并重新计时；检索测试基于文档文本做简单的字符重合评分（无重合返回空列表），返回 `chunks` 与 `latencyMs`；删除知识库时级联删除其文档；删除被知识库引用的模型配置返回 `40901`。
- 运行 Mock（`run-simulator.ts`）：创建运行时根据定义生成确定性的“执行计划”（start → 就绪节点顺序执行；condition 按表达式求值选择 true/false 分支；end 为 OR 汇合；失败快速终止；多 end 取字典序最小者），按时间（约每 0.5～0.7 秒一个节点）推进，生成与契约一致的 `nodeRuns` 与 `runLogs`；读取运行/日志/列表/审批时也会推进。URL 含 `mock-fail` 的 http 节点模拟 `HTTP_REQUEST_FAILED`；引用不存在模型配置的 llm 节点模拟 `MODEL_CONFIG_NOT_FOUND`。V2 节点同样有确定性模拟：`agent` 循环调用工具并写入每轮模型/工具日志（工具失败 warn 不失败节点，`maxIterations=1` 请求工具时 `AGENT_MAX_ITERATIONS`）；`json_parse` 解析 JSON 并提取静态路径（`JSON_PARSE_FAILED` / `JSON_PATH_NOT_FOUND`）；`human_approval` 到达节点时创建 pending 审批并暂停运行/节点为 running，决定后继续（通过输出 `{approved, comment}`、拒绝 `APPROVAL_REJECTED`、取消/超时把审批置 `canceled`）；`code` 使用浏览器 `new Function` 严格模式模拟受限 JS（拒绝 eval/Function/fetch/require/timers 等标识符，input 深拷贝，异常/非 JSON 返回 `CODE_EXECUTION_FAILED`，输出 `{value}`）。
- SSE Mock：`GET /runs/{id}/events` 返回真实 `text/event-stream` 的 `ReadableStream`，依次推送 `run.snapshot`、`run.started`、`node.started`、`node.finished`、`run.log`、`run.finished`，与真实后端帧格式一致；客户端 SSE 不可用时自动降级为 1 秒轮询。
- 连通性测试 Mock 约定：`apiKey` 中包含 `invalid` 时返回 `ok=false` 与错误原因，否则返回 `ok=true`。
- `POST /auth/wechat/login` 按契约固定返回 `50301`（小程序暂缓）。
- 后端对应模块上线后：删除对应处理器，并把 `VITE_USE_MOCK` 置为 `false` 联调。

## 模型配置页（P1）

- 接口：`GET /model-configs?kind=`、`POST /model-configs`、`PATCH /model-configs/{id}`、`DELETE /model-configs/{id}`、`POST /model-configs/{id}/test`；字段规则按 `docs/api/README.md` 4.3。
- 列表按 kind 筛选（全部 / 对话模型 / 向量模型）；在某个筛选下点击「添加模型配置」时默认选中该类型。
- 表单联动：`kind=embedding` 时供应商可选 `openai_compatible` / `opencode_go`、显示 `dimensions`（1～8192 必填）；`kind=chat` 时供应商可选 `deepseek` / `openai_compatible` / `opencode_go`。`deepseek`（默认 `https://api.deepseek.com/v1`）与 `opencode_go`（默认 `https://opencode.ai/inference/go/openai/v1`）的 `baseUrl` 可留空并由前端/后端补默认地址，`openai_compatible` 必填且以 `http://` / `https://` 开头。
- API Key：创建必填、编辑时留空表示不修改；密码输入框，不写入 localStorage / 状态持久化 / 控制台；列表只展示 `apiKeyMasked` 与 `apiKeyLast4`。
- 连通性测试：每个配置行独立展示「测试中 / 连接正常 · {latencyMs}ms / 失败：{error} · {latencyMs}ms」；`HTTP 200` 且 `ok=false` 时展示 `error` 与耗时；配置被编辑后清除旧的测试结果。
- 删除：确认对话框；后端返回 `40901`（被知识库引用）时在对话框内展示后端 `message`；`40401` 等同样展示 `message`。

## 工作流列表与编辑器（P2）

- 工作流列表（`/workflows`）：分页（默认 pageSize 20）、关键字搜索（按名称）、状态筛选（全部 / 已发布 / 草稿），筛选条件保存在 URL 查询参数中；创建（名称 1～100、描述 ≤500，创建后直接进入编辑器）、复制（`POST /workflows/{id}/duplicate`）、删除（确认对话框，软删除）、点击名称或「编辑」进入编辑器。空状态区分「还没有工作流」与「没有符合条件的工作流」。
- 路由守卫：编辑器路由 `/workflows/:id/edit` 需登录；接口返回 `40401` 时展示「无法打开工作流」与返回/重试。
- 画布（`@xyflow/react`）：受控 `nodes/edges` 存放在 `features/workflow/editor/store.ts`；`definition/convert.ts` 提供定义 JSON ↔ React Flow 的双向纯函数转换（保留未知字段、`position` 缺省为 `{0,0}`、未定义节点类型映射为 `unknown` 并在导出时还原原 `type`）。
- 节点：10 种自定义节点（start / end / llm / condition / http / knowledge + V2 agent / json_parse / human_approval / code）+ `unknown` 兜底；`start` 只有 `out` 出边 handle，`end` 只有 `in` 入边 handle，`condition` 有 `true`/`false` 两个出边 handle（边标签显示「是 / 否」）。节点卡片显示类型、名称与配置摘要（如「2 个输入参数」「模型配置 #3」「GET https://…」「路径 order.id」）。
- 节点面板：点击将节点添加到视口中心的空闲位置（自动避让已有节点），或拖拽到画布指定位置（`screenToFlowPosition`）。节点 ID 为 `${type}_${6位短随机}`，满足 `^[a-zA-Z][a-zA-Z0-9_]{0,31}$` 且不与已有 ID 冲突。
- 连线规则（`definition/connection.ts`，前端即时校验）：禁止自环、禁止连入 `start`、禁止从 `end` 连出、handle 必须匹配（`out` / `true` / `false` → `in`）、禁止重复 `(source, sourceHandle, target)`、条件节点每个分支只能连一条出边、边数上限 200。违反时 toast 提示且不写入边。
- 删除：选中节点/边后按 Delete / Backspace，或在右侧面板点击删除按钮；删除节点同时删除关联边。
- 右侧配置面板：选中节点可编辑名称（≤50）并查看节点 ID、校验错误与配置 JSON 预览，按节点类型渲染对应配置表单（含 V2 的 agent / json_parse / human_approval / code，见下文「第二版节点与审批」）；选中边可查看端点并删除；未选中时显示工作流信息、节点/连线数量与操作提示。
- 工具栏：返回、工作流名称与状态、修订号、保存状态、调试、校验结果、校验、版本历史、保存、发布、下线（仅 `status=published` 时显示）。
  - 发布：`PublishDialog`（可选变更说明 ≤500）→ 先自动保存草稿（`ensureSaved`）→ `POST /workflows/{id}/publish`；成功 toast「已发布 v{n}」并把状态更新为已发布；`40002` 把 `data.errors` 映射到画布并切到校验面板；草稿冲突或保存失败时阻断发布并提示；已发布状态下可再次发布生成新版本。
  - 下线：确认对话框（说明回到草稿状态、线上版本下线、版本历史保留）→ `POST /workflows/{id}/offline`；成功后状态更新为草稿、`publishedVersion` 置空、隐藏下线按钮并 toast；`40901` 等错误在对话框内联展示。
  - 版本历史（`VersionHistoryDialog`，只读）：`GET /workflows/{id}/versions` 按 version 倒序列出（version、`当前线上` 标注、changelog、createdBy、createdAt；无版本显示空态）；点击版本调用 `GET /workflows/{id}/versions/{version}` 展示元信息与格式化定义的只读 JSON（`JsonView`）；细节加载失败可重试；下线后版本保留但不再标注当前线上。
- 保存（`PUT /workflows/{id}/draft`）：任何修改后 2 秒防抖自动保存（静默）；手动保存（按钮 / Ctrl+S）带 toast 并展示校验结果；保存携带当前 `revision`，成功后更新 `revision` 与归一化校验结果。`40902` 时进入冲突状态：停止自动保存、禁用保存按钮、显示冲突横幅，用户可选择「重新加载服务端草稿」（放弃本地修改）——不会强制覆盖服务端草稿。离开页面（返回按钮 / 刷新 / 关闭）在存在未保存修改时二次确认。
- 校验（`POST /workflows/{id}/validate`）：对当前画布（未保存内容也可校验）；结果面板列出 `code / message / 节点或边 / 全局`，点击错误可选中并居中定位节点（或边的两端节点）；错误节点在画布上红色描边并显示警示图标；保存响应中的 `validation` 与 `40002` 的 `data.errors` 同样映射到画布。
- 纯函数与单元测试：`definition/defaults.ts`（默认定义/默认配置/ID 生成）、`convert.ts`、`validation.ts`、`connection.ts` 等均有 Vitest 测试（含往返转换、未知字段保留、多 end、条件分支边、位置缺省、错误映射与连线规则；当前测试数量见下文「单元测试（Vitest）」）。

## 节点配置、调试运行与运行记录（P3）

### 节点配置面板

- 通用：名称（≤50）、节点超时 `timeoutMs`（1000～300000，留空使用类型默认值）、重试 `retry`（仅 llm / agent / http / knowledge：开关启用后配置 `maxAttempts` 1～3、`backoffMs` 100～5000；其余类型提示不支持）。
- start：`inputs` 增删（1～20）：`name`（`^[a-zA-Z_][a-zA-Z0-9_]{0,31}$`、唯一、不能是 `run`）、`type`（5 种）、`required`、`default`（按类型渲染控件；`required=true` 时禁用并清除；object / array 用 JSON 文本并校验）、`description`（≤200）。
- end：`outputs`（1～20）：`name` + `value` 模板（带变量选择器与语法提示）。
- llm：`modelConfigId`（`GET /model-configs?kind=chat` 下拉，空列表提示先到模型配置页添加）、`systemPrompt`、`userPrompt`（模板 + 变量选择器）、`temperature`（0～2，默认 0.7）、`maxTokens`（1～8192，默认 1024）。
- condition：递归条件树编辑器——根 group（and/or），可添加/删除叶子（≤20）与嵌套 group（深度 ≤3，超出禁用添加），叶子 `left`/`right` 为模板输入（变量选择器），运算符 14 种（`is_empty` / `is_not_empty` 隐藏右值），必填提示。
- http：`method`、`url`（模板，校验 `http://` / `https://` 前缀）、`headers` / `query` 键值列表（各 ≤20；key 静态且 headers 禁止 Host / Content-Length，value 为模板）、`bodyType` 联动 body（none / json：JSON 文本域并校验合法 JSON / text：模板 / form：键值列表）、`failOnHttpError` 开关。
- knowledge：`knowledgeBaseId`（`GET /knowledge-bases` 下拉，空列表提示先创建知识库）、`query`（模板）、`topK`（1～10，默认 4）、`scoreThreshold`（0～1，默认 0）。
- agent / json_parse / human_approval / code：见下文「第二版节点与审批（V2）」。
- 表单只做即时提示；最终合法性以服务端校验/保存结果为准，校验错误仍映射到画布与错误面板。

### 变量引用选择器与模板

- `definition/variables.ts`：按当前节点计算祖先节点（沿入边反向可达，由近到远）与保留根 `run`（`run.id` / `run.mode` / `run.triggerSource`）；输出字段按类型：start 为 `inputs[].name`、llm `text`、condition `result`、http `statusCode/headers/body/truncated`、knowledge `chunks/context`、agent `text/iterations/toolCallCount`、json_parse `value`、human_approval `approved/comment`、code `value`，end 无输出。
- **end 节点按支配（dominance）规则过滤**（`definition/dominance.ts`，docs/workflow-engine.md 7.2 修订）：候选 = 支配该 end 的祖先节点。分支各自的 end 可引用本分支内节点；两个分支汇入同一 end 时只保留分支前的节点。
- `TemplateField`：选择变量后按光标位置插入 `{{ 节点ID.字段 }}`（整串引用与插值都支持）；`definition/template.ts` 实时提示模板语法问题（未闭合的 `{{`、非法路径），不阻断输入。

### 调试运行

- 工具栏「调试」打开底部调试面板：按 start.inputs 生成运行输入表单（`RunInputForm` + `useRunInputForm`，与已发布页共用）；开始调试前自动保存草稿（冲突/保存失败则阻断），提交 `POST /workflows/{id}/runs { mode: "debug", input }`。
- `useRunStream`：`fetch` + `ReadableStream` 消费 `GET /runs/{id}/events`（`Authorization` 头）；解析 `id:` / `event:` / `data:` 与 `: ping` 心跳；处理 `run.snapshot`、`run.started`、`node.started`、`node.finished`、`run.log`、`run.finished`；断线重连一次（重新以 snapshot 校准），不可用或两次失败后降级为 1 秒轮询 `GET /runs/{id}`；运行终态/切换运行/离开页面/关闭面板时 `AbortController.abort()`。
- 画布节点显示实时状态徽标（运行中 / 成功 / 失败 / 已跳过 / 已取消）；调试面板展示节点状态列表、选中节点的 input / output / errorCode / errorMessage / attempt / durationMs、相关日志（`GET /runs/{id}/logs?afterId=&limit=` 增量补齐）、运行结果与错误（agent 节点额外展示输出摘要；运行结束后以 `ResultView` 展示最终结果）；支持取消运行（`POST /runs/{id}/cancel`）、重新填写/重新运行；运行非终态且当前用户为触发者时展示待审批卡片（见「审批页面与运行内审批」）。
- `40002`（草稿校验未通过）把 `data.errors` 映射到画布并切到校验结果面板；`42901`（并发/每日上限）按信封 message 提示。

### 运行记录与已发布页

- `/runs`：按工作流（我的工作流下拉）、状态、范围（全部可见 / 我触发的）筛选，条件写入 URL；分页；展示 runId、workflowName、运行模式、触发来源、状态（失败附带 errorCode）、创建时间、耗时。
- `/runs/:id`：实时/历史详情——状态、模式、来源、版本、触发用户、时间与耗时、错误；**运行结果区块优先展示 `ResultView`**（默认渲染 Markdown 结果，可切换原始 JSON），保留运行输入、节点时间线（按契约顺序）与选中节点详情（agent 节点展示输出摘要）、日志增量加载；运行中显示连接方式并支持取消；非终态且当前用户是触发者时展示待审批卡片与通过/拒绝操作。非所有者且非触发者访问返回 `40401`。
- `/published`：已发布工作流列表（关键字、分页、作者/版本/发布时间/输入数）。
- `/published/:id`：按 `inputs` 生成参数表单 → `POST /workflows/{id}/runs { mode: "published", input }` → `RunLivePanel`（复用 `useRunStream`）实时展示节点进度（含 skipped）、取消、最终输出/错误与日志；运行成功后直接内嵌 `ResultView` 渲染结果（无需进入运行记录），并可跳转运行详情；运行非终态且当前用户为触发者时同样展示待审批卡片；非所有者只能看到自己触发的运行。

### 运行结果展示（ResultView）

`src/features/execution/ResultView.tsx` + `resultPresentation.ts`（纯函数）统一承载 `RunDetailPage`、`RunLivePanel`、`DebugPanel` 的运行结果展示：

- **输入与识别**：接受 `run.output`（string / object / null）。string 直接按 Markdown 渲染；object 按优先级识别字符串字段 `markdown` → `answer` → `content` → `text` → `result` → `summary` 作为 Markdown 主结果卡片；其余简单字段（string / number / boolean / null，如 `approved`、`comment`、`iterations`、`toolCallCount`）作为元信息标签展示；其余对象/数组字段收进可折叠“原始数据字段”；`{truncated: true, preview}` 显示截断提示与预览，空结果/运行中占位兼容。
- **Markdown 安全渲染**：`react-markdown` + `remark-gfm`（`package.json` 锁定 `10.1.0` / `4.0.1`），支持标题、列表、粗体、行内代码、代码块、引用、GFM 表格、链接、分隔线；使用内置 `skipHtml`，不使用 `rehype-raw` / `dangerouslySetInnerHTML`，原始 HTML 不渲染；链接统一 `target="_blank" rel="noopener noreferrer"`；Tailwind 类适配亮/暗色。
- **视图与操作**：默认“渲染结果”，可切换“原始 JSON”；提供“复制结果”（有 Markdown 时复制 Markdown，否则复制 JSON）、“下载 .md”（存在 Markdown 时显示）、“下载 .json”、“复制结果链接”（运行页 `/runs/{runId}`）；操作后 toast 提示成功/失败。
- **位置**：`RunDetailPage` 在基本信息之后以独立“运行结果”区块优先展示（运行输入/节点执行/日志保留）；`RunLivePanel` 运行成功后直接内嵌渲染结果并保留查看运行详情链接；`DebugPanel` 运行结束后在左侧输出区域用 `ResultView` 展示最终结果（`data-testid` 保持 `run-output` / `live-run-output` / `debug-run-output`）。

### 单元测试（Vitest）

- `pnpm test`（`vitest run`）当前共 **23 个测试文件 189 个用例**，覆盖：definition（`convert` / `defaults` / `validation` / `connection` / `condition` / `dominance` / `variables` / `template` / `runInput`）、`api/sse` / `api/approvals` / `api/checklist`、`features/knowledge/utils`、`features/execution/useRunApprovals`（审批轮询条件与节点匹配）、`features/execution/resultPresentation`（结果字段识别 / 截断 / 下载内容 / tasks 消费）、`features/execution/ResultView`（Markdown 渲染与 HTML 安全）、`features/execution/checklistTasks`（tasks 解析/非法忽略/分组顺序/进度）、`features/execution/TaskChecklist`（分组渲染/只读/与 ResultView 集成）、`mocks/checklistHandlers`（GET/PUT 权限、幂等、校验）、`mocks/workflow-validator`（含 V2 节点校验）、`mocks/run-simulator`（含 agent/json_parse）、`mocks/approval-simulator`（审批等待/通过/拒绝/超时/标题为空）、`mocks/code-simulator`（受限 JS 执行与错误码）。

## 知识库（P4）

- `/knowledge` 列表（不分页，按 createdAt 倒序）：展示 name、description、embeddingModelName · dimensions、chunkSize/chunkOverlap、documentCount、chunkCount、updatedAt；卡片操作：进入详情、编辑（仅 name/description）、删除（确认框提示级联删除文档/分片/向量与原始文件）。
- 创建知识库对话框：name（1～100）、description（≤500）、embeddingModelId 下拉（`GET /model-configs?kind=embedding`，显示名称/模型/维度；空列表提示前往模型配置页创建并给出链接）、chunkSize（100～2000，默认 500）、chunkOverlap（0～chunkSize/2，默认 80，随 chunkSize 联动校验）；提交中按钮 loading；40901 等服务端 message 内联展示；创建成功后进入详情页。
- `/knowledge/:id` 详情：基本信息与统计（文档数/分片数，处理完成后自动刷新）；`GET /knowledge-bases/{id}` 40401 时展示错误页。
  - 文档区：状态筛选（全部 / pending / processing / ready / failed）+ 分页；展示名称、来源类型（文件 / 粘贴文本）、fileName、大小（`humanFileSize`）、状态徽标、分片数、errorMessage、创建时间。
  - 上传文件：`accept=".txt,.md,.pdf"`，前端即时校验扩展名与 ≤20MB（不合法禁用提交并提示）；可选显示名（留空由后端取文件名去扩展名）；multipart 提交 `POST /knowledge-bases/{id}/documents`（上传中禁用按钮）。
  - 粘贴文本：name（1～255）+ content（1～1,000,000，带字符计数），`POST /knowledge-bases/{id}/documents/text`。
  - 状态轮询（`useDocumentPolling`）：对列表中的非终态文档调用 `GET /documents/{id}`，间隔 1s；连续 5 次无状态变化放宽到 2s，再 5 次上限 3s；到达 ready/failed 或单文档超过 5 分钟停止（超时 toast 提示并刷新列表）；离开页面/文档不再需要轮询时清理定时器并中止在途请求；文档变为终态时刷新知识库统计。
  - 文档操作：删除（确认框）；`failed` 文档显示「重新处理」（`POST /documents/{id}/reprocess`，202 后重新进入轮询）；非 failed 不显示该按钮。
  - 检索测试：query（1～1000，必填）、topK（1～10，默认 4）、scoreThreshold（0～1，默认 0）→ `POST /knowledge-bases/{id}/search`；展示命中数与 latencyMs、每个片段的 `documentName#chunkIndex`、score 与内容；无命中/阈值过滤后为空显示空态；50301 等错误内联展示。
- 编辑器衔接：knowledge 节点配置的下拉在节点表单挂载（选中节点）时重新拉取最新知识库列表，并提供「刷新列表」按钮；模型配置页删除被知识库引用的配置时内联展示后端 40901 message。
- 单元测试：`features/knowledge/utils.test.ts`（上传扩展名/大小/空文件校验、humanFileSize、切分参数校验、轮询间隔与 5 分钟超时、状态签名）；整体测试数量见「单元测试（Vitest）」。

## 第二版节点与审批（V2）

契约见 [`docs/workflow-engine.md`](../docs/workflow-engine.md) 4.7～4.10 与 ADR-0007 / 0008 / 0009；节点类型、默认配置、限制与错误码统一维护在 `src/features/workflow/definition/`。

### 节点配置入口与行为摘要

- **agent（Agent 自主工具调用）**：节点面板「Agent 工具调用」→ `AgentConfigForm`。配置 chat 模型（`GET /model-configs?kind=chat`）、`systemPrompt` / `userPrompt`（模板 + 祖先变量选择器）、`temperature`（0～2，默认 0.7）、`maxTokens`（1～8192，默认 1024）、`maxIterations`（1～10，默认 5）、`tools`（0～5 项，可增删/切换类型：knowledge 选择知识库并配置 `topK`/`scoreThreshold`；http 复用 HTTP 节点字段与变量选择器，提示模型只能附加 query/body）。默认超时 180000ms，支持 retry。输出 `{text, iterations, toolCallCount}`；运行时错误含 `AGENT_MAX_ITERATIONS`；调试/运行详情展示输出摘要与每轮模型/工具日志。
- **json_parse（JSON 解析与字段提取）**：节点面板「JSON 解析」→ `JsonParseConfigForm`。`input` 模板（必填 ≤2000 + 祖先变量选择器）与静态 `path`（非模板、≤200、格式 `^[a-zA-Z_][a-zA-Z0-9_]*(\.[a-zA-Z_][a-zA-Z0-9_]*|\[\d+\])*$`，空串取整个 JSON）；错误提示与校验按 `nodeId/path` 定位。默认超时 5000ms，不支持 retry。输出 `{value}`；运行时错误 `JSON_PARSE_FAILED` / `JSON_PATH_NOT_FOUND`。
- **human_approval（人工审批）**：节点面板「人工审批」→ `HumanApprovalConfigForm`。`title`（模板必填 ≤200）、`description`（模板可空 ≤2000），均支持祖先变量选择器与 `{{ }}` 语法提示；默认超时 300000ms，不支持 retry。输出 `{approved, comment}`；拒绝失败 `APPROVAL_REJECTED`；运行等待期间节点/运行保持 `running`。审批人为运行触发者。
- **code（受限 JavaScript 代码节点）**：节点面板「代码执行」→ `CodeConfigForm`。`input` 模板（必填 ≤2000 + 祖先变量选择器）与 `code` 等宽多行编辑区（非模板、trim 非空、≤4000，带行数/字数提示，提示「ES5.1 函数体，使用全局 input 并 return JSON 可序列化值；禁止 eval/Function/fetch/require/timers 等」）；默认超时 5000ms，不支持 retry。输出 `{value}`；语法/运行异常/非 JSON 返回值失败 `CODE_EXECUTION_FAILED`。Mock 模拟器使用浏览器端受限 `new Function` 执行（仅开发 Mock，不承担真实安全边界）。

### 审批页面与运行内审批

- 侧边导航「审批」→ `/approvals`（`ApprovalsPage`）：默认展示待审批（`GET /approvals?status=pending`），可切换「全部」（`status=all`）；分页展示 `workflowName` / `title` / `description` / 创建时间 / 状态 / 运行详情链接（`/runs/:runId`）；对 `pending` 项提供「通过」「拒绝」与审批意见输入（≤500 字符），提交中禁用防重复，404 / 409 等错误内联与 toast 提示，处理后刷新列表；全部列表展示处理时间与审批意见。
- `useRunApprovals`：仅当运行非终态且 `run.triggeredBy === 当前用户` 时每 1 秒轮询 `GET /approvals?runId=&status=pending`，运行终态/切换运行/离开页面时停止并 `AbortController.abort()`；只展示匹配 `human_approval` 节点（按 `nodeId`）的 `pending` 审批。
- `RunDetailPage`、`DebugPanel`、`RunLivePanel` 均展示审批卡片（`ApprovalCard` + `ApprovalDecisionForm`，标题/说明、通过/拒绝 + 意见）；审批决定提交成功后立即刷新审批列表并重连/刷新运行流，卡片随即消失；已处理、非触发者或没有待审批记录时不展示操作区域。审批状态以 REST 为事实来源，不新增 SSE 事件。

## 路由级懒加载与构建体积

- `src/router/index.tsx` 对每个路由页面使用 `React.lazy` + `Suspense` 拆分为独立 chunk（加载中显示统一的「加载中…」占位）：
  编辑器（React Flow + 表单 + 调试面板）、知识库、模型配置、运行记录、已发布等页面按访问按需下载，登录页与主框架保持轻量。
- `src/main.tsx` 启用 Mock 时分别动态加载 `msw/browser` 与 `./mocks/handlers`，Mock 相关代码只在 `VITE_USE_MOCK` 开启时下载，且各自成为独立 chunk。
- `pnpm run build` 不再出现单 chunk > 500KB 的体积提示：最大 chunk 为入口（含 React / 路由 / axios / zustand，约 471KB minified），编辑器约 352KB，运行日志/结果展示共享 chunk 约 181KB，Mock 相关 chunk 约 87KB + 106KB。

## E2E 冒烟（Playwright）

```bash
cd web
pnpm install
pnpm exec playwright install chromium   # 首次需要下载 Playwright 自带的 Chromium
pnpm test:e2e                           # 自动启动 Vite（127.0.0.1:5173，VITE_USE_MOCK=true）并运行 e2e/
```

- 也可使用本机已安装的 Chrome：`PLAYWRIGHT_CHANNEL=chrome pnpm test:e2e`（无需下载 Chromium）。
- 配置见 `playwright.config.ts`：`webServer` 自动启动 `pnpm dev --host 127.0.0.1 --port 5173 --strictPort` 并注入 `VITE_USE_MOCK=true`；单 worker 顺序执行；每个用例使用独立浏览器上下文（localStorage 隔离 → Mock 数据按用例隔离）；失败时保留 trace / 截图（`test-results/` 已忽略）。
- 当前 Mock 模式共 22 个用例，结果 **13 passed / 9 skipped**（`real-backend.spec.ts` 5 个与 `real-backend-v2.spec.ts` 4 个因未设置 `E2E_REAL=1` 自动 skip）。
- Mock 用例（`e2e/`）：
  - `auth.spec.ts`：注册 → 自动登录 → 退出 → 错误密码提示 → 新账号登录 → 重复用户名提示；
  - `models.spec.ts`：创建 chat + embedding 模型配置、掩码展示与明文不出现在页面、连通性测试、类型筛选；`opencode_go` 默认 Base URL 与提示文案；
  - `knowledge.spec.ts`：创建知识库（选择 embedding 模型）→ 上传 .md → 轮询到 ready → 检索测试命中（片段/分数/来源）→ 删除文档；
  - `workflow-editor.spec.ts`：创建工作流 → 编辑器添加并配置 llm / condition / http / end 节点 → 删除默认边并连线（start→llm→condition；true→http→end_1；false→llm_2→end_false）→ 校验通过 → 调试运行（SSE/降级轮询）观察节点状态变化与 skipped、查看节点输出与运行输出 → 保存 → 发布 v1 → 版本历史可见 v1（当前线上）与只读定义 → 已发布页运行并看到结果 → 运行记录列表与详情（节点、输出、日志）→ 下线（确认框）回到草稿 → 版本历史仍保留 v1 且不再标注当前线上 → 已发布页不再出现该工作流；
  - `agent-node.spec.ts`：创建 agent 节点、变量选择器、配置 HTTP + 知识库工具、未配置时校验错误定位、调试运行输出 `text/iterations/toolCallCount` 与模型/工具日志；
  - `json-parse.spec.ts`：创建 json_parse 节点、input 变量选择器、非法 path 校验定位、调试运行提取字段与缺失路径 `JSON_PATH_NOT_FOUND`；
  - `approvals.spec.ts`：human_approval 调试进入待审批（审批卡片）→ 审批页通过并填写意见 → 运行成功输出 `approved/comment`；运行详情拒绝 → `APPROVAL_REJECTED` 且审批记录 `rejected`；
  - `code-node.spec.ts`：创建 code 节点、input 变量选择器、空白代码校验定位、ES5.1 转换调试运行输出 `{value}`、语法错误失败 `CODE_EXECUTION_FAILED`；
  - `result-view.spec.ts`：code 节点返回含标题/列表/粗体/行内代码/代码块/引用/表格/链接/分隔线的 Markdown answer → 调试面板、已发布实时面板与运行详情均默认渲染 Markdown（非 JSON 文本框），支持切换原始 JSON 与复制/下载按钮；
  - `task-checklist.spec.ts`：code 节点返回 `{markdown, tasks}`（跨 Day 1 / Day 2 / 未分组）→ 调试、实时面板、运行详情渲染任务清单与进度；勾选/取消勾选与刷新持久化；跨用户已发布运行由查看者勾选，工作流所有者查看该运行时清单只读且显示已有勾选；
  - `guards.spec.ts`：未登录访问 `/workflows` 重定向到 `/login`；新用户访问他人运行详情/编辑器返回 40401 错误页、运行记录为空。
- 辅助方法在 `e2e/helpers.ts`（登录/注册/退出、Mock API 调用、节点 ID 枚举、拖拽连线等）；连线拖拽会先朝目标方向移动再落点，避免触发 React Flow 的 `autoPanOnConnect` 导致坐标偏移。

### 真实后端回归（VITE_USE_MOCK=false）

后端已运行在 `http://localhost:8080`（`/readyz` 四项 ok）时，可运行真实接口回归（真实 SSE、真实校验器、真实 Qdrant/文档流水线）：

```bash
cd web
E2E_REAL=1 PLAYWRIGHT_CHANNEL=chrome pnpm test:e2e
```

- 设置 `E2E_REAL=1` 后 Playwright 仅运行 `e2e/real-backend*.spec.ts`（`playwright.config.ts` 的 `realBackend` `testMatch`，匹配 `real-backend.spec.ts` 与 `real-backend-v2.spec.ts`，其余 Mock 用例不参与），`webServer` 以 `VITE_USE_MOCK=false` 启动 dev server（不复用已有 server，避免误连到 Mock 模式的 dev server），Vite 代理 `/api` → `http://localhost:8080`。未设置 `E2E_REAL=1` 时这些 spec 自动 skip，默认 `pnpm test:e2e` 行为不变。
- 当前真实后端 E2E 共 **9 个用例**（原有 `real-backend.spec.ts` 5 个 + 新增 `real-backend-v2.spec.ts` 4 个），不依赖真实 LLM / Embedding API Key：模型连通性测试预期返回 `ok=false` 并展示可读错误；知识库文档处理预期最终 `failed` 并带 `errorMessage`；检索测试预期 `50301` 错误文案。
- 覆盖：
  - `real-backend.spec.ts`（5 个）：注册→自动登录→刷新保持→退出→错误密码 40101→重新登录；模型配置创建（chat/embedding）、掩码与无明文、连通性测试失败文案、编辑留空不改 Key、删除；工作流校验、保存（revision 递增）、调试运行（验证真实 SSE 响应 `200 text/event-stream` 且带 `Authorization`，节点状态/输出更新）、运行记录列表/详情、发布 v1、版本历史、已发布页运行；跨用户权限（他人编辑器/运行 40401、已发布可运行且只看到自己的运行）；下线后已发布页不可见；知识库创建、上传 .md 处理失败与错误信息、重新处理按钮、检索 50301 文案、删除文档与知识库。
  - `real-backend-v2.spec.ts`（4 个）：`json_parse` 合法 JSON 提取字段 + 非法 JSON → `JSON_PARSE_FAILED` + 缺失路径 → `JSON_PATH_NOT_FOUND`；`code` ES5.1 转换输出 `{value}` + 运行期异常 → `CODE_EXECUTION_FAILED`；`human_approval` 调试进入待审批 → 审批页通过并填写意见 → 运行成功输出 `approved/comment`；`human_approval` 运行详情拒绝 → `APPROVAL_REJECTED` 且审批记录 `rejected`。
- 每个 V2 用例注册唯一用户与唯一工作流名，结束时通过 API 删除工作流；原有资源用例创建唯一用户（`rb_a_*` / `rb_b_*`）与唯一命名资源，结束时删除工作流、知识库与 embedding 模型。

## 契约一致性自查（对应 docs/api/openapi.yaml、docs/workflow-engine.md）

- `src/api/types.ts` 已逐项核对：所有组件 Schema 的字段名、类型、枚举值、可空性、必填/可选性与 `openapi.yaml` 一致；`WorkflowInvalidData` / 校验错误、SSE 事件 data（README 第 5 节）与通知接口字段一致；错误码常量与 README 2.1 一致。
- 最近一次文档修订（ee24ecb）已同步到前端行为：
  - `start` 节点 `node_runs.input` 记录归一化输入（与 `workflow_runs.input` 相同）——Mock 模拟器已按此输出；
  - SSE 连接时运行已处于终态只发送 `run.snapshot`（`id: 0`）后关闭、不再补发 `run.finished`——Mock SSE 处理器已按此实现，`useRunStream` 收到终态 snapshot 直接收尾，不依赖 `run.finished`。
- 自查中修正的两处 TS 类型宽松问题：`RunDetail.output` 由可选改为必填可空（`Record<string, unknown> | null`）；`ErrorEnvelope.requestId` 由可选改为必填（与 Envelope 一致）。
- `features/workflow/definition/types.ts` 与 `constants.ts` 已逐项核对 `workflow-engine.md` 第 2～11 节：10 种节点类型（start/end/llm/condition/http/knowledge + V2 的 agent/json_parse/human_approval/code；未定义/保留类型以 `UNKNOWN_NODE_TYPE` 拒绝）、各类型 config 字段与可选性、默认配置与默认超时（含 agent 180000 / json_parse 5000 / human_approval 300000 / code 5000）、retry 仅 llm/agent/http/knowledge、handle（in / out / true / false）、条件运算符 14 种（is_empty / is_not_empty 无右值）、模板路径语法、全部校验错误码与 19 个运行时错误码（含 `AGENT_MAX_ITERATIONS` / `JSON_PARSE_FAILED` / `JSON_PATH_NOT_FOUND` / `APPROVAL_REJECTED` / `CODE_EXECUTION_FAILED`）与限制常量一致；`end.outputs` 引用按支配（dominance，e63c4ae）规则实现（`definition/dominance.ts`）。

## 容器构建（Dockerfile + Nginx）

> 说明：容器化文件按 `docs/architecture.md` 第 11 节部署拓扑编写，已在 Docker Desktop 下通过 `make up-app` 构建并验证（Nginx 同源反代、SSE 无缓冲与真实后端 E2E；详见根目录 `docs/handoff.md`）。

- 文件：`web/Dockerfile`（多阶段：`node:22-alpine` + `pnpm@11.10.0` 构建 → `nginx:1.27-alpine` 运行）、`web/nginx.conf`（只含 `server` 块，覆盖镜像默认 `/etc/nginx/conf.d/default.conf`）、`web/.dockerignore`。
- 在仓库根目录构建（构建上下文为 `web/`）：
  ```bash
  docker build -f web/Dockerfile -t flowpilot-web ./web
  # 可选构建参数（默认值即适合容器内同源部署）：
  docker build -f web/Dockerfile \
    --build-arg VITE_API_BASE_URL= \
    --build-arg VITE_USE_MOCK=false \
    -t flowpilot-web ./web
  ```
- 构建参数：
  - `VITE_API_BASE_URL`：默认空字符串 → 前端使用同源 `/api/v1`（由 Nginx 反代到 `http://backend:8080`）；
  - `VITE_USE_MOCK`：默认且**生产镜像必须为 `false`**（关闭 MSW Mock，不启动 Service Worker；Dockerfile 默认即 `false`）。
- 与 Docker Compose 的约定：
  - Web 容器暴露 **80** 端口（`EXPOSE 80`）；后端服务名为 **`backend`**、容器端口 **8080**；
  - Nginx `/api/` → `http://backend:8080`（`proxy_pass` 不带 URI，`/api/v1/...` 路径原样转发），`proxy_read_timeout 300s`；
  - SSE 专用正则 location `^/api/v1/runs/[0-9]+/events$`（正则优先级高于普通前缀 `/api/`）：`proxy_http_version 1.1`、`Connection ""`、`proxy_buffering off`、`proxy_cache off`、`proxy_request_buffering off`、`gzip off`、`proxy_read_timeout 3600s`，并附加 `X-Accel-Buffering: no`；
  - `client_max_body_size 25m`（覆盖知识库文档上传 ≤20MB 的 multipart 开销）；
  - `/assets/` 带哈希产物长缓存（`immutable`），`/index.html` `no-cache`，其余路径 `try_files $uri $uri/ /index.html` 做 SPA 回退；
  - 基础安全头：`X-Content-Type-Options: nosniff`、`X-Frame-Options: SAMEORIGIN`、`Referrer-Policy: strict-origin-when-cross-origin`；静态资源启用 gzip；
  - 镜像自带 `HEALTHCHECK`（busybox `wget` 请求 `/`）。
- 静态检查与容器验证：`VITE_API_BASE_URL= VITE_USE_MOCK=false pnpm run build` 通过（验证生产构建参数组合与同源 API 基地址）；Dockerfile 所有 `COPY` 源文件均已确认存在于 `web/`；`nginx.conf` 仅含 `server` 块并完成括号/分号静态检查；Docker Desktop 下 `make up-app` 已构建镜像并通过容器内运行与真实后端 E2E 验证。

## 变更约定

- 接口契约以 `docs/api/openapi.yaml` 为准；发现缺字段/有误先通知总体 Agent 改 `docs/`，再同步 `src/api/types.ts`。
- 工作流定义的节点类型、handle、配置字段、校验错误码只在 `src/features/workflow/definition/` 维护，与 `docs/workflow-engine.md` 一致，不得自造节点类型；end 节点引用候选与 Mock 校验均按**支配（dominance）**规则计算（见 `definition/dominance.ts`）。
- 不引入额外状态管理大库与其他 UI 框架（Zustand 仅用于登录态等必要场景，组件库只用 shadcn/ui）。
- API Key 等密钥只在模型配置表单中提交给后端，不写入 localStorage、不打印日志。

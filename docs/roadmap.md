# 06 开发阶段划分

## 1. 总体节奏

- 周期：16 周（3～4 个月），其中 14 周核心开发 + 2 周缓冲。
- 组织方式：**三 Agent 并行 + 契约先行 + 错峰并行**（后端 Agent、Web 前端 Agent、总体 Agent 负责契约/部署/验收）。
- 原则：
  - **契约先行**：`docs/` 是唯一契约来源；接口未落地前前端按 `openapi.yaml` + Mock 开发，接口上线后联调。
  - **模块内先后、模块间并行**：后端完成一个模块的接口，前端立即对接；后端做下一模块时，前端做上一模块页面 + 下一模块的 Mock 页面。
  - **编辑器提前启动**：React Flow 编辑器最耗时且只依赖定义结构与校验接口，W4 即开始，不等到后端全部完成。
  - 每个阶段都有可运行的验证手段（测试命令 / curl / 页面）；不允许阶段性"推倒重来"。
- 里程碑 M1～M4 是硬节点，未达成不进入下一阶段（可裁剪范围，不可跳过验收）。
- **微信小程序暂缓**，不纳入当前排期（见第 10 节）；相关 API 契约保留。

```
周次    W1          W2-3        W4-5          W6-8           W9-10         W11-12        W13-14       W15-16
后端    P0 脚手架   P1 认证/    P2 工作流/    P3 引擎/      P4 LLM/      联调/加固     部署/集成    缓冲
        + 中间件    模型        校验/模板     非AI节点/SSE  知识库
Web     Web 工程    P5 登录/    P5 编辑器     P5 调试面板/   P5 知识库/   编辑器打磨    E2E/演示     缓冲
前端    +API 层     模型配置    画布/校验     运行记录       AI 节点面板
总体    deploy/git  联调把关    M1 验收       M2 验收        M3 验收       M4 验收       安全/部署    交付
        契约复核
```

## 2. 并行协作分工（三 Agent）

| 角色 | 负责目录 | 主要职责 | 不做什么 |
| --- | --- | --- | --- |
| 后端 Agent | `backend/` | P0～P4 后端实现、迁移、后端测试 | 不改 `docs/`、`web/`、`deploy/` |
| 前端 Agent（Web） | `web/` | Web 工程初始化、页面、React Flow 编辑器、Mock、前端测试 | 不改 `docs/`、`backend/`、`deploy/`；`miniprogram/` 暂缓 |
| 总体 Agent | `docs/`、`deploy/`、根目录 `Makefile` 等 | 契约维护与复核、部署配置、联调验收、里程碑检查、文档同步 | 不替其他 Agent 写业务代码 |

协作规则：

1. **目录所有权**：每个 Agent 只改自己负责的目录；跨目录修改先在 Orca 邮件里沟通，由对应 Agent 执行。
2. **契约归口**：任何人发现契约缺字段/有误，先通知总体 Agent 修改 `docs/`，再改两端代码。
3. **Mock 约定**：前端在接口未就绪时用 MSW 按 `docs/api/openapi.yaml` 生成 Mock（字段名、枚举、信封、错误码必须与契约一致）；后端接口上线后删除对应 Mock 并改为真实联调。
4. **联调检查点**：每个里程碑（M1～M4）结束时做一次前后端联调验收；验收标准见对应阶段。
5. **Git**：根目录单一仓库；提交信息带范围前缀（`docs:`、`backend:`、`web:`、`deploy:`、`chore:`）；一个提交只做一件事；不允许把 `.env`、密钥、构建产物提交入库。
6. **汇报**：每个阶段结束向总体 Agent 汇报"完成项 / 未完成项 / 阻塞 / 下一步"。

## 3. 前置条件（第 1 周第一天检查）

- [ ] Go 1.24.x（当前 1.24.2 ✓）
- [ ] Node 22+ / pnpm（当前 Node 26.13.0 ✓；pnpm 需安装）
- [ ] Docker Desktop 安装并验证 `docker version`、`docker compose version`（2026-12-29 检查时当前 shell 未检测到 docker，**必须先解决**）
- [ ] 根目录初始化单一 git 仓库（`git init`），配置 `.gitignore`、`.gitattributes`（LF）、`.editorconfig`
- [ ] 准备 DeepSeek API Key（或 OpenAI 兼容对话服务）；准备一个 OpenAI 兼容 Embedding 服务（如硅基流动的 BGE-M3、阿里云百炼、本地 Ollama）
- [ ] 微信小程序：**暂缓**，当前不需要 AppID/AppSecret 与微信开发者工具

---

## 4. P0：工程脚手架与基础设施（第 1 周）—— 后端 + 前端并行

**目标**：一条命令起中间件，一个进程起后端，一个页面起 Web，健康检查通过，数据库迁移可执行。

后端 Agent 任务：

1. `backend/go.mod`（module 路径确定并写入所有 import 前缀）。
2. `deploy/docker-compose.yml` 由总体 Agent 提供；后端对接：MySQL 8（初始化数据库与用户）、Redis 7、Qdrant、MinIO；healthcheck；数据卷；`deploy/.env.example`。
3. `backend/internal/config`：环境变量加载 + 校验（必填项、密钥长度）。
4. `backend/internal/platform`：mysql（GORM 打开、连接池参数、slog 适配）、redis、qdrant、minio、logger（slog JSON）、crypto（AES-GCM）。
5. `backend/cmd/migrate` + `migrations/0001_init`（可先只建 `schema_migrations` 验证流程；表结构随各阶段迁移文件增量添加）。
6. `backend/internal/server`：Gin 路由骨架、requestId/recovery/access log/cors 中间件、统一响应包 `response`（OK/Error/AppError）、`/healthz`、`/readyz`（逐项 PING MySQL/Redis、Qdrant healthz、MinIO bucket 检查）。
7. `cmd/server` 优雅退出；`Makefile` 目标约定：`make up` / `down` / `run` / `migrate` / `test` / `lint`；`.golangci.yml`（可选但建议）。
8. 把本地启动步骤写入 `backend/README.md`（总体 Agent 汇总到根 `README.md`）。

前端 Agent 任务（与后端并行，不依赖后端进程）：

1. `web/` 工程初始化：Vite + React + TS + Tailwind + shadcn/ui + 路由 + 布局（侧边导航：工作流 / 已发布 / 运行记录 / 知识库 / 模型配置）。
2. `web/src/api/`：请求封装（信封解析、`Authorization`、`X-Client: web`、`40102` 刷新重放、`ApiError`）；`web/src/api/types.ts` 按 `docs/api/openapi.yaml` 定义类型与枚举。
3. MSW Mock 基础设施：按 `openapi.yaml` 提供基础 Mock 处理器（先覆盖健康检查与后续认证接口）。
4. 登录/注册页骨架与受保护路由（先用 Mock）。

总体 Agent 任务：

1. 根目录 `git init`、`.gitignore`、`.gitattributes`、`.editorconfig`、`Makefile`（顶层目标转发）。
2. `deploy/docker-compose.yml`、`deploy/.env.example`、根 `README.md` 快速开始。
3. 契约复核与必要的 OpenAPI 小修订（例如标注暂缓的微信登录接口）。

测试方法：

- `docker compose up -d` 后 `docker compose ps` 四个服务均为 healthy。
- `make migrate` 成功、重复执行幂等。
- `go run ./cmd/server` 启动，`curl localhost:8080/healthz` → 200；停掉 Redis 后 `/readyz` → 503 且 `checks.redis` 有错误摘要；恢复后 → 200。
- `go test ./...` 通过（crypto 加解密往返测试、config 校验测试）。
- `pnpm dev` 打开 Web 首页，Mock 登录可走通。

验收标准：

- 新机器按 README 可在 15 分钟内完成"起中间件 → 迁移 → 启动后端 → 启动 Web → `/readyz` 200"。
- 仓库中没有明文密钥（`.env` 被忽略，存在 `.env.example`）。
- 进程收到 Ctrl+C 后 5 秒内体面退出。

---

## 5. P1：用户、认证与模型配置（第 2～3 周）

**目标**：完整的账号体系与模型配置管理；后端接口可被 curl 走通，Web 登录与模型配置页对接可用。

后端任务：

1. `module/user`：`users`、`user_identities` 迁移；注册/登录/刷新/登出；资料读写；bcrypt；JWT 签发与解析；Refresh Token 存 Redis（哈希键、TTL、轮换、吊销）；认证中间件（`40101`/`40102` 区分）。**微信登录暂缓**：`/auth/wechat/login` 路由保留并固定返回 `50301`（"微信登录未配置/暂缓"）。
2. 登录失败限流（Redis 计数）；`RATE_LIMITED`。
3. `module/modelconfig`：CRUD、`is_default` 事务处理、API Key 加密存储与掩码返回、被知识库引用时的删除保护（表未建前先留接口，随 P4 完成校验）。
4. 连通性测试：`ChatClient` / `Embedder` 适配层雏形（先直接按 OpenAI 兼容协议实现最小 HTTP 调用或直接引入 Eino 组件，P4 统一收敛到 Eino）。
5. 单元测试：密码哈希、JWT 过期/伪造、Refresh Token 轮换（可用 miniredis 或真实 Redis 测试容器）、加密往返、配置归属校验。

前端任务（另一 Agent，与后端并行）：

1. 登录/注册页、受保护路由、Token 存储与刷新（409/401 处理）。
2. 模型配置页：列表、创建/编辑表单（kind/provider/baseUrl/model/dimensions/apiKey 掩码、isDefault）、连通性测试按钮。
3. 接口就绪前用 Mock；后端接口上线后切换真实联调。

测试方法：

- 接口级测试（`httptest` 或 curl 脚本）：注册 → 登录 → 带 Token 访问 `/users/me` → 刷新（旧 refreshToken 失效）→ 登出 → 刷新失败。
- 越权测试：用户 A 访问用户 B 的模型配置 → 404。
- `POST /model-configs` 后用 `SELECT api_key_cipher FROM model_configs` 确认不是明文；接口响应中无 `apiKey` 字段。
- 用真实假 Key 和真实 Key 各测一次 `/test`。
- Web：Mock 与真实接口各走一遍登录 → 刷新 → 模型配置 CRUD → 测试。

验收标准：

- `openapi.yaml` 与 `api/README.md` 第 4 节定义的认证、用户、模型配置接口全部可用，错误码符合契约。
- 所有认证相关单元测试通过，核心分支覆盖率 ≥ 80%。
- 数据库中找不到任何明文 API Key。

---

## 6. P2：工作流管理、定义校验、模板与条件（第 4～5 周）→ 里程碑 M1

**目标**：工作流定义这个"数据核心"完全可靠——校验、模板、条件、版本、乐观锁都通过纯单元测试证明；Web 编辑器骨架启动。此时还没有执行引擎。

后端任务：

1. 迁移 `workflows`、`workflow_versions`。
2. `engine/definition`：Go 结构体（Node/Edge/各类型 Config 使用强类型 + `json.RawMessage` 分发）、JSON 解析与未知字段检测（`DisallowUnknownFields` 思路）、默认值填充。
3. `engine/validator`：实现 workflow-engine.md 第 8 节全部规则（结构 → 大小 → 节点 → 边 → 图：start/end 数量、连通性、环、handle 计数 → 模板/引用：祖先 + end 支配（dominance）→ 资源引用）。返回结构化 `ValidationError`。
4. `engine/template`：解析与求值（整串引用保留类型、插值、错误定位、`run` 根）。
5. `engine/condition`：表达式解析、求值、类型规则。
6. `engine/graph`：拓扑、可达、祖先、condition 祖先标记、边状态推导（纯函数，为 P3 调度器准备）。
7. `module/workflow`：CRUD、草稿读写（乐观锁 `draftRevision`）、默认定义、复制、发布（事务+版本号）、下线、版本查询、`inputSchema` 提取。
8. 所有接口测试 + 表驱动单元测试（校验错误码逐条覆盖、模板边界、条件运算符矩阵）。

前端任务（编辑器提前启动）：

1. 工作流列表页：分页、搜索、状态筛选、创建/删除/复制、进入编辑器。
2. `web/src/features/workflow/definition/`：定义类型、节点类型常量、handle 常量、默认定义、定义 ↔ React Flow 节点/边的双向转换（纯函数 + Vitest 单测）。
3. 编辑器骨架：React Flow 画布、6 种自定义节点组件、节点面板拖入创建、连线规则、选中/删除、位置保存。
4. 校验展示：调用 `/validate`（未就绪时用 Mock）后按 `nodeId`/`path` 高亮节点并列出错误；手动保存草稿（revision 乐观锁 + 40902 提示）。

测试方法：

- `go test ./internal/engine/...` 表驱动用例 ≥ 60 条：每个校验错误码至少 1 个反例 + 合法用例；模板：整串/插值/缺失/越界/null/run；条件：每个运算符 × 类型组合。
- 并发保存草稿测试：两个 goroutine 携带同一 revision 保存，恰有一个成功、一个 40902。
- 并发发布测试：两个 goroutine 同时发布，版本号不重复。
- 前端：画布增删节点、连线、校验错误高亮与定位手工走通；定义转换函数单测。

验收标准（M1）：

- workflow-engine.md 第 8 节每个错误码都有对应测试并返回正确 `code/nodeId/path`。
- 通过 API 能完成：创建 → 保存草稿 → 校验（错误可定位）→ 修正 → 发布 v1 → 再改草稿 → 发布 v2 → 查版本 → 下线。
- 草稿保存的乐观锁与发布版本不可变经测试证明。
- Web 编辑器可创建节点、连线、保存草稿并对接真实校验接口。

---

## 7. P3：执行引擎与非 AI 节点（第 6～8 周）→ 里程碑 M2

**目标**：不依赖任何 AI 服务就能完整运行包含 start / end / condition / http 的工作流，具备超时、重试、取消、日志、SSE、崩溃恢复；Web 调试面板与运行记录页可用。

后端任务：

1. 迁移 `workflow_runs`、`node_runs`、`run_logs`。
2. `engine/scheduler`：就绪队列、严格 AND / end OR 语义、跳过传播、并行度限制、失败快速终止、终态裁决、第一个成功 end 的输出、事件回调接口（存储/发布解耦，便于单测）。
3. `engine/registry` + `executor.go`：超时、重试（指数退避、可重试错误分类）、计时、截断、错误包装。
4. `engine/nodes`：`start`、`end`、`condition`、`http`（含 SSRF 防护、重定向校验、响应体截断、`failOnHttpError`）。
5. `module/execution`：创建运行（权限/输入校验/快照/入队）、列表、详情、日志增量、取消。
6. `worker/run_worker`：Redis Streams 消费组、租约心跳、`XAUTOCLAIM` 恢复、取消订阅、孤儿 pending 扫描重入队。
7. 事件发布（Redis Pub/Sub）与 SSE Handler（快照、事件、心跳、断开清理）。
8. 测试：
   - 调度器用假 Executor 做确定性单测：线性链、菱形并行、条件 true/false、跳过传播、多 end、节点失败、取消、超时、重试次数与退避（可注入时钟）。
   - http 执行器用 `httptest.Server` 做集成测试：200 JSON / 非 JSON / 404 且 failOnHttpError / 500 重试后成功 / 响应体截断 / SSRF 地址被拒（注意 `httptest` 默认 127.0.0.1 会被 SSRF 拦截，测试需通过可配置的测试白名单或在单元测试中仅测校验函数）。
   - 恢复测试：模拟 Worker 中途退出（在节点之间 panic/重启），重新消费后已成功节点不重跑。

前端任务：

1. 节点配置面板：6 种节点的表单（start 输入列表、end 输出映射、llm 提示词、condition 条件树、http 请求配置、knowledge 检索参数），变量引用选择器（只列上游节点）。
2. 调试面板：按 start.inputs 生成表单 → 创建 debug 运行 → SSE（`fetch` + `ReadableStream`）实时刷新节点状态 → 选中节点查看输入/输出/错误/耗时；SSE 失败降级轮询；离开页面 abort。
3. 运行记录页：列表（筛选/分页）、详情（节点时间线、输入输出、错误、日志增量加载）、取消按钮。
4. 已发布页：已发布工作流列表、详情（inputs）与运行。

验收标准（M2）：

- 通过 API 可运行"条件分支 + HTTP"工作流（http 指向一个公开测试接口或本地 mock），运行记录、节点记录、日志、SSE 全部正确。
- 取消运行后 2 秒内进入 `canceled`；运行超时进入 `timed_out`；不可达 HTTP 地址最终失败且错误码正确。
- 调度器单元测试覆盖 workflow-engine.md 7.2 的所有规则；`go test -race ./...` 通过。
- 恢复：强杀进程后重启，运行最终完成且已成功节点的 `attempt` 不增加。
- Web：在编辑器中调试运行一个含条件分支的工作流，实时看到节点状态与 `skipped` 节点，并在运行记录中回看。

---

## 8. P4：LLM 节点与知识库全链路（第 9～10 周）→ 里程碑 M3

**目标**：AI 能力接入，完整实现 requirements.md 场景 A；Web 知识库页与 LLM / knowledge 节点配置可用。

后端任务：

1. `platform/aiclient`：基于 Eino 实现 `ChatClient`（deepseek / openai_compatible）与 `Embedder`（openai_compatible），锁定依赖版本，错误映射为可重试/不可重试分类（401/400 不可重试，429/5xx/网络可重试）。先用一个独立 Go 测试程序验证真实服务可调通。
2. `engine/nodes/llm`：配置求值、调用、输出 `{text}`、token 用量写日志。
3. 迁移 `knowledge_bases`、`kb_documents`、`kb_chunks`。
4. `module/knowledge`：KB CRUD（Qdrant 集合生命周期）、文档上传（MinIO）、文本粘贴、检索测试、删除/级联、reprocess。
5. `worker/doc_worker`：Redis Stream `flowpilot:stream:docs`、解析（txt/md/pdf）→ 规范化 → 切分 → 批量 Embedding → Qdrant upsert + `kb_chunks` 事务；失败状态与错误信息；幂等（按 document_id 先删后插）。
6. `engine/nodes/knowledge`：检索 + `chunks/context` 组装（含 8000 字符截断）。
7. 端到端：场景 A 工作流。

前端任务：

1. 知识库页：KB 列表/创建/编辑/删除、文档上传（multipart）与处理状态轮询、粘贴文本、检索测试、删除文档、失败重试。
2. LLM 节点与 knowledge 节点的配置表单补全（模型配置下拉、知识库下拉、topK/scoreThreshold）。

测试方法：

- aiclient：单元测试用假 HTTP 服务器模拟 OpenAI 兼容响应；真实调用用带标签的集成测试（`go test -tags=integration`，需要环境变量里的 Key，默认跳过）。
- 切分：表驱动测试（中英文混排、超长段落、空行、overlap 正确性、chunkSize 边界）。
- 知识库集成测试（依赖 Docker 中间件）：创建 KB → 上传 md → 等待 ready → 检索命中 → 删除文档后检索不到 → 删除 KB 后集合不存在。
- 端到端脚本：用真实 DeepSeek + 真实 Embedding 跑场景 A，检查 `output.answer` 非空且引用了知识库内容。

验收标准（M3）：

- 场景 A 全流程通过 API 可完成；`node_runs` 中 llm/knowledge 的输入输出符合 workflow-engine.md。
- LLM 服务返回 401 时运行失败为 `LLM_CALL_FAILED` 且不可重试（attempt=1）；返回 500 时按配置重试。
- 知识库处理失败（如非法 PDF）文档状态 `failed` 且有可读的 `errorMessage`，可删除。
- `go test ./...` 与 `-tags=integration` 集成测试在本地全部通过并记录在 README。
- Web：能在页面上完成建库 → 上传 → 检索测试，并在编辑器里配置 LLM / knowledge 节点跑通场景 A。

---

## 9. P5：Web 前端（第 1 周启动，第 4～12 周为主力）→ 里程碑 M4

**目标**：Web 端完整可用：认证、模型配置、知识库、React Flow 编排、校验定位、调试运行、运行记录、已发布运行。前端 Agent 按第 2 节规则独立开发，接口未就绪时按 `openapi.yaml` + MSW Mock。

任务汇总（各阶段的任务见 P0～P4 中"前端任务"；此处列验收前必须完成的整体清单）：

1. 工程与基础设施：Vite + React + TS + Tailwind + shadcn/ui + 路由 + 布局；`api/client.ts` 信封解析、Token 刷新、`X-Client: web`；openapi 类型；MSW Mock。
2. 认证与模型配置：登录/注册、受保护路由、模型配置 CRUD 与测试。
3. 工作流管理与**编辑器**（核心，预留 1.5 周以上）：
   - React Flow 画布 + 自定义节点组件（6 种，显示类型、名称、状态徽标）；
   - 节点面板拖入创建、连线规则（handle 校验）、删除、节点配置表单（按类型，含变量引用下拉）；
   - 校验：保存后/手动校验后标记错误节点与错误列表定位；发布前强制校验；
   - 草稿自动保存（防抖 2s + revision 乐观锁 + 冲突提示）；发布/下线按钮与版本历史；
   - 调试面板：输入表单 → 运行 → SSE 实时节点状态 → 选中节点查看输入/输出/错误。
4. 知识库页：KB 列表/创建、文档上传与状态轮询、检索测试、删除。
5. 运行记录页：列表（筛选）、详情（节点时间线、输入输出、错误、日志）、取消按钮；已发布页（浏览 + 运行）。
6. 前端测试：关键纯函数（定义 JSON 与 React Flow 节点/边的双向转换、校验错误映射）单元测试（Vitest）；用 webapp-testing/Playwright 走一遍场景 A 的冒烟脚本（可选）。

验收标准（M4）：

- 不用 curl，仅用 Web 页面即可完成：注册 → 配置模型 → 建知识库并上传 → 编排场景 A → 调试成功 → 发布 → 在"已发布"页运行 → 在运行记录查看节点与日志。
- 场景 B（Web 运行端）的条件分支与未命中节点 `skipped` 在画布上可见。
- 两个标签页同时编辑同一工作流时，后保存者收到冲突提示且不覆盖。
- 刷新页面后草稿不丢；校验错误可点击定位到节点。

---

## 10. 暂缓：微信小程序（不纳入当前排期）

- 状态：**暂缓**，不纳入第一版交付；`miniprogram/` 目录保留占位。
- 契约保留：`/auth/wechat/login`（后端暂以 `50301` 响应）、`X-Client: miniprogram`、`trigger_source=miniprogram`、`/published-workflows*` 接口、轮询约定（`api/README.md` 8.2）、`FR-MP-*` 需求（requirements.md 4.8）全部保留在文档/OpenAPI 中，后续可直接实现。
- 若以后恢复，按原计划执行（约 2 周）：Taro 初始化与请求封装 → 登录页（微信登录 + 账密降级）→ 已发布列表 → 参数表单 + 提交 + 轮询 → 我的运行记录 → 微信开发者工具/真机验证。
- 恢复前需准备：小程序 AppID/AppSecret、微信开发者工具、后端实现 `/auth/wechat/login`。

---

## 11. P7：加固、部署与交付（第 13～14 周 + 第 15～16 周缓冲）

**目标**：演示零故障，论文材料齐全。

任务：

1. 安全复查：SSRF 用例、越权用例、上传校验、日志脱敏、CORS、限流、错误信息不泄露；`go vet`、`govulncheck`、前端 `tsc --noEmit`。
2. 性能与稳定性冒烟：并发 5 个运行 + SSE；单次运行 100 节点链的长度校验与拒绝；长文本输出截断。
3. 恢复演练：运行中重启后端，确认恢复逻辑（FR-ENGINE-11）。
4. 部署：后端 Dockerfile、Web 构建产物 + Nginx（含 SSE 的 `proxy_buffering off`）、完整 compose（一键启动全部服务）；`.env.example` 与部署说明。
5. 演示数据脚本/手册：演示账号、模型配置、示例知识库文档、两个示例工作流（场景 A、B）的 JSON（放在 `docs/examples/` 或在 README 中给出导入方法）。
6. 文档收尾：更新 architecture.md 第 7 节（切分细节）、补充"已知限制"、整理 API 变更记录、撰写论文/答辩所需的架构图与测试统计。
7. 全量回归：`go test ./...`、`-race`、集成测试、Web 冒烟脚本（Playwright）。

验收标准：

- 从空环境按 README 部署后 30 分钟内可演示场景 A、B、C。
- 连续演示 3 次无失败；失败路径（场景 C）表现符合契约。
- 测试统计（单元 + 集成用例数、覆盖率）可写入论文。

---

## 12. 里程碑汇总

| 里程碑 | 时间 | 判定标准（一句话） |
| --- | --- | --- |
| M1 | 第 5 周末 | 工作流定义校验/模板/条件/版本全部有测试，API 可用，编辑器骨架可保存与校验 |
| M2 | 第 8 周末 | 非 AI 工作流可异步执行，SSE/取消/超时/重试/恢复全部验证，Web 调试面板可用 |
| M3 | 第 10 周末 | LLM + 知识库全链路跑通场景 A，Web 知识库页与 AI 节点配置可用 |
| M4 | 第 12 周末 | Web 端不靠 curl 完成编排-调试-发布-运行-查看（场景 A、B） |
| 交付 | 第 14 周末（第 15～16 周缓冲） | 加固、部署、演示脚本、文档完成 |

## 13. 进度落后时的裁剪顺序（从先到后）

1. FR-EDITOR-08 撤销/重做、FR-EDITOR-09 导入导出
2. FR-WF-11 复制工作流、FR-MODEL-06 默认模型（节点显式选择）
3. FR-ENGINE-11 崩溃恢复（改为启动时把 running 运行标为 failed 并提示）
4. FR-KB-08 重新处理
5. FR-PLAT-06 限流、FR-RUN-06 错误美化
6. FR-ENGINE-04 单运行并行（将 `ENGINE_RUN_PARALLELISM` 设为 1；语义不变）
7. 知识库 PDF 支持（保留 txt/md）

**已暂缓（不在裁剪范围内）**：微信小程序全部需求（FR-MP-*、FR-AUTH-04/05）。

**不可裁剪**：场景 A/B/C 涉及的全部 M 级需求、校验器、超时/取消/日志、SSE、归属权限校验。

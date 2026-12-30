# 01 需求分析

## 1. 背景与定位

FlowPilot 是一个基于大语言模型的智能 Agent 工作流平台。用户通过 Web 端的可视化画布编排工作流（组合 LLM、条件判断、HTTP 请求、知识库检索等节点），发布后可通过 Web 触发执行，并查看完整的执行过程与结果。（微信小程序端暂缓到后续版本，API 契约与数据结构保留。）

它**不是**通用聊天机器人，也**不是**固定审批流系统。核心差异在于：

- 工作流是用户可视化编排的 DAG，由项目自研引擎解析与调度；
- 节点可以调用 LLM、知识库（RAG）、外部 HTTP 服务；
- 执行过程可观测（每个节点的输入、输出、状态、耗时、日志）；
- 后端 API 与前端解耦：第一版只交付 Web 端，后续接入微信小程序时共用同一套后端 API 与数据。

## 2. 角色

第一版只有一个业务角色 `user`（数据模型预留 `role` 字段，便于以后扩展 `admin`）。

| 角色 | 说明 | 主要入口 |
| --- | --- | --- |
| 工作流作者（已登录用户） | 创建、编排、调试、发布自己的工作流；管理模型配置与知识库；查看自己工作流的全部执行记录 | Web |
| 工作流使用者（已登录用户） | 运行他人已发布的工作流、填写参数、查看自己的执行记录 | Web（"已发布"页）；微信小程序暂缓 |
| 系统（后台） | 执行引擎 Worker：消费运行任务、调度节点、写日志与状态；文档处理 Worker：解析、切分、向量化知识库文档 | 无界面 |

说明：

- 第一版**不设**独立的管理员后台；"发布"即对全站已登录用户可见（见 FR-WF-08）。
- 同一个用户可同时是作者和使用者。
- 所有资源（工作流、模型配置、知识库、运行记录）都按 `user_id` 做归属校验；已发布工作流的"定义"只读开放给运行所需的最小信息（输入参数定义），**不暴露**节点配置原文。

## 3. 第一版范围

### 3.1 必须实现（In Scope）

**节点类型（6 种）**

| 类型 | 标识 | 作用 |
| --- | --- | --- |
| 开始 | `start` | 定义工作流输入参数；有且仅有一个 |
| 结束 | `end` | 定义工作流输出；至少一个（1～10 个），条件分支各自以 `end` 结束 |
| 大语言模型 | `llm` | 调用 DeepSeek（或 OpenAI 兼容）对话模型，返回文本 |
| 条件判断 | `condition` | 对变量做受限表达式判断，走 `true` / `false` 分支 |
| HTTP 请求 | `http` | 发起外部 HTTP 请求，返回状态码、响应头、响应体 |
| 知识库检索 | `knowledge` | 在指定知识库中语义检索 Top-K 片段，返回片段列表与拼接上下文 |

**功能模块**

1. 用户与认证（Web 账号密码、JWT、资料查看修改；微信小程序登录暂缓）
2. 模型配置（对话模型、向量模型；API Key 加密存储；连通性测试）
3. 工作流管理（CRUD、草稿自动保存与乐观锁、校验、发布、下线、版本历史）
4. 可视化编排（React Flow 画布、节点配置面板、连线、校验错误定位）
5. 执行引擎（DAG 校验与调度、超时、重试、取消、日志、异常处理、崩溃恢复）
6. 调试运行与发布运行（参数表单、实时进度、节点输入输出查看）
7. 执行记录（列表、详情、节点日志、按工作流/状态筛选）
8. 知识库管理（知识库 CRUD、文件/文本上传、解析切分、向量化、检索测试、删除）
9. ~~微信小程序~~（暂缓，不纳入第一版；需求见 4.8，契约保留）
10. 部署与运维基础（Docker Compose、环境变量配置、健康检查、结构化日志）

### 3.2 明确不做（Out of Scope，第一版）

| 项目 | 原因 / 计划 |
| --- | --- |
| Agent 节点（自主 Tool Calling） | 第二版扩展（已启动：契约见 `workflow-engine.md` 4.7 与 ADR-0007）；第一版校验器曾拒绝 |
| Human Approval 节点、审批流 | 第二版扩展 |
| Code 节点（受限代码执行） | 第二版扩展（V2-R4 已启动：受限 JavaScript 沙箱，见 `workflow-engine.md` 4.10 与 ADR-0009） |
| Web 端拖拽之外的协作编辑、多人实时协同 | 个人毕业设计体量不考虑 |
| 工作流市场、评论、点赞、计费 | 与核心价值无关 |
| 定时触发、Webhook 触发、API Key 调用 | 第一版只支持手动触发（Web） |
| 微信小程序（微信登录、已发布工作流、参数填写、运行、状态轮询、我的记录） | **暂缓**（不纳入第一版交付）；`/auth/wechat/login`、`X-Client: miniprogram`、`trigger_source=miniprogram`、轮询约定等契约保留，后续可直接接入 |
| 管理员后台、RBAC 细粒度权限 | 第一版仅归属校验 + 预留 role 字段 |
| LLM 流式输出到节点/画布 | 第一版节点完成后整体返回；流式属于体验增强 |
| 多租户组织/空间 | 单用户归属模型 |
| 手机号注册、邮箱验证码、找回密码 | 第一版账号密码即可 |
| 文档格式 docx/html/网页抓取 | 第一版支持 txt / md / pdf；其他后续扩展 |

## 4. 功能需求

编号规则：`FR-<模块>-<序号>`。优先级：M = 必须有，S = 应该有（时间不够时可裁剪），D = 暂缓（不纳入第一版，契约保留）。

### 4.1 用户与认证（AUTH）

| 编号 | 优先级 | 需求 |
| --- | --- | --- |
| FR-AUTH-01 | M | 支持用户名 + 密码注册，用户名 4～32 位字母数字下划线，密码 8～64 位；密码使用 bcrypt 存储 |
| FR-AUTH-02 | M | 支持用户名 + 密码登录，签发 Access Token（JWT，30 分钟）与 Refresh Token（不透明随机串，14 天，Redis 存储、可吊销、刷新时轮换） |
| FR-AUTH-03 | M | 支持退出登录（吊销当前 Refresh Token） |
| FR-AUTH-04 | D | 小程序端支持 `wx.login` 的 code 换取 openid 完成登录；首次登录自动创建用户并绑定身份（暂缓；后端接口契约保留，未实现前返回 `50301`） |
| FR-AUTH-05 | D | 小程序端在微信登录不可用（无 AppID/网络限制）时，可用账号密码登录作为降级方案（暂缓） |
| FR-AUTH-06 | M | 查看和修改个人资料（昵称、头像 URL） |
| FR-AUTH-07 | M | 除注册、登录、刷新、健康检查外，所有接口必须登录 |

### 4.2 模型配置（MODEL）

| 编号 | 优先级 | 需求 |
| --- | --- | --- |
| FR-MODEL-01 | M | 用户可创建多个模型配置，类型分 `chat`（对话）与 `embedding`（向量） |
| FR-MODEL-02 | M | 对话模型支持 DeepSeek 与 OpenAI 兼容协议（自定义 `baseUrl` + `model`）；向量模型支持 OpenAI 兼容协议（自定义 `baseUrl`、`model`、`dimensions`） |
| FR-MODEL-03 | M | API Key 使用服务端主密钥做 AES-256-GCM 加密后落库；任何接口不返回明文，只返回末 4 位掩码 |
| FR-MODEL-04 | M | 编辑配置时 API Key 留空表示不修改 |
| FR-MODEL-05 | M | 提供连通性测试接口（对话：发起一次极小请求；向量：对 "ping" 求向量） |
| FR-MODEL-06 | S | 每种类型可设置一个默认配置（`is_default`），节点未显式指定时使用默认 |

### 4.3 工作流管理（WF）

| 编号 | 优先级 | 需求 |
| --- | --- | --- |
| FR-WF-01 | M | 工作流列表：分页、按名称关键字搜索、按状态（draft/published）筛选，仅返回当前用户自己的工作流 |
| FR-WF-02 | M | 创建工作流：名称（1～100 字）、描述；未提供定义时后端生成默认定义（`start → end`） |
| FR-WF-03 | M | 查看工作流详情（元信息、状态、当前发布版本号、草稿修订号） |
| FR-WF-04 | M | 修改名称/描述；删除工作流（软删除，历史运行记录保留可查） |
| FR-WF-05 | M | 读取草稿定义；保存草稿定义。保存使用 `revision` 乐观锁，冲突返回 409；无效定义允许保存（由校验接口提示），但**不能发布** |
| FR-WF-06 | M | 校验定义：返回结构化错误列表（错误码、节点/边、字段路径、说明），供画布高亮定位 |
| FR-WF-07 | M | 发布：对当前草稿执行完整校验，通过后生成不可变版本（版本号从 1 递增），工作流状态变为 `published`，记录变更说明 |
| FR-WF-08 | M | 发布后的工作流对全站已登录用户可见（"已发布"列表），可供 Web 运行（后续小程序复用同一接口）；再次发布生成新版本并替换线上版本 |
| FR-WF-09 | M | 下线：状态回到 `draft`，版本历史保留；已发起的运行不受影响 |
| FR-WF-10 | M | 查看版本列表与指定版本的完整定义 |
| FR-WF-11 | S | 复制工作流（以已有工作流草稿为蓝本创建新工作流） |

**草稿与发布的关系**：草稿可随时编辑，不影响已发布版本；线上运行只使用已发布版本；调试运行使用草稿。详见 ADR-0004。

### 4.4 可视化编排（EDITOR，Web）

| 编号 | 优先级 | 需求 |
| --- | --- | --- |
| FR-EDITOR-01 | M | 基于 React Flow 的画布：节点拖拽、连线、选中、删除、缩放、小地图；节点位置保存在定义的 `position` 中 |
| FR-EDITOR-02 | M | 左侧节点面板提供 6 种节点；拖入画布即创建节点并赋予唯一 ID |
| FR-EDITOR-03 | M | 右侧配置面板按节点类型渲染表单；变更实时写回画布状态 |
| FR-EDITOR-04 | M | 变量引用选择器：配置提示词、URL、条件左值时，可从"上游节点"下拉选择输出变量，避免手写错误 |
| FR-EDITOR-05 | M | 画布展示校验结果：节点标红、错误信息列表可点击定位 |
| FR-EDITOR-06 | M | 草稿自动保存（变更后防抖 2 秒）+ 手动保存；保存冲突时提示刷新；未保存时离开页面提示 |
| FR-EDITOR-07 | M | 调试面板：根据开始节点输入定义动态生成表单 → 运行草稿 → 实时显示节点状态 → 查看每个节点输入/输出/错误 |
| FR-EDITOR-08 | S | 撤销/重做（前端实现，最近 50 步） |
| FR-EDITOR-09 | S | 画布导入/导出 JSON 定义 |

### 4.5 执行引擎（ENGINE）

| 编号 | 优先级 | 需求 |
| --- | --- | --- |
| FR-ENGINE-01 | M | 运行创建后异步执行，接口立即返回 `202` 与 runId；前端通过 SSE 观察进度（后续小程序使用轮询接口） |
| FR-ENGINE-02 | M | 按 DAG 调度：所有入边均已"触发"的节点才可执行（普通节点为严格 AND 汇合）；入边全部就绪且至少一条被跳过时，普通节点标记为 `skipped` 并继续向下传播。`end` 节点为 OR 汇合：入边全部就绪且至少一条被触发即可执行；一个工作流允许 1～10 个 `end`，运行输出取第一个成功执行的 `end` |
| FR-ENGINE-03 | M | 条件节点只触发命中的分支边，另一条分支边标记为"跳过" |
| FR-ENGINE-04 | M | 同一运行内并行分支可并发执行（单个运行并发上限默认为 4，可配置） |
| FR-ENGINE-05 | M | 每个节点有独立超时（类型默认值 + 节点级 `timeoutMs` 覆盖）；运行有整体超时（默认 10 分钟，可配置） |
| FR-ENGINE-06 | M | 节点可配置重试：`maxAttempts` 1～3，失败后按指数退避重试；仅对可重试错误（网络错误、上游 429/5xx、超时）重试，LLM/HTTP/Knowledge 节点支持，其他节点忽略重试配置 |
| FR-ENGINE-07 | M | 默认快速失败：任一节点最终失败则整条运行标记 `failed`，不再调度新节点，正在执行的并行节点通过 context 取消 |
| FR-ENGINE-08 | M | 取消：运行中可调用取消接口；运行在为 `canceled`，正在执行的节点取消，未开始的节点不再执行（记为 `skipped` 或保持 `pending`，见 workflow-engine.md） |
| FR-ENGINE-09 | M | 日志：运行级与节点级日志落库（级别、消息、结构化字段、时间），可增量拉取 |
| FR-ENGINE-10 | M | 每次运行保存所用定义的快照（`definition_snapshot`），保证草稿后续修改不影响历史运行的可解释性 |
| FR-ENGINE-11 | S | 崩溃恢复：Worker 重启后回收租约过期的运行，已成功节点直接复用其持久化输出，只重新调度未完成节点（HTTP 等有副作用节点为"至少一次"语义，文档明示） |
| FR-ENGINE-12 | M | 每个节点记录：状态、尝试次数、输入、输出、错误码、错误信息、开始/结束时间、耗时 |
| FR-ENGINE-13 | M | 节点输入/输出超过 64KB 时截断存储并标记 `truncated`，避免撑爆数据库 |

### 4.6 运行记录（RUN）

| 编号 | 优先级 | 需求 |
| --- | --- | --- |
| FR-RUN-01 | M | 运行列表：按工作流、状态、范围（我触发的 / 我工作流的全部）筛选，分页，按创建时间倒序 |
| FR-RUN-02 | M | 运行详情：运行元信息、输入、输出、错误、全部节点运行记录（含输入/输出/耗时/错误） |
| FR-RUN-03 | M | 节点日志增量查询（`afterId` + `limit`） |
| FR-RUN-04 | M | Web 端实时事件流（SSE）：`run.started`、`node.started`、`node.finished`、`run.log`、`run.finished` |
| FR-RUN-05 | M | 权限：工作流所有者可查看该工作流全部运行；其他用户只能查看自己触发的运行 |
| FR-RUN-06 | S | 运行失败时，错误信息明确指出失败节点名称、错误码与原因 |

### 4.7 知识库（KB）

| 编号 | 优先级 | 需求 |
| --- | --- | --- |
| FR-KB-01 | M | 知识库 CRUD：名称、描述、绑定一个 `embedding` 类型模型配置、切分参数（`chunkSize` 默认 500 字符，`chunkOverlap` 默认 80） |
| FR-KB-02 | M | 创建知识库时在 Qdrant 创建独立集合 `kb_{id}`，维度取自向量模型配置的 `dimensions`，距离 Cosine |
| FR-KB-03 | M | 文档上传：支持文件（`.txt`、`.md`、`.pdf`，单文件 ≤ 20MB）与粘贴纯文本；原文件存 MinIO |
| FR-KB-04 | M | 文档异步处理流水线：`pending → processing → ready / failed`；解析文本 → 切分 → 批量求向量（每批 16 片）→ 写入 Qdrant 与 `kb_chunks` |
| FR-KB-05 | M | 文档列表（状态、分片数、错误信息）、删除文档（同时删除其 Qdrant 点与 MinIO 对象） |
| FR-KB-06 | M | 检索测试：输入查询文本，返回 Top-K 片段（内容、相似度分数、来源文档） |
| FR-KB-07 | M | 删除知识库：级联删除文档、分片、Qdrant 集合、MinIO 对象；被工作流引用的知识库删除后，运行时报 `KNOWLEDGE_BASE_NOT_FOUND` |
| FR-KB-08 | S | 失败文档可重新处理（重新解析、重新向量化） |

### 4.8 微信小程序（MP）——暂缓

> 本节需求整体暂缓（优先级 D），不纳入第一版交付。对应后端契约（`/auth/wechat/login`、`/published-workflows`、`trigger_source=miniprogram`）保留在 `docs/api/openapi.yaml`，便于后续版本直接实现。

| 编号 | 优先级 | 需求 |
| --- | --- | --- |
| FR-MP-01 | D | 登录（微信 `code` 登录为主，账号密码登录为降级方案） |
| FR-MP-02 | D | 已发布工作流列表（分页、关键字搜索）与详情（名称、描述、作者、输入参数定义） |
| FR-MP-03 | D | 根据开始节点输入定义动态生成参数表单（字符串、数字、布尔、对象/数组用 JSON 文本域），并做必填与类型校验 |
| FR-MP-04 | D | 提交运行后轮询运行详情接口（间隔 1 秒，指数退避到 3 秒，离开页面停止）展示节点状态与最终输出 |
| FR-MP-05 | D | 我的执行记录列表与详情（仅自己触发的） |
| FR-MP-06 | D | 运行中可取消 |
| FR-MP-07 | D | 运行完成/失败的小程序内提示（订阅消息不在第一版范围） |

### 4.9 平台基础（PLATFORM）

| 编号 | 优先级 | 需求 |
| --- | --- | --- |
| FR-PLAT-01 | M | 所有配置从环境变量读取，敏感配置不写死在代码与仓库中，提供 `.env.example` |
| FR-PLAT-02 | M | `GET /healthz`（进程存活）与 `GET /readyz`（MySQL/Redis/MinIO/Qdrant 连通性） |
| FR-PLAT-03 | M | 结构化 JSON 日志（slog），每条日志带 `requestId`，运行相关日志带 `runId`、`nodeId` |
| FR-PLAT-04 | M | Docker Compose 一键启动 MySQL 8、Redis 7、Qdrant、MinIO；后端、前端可本机运行也可容器化 |
| FR-PLAT-05 | M | 数据库结构通过版本化 SQL 迁移管理（`backend/migrations/`） |
| FR-PLAT-06 | S | 登录/注册接口限流（Redis 计数器） |

## 5. 非功能需求

| 类别 | 要求 |
| --- | --- |
| 性能 | 运行创建接口 P95 < 300ms；SSE 事件从状态落库到推送 < 1s；单 Worker 进程支持至少 10 个并发运行；单个工作流定义 ≤ 100 节点、≤ 200 条边、≤ 512KB |
| 可靠性 | 运行状态机转换使用条件更新防并发覆盖；Worker 异常退出后运行可在重启后被回收；所有外部调用（LLM、HTTP、Qdrant、MinIO、Embedding）都有超时与 context 取消 |
| 安全 | 密码 bcrypt；API Key AES-256-GCM 加密；HTTP 节点防 SSRF（禁止访问内网/回环/链路本地/元数据地址，重定向后重新校验，响应体截断）；上传文件类型与大小校验；所有资源归属校验；CORS 白名单；错误信息不泄露内部细节与密钥 |
| 可维护性 | 模块边界清晰；节点执行器以注册表方式扩展；AI 调用集中在独立适配层，便于替换 Eino/模型供应商；核心逻辑（模板解析、条件求值、DAG 校验、调度器、SSRF 校验、加密）必须有单元测试 |
| 兼容性 | Web：Chrome / Edge 最近两个版本，桌面端优先（≥ 1280px），不做移动端适配；后端：Go 1.24，Windows 11 + Docker Desktop 与 Linux 容器均可运行（小程序暂缓，后续要求微信基础库 3.x） |
| 成本 | LLM 节点默认 `maxTokens` 上限 2048；单用户并发运行数上限默认 2；单用户每日运行次数上限默认 200（可配置）；知识库检索 Top-K 上限 10 |
| 数据保留 | 运行记录默认永久保留（毕业设计数据量小）；单个运行日志条数上限 2000 条，超出丢弃并写一条 warning |

## 6. 约束与假设

1. **时间约束**：个人独立开发 3～4 个月（约 16 周），因此第一版以"完整链路 + 可演示 + 真实执行"为目标，砍掉一切非必要节点与高级功能。
2. **技术栈约束**：后端 Go + Gin + GORM + MySQL 8 + Redis + Eino + Qdrant + MinIO；Web React + TS + Vite + Tailwind + shadcn/ui + React Flow；小程序 Taro + React + TS（暂缓，不纳入第一版）。不引入消息队列中间件（Kafka/RabbitMQ）、不引入微服务、不引入 Kubernetes。
3. **模型服务假设**：DeepSeek 提供 OpenAI 兼容的对话接口；**DeepSeek 官方 API 不提供向量（Embedding）模型**，因此向量模型必须可配置为其他 OpenAI 兼容服务（如硅基流动、阿里云百炼、本地 Ollama 等），模型配置表用 `provider=openai_compatible` 统一承载。
4. **微信小程序假设（暂缓）**：后续版本接入小程序时需要已注册的 AppID/AppSecret；第一版不依赖 AppID，`WECHAT_APPID/WECHAT_SECRET` 可留空、`/auth/wechat/login` 返回 `50301`。
5. **部署假设**：单机部署（Docker Compose），后端单实例即可完整运行；架构上通过 Redis Streams 与 Pub/Sub 为多实例预留空间，但第一版不承诺多实例压测。
6. **本机环境**：2026-12-29 检查时 Go 1.24.2、Node 26.13.0、Git 可用；当前 shell 中 `docker` 命令不可用，开发开始前需安装并验证 Docker Desktop。

## 7. 核心演示场景（验收故事）

**场景 A：智能客服问答工作流（Web 编排 + 调试 + 发布）**

1. 用户在 Web 注册登录，配置 DeepSeek 对话模型与一个向量模型，均测试通过。
2. 创建知识库"售后政策"，上传 `refund-policy.md`，等待处理完成，检索测试能召回退款条款。
3. 创建工作流：`开始(question)` → `知识库检索(question)` → `LLM(基于检索上下文回答)` → `结束(answer)`。
4. 画布上校验通过，发布 v1。
5. 在调试面板输入问题，实时看到每个节点由 `pending → running → succeeded`，查看各节点输入/输出；最终得到基于知识库的回答。

**场景 B：条件分支 + 外部请求（已发布工作流，Web 运行端触发）**

1. 作者发布工作流：`开始(question)` → `LLM(意图分类，输出 JSON 文本)` → `条件(是否包含"订单")`；`true` 分支 → `HTTP 查询订单接口` → `结束`；`false` 分支 → `LLM(通用回答)` → `结束`。
2. 另一名用户在 Web 的"已发布"页打开该工作流，填写问题并提交。
3. 页面通过 SSE 实时显示节点进度；条件未命中的分支节点显示为 `skipped`；最终展示输出。
4. 运行人在"运行记录"中可回看该次运行的节点详情；作者在自己的运行记录中也能看到这次运行（同一接口，按权限过滤）。

**场景 C：失败与观测**

1. 构造一个 HTTP 节点访问不可达地址或 LLM 配置错误密钥的运行。
2. 运行最终 `failed`，错误码与失败节点明确；节点记录中能看到重试次数与每次错误；上游已成功的节点保留输出；可在记录中查看日志与耗时。

## 8. 术语表

| 术语 | 含义 |
| --- | --- |
| 工作流定义（Definition） | 描述节点、边、配置、位置的 JSON 文档，见 workflow-engine.md |
| 草稿（Draft） | 工作流当前可编辑的定义，每个工作流一份 |
| 版本（Version） | 发布时对草稿的快照，不可变，版本号按工作流递增 |
| 运行（Run） | 一次工作流执行实例，对应 `workflow_runs` 一行 |
| 节点运行（NodeRun） | 一次运行中某个节点的执行记录，对应 `node_runs` 一行 |
| 边状态 | 运行中每条边被解析为"已触发（fired）"或"已跳过（skipped）" |
| 模板 | 节点配置字符串中的 `{{ ... }}` 变量引用语法 |
| SSE | Server-Sent Events，Web 端实时接收运行事件 |

## 9. 第二版功能需求（V2，进行中）

### 9.1 V2-R1：Agent 自主工具调用节点

契约与安全约束见 `workflow-engine.md` 4.7 与 ADR-0007。

| 编号 | 优先级 | 需求 |
| --- | --- | --- |
| FR-AGENT-01 | M | 新增 `agent` 节点：引用一个 chat 模型配置，按 `maxIterations`（默认 5，1～10）循环调用模型与工具，输出 `{text, iterations, toolCallCount}` |
| FR-AGENT-02 | M | 支持 0～5 个工具：`knowledge`（按 knowledgeBaseId 检索，模型提供 query/可选 topK）与 `http`（复用 HTTP 节点配置/模板/SSRF/截断约束，模型只可附加 query 与 body，不能改 URL/headers） |
| FR-AGENT-03 | M | 工具错误（未知工具、参数非法、HTTP/SSRF/知识库错误）以 JSON 错误结果交回模型继续推理；模型调用失败或迭代超限（`AGENT_MAX_ITERATIONS`）使节点失败 |
| FR-AGENT-04 | M | 校验器支持 `agent` 的配置、模板祖先引用、模型配置与工具知识库归属校验；`human_approval` / `code` 继续返回 `UNKNOWN_NODE_TYPE` |
| FR-AGENT-05 | M | Web 编辑器提供 `agent` 节点面板、配置表单（工具列表编辑、变量选择器）、校验定位；Mock 与真实后端行为一致，并补充 E2E |
| FR-AGENT-06 | S | 运行日志记录每轮模型调用（iteration/tokens/toolCallCount）与每次工具调用（iteration/tool/toolType/durationMs/errorCode?），不记录密钥与完整请求体 |

### 9.2 V2-R2：JSON 解析与字段提取节点（`json_parse`）

契约见 `workflow-engine.md` 4.8 与 ADR-0006。

| 编号 | 优先级 | 需求 |
| --- | --- | --- |
| FR-JSON-01 | M | 新增 `json_parse` 节点：对 `input` 模板求值后的字符串做 RFC 8259 JSON 解析，按静态 `path`（可省略）提取字段，输出 `{value}` |
| FR-JSON-02 | M | 非法输入/非法 JSON 返回 `JSON_PARSE_FAILED`；路径不存在或类型不匹配返回 `JSON_PATH_NOT_FOUND`；均不可重试 |
| FR-JSON-03 | M | 校验器校验 `input` 模板（祖先引用）与 `path` 静态格式；`retry` 不支持；默认超时 5000ms |
| FR-JSON-04 | M | Web 编辑器提供 `json_parse` 节点面板、配置表单（input 模板/变量选择器 + path）与输出展示；Mock 与真实后端一致 |
| FR-JSON-04 | M | Web 编辑器提供 `json_parse` 节点面板、配置表单（input 模板/变量选择器 + path）与输出展示；Mock 与真实后端一致 |
| FR-JSON-05 | S | 补充后端单测（解析/路径/错误码/校验）与前端 Mock/E2E 用例 |

### 9.3 V2-R3：人工审批节点（`human_approval`）与审批流

契约见 `workflow-engine.md` 4.9、`api/openapi.yaml` `/approvals*`、`api/README.md` 4.9、`database.md` 2.12 与 ADR-0008。

| 编号 | 优先级 | 需求 |
| --- | --- | --- |
| FR-APPROVAL-01 | M | 新增 `human_approval` 节点：`title`（必填模板 ≤200）、`description`（可选模板 ≤2000）；默认超时 300000ms；不支持 retry；等待期间节点/运行保持 `running` |
| FR-APPROVAL-02 | M | 审批记录持久化到 `node_approvals`（唯一 `(run_id,node_id)`），审批人固定为运行触发者；通过 → 输出 `{approved:true,comment}`；拒绝 → 节点失败 `APPROVAL_REJECTED`；超时 `NODE_TIMEOUT`；取消/超时把 pending 置 `canceled` |
| FR-APPROVAL-03 | M | API：`GET /approvals`（当前用户审批列表，`status=pending|all`、`runId`、分页）；`POST /approvals/{id}/decision`（approved/rejected + comment ≤500，仅审批人，非 pending/运行终态 40901，越权 40401）；OpenAPI/数据库迁移 0006 同步 |
| FR-APPROVAL-04 | M | Web「审批」页面（待审批/全部列表、通过/拒绝与意见、运行链接）；运行详情/调试/RunLivePanel 对触发者展示待审批卡片并轮询 `GET /approvals?runId=`；已处理/非触发者不显示操作 |
| FR-APPROVAL-05 | M | 校验器支持 `human_approval` 配置/模板祖先引用/retry 拒绝；`code` 仍返回 `UNKNOWN_NODE_TYPE`；编辑器新增节点面板与配置表单；Mock 校验/模拟器保持一致 |
| FR-APPROVAL-06 | S | 补充后端单测（校验、执行器通过/拒绝/超时/取消/恢复复用、API 权限与冲突、数据库迁移）与前端 vitest/Mock E2E |

### 9.4 V2-R4：Code 节点（受限 JavaScript 沙箱）

契约见 `workflow-engine.md` 4.10 与 ADR-0009。

| 编号 | 优先级 | 需求 |
| --- | --- | --- |
| FR-CODE-01 | M | 新增 `code` 节点：`input` 模板（必填 ≤2000，求值结果作为只读全局 `input`）、`code` JavaScript 函数体（必填 ≤4000，非模板，顶层 `return`），输出 `{value}`；默认超时 5000ms，不支持 retry |
| FR-CODE-02 | M | 沙箱使用纯 Go JS 解释器（goja），不注入宿主机能力（无网络/文件/环境/模块/定时器/动态代码），仅 ES5.1 纯计算与 JSON/Math 等内建；返回值必须 JSON 可序列化；执行受节点超时/取消中断 |
| FR-CODE-03 | M | 语法错误/运行异常/返回值非法 → `CODE_EXECUTION_FAILED`（不可重试）；超时 → `NODE_TIMEOUT`；校验器支持 config 字段/范围、input 模板祖先引用、retry 拒绝；未定义节点类型仍 `UNKNOWN_NODE_TYPE` |
| FR-CODE-04 | M | Web 编辑器新增 `code` 节点面板与配置表单（input 模板/变量选择器 + code 子编辑器样式/提示），调试/运行详情展示 `{value}` 输出；Mock 校验与模拟器保持一致 |
| FR-CODE-05 | S | 补充后端单测（校验、沙箱通过/异常/语法/非 JSON 返回/超时取消/input 类型）与前端 vitest/Mock E2E |

### 9.5 V2-R8：运行结果任务清单（每日任务可勾选持久化）

契约见 `workflow-engine.md` 7.6、`api/openapi.yaml` `/runs/{id}/checklist*`、`api/README.md` 4.10、`database.md` 2.13 与 ADR-0010。

| 编号 | 优先级 | 需求 |
| --- | --- | --- |
| FR-CHECKLIST-01 | M | 约定 `run.output.tasks[]`：`id`（唯一 1～64）、`title`（1～200）、`date`（可选分组标签）、`detail`（可选）；前端检测到合法 tasks 时在主结果下方渲染任务清单，按 date 首次出现顺序分组并显示「已完成 X / Y」进度 |
| FR-CHECKLIST-02 | M | 每个任务项渲染 checkbox；仅运行触发者可勾选/取消勾选（乐观更新、失败回滚提示），其他可见者只读；刷新/重新打开页面后勾选状态保持 |
| FR-CHECKLIST-03 | M | 新增 `run_checklist_items` 表（迁移 0007）与 `GET /runs/{id}/checklist`、`PUT /runs/{id}/checklist/{taskId}`：校验 taskId 属于运行输出合法 tasks（否则 40001）、仅触发者可改（否则 40401）、勾选/取消幂等；不修改 run.output |
| FR-CHECKLIST-04 | M | Web 在 ResultView（运行详情、已发布实时面板、调试面板）集成清单，接入 `web/src/api` 与 Mock handlers；Mock 模式保持相同接口语义 |
| FR-CHECKLIST-05 | S | 后端单测/处理器测试与迁移测试，前端 vitest 与 Mock/真实后端 E2E（生成含 tasks 的运行 → 勾选 → 刷新保持 → 取消勾选 → 越权只读/404） |

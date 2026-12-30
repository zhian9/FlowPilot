# API 契约说明

本目录是前后端接口契约：

- **`openapi.yaml`**：接口、请求体、响应体、字段类型与枚举的**字段级唯一来源**（OpenAPI 3.0.3）。
- **本文档**：OpenAPI 难以表达的内容——统一约定、业务错误码、业务规则、SSE 事件、权限矩阵、前端消费约定。

约定：**先改契约、再改实现**。字段名、类型、枚举、路径以 `openapi.yaml` 为准；业务规则以本文档为准；工作流定义的数据结构以 `../workflow-engine.md` 为准。三者冲突时先修正文档，再改代码。

## 1. 通用约定

| 项 | 约定 |
| --- | --- |
| Base Path | `/api/v1`（健康检查 `/healthz`、`/readyz` 不带前缀） |
| 传输 | HTTPS（本地开发 HTTP）；JSON 接口 `application/json; charset=utf-8`，上传为 `multipart/form-data` |
| 认证 | `Authorization: Bearer <accessToken>`；除公开接口外必须携带 |
| 客户端标识 | 请求头 `X-Client: web \| miniprogram`（可选；用于判定 `published` 运行的 `triggerSource`，缺省按 `web`） |
| 请求追踪 | 请求头/响应头 `X-Request-ID`（客户端可传，服务端缺省生成） |
| 时间 | ISO 8601 UTC，毫秒精度，例如 `2026-12-29T10:00:00.123Z` |
| ID | 正整数（`int64`），JSON 中为 number |
| 命名 | JSON 字段一律 lowerCamelCase；路径参数 `{id}`；查询参数 lowerCamelCase |
| 空值 | 可选字段省略或为 `null` 均可，客户端需兼容两种；OpenAPI 中标注 `nullable: true` 的字段会显式返回 `null` |
| 请求体大小 | JSON ≤ 1MB（工作流草稿接口定义本身 ≤ 512KB）；上传 ≤ 20MB |

公开接口（无需 Token）：`POST /auth/register`、`POST /auth/login`、`POST /auth/refresh`、`POST /auth/wechat/login`、`GET /healthz`、`GET /readyz`。

## 2. 响应信封与错误码

所有 `/api/v1` 接口（健康检查除外）使用统一信封。

成功（HTTP 2xx）：

```json
{ "code": 0, "message": "ok", "data": { }, "requestId": "req_01J..." }
```

失败（HTTP 4xx/5xx）：

```json
{
  "code": 40002,
  "message": "工作流定义校验未通过",
  "data": {
    "errors": [
      { "code": "GRAPH_CYCLE", "nodeId": "llm_1", "edgeId": null, "path": "nodes[2]", "message": "工作流中存在环：llm_1 → cond_1 → llm_1" }
    ]
  },
  "requestId": "req_01J..."
}
```

- `code` 为业务错误码（0 表示成功）；`message` 为可直接展示的中文提示；`data` 仅在需要结构化详情时出现（见各接口）。
- 校验类错误的 `data.errors[]` 结构固定为 `{ code, nodeId, edgeId, path, message }`（`nodeId`/`edgeId` 可为 null），`code` 取值见 `../workflow-engine.md` 第 8 节。

### 2.1 业务错误码

| code | HTTP | 名称 | 含义 | 典型场景 |
| --- | --- | --- | --- | --- |
| 0 | 200/201/202 | OK | 成功 | — |
| 40001 | 400 | VALIDATION_FAILED | 参数校验失败 | 缺字段、类型错、分页参数非法、运行输入不符合 start.inputs |
| 40002 | 400 | WORKFLOW_INVALID | 工作流定义无效 | 发布时校验失败、调试运行时草稿无效；`data.errors` 为校验错误列表 |
| 40101 | 401 | UNAUTHENTICATED | 未认证 | 缺 Token、Token 无效、Refresh Token 失效、微信 code 无效 |
| 40102 | 401 | TOKEN_EXPIRED | 登录已过期 | Access Token 过期（前端刷新后重放一次） |
| 40301 | 403 | FORBIDDEN | 无权限 | 访问他人不可见资源、账号被禁用 |
| 40401 | 404 | NOT_FOUND | 资源不存在 | 不存在、已删除，或不属于当前用户且不对外可见（用 404 避免泄露存在性） |
| 40901 | 409 | CONFLICT | 资源冲突 | 用户名已存在；模型配置被知识库引用；运行已结束无法取消；文档非 failed 状态不可重新处理 |
| 40902 | 409 | REVISION_CONFLICT | 草稿修订冲突 | 保存草稿时 `revision` 与服务端不一致 |
| 42901 | 429 | RATE_LIMITED | 请求过于频繁 | 登录失败次数超限、并发运行数或每日运行次数超限 |
| 50001 | 500 | INTERNAL_ERROR | 服务器内部错误 | 未捕获错误（不返回细节） |
| 50301 | 503 | DEPENDENCY_UNAVAILABLE | 依赖不可用 | MySQL/Redis/Qdrant/MinIO 暂不可用；微信登录未配置 |

运行/节点级错误码（`run.errorCode`、`nodeRun.errorCode`）是字符串（如 `LLM_CALL_FAILED`、`RUN_TIMEOUT`），取值见 `../workflow-engine.md` 7.5，**不是**上表的数字码。

## 3. 接口总览

| 方法 | 路径 | 认证 | 说明 | 成功 |
| --- | --- | --- | --- | --- |
| POST | `/auth/register` | 否 | 注册 | 201 |
| POST | `/auth/login` | 否 | 账号密码登录 | 200 |
| POST | `/auth/refresh` | 否 | 刷新令牌（轮换） | 200 |
| POST | `/auth/logout` | 是 | 退出登录（吊销 refreshToken） | 200 |
| POST | `/auth/wechat/login` | 否 | 微信小程序 code 登录（**暂缓**：后端暂不实现，固定返回 `50301`） | 200 |
| GET | `/users/me` | 是 | 当前用户 | 200 |
| PATCH | `/users/me` | 是 | 修改昵称/头像 | 200 |
| GET | `/model-configs` | 是 | 模型配置列表（`?kind=`） | 200 |
| POST | `/model-configs` | 是 | 创建模型配置 | 201 |
| GET | `/model-configs/{id}` | 是 | 模型配置详情 | 200 |
| PATCH | `/model-configs/{id}` | 是 | 修改模型配置 | 200 |
| DELETE | `/model-configs/{id}` | 是 | 删除模型配置 | 200 |
| POST | `/model-configs/{id}/test` | 是 | 连通性测试 | 200 |
| GET | `/workflows` | 是 | 我的工作流列表（`keyword/status/page/pageSize`） | 200 |
| POST | `/workflows` | 是 | 创建工作流（可带默认定义） | 201 |
| GET | `/workflows/{id}` | 是 | 工作流详情（含 `inputSchema`） | 200 |
| PATCH | `/workflows/{id}` | 是 | 修改名称/描述 | 200 |
| DELETE | `/workflows/{id}` | 是 | 删除工作流（软删除） | 200 |
| GET | `/workflows/{id}/draft` | 是 | 读取草稿 | 200 |
| PUT | `/workflows/{id}/draft` | 是 | 保存草稿（乐观锁） | 200 |
| POST | `/workflows/{id}/validate` | 是 | 校验定义（不落库） | 200 |
| POST | `/workflows/{id}/publish` | 是 | 发布 | 201 |
| POST | `/workflows/{id}/offline` | 是 | 下线 | 200 |
| GET | `/workflows/{id}/versions` | 是 | 版本列表 | 200 |
| GET | `/workflows/{id}/versions/{version}` | 是 | 指定版本详情（含定义） | 200 |
| POST | `/workflows/{id}/duplicate` | 是 | 复制工作流 | 201 |
| POST | `/workflows/{id}/runs` | 是 | 创建运行（`debug` / `published`） | 202 |
| GET | `/runs` | 是 | 运行列表（`workflowId/status/scope/page/pageSize`） | 200 |
| GET | `/runs/{id}` | 是 | 运行详情（含 nodeRuns） | 200 |
| GET | `/runs/{id}/logs` | 是 | 日志增量（`afterId/limit`） | 200 |
| GET | `/runs/{id}/events` | 是 | SSE 实时事件流 | 200（`text/event-stream`） |
| POST | `/runs/{id}/cancel` | 是 | 取消运行 | 200 |
| GET | `/runs/{id}/checklist` | 是 | 运行结果任务清单勾选状态 | 200 |
| PUT | `/runs/{id}/checklist/{taskId}` | 是 | 勾选/取消勾选任务（仅运行触发者） | 200 |
| GET | `/approvals` | 是 | 当前用户的审批列表（`status/runId/page/pageSize`） | 200 |
| POST | `/approvals/{id}/decision` | 是 | 提交审批决定（通过/拒绝） | 200 |
| GET | `/published-workflows` | 是 | 已发布工作流列表（`keyword/page/pageSize`） | 200 |
| GET | `/published-workflows/{id}` | 是 | 已发布工作流详情（含 `inputs`） | 200 |
| GET | `/knowledge-bases` | 是 | 知识库列表 | 200 |
| POST | `/knowledge-bases` | 是 | 创建知识库 | 201 |
| GET | `/knowledge-bases/{id}` | 是 | 知识库详情 | 200 |
| PATCH | `/knowledge-bases/{id}` | 是 | 修改名称/描述 | 200 |
| DELETE | `/knowledge-bases/{id}` | 是 | 删除知识库（级联） | 200 |
| POST | `/knowledge-bases/{id}/search` | 是 | 检索测试 | 200 |
| GET | `/knowledge-bases/{id}/documents` | 是 | 文档列表（`status/page/pageSize`） | 200 |
| POST | `/knowledge-bases/{id}/documents` | 是 | 上传文件（multipart：`file`、`name?`） | 201 |
| POST | `/knowledge-bases/{id}/documents/text` | 是 | 粘贴文本创建文档 | 201 |
| GET | `/documents/{id}` | 是 | 文档详情 | 200 |
| DELETE | `/documents/{id}` | 是 | 删除文档 | 200 |
| POST | `/documents/{id}/reprocess` | 是 | 重新处理失败文档 | 202 |
| GET | `/healthz` | 否 | 进程存活 | 200 |
| GET | `/readyz` | 否 | 依赖就绪检查 | 200 / 503 |

## 4. 业务规则

### 4.1 认证

- 注册：`username` 4～32 位 `^[a-zA-Z0-9_]+$`，`password` 8～64 位，`nickname` 可选（缺省等于 username）；用户名已存在 `40901`。
- 登录：用户名或密码错误统一返回 `40101`（不区分）；同一用户名连续失败 5 次后限流 5 分钟（`42901`）。
- TokenPair：`accessToken` 为 JWT（30 分钟），`refreshToken` 为不透明随机串（14 天，服务端存哈希、刷新时轮换、旧串立即失效），`expiresIn` 为 Access Token 有效秒数（1800）。
- 刷新失败/过期/伪造：`40101`。
- 微信登录（**暂缓**，第一版不实现）：契约保留。请求体 `{ "code": "wx.login 返回的 code" }`；恢复实现时首次登录自动创建用户（`username = "wx_" + 随机 8 位`，无密码）并绑定 `user_identities`；未配置微信凭据返回 `50301`；code 无效 `40101`。第一版该接口固定返回 `50301`（message："微信小程序登录暂缓/未配置，请使用账号密码登录"）。

### 4.2 用户

- `PATCH /users/me`：`nickname` 1～64 字符，`avatarUrl` ≤ 512 字符。

### 4.3 模型配置

- `kind`：`chat` / `embedding`；`provider`：`chat` 可用 `deepseek` / `openai_compatible` / `opencode_go`，`embedding` 可用 `openai_compatible` / `opencode_go`。
- `baseUrl`：`http://` 或 `https://` 开头，≤ 255 字符；`provider=deepseek` 时可留空，后端补 `https://api.deepseek.com/v1`；`provider=opencode_go` 时可留空，后端补 `https://opencode.ai/inference/go/openai/v1`（OpenCode Go 的 OpenAI 兼容网关，chat 与 embedding 共用该 baseUrl）。`provider=opencode_go` 时后端发出的 chat 请求会自动附带 `User-Agent: FlowPilot/1.0` 与会话级 `x-opencode-session` 请求头（同一运行同一节点/同一次连通性测试保持稳定），embedding 请求附带同样的 `User-Agent`。
- `apiKey`：创建必填，修改时省略或 null 表示不变；**任何接口都不返回明文**，仅返回 `apiKeyMasked`（形如 `sk-****abcd`）与 `apiKeyLast4`。
- `dimensions`：`kind=embedding` 必填（1～8192）；`kind=chat` 时必须为 null。
- `isDefault`：设为 true 时自动把同用户同 kind 的其他配置置 false。
- `name` 同用户内唯一（`40901`）；被知识库引用的配置不可删除（`40901`）。
- `POST /model-configs/{id}/test`：请求体可省略。测试结果是业务结果，**HTTP 200**：`data = { ok, latencyMs, error? }`。chat 发起 `maxTokens=1` 的 "ping" 请求；embedding 对 `["ping"]` 求向量并校验维度等于 `dimensions`。配置不存在返回 `40401`。

### 4.4 工作流

- 创建：`name` 1～100 字符，`description` ≤ 500 字符；`definition` 省略/为 null 时后端生成默认定义（`start_1 → end_1`，输入 `query`，输出 `result = {{ start_1.query }}`，见 `../workflow-engine.md`）。提供 `definition` 时只做结构合法性检查（失败 `40002`），不要求业务校验通过。
- 草稿保存：定义 ≤ 512KB 且结构合法（否则 `40002`）；**允许保存业务上无效的半成品**；响应 `validation` 字段返回完整校验结果。
- 乐观锁：请求中的 `revision` 必须等于服务端 `draftRevision`，否则 `40902`；成功后 `revision + 1`。
- 校验接口：对请求体中的定义做完整校验（`../workflow-engine.md` 第 8 节全部规则，含模型配置/知识库归属）；即使不通过也返回 HTTP 200，`data = { valid, errors }`。
- 发布：对**已保存的草稿**完整校验，不通过 → `40002`；通过 → 生成不可变版本（版本号从 1 递增），`status=published`。再次发布生成新版本并替换线上版本；下线后再次发布不复用旧版本号。
- 下线：未发布时 `40901`；成功后保留版本历史。
- 删除：软删除，并置 `status=draft`、清空线上版本；已发布列表不再出现该工作流；已有运行记录仍可查询（`workflowName` 取工作流记录的名称）。
- 版本：`GET /workflows/{id}/versions/{version}` 的 `{version}` 为**版本号**（整数），不是版本表 ID；版本列表按 version 倒序，不分页。
- 复制：以当前草稿为蓝本创建新工作流，名称加 " 副本" 后缀（超过 100 字符截断）。
- `GET /workflows/{id}` 的 `publishedVersion` 为当前线上版本号，未发布/已下线为 `null`；`inputSchema` 从草稿的 start 节点提取（草稿非法时可能为 `[]`）。

### 4.5 运行

创建运行 `POST /workflows/{id}/runs`：

| `mode` | 权限 | 使用的定义 | `runMode` | `triggerSource` | `workflowVersionId` |
| --- | --- | --- | --- | --- | --- |
| `debug` | 仅工作流所有者 | 当前草稿 | `debug` | `web_debug` | `null` |
| `published` | 任何已登录用户（工作流须为 `published`） | 当前线上版本 | `published` | 请求头 `X-Client` 为 `miniprogram` 时 `miniprogram`（暂缓），否则 `web_published` | 当前线上版本 ID |

- `input` 必填对象，按所选定义的 start 节点 `inputs` 校验（必填、类型、补默认）；不符合 → `40001`（message 指出字段）。`debug` 模式草稿业务校验不通过 → `40002` + `errors`。
- 成功 `202`，`data = { id, workflowId, runMode, status: "pending", createdAt }`。
- 限制：单用户同时 `pending/running` 的运行数 ≤ `RATE_LIMIT_MAX_CONCURRENT_RUNS`（默认 2）；单用户每日创建运行数 ≤ 200；超出 `42901`。
- 列表 `GET /runs`：工作流所有者可见该工作流下全部运行；其他用户只可见自己触发的运行。`scope=mine` 仅返回 `triggeredBy = 当前用户`；默认（不传或 `all`）按可见性返回。`workflowId`、`status` 可选筛选；按 `createdAt` 倒序；列表项包含 `workflowName`（工作流当前名称，便于跨工作流展示），不含 `input`/`output`/`nodeRuns`。
- 详情 `GET /runs/{id}`：含 `workflowName`、`workflowVersionId`、`input`、`output`、`nodeRuns`（按 `startedAt` 升序、`nodeId` 字典序，未开始的排在最后）。不可见或不存在 → `40401`。
- 日志 `GET /runs/{id}/logs?afterId=0&limit=200`：返回 `id > afterId` 的日志，按 `id` 升序；`limit` 1～500，默认 200；`data = { items, hasMore, lastId }`，客户端用 `lastId` 作为下次 `afterId`。
- 取消 `POST /runs/{id}/cancel`：运行处于 `pending`/`running` → 记录取消请求并返回 `200`，`data = { id, status, cancelRequested: true }`（若仍在 `pending` 未被领取，终态由 Worker 在领取时置 `canceled`）；已处于终态 → `40901`。取消后的终态为 `canceled`（`errorCode=RUN_CANCELED`）。
- 终态集合：`succeeded` / `failed` / `canceled` / `timed_out`；非终态：`pending` / `running`。

### 4.6 已发布工作流

- `GET /published-workflows`：所有 `status=published` 且未删除的工作流（跨用户），按发布时间倒序，`keyword` 匹配名称/描述。
- 列表项：`id, name, description, ownerNickname, publishedVersion, publishedAt, inputs`。
- 详情同上（加 `ownerNickname` 等）。**不返回**工作流定义、节点配置、提示词、模型配置、知识库 ID。
- `inputs` 即 `StartInput[]`（`name/type/required/default/description`），用于运行端生成参数表单。
- 运行已发布工作流使用 `POST /workflows/{id}/runs`（`mode=published`）。

### 4.7 知识库

- 创建：`embeddingModelId` 必须是当前用户的 `kind=embedding` 配置（否则 `40001`）；`chunkSize` 100～2000（默认 500）；`chunkOverlap` 0～`chunkSize/2`（默认 80）；名称同用户唯一（`40901`）。后端在 Qdrant 创建集合 `kb_{id}`（维度取模型配置的 `dimensions`）；Qdrant 失败返回 `50301` 并回滚记录。
- 修改：仅允许 `name`、`description`；向量模型与切分参数创建后不可改。
- 删除：级联删除文档、分片、Qdrant 集合、MinIO 对象。
- 检索测试：`query` 1～1000 字符，`topK` 1～10 默认 4，`scoreThreshold` 0～1 默认 0；返回 `{ chunks, latencyMs }`，无命中 `chunks: []`；Embedding/Qdrant 失败 `50301`。
- 文档上传（multipart）：字段 `file` 必填 + `name` 可选（缺省取文件名去扩展名，≤ 255 字符）；仅 `.txt` / `.md` / `.pdf`，≤ 20MB，否则 `40001`。
- 粘贴文本：`name` 1～255 字符，`content` 1～1,000,000 字符。
- 文档异步处理：`pending → processing → ready | failed`；上传返回 `201`（`status=pending`）；前端轮询 `GET /documents/{id}`（1s 间隔，直到 `ready`/`failed`，上限 5 分钟）。失败文档 `errorMessage` 非空。
- `POST /documents/{id}/reprocess`：仅 `status=failed` 可用，否则 `40901`；返回 `202`，文档回到 `pending`。
- 删除文档：`200`；同时清理 Qdrant 点与 MinIO 对象。

### 4.8 健康检查

- `GET /healthz`：`200 {"status":"ok"}`。
- `GET /readyz`：全部依赖正常 `200 {"status":"ok","checks":{"mysql":"ok","redis":"ok","qdrant":"ok","minio":"ok"}}`；任一失败 `503`，失败项为错误摘要。两者均不套信封。

### 4.9 人工审批（human_approval 节点）

- 审批记录在执行到 `human_approval` 节点时创建/复用（`workflow-engine.md` 4.9）；`approver` 固定为运行触发者 `workflow_runs.triggered_by`。
- `GET /approvals`：只返回 `approver_user_id = 当前用户` 的审批；`status` 默认 `pending`（仅待审批），`all` 返回全部状态；`runId` 可选过滤；按 `createdAt` 倒序分页；返回 `{ items, total, page, pageSize }`。
- `POST /approvals/{id}/decision`：请求体 `{ "decision": "approved" | "rejected", "comment": "..." }`，`comment` 可选 ≤ 500 字符。仅审批人可操作，他人（包括非触发者的工作流所有者）操作返回 `40401`；审批不存在也返回 `40401`。审批必须处于 `pending` 且关联运行仍为 `pending`/`running`，否则返回 `40901`（条件更新 `WHERE id=? AND status='pending'`，并发只有一次成功）。成功后返回更新后的 `Approval`，节点继续执行：`approved` → 节点成功并输出 `{approved: true, comment}`；`rejected` → 节点失败 `APPROVAL_REJECTED`。
- 节点超时/运行取消时，仍为 `pending` 的审批由执行器条件更新为 `canceled`，不再出现在 `pending` 列表；`GET /approvals?status=all` 仍可查到。
- 审批状态为 REST 事实查询，不新增 SSE 事件；Web 运行详情/调试面板对触发者展示待审批卡片与通过/拒绝操作，并在运行未终态且有 `human_approval` 节点运行时轮询 `GET /approvals?runId=`；独立「审批」页列出当前用户的待审批/全部审批。

### 4.10 运行结果任务清单（第二版 V2-R8）

- 约定：`run.output.tasks[]` 为任务清单项（字段/长度/唯一性见 `../workflow-engine.md` 7.6）；`run.output` 本身不会被勾选操作修改。
- `GET /runs/{id}/checklist`：权限同运行详情（工作流所有者或运行触发者可见，否则 `40401`）；返回已勾选的 `taskId` 集合 `{ checkedTaskIds: string[] }`（未勾选的项不在数组中；列表顺序不保证）。
- `PUT /runs/{id}/checklist/{taskId}`：请求体 `{ "checked": true | false }`（必填 boolean，否则 `40001`）。仅**运行触发者**可修改：他人（包括非触发者的工作流所有者）返回 `40401`；运行不存在或无权查看返回 `40401`。`taskId` 必须存在于该运行 `output.tasks[]` 中合法的任务（字段合法且 id 唯一；输出缺失/无 `tasks`/不匹配均返回 `40001`）。`checked=true` 幂等写入/更新 `checked_at`；`checked=false` 幂等删除该勾选记录；响应 `{ taskId, checked, updatedAt }`。
- 非终态运行通常没有输出/tasks，该接口对无合法 `tasks` 的运行返回 `40001`；运行结束后仍可随时勾选。
- 前端约定：`ResultView` 检测到合法 `tasks` 时，在主结果下方渲染「任务清单」：按 `date` 首次出现顺序分组（缺省归入未分组），显示 `已完成 X / Y` 进度；每项为 checkbox + title + detail；点击调用 `PUT` 并乐观更新（失败回滚并提示）；仅触发者可操作，其余可见者只读（显示已有勾选状态）；进入结果视图时调用 `GET` 恢复勾选状态，刷新/重新打开页面后保持。

## 5. 实时事件（SSE）

`GET /runs/{id}/events`（`Accept: text/event-stream`）

- 权限同运行详情。连接建立后先推 `run.snapshot`，随后推增量事件；运行进入终态并推送 `run.finished` 后服务端关闭连接。若连接建立时运行已处于终态，只发送 `run.snapshot`（`id: 0`）后直接关闭（不再补发 `run.finished`）。
- 事件格式（`id`、`event`、`data` 三行；`data` 为单行 JSON）：

```
id: 17
event: node.finished
data: {"runId":1024,"nodeId":"llm_1","nodeType":"llm","nodeName":"生成回答","status":"succeeded","attempt":1,"durationMs":2310,"at":"2026-12-29T10:00:03.510Z"}
```

| event | data | 触发时机 |
| --- | --- | --- |
| `run.snapshot` | Run 详情（同 `GET /runs/{id}` 的 `data`，含 `nodeRuns`） | 连接建立时 |
| `run.started` | `{runId, startedAt, at}` | Worker 开始执行 |
| `node.started` | `{runId, nodeId, nodeType, nodeName, attempt, at}` | 节点开始（含重试的第 n 次尝试，`attempt` 从 1 开始） |
| `node.finished` | `{runId, nodeId, nodeType, nodeName, status, attempt, durationMs, errorCode?, errorMessage?, at}` | 节点进入 `succeeded`/`failed`/`skipped`/`canceled` |
| `run.log` | RunLog 对象 | 产生运行日志时 |
| `run.finished` | `{runId, status, errorCode, errorMessage, durationMs, finishedAt, output?}` | 运行进入终态 |

- 心跳：每 15 秒发送一行注释 `: ping`。
- `id` 为事件序号（`run.log` 使用日志 ID，其他事件使用运行内递增序号），仅用于调试与排序；第一版不支持 `Last-Event-ID` 续传。
- 事件是**尽力而为**的实时通知，不是事实来源：断线后前端调用 `GET /runs/{id}` 与 `GET /runs/{id}/logs?afterId=` 补齐。

## 6. 分页、幂等与并发

- 分页请求 `?page=1&pageSize=20`：`page` 从 1 开始；`pageSize` 1～100，默认 20；超出范围 `40001`。响应 `data = { items, total, page, pageSize }`。
- 列表默认按 `createdAt` 倒序；工作流列表按 `updatedAt` 倒序。
- 唯一需要幂等保护的接口是 `PUT /workflows/{id}/draft`（`revision` 乐观锁）；运行创建与发布第一版不做 Idempotency-Key，前端需在请求进行中禁用按钮。

## 7. 权限矩阵

| 资源 / 操作 | 未登录 | 已登录（非所有者） | 所有者 |
| --- | --- | --- | --- |
| 注册/登录/刷新/微信登录 | ✓ | ✓ | ✓ |
| 已发布工作流列表/详情 | ✗ | ✓ | ✓ |
| 运行已发布工作流（`mode=published`） | ✗ | ✓ | ✓ |
| 查看自己触发的运行（详情/日志/SSE/取消） | ✗ | ✓ | ✓ |
| 查看运行任务清单勾选状态 | ✗ | 可见该运行时（所有者/触发者） | ✓ |
| 修改运行任务清单勾选状态 | ✗ | 仅运行触发者 | 仅运行触发者（非触发者为 404） |
| 查看/处理自己触发的运行的人工审批 | ✗ | ✓（仅审批人=触发者） | ✓（仅触发者） |
| 查看/处理他人触发运行的人工审批 | ✗ | ✗（404） | ✗（非触发者为 404） |
| 查看他人工作流下的运行记录 | ✗ | ✗（404） | ✓ |
| 工作流 CRUD、草稿读写、校验、发布、下线、版本、复制 | ✗ | ✗（404） | ✓ |
| 调试运行（`mode=debug`） | ✗ | ✗（404） | ✓ |
| 模型配置 / 知识库 / 文档 的所有操作 | ✗ | ✗（404） | ✓ |
| 用户资料读写 | ✗ | 仅自己 | 仅自己 |

说明：已发布工作流对全站已登录用户可见（列表/详情/运行）；未发布工作流的任何访问（包括运行、编辑）一律返回 `40401`（不泄露存在性）。取消他人触发的运行返回 `40401`。

## 8. 前端消费约定

### 8.1 Web（React）

- `web/src/api/client.ts` 统一封装：注入 `Authorization`、`X-Request-ID`（可选）、`X-Client: web`；解析信封；`40102` 时用 refreshToken 刷新一次并重放原请求，刷新失败跳转登录页；其他错误抛出 `ApiError{code, message, data}`。
- 校验错误（`40002` 的 `data.errors` 或校验接口的 `data.errors`）直接映射到编辑器错误面板，按 `nodeId` / `path` 定位。
- 草稿自动保存：变更后 2 秒防抖调用 `PUT /draft`，携带当前 `revision`；收到 `40902` 时停止自动保存并提示用户刷新（避免覆盖他人修改）。
- 调试运行：`POST /runs` → 用 `fetch` 打开 SSE（失败降级为 1 秒轮询）→ 结束或离开页面时 `AbortController.abort()`。
- SSE 请求无法使用 `EventSource`（不能带 `Authorization`），必须用 `fetch` + `ReadableStream` 逐行解析 `event:`/`data:`/`id:`。
- 文档上传后轮询文档详情；知识库列表在页面切回时重新拉取。
- 人工审批：Web 提供「审批」页面列出 `GET /approvals`（待审批/全部），对 `pending` 项提供通过/拒绝（可填审批意见）；运行详情/调试/实时面板中若当前用户是触发者且存在待审批记录，展示审批卡片与操作按钮，并在运行非终态时轮询 `GET /approvals?runId=`（1 秒，运行终态或离开页面停止）。
- 运行任务清单：`ResultView` 在运行输出含合法 `tasks` 时渲染可勾选清单（按 `date` 分组、进度统计、乐观更新、失败回滚）；勾选状态通过 `GET/PUT /runs/{id}/checklist` 持久化，非触发者只读；Mock 模式保持同样接口语义。

### 8.2 微信小程序（Taro）——暂缓

> 第一版不交付小程序；以下约定保留，恢复开发时生效。

- `miniprogram/src/services/request.ts` 使用 `Taro.request` 封装同样的信封解析与 Token 刷新；请求头 `X-Client: miniprogram`。
- Token 存 `Taro.setStorageSync`；刷新失败（或微信重登失败）时跳转登录页。
- 运行使用轮询，不实现 SSE：`GET /runs/{id}` 间隔 1s，连续 5 次无状态变化后放宽到 2s，上限 3s；进入终态或离开页面即停止。
- 输入表单按 `inputs[].type` 渲染：`string` → 输入框；`number` → 数字输入；`boolean` → 开关；`object`/`array` → 文本域 + `JSON.parse` 校验。

### 8.3 兼容性承诺

- 后端在同一 `/api/v1` 下只做向后兼容的字段新增；删除字段或改变语义必须升 `/api/v2`。
- 前端不得依赖未在 `openapi.yaml` 中列出的字段；后端不得改变已列字段的类型与含义。

## 9. 契约维护流程

1. 任何接口变更：先改 `openapi.yaml`（和必要的本文档章节）→ 在 PR/提交说明中注明影响的端（Web / 小程序）→ 再改后端实现与前端调用。
2. `openapi.yaml` 必须通过 OpenAPI 语法校验（例如 `npx @redocly/cli lint docs/api/openapi.yaml`），并保证每个接口都有响应示例或 schema。
3. 后端路由、请求/响应结构体字段名（JSON tag）必须与 `openapi.yaml` 一致；新增错误场景时同步更新第 2.1 节错误码表。
4. 工作流定义结构变更属于 `../workflow-engine.md` 的 `schemaVersion` 范畴，按该文档第 11 节处理。

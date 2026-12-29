# web — FlowPilot Web 管理平台

React + TypeScript + Vite + Tailwind CSS + shadcn/ui（后续编辑器使用 `@xyflow/react`）。
第一版只交付 Web 端；后端接口未就绪时使用 MSW Mock 按 `docs/api/openapi.yaml` 开发，接口上线后切换真实联调。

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
- 验证点：未登录访问任意受保护路由 → 跳转 `/login`；登录后进入主布局（侧边导航：工作流 / 已发布 / 运行记录 / 知识库 / 模型配置）；刷新页面登录态保持；Access Token 过期会自动刷新并重放请求；退出登录清除本地 Token。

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
│   │   ├── auth.ts / users.ts / modelConfigs.ts / workflows.ts
│   │   └── index.ts
│   ├── mocks/                    # MSW Mock（仅开发/演示）
│   │   ├── db.ts                 # localStorage 持久化的最小 Mock 数据（用户、模型配置、工作流、版本）
│   │   ├── handlers.ts           # 健康检查、认证、用户、模型配置处理器（汇总各模块）
│   │   ├── workflowHandlers.ts   # 工作流、草稿、校验、发布、下线、版本、复制
│   │   ├── workflow-validator.ts # Mock 专用轻量校验器（结构/图/模板引用/模型引用）
│   │   ├── utils.ts              # 信封、Mock Token、鉴权、序列化
│   │   └── browser.ts
│   ├── stores/auth.ts            # 登录态（Zustand）
│   ├── router/                   # 路由表与守卫（ProtectedRoute / GuestRoute）
│   ├── layouts/                  # AppLayout（侧边导航 + 顶栏）、AuthLayout
│   ├── components/ui/            # shadcn/ui 组件（new-york 风格）
│   ├── components/common/        # PageHeader、EmptyState、ModulePlaceholder、FullPageLoading、ConfirmDialog、Pagination
│   ├── features/
│   │   ├── auth/                 # 登录、注册页
│   │   ├── workflows/            # 工作流列表页（搜索/筛选/分页/创建/复制/删除）
│   │   ├── published/            # 已发布工作流（P3 占位）
│   │   ├── runs/                 # 运行记录（P3 占位）
│   │   ├── knowledge/            # 知识库（P4 占位）
│   │   ├── model-configs/        # 模型配置（列表、筛选、表单对话框、删除确认、连通性测试）
│   │   ├── not-found/
│   │   └── workflow/
│   │       ├── definition/       # 定义类型、常量、默认定义、↔ React Flow 转换、校验映射、连线规则（纯函数 + Vitest）
│   │       └── editor/           # React Flow 编辑器：store、画布、节点/边、节点面板、配置面板占位、校验面板、工具栏、自动保存
│   ├── lib/                      # cn、运行环境开关、时间/耗时格式化
│   └── vite-env.d.ts
├── components.json               # shadcn/ui 配置
├── tailwind.config.ts / postcss.config.js
├── tsconfig.json / tsconfig.node.json
├── vite.config.ts / vitest.config.ts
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
| `/published` | 已发布工作流（占位） | 需登录 |
| `/runs` | 运行记录（占位） | 需登录 |
| `/knowledge` | 知识库（占位） | 需登录 |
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

## MSW Mock 说明

- 仅在 `VITE_USE_MOCK` 开启时启动（开发默认开启）；启动入口在 `src/main.tsx`，Service Worker 文件为 `public/mockServiceWorker.js`。
- Mock 数据保存在 localStorage 的 `flowpilot.mock.db.v1`（含明文 Mock 密码/API Key，仅用于本地开发；清除该键即可重置）。
- 已覆盖接口：
  - 健康检查：`GET /healthz`、`GET /readyz`；
  - 认证与用户：`POST /auth/register`、`POST /auth/login`、`POST /auth/refresh`、`POST /auth/logout`、`POST /auth/wechat/login`（固定 50301）、`GET/PATCH /users/me`；
  - 模型配置：`GET/POST /model-configs`、`GET/PATCH/DELETE /model-configs/{id}`、`POST /model-configs/{id}/test`；
  - 工作流：`GET/POST /workflows`、`GET/PATCH/DELETE /workflows/{id}`、`GET/PUT /workflows/{id}/draft`、`POST /workflows/{id}/validate`、`POST /workflows/{id}/publish`、`POST /workflows/{id}/offline`、`GET /workflows/{id}/versions`、`GET /workflows/{id}/versions/{version}`、`POST /workflows/{id}/duplicate`。
- Mock 响应遵循契约：信封格式、HTTP 状态码与业务错误码（40001/40002/40101/40102/40401/40901/40902/50301）。
- 工作流 Mock 的校验器（`src/mocks/workflow-validator.ts`）是**轻量实现**，用于在真实后端校验器就绪前演示错误结构：覆盖结构、节点/边基础规则、start/end 数量、连通性、环、条件句柄计数、模板引用（祖先 / end 必然执行）、llm 模型引用等；后端校验器是最终权威。
- 草稿保存 Mock 按乐观锁校验 `revision`，不一致返回 `40902`；发布前对草稿做校验，不通过返回 `40002` 且 `data.errors` 为校验错误列表。
- 连通性测试 Mock 约定：`apiKey` 中包含 `invalid` 时返回 `ok=false` 与错误原因，否则返回 `ok=true`。
- `POST /auth/wechat/login` 按契约固定返回 `50301`（小程序暂缓）。
- 后端对应模块上线后：删除对应处理器，并把 `VITE_USE_MOCK` 置为 `false` 联调。

## 模型配置页（P1）

- 接口：`GET /model-configs?kind=`、`POST /model-configs`、`PATCH /model-configs/{id}`、`DELETE /model-configs/{id}`、`POST /model-configs/{id}/test`；字段规则按 `docs/api/README.md` 4.3。
- 列表按 kind 筛选（全部 / 对话模型 / 向量模型）；在某个筛选下点击「添加模型配置」时默认选中该类型。
- 表单联动：`kind=embedding` 时供应商仅 `openai_compatible` 且锁定、显示 `dimensions`（1～8192 必填）；`kind=chat` 时供应商可选 `deepseek` / `openai_compatible`，`deepseek` 的 `baseUrl` 可留空（后端补默认地址），`openai_compatible` 必填且以 `http://` / `https://` 开头。
- API Key：创建必填、编辑时留空表示不修改；密码输入框，不写入 localStorage / 状态持久化 / 控制台；列表只展示 `apiKeyMasked` 与 `apiKeyLast4`。
- 连通性测试：每个配置行独立展示「测试中 / 连接正常 · {latencyMs}ms / 失败：{error} · {latencyMs}ms」；`HTTP 200` 且 `ok=false` 时展示 `error` 与耗时；配置被编辑后清除旧的测试结果。
- 删除：确认对话框；后端返回 `40901`（被知识库引用）时在对话框内展示后端 `message`；`40401` 等同样展示 `message`。

## 工作流列表与编辑器（P2）

- 工作流列表（`/workflows`）：分页（默认 pageSize 20）、关键字搜索（按名称）、状态筛选（全部 / 已发布 / 草稿），筛选条件保存在 URL 查询参数中；创建（名称 1～100、描述 ≤500，创建后直接进入编辑器）、复制（`POST /workflows/{id}/duplicate`）、删除（确认对话框，软删除）、点击名称或「编辑」进入编辑器。空状态区分「还没有工作流」与「没有符合条件的工作流」。
- 路由守卫：编辑器路由 `/workflows/:id/edit` 需登录；接口返回 `40401` 时展示「无法打开工作流」与返回/重试。
- 画布（`@xyflow/react`）：受控 `nodes/edges` 存放在 `features/workflow/editor/store.ts`；`definition/convert.ts` 提供定义 JSON ↔ React Flow 的双向纯函数转换（保留未知字段、`position` 缺省为 `{0,0}`、非第一版节点类型映射为 `unknown` 并在导出时还原原 `type`）。
- 节点：6 种自定义节点 + `unknown` 兜底；`start` 只有 `out` 出边 handle，`end` 只有 `in` 入边 handle，`condition` 有 `true`/`false` 两个出边 handle（边标签显示「是 / 否」）。节点卡片显示类型、名称与配置摘要（如「2 个输入参数」「模型配置 #3」「GET https://…」）。
- 节点面板：点击将节点添加到视口中心的空闲位置（自动避让已有节点），或拖拽到画布指定位置（`screenToFlowPosition`）。节点 ID 为 `${type}_${6位短随机}`，满足 `^[a-zA-Z][a-zA-Z0-9_]{0,31}$` 且不与已有 ID 冲突。
- 连线规则（`definition/connection.ts`，前端即时校验）：禁止自环、禁止连入 `start`、禁止从 `end` 连出、handle 必须匹配（`out` / `true` / `false` → `in`）、禁止重复 `(source, sourceHandle, target)`、条件节点每个分支只能连一条出边、边数上限 200。违反时 toast 提示且不写入边。
- 删除：选中节点/边后按 Delete / Backspace，或在右侧面板点击删除按钮；删除节点同时删除关联边。
- 右侧配置面板（P2 占位）：选中节点可编辑名称（≤50）并查看节点 ID、校验错误与配置 JSON 预览；选中边可查看端点并删除；未选中时显示工作流信息、节点/连线数量与操作提示。各类型详细配置表单在 P3 补全。
- 保存（`PUT /workflows/{id}/draft`）：任何修改后 2 秒防抖自动保存（静默）；手动保存（按钮 / Ctrl+S）带 toast 并展示校验结果；保存携带当前 `revision`，成功后更新 `revision` 与归一化校验结果。`40902` 时进入冲突状态：停止自动保存、禁用保存按钮、显示冲突横幅，用户可选择「重新加载服务端草稿」（放弃本地修改）——不会强制覆盖服务端草稿。离开页面（返回按钮 / 刷新 / 关闭）在存在未保存修改时二次确认。
- 校验（`POST /workflows/{id}/validate`）：对当前画布（未保存内容也可校验）；结果面板列出 `code / message / 节点或边 / 全局`，点击错误可选中并居中定位节点（或边的两端节点）；错误节点在画布上红色描边并显示警示图标；保存响应中的 `validation` 与 `40002` 的 `data.errors` 同样映射到画布。
- 纯函数与单元测试：`definition/defaults.ts`（默认定义/默认配置/ID 生成）、`convert.ts`、`validation.ts`、`connection.ts` 均有 Vitest 测试（共 40+ 用例，含往返转换、未知字段保留、多 end、条件分支边、位置缺省、错误映射与连线规则）。

## 变更约定

- 接口契约以 `docs/api/openapi.yaml` 为准；发现缺字段/有误先通知总体 Agent 改 `docs/`，再同步 `src/api/types.ts`。
- 工作流定义的节点类型、handle、配置字段、校验错误码只在 `src/features/workflow/definition/` 维护，与 `docs/workflow-engine.md` 一致，不得自造节点类型。
- 不引入额外状态管理大库与其他 UI 框架（Zustand 仅用于登录态等必要场景，组件库只用 shadcn/ui）。
- API Key 等密钥只在模型配置表单中提交给后端，不写入 localStorage、不打印日志。

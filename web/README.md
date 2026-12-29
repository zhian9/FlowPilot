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

质量门禁：`pnpm typecheck` 与 `pnpm build` 必须通过。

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
│   │   ├── auth.ts / users.ts / modelConfigs.ts
│   │   └── index.ts
│   ├── mocks/                    # MSW Mock（仅开发/演示）
│   │   ├── db.ts                 # localStorage 持久化的最小 Mock 数据
│   │   ├── handlers.ts           # 健康检查、认证、用户、模型配置处理器
│   │   ├── utils.ts              # 信封、Mock Token、鉴权、序列化
│   │   └── browser.ts
│   ├── stores/auth.ts            # 登录态（Zustand）
│   ├── router/                   # 路由表与守卫（ProtectedRoute / GuestRoute）
│   ├── layouts/                  # AppLayout（侧边导航 + 顶栏）、AuthLayout
│   ├── components/ui/            # shadcn/ui 组件（new-york 风格）
│   ├── components/common/        # PageHeader、EmptyState、ModulePlaceholder、FullPageLoading
│   ├── features/
│   │   ├── auth/                 # 登录、注册页
│   │   ├── workflows/            # 工作流列表（P2 占位）
│   │   ├── published/            # 已发布工作流（P3 占位）
│   │   ├── runs/                 # 运行记录（P3 占位）
│   │   ├── knowledge/            # 知识库（P4 占位）
│   │   ├── model-configs/        # 模型配置（列表、筛选、表单对话框、删除确认、连通性测试）
│   │   ├── not-found/
│   │   └── workflow/definition/  # 工作流定义类型与常量（workflow-engine.md 第 3～6、8、10 节）
│   ├── lib/                      # cn、运行环境开关
│   └── vite-env.d.ts
├── components.json               # shadcn/ui 配置
├── tailwind.config.ts / postcss.config.js
├── tsconfig.json / tsconfig.node.json
├── vite.config.ts
└── package.json
```

## 路由（P0 骨架）

| 路径 | 页面 | 访问 |
| --- | --- | --- |
| `/login` | 登录 | 未登录可见；已登录跳 `/workflows` |
| `/register` | 注册 | 未登录可见 |
| `/` | 重定向到 `/workflows` | 需登录 |
| `/workflows` | 工作流（占位） | 需登录 |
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
- 已覆盖接口：`GET /healthz`、`GET /readyz`、`POST /auth/register`、`POST /auth/login`、`POST /auth/refresh`、`POST /auth/logout`、`POST /auth/wechat/login`（固定 50301）、`GET/PATCH /users/me`、`GET/POST /model-configs`、`GET/PATCH/DELETE /model-configs/{id}`、`POST /model-configs/{id}/test`。
- Mock 响应遵循契约：信封格式、HTTP 状态码与业务错误码（40001/40101/40102/40401/40901/50301）。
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

## 变更约定

- 接口契约以 `docs/api/openapi.yaml` 为准；发现缺字段/有误先通知总体 Agent 改 `docs/`，再同步 `src/api/types.ts`。
- 工作流定义的节点类型、handle、配置字段、校验错误码只在 `src/features/workflow/definition/` 维护，与 `docs/workflow-engine.md` 一致，不得自造节点类型。
- 不引入额外状态管理大库与其他 UI 框架（Zustand 仅用于登录态等必要场景，组件库只用 shadcn/ui）。
- API Key 等密钥只在模型配置表单中提交给后端，不写入 localStorage、不打印日志。

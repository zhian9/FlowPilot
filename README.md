# FlowPilot

基于大语言模型的智能 Agent 工作流平台：在 Web 端用可视化画布编排工作流（LLM、条件判断、HTTP 请求、知识库检索等节点），发布后可通过 Web 触发执行，并查看完整的执行过程与结果。

> 范围：第一版交付 **Web 端（后端 + Web）**；微信小程序暂缓到后续版本（`miniprogram/` 目录与相关 API 契约保留）。

> 当前状态：后端 P0～P4 与 Web 前端（P0～P4 及收尾）已完成；已在 Windows 原生本地环境（MySQL 8 / Memurai（Redis 7 兼容）/ Qdrant / MinIO，无需 Docker）通过后端 `-tags=integration` 全量测试与真实后端 E2E 回归。Docker 容器化与 compose `app` profile（`make up-app`）已实际构建验证：6 个容器 healthy，Nginx 同源反代与 SSE 无缓冲正常。已使用 OpenCode Go（`provider=opencode_go`，对话 `deepseek-v4.1-flash` + 向量 `text-embedding-3-small` 1536 维）真实验证场景 A/B；取消、限流、40902 双窗口冲突、20MB 上传校验及每次运行的节点/运行生命周期日志均已完成验收。第二版已完成受限 Agent 自主工具调用节点（`agent`，支持 knowledge/http 工具）、`json_parse` 节点、`human_approval` 人工审批节点（含审批 API 与 Web 审批页）、受限 `code` 节点（goja 沙箱）、运行结果 Markdown 渲染/复制/下载（ResultView）及可勾选持久化的每日任务清单（`output.tasks` + `run_checklist_items`），并完成质量收尾（迁移 CLI 安全化、V2 真实后端 E2E、Docker 中间件 + 隔离库 `-tags=integration` 集成测试全通过）。设计与契约见 `docs/`。

## 核心特性（第一版）

- 可视化编排：React Flow 画布、6 种节点、变量引用选择器、校验错误定位、草稿自动保存与版本发布
- 自研工作流引擎：DAG 校验与调度、条件分支（跳过传播）、超时、重试、取消、日志、崩溃恢复
- AI 能力：DeepSeek / OpenAI 兼容对话模型，知识库 RAG（上传 → 切分 → 向量化 → 检索）
- 执行可观测：每个节点的输入、输出、状态、耗时、错误与日志；Web 实时 SSE（后续小程序用同一接口轮询）
- API 与前端解耦：统一 `/api/v1` 契约；第一版交付 Web，后续小程序复用同一套 API 与数据

## 技术栈

| 端 | 技术 |
| --- | --- |
| 后端 | Go 1.24 · Gin · GORM · MySQL 8 · Redis 7 · Eino · Qdrant · MinIO · Docker Compose |
| Web | React · TypeScript · Vite · Tailwind CSS · shadcn/ui · React Flow |
| 小程序（暂缓） | Taro · React · TypeScript（不纳入第一版） |
| AI | DeepSeek（对话）、OpenAI 兼容 Embedding 服务、Eino |

## 仓库结构

```
FlowPilot/
├── AGENTS.md          # 项目总规范（前后端共同遵守）
├── docs/              # 需求、架构、数据库、工作流引擎、API 契约、ADR、排期、风险
├── backend/           # Go 后端（P0 阶段创建）
├── web/               # Web 管理平台（P5 阶段创建）
├── miniprogram/       # 微信小程序（暂缓，仅保留占位）
└── deploy/            # Docker Compose 等部署配置（P0 阶段创建）
```

## 文档导航

| 文档 | 内容 |
| --- | --- |
| [AGENTS.md](./AGENTS.md) | 项目总规范：契约统一原则、共享约定、各端规范、变更流程、质量门禁 |
| [docs/handoff.md](./docs/handoff.md) | 开发状态与跨机器接续：当前进度、待办、新机器初始化、三 Agent 启动提示 |
| [docs/requirements.md](./docs/requirements.md) | 产品需求：角色、第一版范围、功能需求、非功能需求、演示场景 |
| [docs/architecture.md](./docs/architecture.md) | 系统架构：模块划分、目录结构、执行引擎、Eino 边界、安全、配置、部署 |
| [docs/database.md](./docs/database.md) | 数据库设计：11 张 MySQL 表、Qdrant 与 MinIO 数据、事务边界 |
| [docs/workflow-engine.md](./docs/workflow-engine.md) | 工作流引擎设计：定义 Schema、节点配置、模板与条件、执行语义、校验规则 |
| [docs/api/openapi.yaml](./docs/api/openapi.yaml) | API 契约（字段级唯一来源） |
| [docs/api/README.md](./docs/api/README.md) | API 约定、错误码、业务规则、SSE 事件、权限矩阵 |
| [docs/adr/](./docs/adr/) | 架构决策记录（ADR-0001 ~ 0006） |
| [docs/roadmap.md](./docs/roadmap.md) | 开发阶段划分（P0～P7，16 周）与验收标准 |
| [docs/risks.md](./docs/risks.md) | 关键技术风险与应对 |
| [docs/examples/](./docs/examples/README.md) | 示例工作流 JSON 与样例知识库文档 |
| [docs/demo-walkthrough.md](./docs/demo-walkthrough.md) | 演示手册（场景 A/B/C 操作步骤） |

## 快速开始

> P0 进行中：中间件编排（`deploy/docker-compose.yml`）与根目录 `Makefile` 已就绪；`backend/`、`web/` 代码由各 Agent 按 `docs/roadmap.md` P0 创建，完成后以下命令即可直接运行。

前置条件：

- Go 1.24+
- Node 22+ 与 pnpm
- Docker Desktop（需验证 `docker compose version` 可用）
- DeepSeek API Key（或其他 OpenAI 兼容对话服务）
- 一个 OpenAI 兼容 Embedding 服务（如硅基流动 BGE-M3、阿里云百炼、本地 Ollama）；DeepSeek 官方 API 不提供向量模型

步骤：

1. 启动中间件：

   ```bash
   cp deploy/.env.example deploy/.env
   make up      # docker compose -f deploy/docker-compose.yml --env-file deploy/.env up -d
   make ps      # mysql / redis / qdrant / minio 均为 healthy
   ```

2. 启动后端：

   ```bash
   cp backend/configs/.env.example backend/.env
   # 按文件内说明生成并填入 JWT_SECRET、MODEL_CONFIG_ENC_KEY，并与 deploy/.env 的 MinIO 凭据保持一致
   make migrate
   make run-backend        # 默认监听 :8080
   curl http://localhost:8080/healthz
   curl http://localhost:8080/readyz
   ```

3. 启动 Web（P0 完成后可用）：

   ```bash
   cd web && pnpm install && pnpm dev
   ```

### 不使用 Docker 的本地运行（Windows 原生服务）

后端与 Web 本身不依赖 Docker，也可以用 Windows 原生方式准备 4 个中间件后直接本机运行：

| 组件 | 端口 | Windows 原生方案 |
| --- | --- | --- |
| MySQL 8 | 3306 | MySQL Server 8.x（如 winget `Oracle.MySQL`）；建库 `flowpilot`（utf8mb4）与用户 `flowpilot` |
| Redis 7 | 6379 | Memurai Developer（Redis 7 兼容，支持 Streams/XREADGROUP/XAUTOCLAIM；winget `Memurai.MemuraiDeveloper`）或任意 Redis 7 |
| Qdrant | 6333 | 官方 Windows 二进制：GitHub release 的 `qdrant-x86_64-pc-windows-msvc.zip`，解压后在其目录运行 `qdrant.exe`（默认 6333 / 6334） |
| MinIO | 9000 / 9001 | MinIO Windows 服务或二进制（如可获取）；根凭证自行设置，桶 `flowpilot-kb` 由后端启动时自动创建 |

步骤：

1. 确认 4 个服务在运行（MySQL/Memurai 为 Windows 服务，Qdrant 为 `qdrant.exe` 进程）。
2. 准备 `backend/.env`：`cp backend/configs/.env.example backend/.env`，按实际服务修改 `MYSQL_DSN`、`REDIS_ADDR`、`QDRANT_URL`、`MINIO_ENDPOINT` / `MINIO_ACCESS_KEY` / `MINIO_SECRET_KEY`，并填入 `JWT_SECRET` 与 `MODEL_CONFIG_ENC_KEY`。
3. 初始化数据库并启动后端：

   ```bash
   make migrate        # 等价于 cd backend && go run ./cmd/migrate up（幂等）
   make run-backend    # 默认 :8080
   curl http://localhost:8080/readyz   # {"status":"ok","checks":{"mysql":"ok","redis":"ok","qdrant":"ok","minio":"ok"}}
   ```

4. 启动 Web 并连接真实后端（关闭 Mock）：

   ```bash
   cd web && VITE_USE_MOCK=false pnpm dev   # http://localhost:5173，/api 代理到 :8080
   ```

### 容器化一键部署（可选）

```bash
cp deploy/.env.example deploy/.env   # 演示占位密钥，生产请重新生成 JWT_SECRET / MODEL_CONFIG_ENC_KEY
make up-app                          # 构建并启动 backend + web 容器（连同中间件，compose profile: app）
# Web UI:  http://localhost:8088   （Nginx 同源反代 /api → backend:8080，SSE 已关闭缓冲）
# 后端直连: http://localhost:8080
make down-app                        # 停止应用容器
```

- `backend` 容器启动时先执行 `/app/migrate up`（幂等）再启动服务；`web` 镜像为 Nginx 托管的静态站点（`VITE_USE_MOCK=false`）。
- 已验证：`make up-app` 可构建 `flowpilot-backend` / `flowpilot-web` 镜像并启动全栈，Nginx 同源反代与 SSE 无缓冲正常。
- 若本机已有原生 MySQL/Redis 占用 `3306`/`6379`，可在 `deploy/.env` 调整 `MYSQL_PORT` / `REDIS_PORT`（容器间仍通过服务名 `mysql:3306` / `redis:6379` 连接）。
- 若 `minio/minio` 官方镜像暂时无法拉取，可使用可用的 MinIO 兼容镜像并本地 `docker tag <image> minio/minio:latest`，无需修改 compose 文件。

## 开发阶段

| 里程碑 | 时间 | 内容 |
| --- | --- | --- |
| P0 | 第 1 周 | 工程脚手架、Docker Compose、配置、迁移、健康检查 |
| P1 | 第 2～3 周 | 用户与认证、模型配置 |
| P2（M1） | 第 4～5 周 | 工作流管理、定义校验、模板与条件 |
| P3（M2） | 第 6～8 周 | 执行引擎、非 AI 节点、SSE、恢复 |
| P4（M3） | 第 9～10 周 | LLM 节点、知识库全链路 |
| P5（M4） | 第 1 周启动，第 4～12 周为主力 | Web 前端（React Flow 编排与调试），与后端并行，Mock 先行 |
| P7 | 第 13～16 周 | 加固、部署、演示与文档（含 2 周缓冲） |

> 微信小程序暂缓，不纳入第一版排期；`docs/api/openapi.yaml` 中的小程序相关接口契约保留。

详细任务、测试方法与验收标准见 [docs/roadmap.md](./docs/roadmap.md)。

## 贡献与修改约定

1. 先读 [AGENTS.md](./AGENTS.md) 与相关设计文档。
2. 任何接口、数据结构、业务规则变更：**先改 `docs/`，再改代码**。
3. 前后端独立开发，但只以 `docs/api/openapi.yaml`、`docs/workflow-engine.md`、`docs/api/README.md` 为统一契约。

# 开发状态与跨机器接续（Handoff）

> 更新时间：2026-12-29。仓库：https://github.com/zhian9/FlowPilot （`main` 分支）。
> 换机器/换 Agent 时先读本文件，再读 `AGENTS.md` 与 `docs/roadmap.md`。

## 1. 当前进度

| 部分 | 状态 |
| --- | --- |
| 设计文档（需求/架构/数据库/工作流引擎/API 契约/ADR/排期/风险） | ✅ 完成（`docs/`） |
| 后端 P0～P4（脚手架、认证、模型配置、工作流管理+校验器+模板+条件、执行引擎+HTTP 节点+Worker+SSE、LLM 节点+知识库全链路） | ✅ 完成 |
| Web 前端 P0～P4 + 收尾（登录/模型配置/知识库/工作流列表/React Flow 编辑器/变量选择器/调试 SSE/运行记录/已发布/发布·下线·版本历史） | ✅ 完成 |
| 本地真实依赖联调（Windows 原生：MySQL 8 + Memurai(Redis 7 兼容) + Qdrant + MinIO，无 Docker） | ✅ 通过：后端 `-tags=integration` 全量测试、前端 Mock E2E 6/6、真实后端 E2E 5/5、条件分支/知识库流水线真实栈冒烟 |
| 微信小程序 | ⏸ 暂缓（契约与 `miniprogram/` 占位保留） |
| Docker 容器化（`backend/Dockerfile`、`web/Dockerfile` + `nginx.conf`、compose `app` profile、`make up-app`） | ✅ 已实际构建验证（Docker Desktop）：6 容器 healthy；Nginx 同源反代、SSE 无缓冲、真实后端 E2E 5/5 |
| OpenCode Go 供应商支持（`provider=opencode_go`，chat/embedding） | ✅ 契约、后端、Web 完成（提交 `b27e21f`、`277f91e`） |
| 每次运行的节点/运行生命周期日志（含快速成功运行） | ✅ 完成（提交 `40d710b`），SSE `run.log` 同步推送 |
| 真实 LLM / Embedding 成功路径（场景 A/B 完整链路） | ✅ 已用 OpenCode Go 实测：`deepseek-v4.1-flash` + `text-embedding-3-small`(1536 维) 跑通知识库检索问答与条件分支，并发布运行成功 |
| V2-R1：Agent 自主工具调用节点（`agent`，knowledge/http 工具） | ✅ 完成并真实验收：后端 `053b155` / `d00052e`、前端 `569fa3e`；真实 OpenCode Go 实测 knowledge 与 http 工具调用（2 轮、toolCallCount≥1）、`AGENT_MAX_ITERATIONS`、校验错误码、Web 真实后端编辑/校验/调试均通过 |
| V2-R2：JSON 解析节点（`json_parse`） | ✅ 完成并真实验收：后端 `6552ddb`、前端 `c8bc8ca`；真实栈验证合法/非法 JSON、空串、路径缺失/类型不符、非法 path/retry/非祖先校验、发布运行，Web 真实后端编辑/校验/调试通过 |
| V2-R3：Human Approval 节点（审批流） | ✅ 完成并真实验收：后端 `5342e58`/`b85502d`、前端 `cba9ebb`；迁移 0006 实测 up/down/幂等 up，通过/拒绝/取消/超时/已发布跨用户权限/409/404 均验证，Web 审批页与运行内审批卡片真实后端 smoke 通过 |
| V2-R4：Code 节点（受限 JavaScript 执行） | ✅ 完成并真实验收：后端 `1abd524`（goja 锁定兼容 Go 1.24 版本）、前端 `297e604`；真实栈验证转换输出、原始类型 input、发布运行、宿主机能力隔离/动态代码拦截、语法/运行/非 JSON 返回值 `CODE_EXECUTION_FAILED`、死循环 `NODE_TIMEOUT`（1.8s）与取消中断（250ms），Web 真实后端编辑/校验/调试通过 |
| V2-R5：质量收尾（迁移 CLI 安全化 + V2 真实后端 E2E 扩展） | ✅ 完成：后端 `c5fdee1`（`migrate down` 默认 1 步、支持 `down N`，隔离库实测 down/1/N/基线/恢复与非法参数）、前端 `bf37a57`（新增 `real-backend-v2.spec.ts`，真实后端 E2E 9/9、Mock E2E 11 passed/9 skipped） |
| V2-R6：集成测试真实环境验证 + Web README 同步 | ✅ 完成：后端 `f7ae0ba`（隔离库+Docker 中间件 `-tags=integration -count=1 ./...` 全量通过两次，修复 RunLifecycle 测试残留 pending 运行清理）、前端 `2a9512b`（同步 `web/README.md`，typecheck/test 135/build 通过） |
| V2-R7：运行结果 Markdown 渲染与结果展示体验修复 | ✅ 完成：前端 `6ffa9f7`（ResultView + react-markdown/remark-gfm，RunDetail/RunLivePanel/DebugPanel 渲染结果、切换原始 JSON、复制/下载 .md/.json/复制链接）；Vitest 152/152、Mock E2E 12 passed/9 skipped、真实后端 E2E 9/9，真实 UI 验证 Eino 计划 h1/列表/meta/按钮全部正常 |
| V2-R8：运行结果任务清单（每日任务可勾选持久化） | ✅ 完成并真实验收：后端 `1ab68ee`（迁移 0007 + checklist API/权限/任务校验）、前端 `ec2b71e`（TaskChecklist/ResultView/Mock/E2E）；真实栈验证 56 项每日任务、勾选/刷新保持/取消勾选、非触发者只读、越权 40401、非法 taskId/请求 40001；Eino 学习计划工作流已升级发布 v3 并输出 `tasks` 清单 |

最近提交：`ec2b71e web: 新增 V2-R8 运行结果任务清单与勾选持久化`、`1ab68ee backend: 新增运行结果任务清单勾选状态持久化`、`9c05c03 docs: 定义 V2-R8 任务清单契约`、`6ffa9f7 web: 运行结果 Markdown 渲染与展示体验修复`、`f7ae0ba backend: 修复执行集成测试清理`、`2a9512b web: 同步更新 README`。

## 2. 待办清单（按优先级）

1. ~~**场景 A 真实 AI 验证**~~ ✅ 已完成（2026-12-29，OpenCode Go：`deepseek-v4.1-flash` + `text-embedding-3-small` 1536 维）：上传 `refund-policy.md` → `ready` → 检索命中 → `workflow-a-kb-qa.json` 调试运行成功并发布；场景 B 条件分支（true/false 两分支 + httpbin）也已用 `demo_user` 触发已发布运行验证。
   - 注意：`deepseek-v4.1-flash` 为推理模型，场景 B 的 `llm_1.maxTokens: 16` 会被推理 token 占满导致输出为空，需调大到 256～512（已在 `docs/demo-walkthrough.md` 说明）。
2. ~~**Docker 路径验证**~~ ✅ 已完成：Docker Desktop 下 `make up-app` 构建 `flowpilot-backend` / `flowpilot-web` 成功，6 容器 healthy；已通过 `http://localhost:8088` 验证 Nginx 同源反代、SSE 无缓冲实时事件、注册登录、真实后端 E2E 5/5、场景 A/B API 全链路。本机原生 MySQL/Redis 占用了 3306/6379，故 `deploy/.env` 将 Docker 中间件映射到 3307/6380（不入库）。
3. ~~可选补充真实栈验证~~ ✅ 已完成：取消运行（251ms 进入 `canceled`，在途节点 `canceled`、未开始节点 `pending`，二次取消 `40901`）；限流 `42901`（同一用户名第 6 次登录失败；并发第 3 个运行）；40902 双窗口 UI（冲突横幅、停止自动保存、保存按钮禁用、重新加载服务端草稿恢复）；21MB 上传返回 `400/40001`（提示"文件大小不能超过 20MB"）。
4. ~~可选体验项：快速成功运行无 `run_logs`~~ ✅ 已完成（提交 `40d710b`）：scheduler 输出节点生命周期日志，worker 输出运行开始/结束日志，SSE 同步推送 `run.log`。
5. **V2-R1 已完成并推送**（Agent 节点）：真实栈验收覆盖 knowledge/http 工具、每轮模型与工具日志、SSE 事件、OpenCode Go 请求头、校验器归属/unknown node type、Web 编辑器真实后端 smoke；`human_approval`/`code` 仍以 `UNKNOWN_NODE_TYPE` 拒绝。
6. **V2-R2 已完成并推送**（`json_parse` 节点）：真实栈与 Web 真实后端 smoke 通过；`human_approval`/`code` 仍以 `UNKNOWN_NODE_TYPE` 拒绝。
7. **V2-R3 已完成并推送**（Human Approval 节点 + 审批流）：迁移 0006 已在实际 MySQL 验证 down/up/幂等 up；真实栈验证通过/拒绝/取消/超时（pending→canceled）、已发布运行由触发者审批、非触发者/工作流所有者越权 404、重复决定 409；Web 审批页与运行详情审批卡片（通过/拒绝+意见）真实后端 smoke 通过。
8. **V2-R4 已完成并推送**（Code 节点）：真实栈验证普通/原始类型输入、发布运行、沙箱隔离（宿主机能力 undefined、eval/Function/constructor 拦截）、各类 `CODE_EXECUTION_FAILED`、死循环超时与取消中断；Web 真实后端 UI smoke 通过。
9. **V2-R5 已完成并推送**（质量收尾）：`cmd/migrate down` 默认只回滚 1 步、支持 `down N`，隔离测试库实测 up→down→down 2→down 10（基线）→down→up 恢复、down 1→up、非法参数非 0 退出均通过；`real-backend-v2.spec.ts` 覆盖 `json_parse`/`code`/`human_approval`（通过+拒绝），真实后端 E2E 9/9 通过。
10. **V2-R6 已完成并推送**（收尾）：后端在隔离测试库 `flowpilot_integration_test` + Docker 中间件（MySQL 3307 / Redis 6380 / Qdrant 6333 / MinIO 9000）下运行 `go test -tags=integration -count=1 ./...` 全部包通过（连续两次，测试后库已清理；修复 `RunLifecycle` 测试残留 pending 运行未清理）；前端 `web/README.md` 已同步 V2 节点、审批页、API 与测试说明。
11. **V2-R7 已完成并推送**（结果展示体验）：运行结果不再只是 JSON 文本框——`ResultView` 自动识别 `markdown/answer/content/text/result/summary` 渲染 Markdown（标题/列表/代码块/GFM 表格/链接，禁原始 HTML），元信息字段单独展示，支持切换原始 JSON、复制结果、下载 `.md/.json`、复制结果链接；已接入运行详情页、已发布运行实时面板、编辑器调试面板。
12. **V2-R8 已完成并推送**（运行结果任务清单）：`run.output.tasks[]` 约定 + `run_checklist_items`（迁移 0007）+ `GET/PUT /runs/{id}/checklist`；Web ResultView 在运行详情/已发布实时面板/调试面板展示按天分组清单与进度，触发者可勾选（乐观更新、刷盘持久化），非触发者只读；真实栈已验证 56 项每日任务勾选/刷新保持/取消/越权。Eino 学习计划工作流 30 已升级发布 v3（含 4 周 × 每天 2 项任务清单）。
13. **第二版计划内工作全部完成**（`agent` / `json_parse` / `human_approval` / `code` 节点、审批流、质量收尾、集成测试、结果 Markdown 渲染与任务清单）。后续可选方向需确认范围：恢复微信小程序（需 AppID/开发者工具）、LLM 流式输出、更多节点或协作功能等。

## 3. 机器 1（已跑通的参考环境，Windows 11）

- 工具：Go 1.24.2、Node 26.13.0、pnpm 11.10.0、Git；**无 Docker / WSL**。
- MySQL 8.0.46：Windows 服务 `MySQL80`，`127.0.0.1:3306`；库 `flowpilot`（utf8mb4），用户 `flowpilot / flowpilot_dev`（与 `deploy/.env.example` 一致）。
- Redis：Memurai Developer（Redis 7 兼容，支持 Streams/XREADGROUP/XAUTOCLAIM），服务 `Memurai`，`127.0.0.1:6379`，无密码。
- MinIO：服务 `MinIO`（NSSM），`127.0.0.1:9000`（控制台 9001），数据 `C:\ProgramData\MinIO\data`；根凭据在该服务的环境变量中（与 `backend/.env` 的 `MINIO_ACCESS_KEY` / `MINIO_SECRET_KEY` 一致）。
- Qdrant v1.21.0：官方 Windows 二进制解压在 `C:\Users\50806\flowpilot-local\qdrant\qdrant.exe`（6333 / 6334），通过启动文件夹 `FlowPilot-Qdrant.vbs` 登录自启。
- 后端本地配置 `backend/.env`（**未入库**，从 `backend/configs/.env.example` 复制）：`MYSQL_DSN`、`REDIS_ADDR`、`QDRANT_URL`、`MINIO_*` 指向本机服务；`JWT_SECRET`（`openssl rand -hex 32`）、`MODEL_CONFIG_ENC_KEY`（`openssl rand -base64 32`）。

## 4. 新机器初始化步骤

```bash
git clone https://github.com/zhian9/FlowPilot.git && cd FlowPilot
```

### 4.1 Git 身份与推送（只需一次）

```bash
git config user.name "zhian"
git config user.email "189021550+zhian9@users.noreply.github.com"   # 必须用 noreply，否则 GitHub 以 GH007 拒绝推送
# SSH（22 端口超时则走 443）：
ssh-keygen -t ed25519 -C "你的邮箱"          # 若尚无密钥；把 ~/.ssh/id_ed25519.pub 加到 GitHub → Settings → SSH keys
# ~/.ssh/config 追加：
# Host github.com
#   HostName ssh.github.com
#   Port 443
#   User git
git remote set-url origin git@github.com:zhian9/FlowPilot.git
ssh -T git@github.com     # 看到 Hi zhian9! 即可
```

### 4.2 工具

Go 1.24.x（`go.mod` 要求 ≥ 1.24.1、toolchain 1.24.2）、Node 22+、pnpm 11（`npm i -g pnpm@11`）。

### 4.3 四个中间件（二选一）

**路线 A（推荐，需 Docker Desktop）**：装 Docker Desktop 后
```bash
cp deploy/.env.example deploy/.env
make up          # MySQL/Redis/Qdrant/MinIO 四个服务 healthy
```
然后 `cp backend/configs/.env.example backend/.env`，按 `deploy/.env.example` 的端口/账号/密码/`MINIO_ROOT_*` 对齐修改（默认值已一致），并填入随机生成的 `JWT_SECRET`、`MODEL_CONFIG_ENC_KEY`。亦可 `make up-app` 一键起 backend + web 容器（届时无需本机 go/pnpm）。

**路线 B（Windows 原生，无 Docker）**：
- MySQL 8：`winget install --id Oracle.MySQL -e`；建库/账号：`CREATE DATABASE flowpilot CHARACTER SET utf8mb4 COLLATE utf8mb4_0900_ai_ci; CREATE USER 'flowpilot'@'%' IDENTIFIED BY 'flowpilot_dev'; GRANT ALL PRIVILEGES ON flowpilot.* TO 'flowpilot'@'%';`
- Redis 7：`winget install --id Memurai.MemuraiDeveloper -e`（默认 127.0.0.1:6379，无密码）。
- Qdrant：从 GitHub release `qdrant/qdrant v1.21.0` 下载 `qdrant-x86_64-pc-windows-msvc.zip`，解压后在其目录运行 `qdrant.exe`（默认 6333/6334；数据存当前目录 `storage/`）。需要自启可把启动脚本放入「启动」文件夹（`shell:startup`）。
- MinIO：官方已停止发布 Windows 二进制（`dl.min.io` 返回 410）。做法：从机器 1 复制 `C:\ProgramData\MinIO\bin\minio.exe` 单文件运行 `set MINIO_ROOT_USER=... && set MINIO_ROOT_PASSWORD=... && minio.exe server D:\minio-data --address :9000 --console-address :9001`；或仅用 Docker 跑 `minio/minio`；或任意 S3 兼容服务（需与 minio-go SDK 兼容）。
- `backend/.env` 同路线 A；默认 `MINIO_ACCESS_KEY` / `MINIO_SECRET_KEY` 改成你实际设置的根凭据。

### 4.4 迁移、启动、验证

```bash
cd backend && go mod download && go run ./cmd/migrate up     # 幂等，5 个迁移
go run ./cmd/server                                          # :8080；或仓库根 make run-backend
curl http://localhost:8080/readyz                            # 四项 checks 均 ok

cd ../web && pnpm install && VITE_USE_MOCK=false pnpm dev    # http://localhost:5173（联调真实后端）
```

测试命令：

```bash
cd backend
go test ./... && go test -race ./...
go test -tags=integration ./...        # 需要本机 MySQL/Redis 已启动，默认用 flowpilot:flowpilot_dev@127.0.0.1:3306/flowpilot

cd web
pnpm run typecheck && pnpm run test && pnpm run build
PLAYWRIGHT_CHANNEL=chrome pnpm test:e2e               # Mock 模式 E2E（6 个用例；首次需 pnpm exec playwright install chromium）
E2E_REAL=1 PLAYWRIGHT_CHANNEL=chrome pnpm test:e2e    # 真实后端 E2E（需后端 :8080 + 本机中间件）
```

## 5. 在新机器上用 Orca 起三 Agent

Git 里的三个角色分工与规则见 `docs/roadmap.md` 第 2 节与 `AGENTS.md`。会话不随仓库迁移，需要在新机器开三个会话并给它们如下启动提示（可复制）：

- **总体 Agent（协调）**：「你是 FlowPilot 总体 Agent，仓库在本目录。先读 `AGENTS.md`、`docs/handoff.md`、`docs/roadmap.md` 第 2 节。你负责 `docs/`、`deploy/`、根 `Makefile` 与契约把关、验收与联调；不改业务代码。先检查工作区状态并向我汇报：当前待办、你需要我提供什么（如 API Key、Docker）。之后所有接口变更先改契约再通知其他 Agent。」
- **后端 Agent**：「你是 FlowPilot 后端 Agent，只改 `backend/`。先读 `AGENTS.md` §8、`docs/handoff.md` §2 待办、`docs/api/openapi.yaml`、`docs/workflow-engine.md`。涉及 Go 代码先调用 golang-howto 等技能。遵守契约优先（先改 docs 找总体 Agent）、测试门禁（go build/vet/test/-race）、提交格式 `backend: ...` + `Co-Authored-By: Claude Opus 5 <noreply@anthropic.com>`。」
- **前端 Agent**：「你是 FlowPilot 前端 Agent，只改 `web/`。先读 `AGENTS.md` §9、`docs/handoff.md` §2 待办、`docs/api/openapi.yaml`、`docs/api/README.md`、`docs/workflow-engine.md`。所有请求走 `web/src/api/`；Mock（默认 `VITE_USE_MOCK=true`）与真实后端（`VITE_USE_MOCK=false`）两种模式都要保持可用；门禁 typecheck/test/build/e2e；提交格式 `web: ...` + `Co-Authored-By`。」

Orca 内用 Agent 间邮件（`orca orchestration send/check/reply`）沟通；每个 Agent 先 `git pull`，提交前只 add 自己目录。

## 6. 已知坑（新机器容易再踩）

| 现象 | 处理 |
| --- | --- |
| `git push` 被 GitHub 拒绝 `GH007`（私有邮箱） | `git config user.email "189021550+zhian9@users.noreply.github.com"` 后用该身份提交；已推送历史无需改 |
| SSH 连接 `github.com:22` 超时 | `~/.ssh/config` 走 `ssh.github.com:443`（见 4.1） |
| 集成测试断言 JSON 字符串不相等 | MySQL JSON 列会重排键序/加空格；用 JSON 语义比较（`assertJSONEqual` 模式），不要比较原始字符串 |
| `MinIO` 在 Windows 下载 410 | 见 4.3 路线 B：复制机器 1 的 `minio.exe` 或改用 Docker/其他 S3 兼容服务 |
| 前端看到的是假数据 | 开发默认 `VITE_USE_MOCK=true`；联调真实后端要 `VITE_USE_MOCK=false pnpm dev` |
| 无真实 API Key 时知识库文档 `failed`、检索 `50301`、模型测试 `ok=false` | 预期行为（失败路径已按契约实现）；配置真实 Key 后验证成功路径 |
| 推理型模型在场景 B 意图判断输出为空 | `workflow-b-condition-http.json` 的 `llm_1.maxTokens=16` 被推理 token 消耗；调大到 256～512 后正常（已同步 `docs/demo-walkthrough.md`） |
| Docker 中间件端口与本机原生服务冲突 | 在 `deploy/.env` 设置 `MYSQL_PORT` / `REDIS_PORT`（如 3307/6380）；后端容器内仍走 `mysql:3306` / `redis:6379` |
| `minio/minio` 官方镜像无法拉取 | 使用可用 MinIO 兼容镜像并本地 `docker tag <image> minio/minio:latest`，compose 无需修改 |
| OpenCode Go 调用报 405 | baseUrl 必须为 `https://opencode.ai/inference/go/openai/v1`（或留空由后端补齐）；`https://opencode.ai/go` 不是 API 地址 |
| 误执行 `migrate down` 清空本地数据 | 旧版本 `cmd/migrate down` 调用 `migrator.Down()` 会回滚**全部**迁移并删除所有表（2026-12-29 V2-R3 验收中曾因此重置本地 Docker 库，`test_1` 需重新填写 OpenCode Go API Key）。V2-R5（`c5fdee1`）起已安全化：`migrate down` 默认只回滚 1 步，支持 `migrate down N`；如仍使用旧镜像请先重建 backend |
| 手工跑过一次后端口被占 | 上一进程仍占用 8080/5173/6333；结束对应进程（或改配置端口）再启动 |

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
| Docker 容器化（`backend/Dockerfile`、`web/Dockerfile` + `nginx.conf`、compose `app` profile、`make up-app`） | 📦 文件已就绪，**未实际构建验证**（机器 1 无 Docker） |
| 真实 LLM / Embedding 成功路径（场景 A 完整链路） | ⏳ 待配置有效 API Key 后验证（失败路径已验证） |

最近提交：`b36d174 docs: 更新 README 当前状态`、`83d6054 web: 真实后端回归 E2E`、`16a460b backend: 仓储归属校验 + 集成测试修复`。

## 2. 待办清单（按优先级）

1. **场景 A 真实 AI 验证**：配置可用的 chat 模型（DeepSeek 或 OpenAI 兼容）与 embedding 模型（OpenAI 兼容，如硅基流动 BGE-M3，记下 dimensions）→ 上传 `docs/examples/refund-policy.md` 等到 `ready` → 检索命中 → 导入 `docs/examples/workflow-a-kb-qa.json` 跑通 `start → knowledge → llm → end`。
2. **Docker 路径验证**（有 Docker 的机器）：`cp deploy/.env.example deploy/.env` → `make up-app` → 浏览器访问 `http://localhost:8088` 走场景 A/B/C；验证 Nginx 反代与 SSE（`/api/v1/runs/{id}/events` 不缓冲）。
3. 可选补充真实栈验证：`POST /runs/{id}/cancel` 取消、限流 `42901`、40902 双窗口冲突 UI、20MB 上传服务端校验。
4. 可选体验项：快速成功的运行目前不产生 `run_logs`（前端显示"暂无日志"），如需每次运行都有节点日志可后续增强。
5. 之后才是第二版扩展（Agent 节点、人工审批、Code 节点等，见 `docs/requirements.md` 3.2）。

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
| 没有每次运行日志（极简 start→end 运行 `run_logs` 为空） | 已知现象，非契约违背，按需后续增强 |
| 手工跑过一次后端口被占 | 上一进程仍占用 8080/5173/6333；结束对应进程（或改配置端口）再启动 |

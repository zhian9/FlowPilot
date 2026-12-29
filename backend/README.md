# backend — Go 后端

目录结构与分层以 [`docs/architecture.md`](../docs/architecture.md) 第 3 节为准，接口契约见 [`docs/api/openapi.yaml`](../docs/api/openapi.yaml)，工作流定义见 [`docs/workflow-engine.md`](../docs/workflow-engine.md)。

当前进度：**P0 已完成**（工程脚手架、配置、基础设施适配、迁移管道、健康检查、统一响应与中间件）。业务模块（用户/认证、模型配置、工作流、引擎、知识库）在 P1～P4 按 [`docs/roadmap.md`](../docs/roadmap.md) 增量加入。

## 目录

```
backend/
├── cmd/server/        # HTTP 服务入口（组装依赖、优雅退出）
├── cmd/migrate/       # 数据库迁移入口：go run ./cmd/migrate [up|down]
├── configs/           # .env.example（模板；.env 不入库）
├── migrations/        # NNNN_name.up.sql / .down.sql（embed 进 migrate 二进制）
└── internal/
    ├── config/        # 环境变量加载与校验（含密钥长度、DSN、URL、CORS 等）
    ├── platform/      # mysql / redis / qdrant / minio / logger / crypto
    ├── response/      # 统一信封、业务错误码、AppError、OK/Error 辅助函数
    ├── server/        # Gin 路由、中间件（requestId/recovery/accessLog/cors）、健康检查
    └── module/ engine/ worker/   # P1 起按阶段创建
```

## 快速开始（本地开发）

前置：Go 1.24.x；Docker Desktop（或兼容引擎）；在仓库根目录已执行 `cp deploy/.env.example deploy/.env`。

1. 启动中间件（仓库根目录）：

   ```bash
   make up      # MySQL 3306 / Redis 6379 / Qdrant 6333 / MinIO 9000（控制台 9001）
   make ps      # 四个服务均为 healthy
   ```

2. 准备后端配置：

   ```bash
   cd backend
   cp configs/.env.example .env
   # 生成并填入两个必填密钥（占位值 CHANGE_ME 无法通过启动校验）：
   openssl rand -hex 32      # JWT_SECRET（≥32 字节）
   openssl rand -base64 32   # MODEL_CONFIG_ENC_KEY（base64 编码的 32 字节）
   ```

   `.env` 已被根目录 `.gitignore` 忽略；`cmd/server` 与 `cmd/migrate` 启动时自动加载当前目录的 `.env`（已设置的环境变量优先）。生产环境直接注入环境变量。

3. 执行数据库迁移：

   ```bash
   go run ./cmd/migrate up     # 或仓库根目录 make migrate
   go run ./cmd/migrate down   # 回滚全部迁移（开发用）
   ```

   迁移文件通过 `go:embed` 内嵌，重复执行幂等（`no migration changes`）。`0001_init` 目前仅验证迁移管道，业务表随 P1～P4 按 `docs/database.md` 添加。

4. 启动后端（仓库根目录 `make run-backend` 等价于 `cd backend && go run ./cmd/server`）：

   ```bash
   go run ./cmd/server         # 默认监听 :8080
   curl http://localhost:8080/healthz   # {"status":"ok"}
   curl http://localhost:8080/readyz    # 逐项检查 mysql/redis/qdrant/minio
   ```

   启动时会连接并探测四个依赖（失败即退出）；`/readyz` 每次实时探测，任一失败返回 503，`checks` 中给出错误摘要。MinIO 桶不存在时启动自动创建。收到 Ctrl+C / SIGTERM 后在 5 秒内优雅退出。

## 环境变量

完整清单与含义见 [`docs/architecture.md`](../docs/architecture.md) 第 10 节，模板见 [`configs/.env.example`](configs/.env.example)。启动时 `internal/config` 一次性收集并报告所有配置错误，只输出变量名与原因，不输出密钥值。

- 必填：`MYSQL_DSN`、`REDIS_ADDR`、`JWT_SECRET`（≥32 字节）、`MODEL_CONFIG_ENC_KEY`（base64 编码的 32 字节）、`MINIO_ACCESS_KEY`、`MINIO_SECRET_KEY`。
  - MinIO 凭据不设代码内默认值（避免硬编码凭据）；与 `deploy/.env` 的 `MINIO_ROOT_USER` / `MINIO_ROOT_PASSWORD` 保持一致。
- 默认值：`APP_ENV=development`、`HTTP_ADDR=:8080`、`REDIS_DB=0`、`QDRANT_URL=http://127.0.0.1:6333`、`MINIO_ENDPOINT=127.0.0.1:9000`、`MINIO_BUCKET=flowpilot-kb`、`MINIO_USE_SSL=false`、`ACCESS_TOKEN_TTL=30m`、`REFRESH_TOKEN_TTL=336h`、`ENGINE_WORKERS=4`、`ENGINE_RUN_PARALLELISM=4`、`ENGINE_RUN_TIMEOUT_MS=600000`、`DOC_WORKERS=2`、`HTTP_NODE_ALLOW_PRIVATE=false`、`CORS_ALLOWED_ORIGINS=http://localhost:5173`。
- `MYSQL_DSN` 会被规范化：解析校验后强制 `parseTime=true`、UTC 时区并保留库名。
- `WECHAT_APPID` / `WECHAT_SECRET` 可留空，但必须成对配置。

## 健康检查（不套统一信封）

| 接口 | 说明 |
| --- | --- |
| `GET /healthz` | 进程存活：`200 {"status":"ok"}` |
| `GET /readyz` | 并发探测 MySQL（Ping）、Redis（PING）、Qdrant（`/healthz`）、MinIO（桶存在）；全部正常 `200 {"status":"ok","checks":{"mysql":"ok",...}}`，任一失败 `503 {"status":"unavailable","checks":{...错误摘要}}`；单项超时 3s |

## 统一响应与中间件

- 信封：`{ code, message, data, requestId }`；成功 `code=0`、`message="ok"`；`data` 为空时省略。
- `response.AppError{HTTPStatus, Code, Message, Details}` + `response.Fail(c, err)`：业务错误按其字段输出；未识别错误记录 `slog` error 日志并返回 `50001`，不向客户端泄露细节。错误码常量见 `internal/response/codes.go`（与 `docs/api/README.md` 2.1 一致）。
- 中间件顺序：`RequestID`（透传合法 `X-Request-ID` 或生成 `req_<32hex>`）→ `AccessLog`（slog JSON：method/path/status/durationMs/requestId/clientIp）→ `Recovery`（panic → 50001 信封 + 堆栈日志）→ `CORS`（按 `CORS_ALLOWED_ORIGINS` 白名单）。
- 日志：`log/slog` JSON 输出到 stdout。GORM 日志适配为 slog，**不打印 SQL 文本与绑定参数**（避免泄露密文/哈希/Token）。

## 测试与质量门禁

```bash
go build ./...
go vet ./...
go test ./...
go test -race ./...   # Windows 需要 C 编译器（MinGW-w64 gcc）并启用 CGO
```

已覆盖的单元测试：配置加载与逐项校验（默认值、必填项、密钥长度、DSN/URL/CORS/bucket/数值范围）、AES-256-GCM 加解密往返/随机 nonce/篡改/错误密钥、统一响应信封与错误映射、中间件（requestId、access log、recovery、CORS）、健康检查路由（200/503/超时）、GORM 日志适配不泄露 SQL、Qdrant 健康检查（httptest）。

`go test -race` 需要本机有可用的 C 编译器（Windows 上为 MinGW-w64 `gcc`，且 `CGO_ENABLED=1`）。开发机已通过 winget 安装 `BrechtSanders.WinLibs.POSIX.UCRT`，执行示例：

```bash
export PATH="/c/Users/<user>/AppData/Local/Microsoft/WinGet/Packages/BrechtSanders.WinLibs.POSIX.UCRT_*/mingw64/bin:$PATH"
CGO_ENABLED=1 go test -race ./...
```

`.golangci.yml` 为可选的 lint 配置（golangci-lint v2），未安装时 `go vet` 作为最低门禁。

## 依赖版本说明

按技术栈约定使用 Go 1.24 兼容的最新稳定版本（`go.mod` 中 `go 1.24.0`）：

- `github.com/gin-gonic/gin v1.11.0`、`gorm.io/gorm v1.31.2` + `gorm.io/driver/mysql v1.6.1`
- `github.com/redis/go-redis/v9 v9.22.0`、`github.com/minio/minio-go/v7 v7.0.98`
- `github.com/golang-migrate/migrate/v4 v4.19.1`、`github.com/go-sql-driver/mysql v1.10.2`、`github.com/joho/godotenv v1.5.1`

（更新的 gin v1.12+/go-redis v9.23+/minio v7.0.99+ 要求 Go 1.25/1.26，不适用于当前 Go 1.24。）

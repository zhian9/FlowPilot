# backend — Go 后端

目录结构与分层以 [`docs/architecture.md`](../docs/architecture.md) 第 3 节为准，在 `docs/roadmap.md` 的 P0 阶段创建代码：

```
backend/
├── go.mod / go.sum
├── cmd/server/        # 启动 HTTP + Worker（优雅退出）
├── cmd/migrate/       # 执行 SQL 迁移
├── configs/           # .env.example（模板；.env 不入库）
├── migrations/        # NNNN_name.up.sql / .down.sql
└── internal/
    ├── config/  platform/  server/  response/
    ├── module/{user,modelconfig,workflow,knowledge,execution}/
    ├── engine/{definition,template,condition,graph,nodes}/
    └── worker/
```

约束：见根目录 [`AGENTS.md`](../AGENTS.md) 第 8 节；接口契约见 [`docs/api/openapi.yaml`](../docs/api/openapi.yaml)；工作流定义见 [`docs/workflow-engine.md`](../docs/workflow-engine.md)。

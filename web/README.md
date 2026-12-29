# web — Web 管理平台

React + TypeScript + Vite + Tailwind CSS + shadcn/ui + React Flow（`@xyflow/react`）。

计划结构（`docs/roadmap.md` P5 阶段创建）：

```
web/
├── src/
│   ├── api/               # 唯一 HTTP 出口：信封解析、Token 刷新、X-Client: web
│   ├── features/
│   │   ├── auth/  model-configs/  knowledge/  runs/
│   │   └── workflow/
│   │       ├── definition/   # 工作流定义类型与常量（与 workflow-engine.md 一致）
│   │       ├── editor/       # React Flow 画布、节点面板、配置面板、校验定位
│   │       └── debug/        # 调试面板（SSE）
│   ├── components/ui/     # shadcn/ui
│   └── ...
└── ...
```

约束：见根目录 [`AGENTS.md`](../AGENTS.md) 第 9 节；接口契约见 [`docs/api/openapi.yaml`](../docs/api/openapi.yaml)；API 约定见 [`docs/api/README.md`](../docs/api/README.md)。

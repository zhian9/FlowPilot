# deploy — 部署配置

在 `docs/roadmap.md` 的 P0 阶段创建：

```
deploy/
├── docker-compose.yml   # mysql:8 / redis:7 / qdrant / minio（可选 backend / web）
└── .env.example         # 部署环境变量模板（真实 .env 不入库）
```

环境变量清单见 [`docs/architecture.md`](../docs/architecture.md) 第 10 节；部署拓扑见第 11 节。

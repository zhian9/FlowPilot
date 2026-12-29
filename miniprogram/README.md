> **状态：暂缓。** 第一版只交付 Web 端，不开发微信小程序；本目录仅保留占位。相关 API 契约（`/auth/wechat/login`、`X-Client: miniprogram`、`trigger_source=miniprogram`、`/published-workflows*`）与 `docs/requirements.md` 4.8 节需求保留，恢复开发时按以下结构实现。

# miniprogram — 微信小程序

Taro + React + TypeScript，第一版只做运行端（不做拖拽编排）。

计划结构（`docs/roadmap.md` P6 阶段创建）：

```
miniprogram/
├── src/
│   ├── services/request.ts   # 统一请求封装：信封解析、Token、X-Client: miniprogram
│   ├── pages/
│   │   ├── login/            # 微信登录 + 账号密码登录降级
│   │   ├── workflow-list/    # 已发布工作流
│   │   ├── workflow-run/     # 参数表单、轮询运行状态与结果
│   │   └── runs/             # 我的执行记录
│   └── ...
└── ...
```

约束：见根目录 [`AGENTS.md`](../AGENTS.md) 第 10 节；接口契约见 [`docs/api/openapi.yaml`](../docs/api/openapi.yaml)；轮询约定见 [`docs/api/README.md`](../docs/api/README.md) 8.2。

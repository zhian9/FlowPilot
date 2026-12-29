# ADR-0001：模块化单体 + 按业务模块组织目录

- 状态：已采纳（第一阶段设计）
- 日期：2026-12-29

## 背景

FlowPilot 需要同时提供用户、工作流、执行引擎、知识库、模型配置等能力，并且由个人在 3～4 个月内独立完成。需要决定部署形态与代码组织方式。

## 决策

1. 部署形态为**单一 Go 进程**（模块化单体），同进程内运行 HTTP 服务、RunWorker、DocWorker；不拆分微服务、不引入独立消息队列中间件。
2. 代码按**业务模块**组织：`internal/module/{user,modelconfig,workflow,knowledge,execution}`；通用引擎能力独立为 `internal/engine`，基础设施适配为 `internal/platform`，两者被模块依赖而不是反过来。
3. 模块内部为薄三层 `handler → service → repo`，依赖在 `cmd/server/main.go` 中手动构造函数注入，不引入 DI 框架。
4. 跨模块协作只通过对方导出的 Service 方法，不直接访问对方数据表。
5. 仓库为多端 monorepo：`backend/`、`web/`、`miniprogram/`、`deploy/`、`docs/`。

## 理由

- 单人开发：一个进程、一套日志、一个事务边界，调试与部署成本最低。
- 模块化单体保留了清晰的边界，未来若需要拆分（如 Worker 独立部署），`engine` 与 `module` 的依赖方向已经为此做好准备。
- Redis 已因 Refresh Token、限流、SSE 发布订阅而必需，用它的 Streams 做队列不再增加基础设施。
- 按业务模块组织比按技术层（`handlers/ services/ repositories/`）更利于"一个功能改一个目录"。

## 后果

- 需要自律地维护模块边界（评审时用 import 方向检查）。
- 单体进程内 RunWorker 与 HTTP 共享资源，需通过配置限制 Worker 并发，避免占满连接池。
- 第二版若引入 Agent 节点，作为 `engine/nodes` 的新执行器即可，无需改变部署形态。

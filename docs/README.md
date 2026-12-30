# FlowPilot 设计文档

> 第一阶段（分析与设计）产出，是后续开发的唯一设计依据。
> 项目总规范见根目录 [AGENTS.md](../AGENTS.md)。任何设计变更请先修改文档（必要时新增 ADR），再改代码。

## 文档索引

| 文档 | 内容 |
| --- | --- |
| [handoff.md](./handoff.md) | **开发状态与跨机器接续**：当前进度、待办、新机器环境搭建、三 Agent 启动提示、已知坑 |
| [requirements.md](./requirements.md) | 产品需求：角色、第一版范围（含"明确不做"）、功能需求、非功能需求、核心演示场景 |
| [architecture.md](./architecture.md) | 系统架构：仓库结构、模块划分、执行引擎、Eino 边界、知识库流水线、安全、配置、部署 |
| [database.md](./database.md) | 数据库设计：MySQL 表结构、索引、状态机、Qdrant 与 MinIO 数据、事务边界 |
| [workflow-engine.md](./workflow-engine.md) | 工作流引擎设计：定义 Schema、各节点配置与输出、模板语法、条件表达式、执行语义、校验与运行时错误码 |
| [api/openapi.yaml](./api/openapi.yaml) | API 契约（OpenAPI 3.0.3，字段级唯一来源） |
| [api/README.md](./api/README.md) | API 约定、业务错误码、业务规则、SSE 事件、权限矩阵、前端消费约定、契约维护流程 |
| [roadmap.md](./roadmap.md) | 开发阶段划分（P0～P7）：任务、测试方法、验收标准、里程碑与裁剪顺序 |
| [risks.md](./risks.md) | 关键技术风险分析与应对、阶段检查点 |
| [examples/](./examples/README.md) | 示例工作流 JSON（场景 A 知识库问答、场景 B 条件分支 + HTTP），均已通过后端校验器验证 |
| [demo-walkthrough.md](./demo-walkthrough.md) | 演示手册：场景 A/B/C 的操作步骤与核对方法 |

## 架构决策记录（ADR）

| 编号 | 决策 |
| --- | --- |
| [0001](./adr/0001-modular-monolith-layout.md) | 模块化单体 + 按业务模块组织目录 |
| [0002](./adr/0002-self-built-engine-eino-boundary.md) | 自研 DAG 引擎，Eino 只负责 AI 能力 |
| [0003](./adr/0003-async-execution-redis-streams-sse.md) | Redis Streams 异步执行 + SSE/轮询通知 |
| [0004](./adr/0004-workflow-versioning.md) | 草稿 + 不可变发布版本 |
| [0005](./adr/0005-dual-client-auth.md) | 双端认证：JWT + 微信小程序登录（小程序暂缓，契约保留） |
| [0006](./adr/0006-no-general-script-engine.md) | 模板与条件使用受限表达式，不引入通用脚本引擎 |
| [0007](./adr/0007-agent-node-tool-calling.md) | 第二版新增受限 Tool Calling 的 Agent 节点 |
| [0008](./adr/0008-human-approval-node.md) | 第二版 Human Approval 节点：worker 内受控等待 + 独立审批表 |
| [0009](./adr/0009-code-node-restricted-js.md) | 第二版 Code 节点：受限 JavaScript 沙箱（goja） |
| [0010](./adr/0010-run-result-checklist.md) | 第二版运行结果任务清单：`output.tasks` 约定 + 独立勾选状态表 |

## 阅读顺序建议

1. `requirements.md`：了解"做什么、不做什么"。
2. `architecture.md`、`workflow-engine.md`：理解"系统怎么跑、工作流长什么样"。
3. `api/openapi.yaml`、`api/README.md`、`database.md`：开发时的查表文档。
4. `roadmap.md`、`risks.md`：排期、验收与风险规避。

## 约定

- 所有设计以"3～4 个月个人独立开发可完成"为前提；第一版 6 种节点已交付，第二版已启动 `agent`（ADR-0007、`workflow-engine.md` 4.7）、`json_parse`（4.8）、`human_approval`（ADR-0008、4.9）与 `code`（ADR-0009、4.10）。
- 文档中的枚举、字段名、错误码、接口路径均为代码与前端契约的来源；修改时按 `AGENTS.md` 第 11 节"变更流程"同步全部相关文档与实现。
- 第三方库（Eino、Qdrant、MinIO 等）的具体包路径与 API 以开发时选定的版本为准；本文只约定边界与职责，不约定未经验证的函数签名。
- 前后端可独立开发，但只以本目录的契约（`api/openapi.yaml`、`api/README.md`、`workflow-engine.md`）为准。

# ADR-0002：自研 DAG 引擎，Eino 只负责 AI 能力

- 状态：已采纳（第一阶段设计）
- 日期：2026-12-29

## 背景

项目规范要求：工作流执行引擎由项目自行实现，不能把全部工作流逻辑交给 Eino；Eino 负责 LLM、Agent、Tool Calling、RAG 等 AI 能力。需要明确两者的边界与接口。

## 决策

1. 工作流定义 Schema、校验、模板求值、条件求值、DAG 调度、边/节点状态机、超时、重试、取消、崩溃恢复、状态持久化、日志与事件全部由项目 `internal/engine` 实现，不依赖 Eino 的 Graph/Chain/Checkpoint。
2. Eino 只出现在 `internal/platform/aiclient` 内部，用于调用对话模型与 Embedding 模型（`eino` + `eino-ext` 组件，版本在 P1/P4 锁定）。`aiclient` 对外暴露项目自定义的窄接口 `ChatClient`、`Embedder`。
3. `engine` 的节点执行器（`nodes/llm`、`nodes/knowledge`）依赖 `ChatClient` / `Embedder` 接口，不直接 import Eino。
4. 第二版的 Agent 节点通过同一个 `Executor` 接口接入，内部使用 Eino 的 Agent/Tool Calling 能力；它仍然只是图中的一个节点，调度与状态由自研引擎负责。
5. 第一版不使用 Eino 的流式回调与 Retriever 编排；知识库检索直接查询 Qdrant。

## 理由

- 工作流编排、分支、持久化、取消与恢复是项目的核心价值与论文内容，必须可控、可测、可解释。
- Eino 的编排抽象与我们的持久化/取消/条件分支语义不完全一致，混用会造成"两套状态机"。
- 适配层隔离后，Eino 版本升级或 API 变动只影响一个包；执行器可用假实现做单元测试。

## 后果

- 需要自己实现并测试调度器（成本集中的地方，已通过单测与 `-race` 门禁控制风险）。
- 若 Eino 组件不可用或差异过大，`aiclient` 可退回直接实现 OpenAI 兼容 HTTP 协议，项目不受阻塞（见 risks.md R2）。

# ADR-0007：第二版新增 Agent 节点（受限 Tool Calling）

- 状态：已采纳（第二版第一轮，2026-12-29）
- 日期：2026-12-29

## 背景

第一版已交付 6 种节点（`start` / `end` / `llm` / `condition` / `http` / `knowledge`）并完成真实验证。平台定位为“Agent 工作流平台”，第二版需要在自研 DAG 引擎内引入“自主工具调用”节点，同时保持第一版的安全边界与可观测性：

- Eino 只能出现在 `internal/platform/aiclient`（AGENTS.md 第 5 节、ADR-0002）；
- 不允许把工作流配置变成可执行代码，HTTP 工具必须受 SSRF 约束；
- 调度、状态机、超时、重试、取消、日志仍由自研引擎负责。

## 决策

1. 在 `workflow-engine.md` 4.7 定义第 7 种节点 `agent`，通过现有 `Executor` 接口与注册表接入，不改调度器。
2. `aiclient` 新增项目自有的 Tool Calling 对话接口（约定后端在 `aiclient` 内用 Eino `modelopenai` 的 `WithTools` / `schema.ToolInfo` 实现），引擎与 `engine/nodes/agent` 只依赖该接口，不 import Eino。
3. Agent 节点执行器负责有界循环（默认最多 5 轮、上限 10 轮）、工具分发、上下文取消、日志与错误码 `AGENT_MAX_ITERATIONS` 等；单次模型调用与工具调用不使用 Eino 的 Graph/ReAct 编排。
4. 第一版 Agent 工具只支持两类，均复用既有安全约束：
   - `knowledge`：按配置的 `knowledgeBaseId` 检索，模型只提供 `query` / 可选 `topK`；
   - `http`：URL/headers 固定来自节点配置（模板求值），模型只可提供附加 `query` 与 `body`；运行时强制 SSRF 校验与重定向重校验。
5. 工具执行失败（参数非法、未知工具、HTTP/SSRF/知识库错误）以 JSON 错误结果交回模型继续推理，不直接使节点失败；模型调用失败、配置缺失或迭代超限才使节点失败。
6. 前端在节点面板新增 `agent` 节点与配置表单（工具列表编辑、变量引用选择器、Mock 与校验同步）。

## 理由

- 保持“引擎负责图与状态、Eino/适配层负责 AI 能力”的清晰边界，测试可注入假 ToolChat 客户端；
- 工具白名单与固定 URL/headers 设计把“自主”限制在安全的参数范围内，避免让模型任意指定请求目标；
- 有界迭代与工具错误回传模型符合常见 Agent 语义，行为可预测、可观测、可单测。

## 后果

- 节点重试会从第一轮重新执行整个循环，HTTP 工具为“至少一次”语义，可能产生重复请求（文档已明示）；
- `agent` 节点默认超时 180s、最多 5 个工具、最多 10 轮；运行输出保留 `text / iterations / toolCallCount`，详细过程写入运行日志；
- `human_approval` / `code` 仍不实现，校验器继续以 `UNKNOWN_NODE_TYPE` 拒绝。

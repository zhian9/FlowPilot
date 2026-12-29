# ADR-0003：Redis Streams 异步执行 + SSE / 轮询通知

- 状态：已采纳（第一阶段设计）
- 日期：2026-12-29

## 背景

工作流运行可能持续数十秒到数分钟（LLM、HTTP、知识库检索），必须异步执行；需要支持 Web 实时查看进度、小程序查询进度、取消运行，以及进程崩溃后的恢复。不能引入 Kafka/RabbitMQ 等额外中间件。

## 决策

1. **创建运行**：API 写入 `workflow_runs(status=pending)` 后 `XADD flowpilot:stream:runs`，返回 `202`。
2. **消费**：`ENGINE_WORKERS` 个 Worker 以消费组 `engine-workers` 通过 `XREADGROUP` 领取，完成后 `XACK`；启动时与周期性地 `XAUTOCLAIM` 回收空闲超过 90s 的待确认消息。
3. **租约**：执行期间每 10s 刷新 `flowpilot:lease:run:{runId}`（TTL 30s）。
4. **恢复**：重新领取时若运行仍为 `running`，已 `succeeded` 的 `node_runs` 复用持久化输出，`running` 的重置为 `pending`，继续调度。语义为节点级至少一次。
5. **取消**：先写 `cancel_requested_at`，再 `PUBLISH flowpilot:run:control:{runId}`；Worker 订阅并在收到后取消运行 context；调度器每步状态变化时也检查 DB 取消标记作为兜底。
6. **事件**：状态落库后 `PUBLISH flowpilot:run:events:{runId}`；Web SSE Handler 订阅并转发（`fetch` + `ReadableStream`，因为 `EventSource` 不能带 `Authorization`）。事件是尽力而为的增量通知，事实来源是 `GET /runs/:id` 与日志增量接口；小程序使用轮询。
7. 文档处理流水线复用同一模式：`flowpilot:stream:docs` + 消费组 `doc-workers`。

## 理由

- Streams 的消费组 + ACK + 待确认回收是 List 方案不具备的，崩溃恢复不必自造；比专业 MQ 轻量，不增加新组件。
- Redis 已是必需依赖（Refresh Token、限流、Pub/Sub）。
- 事件通知与状态持久化解耦：即使 Pub/Sub 丢消息，前端轮询/重连仍能拿到正确状态。

## 后果

- 节点级"至少一次"执行：有副作用的 HTTP 节点在崩溃恢复时可能重复调用，界面与文档明确提示。
- SSE 需要正确处理连接关闭与订阅清理，避免 goroutine 与 Redis 订阅泄漏。
- 单实例下也可工作；多实例时 Streams 与 Pub/Sub 天然跨实例，但第一版不承诺多实例压测。

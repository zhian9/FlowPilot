# ADR-0008：Human Approval 节点采用 worker 内受控等待 + 独立审批表

- 状态：已采纳（第二版 V2-R3，2026-12-29）
- 日期：2026-12-29

## 背景

第二版需要支持人工审批节点（`human_approval`）。审批需要满足：

- 运行在等待期间可被用户取消、受节点超时约束，并能通过 SSE/运行详情观察状态；
- 审批决定必须持久化，Worker 崩溃恢复重跑节点时不能丢失已作出的决定；
- 不能破坏第一版运行状态机（`pending/running/终态`）与调度器已验收的取消/超时/重试语义。

对“暂停运行 + 新状态 + 恢复调度”的方案需要引入新的运行/节点状态、状态机迁移与调度恢复逻辑，改动面大；第一版调度器/Worker 已稳定，第二版第一轮应控制风险。

## 决策

1. `human_approval` 节点在 `Executor.Execute` 内**受控等待**：执行器通过项目自有 `ApprovalCoordinator` 接口创建/复用 `node_approvals` 记录（唯一键 `(run_id, node_id)`，审批人固定为 `workflow_runs.triggered_by`），并阻塞轮询审批状态直到决定或 context 结束；期间运行与节点状态保持 `running`，不新增运行/节点状态。
2. 审批记录持久化在 `node_approvals` 表（迁移 0006）：状态 `pending / approved / rejected / canceled`；决定使用条件更新 `WHERE id=? AND status='pending'` 保证唯一生效；节点超时/取消时把仍 pending 的记录条件更新为 `canceled`；崩溃恢复重跑时已 `approved/rejected` 记录直接复用，`canceled` 重置为 `pending` 重新等待。
3. `human_approval` 不支持 `retry`；等待上限复用节点 `timeoutMs`（默认 300000ms，通用范围 1000～300000ms），超时按 `NODE_TIMEOUT` 失败，取消按调度器通用语义记为 `canceled`。
4. 审批 API 归入 `execution` 模块（该模块拥有 `workflow_runs/node_runs`）：`GET /approvals`、`POST /approvals/{id}/decision`；审批人查看/决策仅限自己的审批，越权返回 `40401`。审批状态以 REST 为事实来源，不新增 SSE 事件；前端在运行非终态时轮询 `GET /approvals?runId=`。
5. 审批通过输出 `{approved: true, comment}`；拒绝使节点以 `APPROVAL_REJECTED` 失败（不重试），随后按快速失败语义终止运行。

## 理由

- 不改动已验证的调度器状态机与 Worker 恢复逻辑，降低回归风险；
- 审批记录持久化 + 条件更新保证幂等/并发安全与崩溃恢复可解释；
- REST 查询审批状态符合“事实来源始终是 REST 查询”的总约定，避免为审批扩展 SSE 协议。

## 后果

- 等待审批期间会占用一个 Worker 运行槽位，且单节点等待最长 5 分钟（节点超时上限）；适用于演示/课程设计规模，后续如支持长时间审批可将审批改为暂停/恢复调度模式。
- 审批人与运行触发者绑定：已发布工作流由其他用户运行时，由该触发者审批，工作流所有者不能代审。
- `code` 节点仍不实现，校验器继续以 `UNKNOWN_NODE_TYPE` 拒绝。

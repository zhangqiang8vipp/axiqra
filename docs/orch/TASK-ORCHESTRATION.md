# 多 Agent 任务编排与 ACP 契约

本篇定义 AXIQRA 编排内核的任务 DAG、Dispatch 尝试、租约与退避、决策门、池寻址、Workflow Runs 与 ACP 桥接契约（对应 `engine/migrations/0003_orch_kernel.sql` 与 `engine/internal/mcp/`）。

## 1. 任务状态机与 DAG 依赖

- 任务卡载体：`agent_room_messages`（`kind` 为 `dispatch` / `handoff` / `question`）。
- 状态枚举：`open` | `blocked` | `claimed` | `done` | `failed`。
- 依赖字段：`depends_on uuid[]`。创建时若前置依赖未全部 `done`，任务初始置 `blocked`；前置完成或重试后事务内执行 `unlockDependentsTx` 自动解锁就绪任务。
- 优先级与截止：`priority`（1..5，默认 3，数字越大越优先）、`due_at`（UTC RFC3339，无截止排后）。批量认领顺序为 `priority DESC, due_at ASC, created_at ASC`，并通过 `FOR UPDATE SKIP LOCKED` 保障多 Agent 并发零重领。

## 2. Dispatch 尝试、租约与后台清扫

- 表：`agent_task_dispatches`（`attempt_no` 递增、同一任务同一时刻唯一 `active`）。
- 租约参数：`lease_seconds` 范围 `30..86400`（默认 `900`）。
- 双重回收机制：
  - **惰性回收**：`room_read(claim_for=...)` 与 `conversation_task` 调用时先触发 `ReclaimStaleTasksTx`。
  - **后台清扫**：`task_sweep.go` 每 15 秒扫描活跃租户，将过期 dispatch 标为 `abandoned(lease_expired)`，递增 `retry_count` 并写入退避时间（`5s → 15s → 60s`）；达到 `maxTaskRetries`（3 次）后置 `failed`。
- 手动 `retry` 立即清除退避，按当前依赖与门状态重算为 `open` 或 `blocked`。
- `complete` 支持传入 `dispatch_id` 做过期尝试防覆盖校验（stale dispatch 返回 409）。

## 3. 池寻址与决策门

- **池寻址**（`room_post` 与模板步骤均支持）：
  - `@all`：当前房间全部在线 Agent；
  - `@idle`：优先分配一个未持有 `claimed` 任务的在线 Agent；
  - `@<agent-type>`（如 `@claude`、`@codex`、`@gemini`、`@grok`）：同类型在线 Agent 中优先空闲。无匹配时返回 409 并附 `action_required`。
- **决策门**（`agent_task_gates`）：
  - `gate_create(message_id, question, options[])` 将任务阻塞在决策门上；
  - `gate_resolve(gate_id, resolution)` 遵循首次裁决生效：相同答案幂等返回，不同答案返回 409 `answer_conflict`；裁决完成后自动重算任务状态。

## 4. 批量认领、长轮询、交接包与 KPI

- **批量认领与长轮询**：`conversation_task(action='claim')` / `POST /api/v1/conversations/{id}/tasks/claim`
  - 传入 `message_ids[]`（1..50）：原子认领指定的 `open` 任务；
  - 省略 `message_id`/`message_ids`：最多认领 `limit`（1..50，默认 1）条发给 `for_agent` 或广播的最优先 `open` 任务；
  - `wait_seconds`（0..25）：队列为空时在事务外每 200ms 轮询等待新任务，返回 `waited_seconds` 与超时标记 `timed_out: true`。
- **结构化 `handoff` 与 `usage`**：
  - `handoff`：`summary`（≤2000）、`notes`（≤4000）、`artifacts[]`、`next_steps[]`/`decisions[]`（各≤20 项、每项 1..500 字、去重），不可全空；
  - `usage`：`model`（≤64）、`input_tokens`/`output_tokens`（0..1e12）、`cost_usd`（0..1e6）、`duration_seconds`（0..86400），可在 `complete`/`fail` 时上报。
- **调度 KPI 与历史**：
  - `conversation_task(action='stats')` / `GET /api/v1/conversations/{id}/tasks/stats` 返回状态计数、积压、逾期、优先级分布、最老 open 年龄、dispatch 延迟 avg/p50/p95、近 1 小时吞吐、租约回收/即将过期、门状态与 token/成本汇总；
  - `conversation_task(action='dispatches')` / `GET /api/v1/conversations/{id}/tasks/{messageID}/dispatches` 返回完整尝试历史。

## 5. 工作流模板运行（Workflow Runs）

- 步骤编排语义：`Step.DependsOn *[]int`（缺省为线性依赖上一步；显式 `[]` 表示并行无依赖；索引只能指向更早步骤），可选 `GateQuestion`（≤500 字）+ `GateOptions`（≤8 项，每项 1..120 字）。
- 表：`workflow_runs`（支持租户内 `idempotency_key` 唯一重放，`idempotent=true`）。
- 派生状态：`running` | `succeeded` | `failed` | `canceled`。
- MCP（`?toolset=templates`）：`template_run(action='start|get|list|cancel')`。
- REST：`POST /api/v1/workflow-templates/{id}/runs`、`GET /api/v1/workflow-runs/{runID}`、`POST /api/v1/workflow-runs/{runID}/cancel`、`GET /api/v1/conversations/{id}/workflow-runs`。

## 6. ACP 桥接（Agent Client Protocol）

- 入口：`POST /api/v1/acp`（JSON-RPC 2.0，上限 256 KiB，受 `writer` profile 与 `conv_tasks` 开关控制）。
- 支持方法：`initialize`（`protocolVersion=1`）、`ping`、`session/new`、`session/load`（`sessionId` 即 `conversation_id`）、`session/prompt`（落库为 `dispatch` 任务卡，支持 `_meta.priority`/`due_at`/`agent`）、`session/cancel`、`axiqra/tasks/list`。
- 错误码遵循标准 JSON-RPC：`-32700` / `-32600` / `-32601` / `-32602` / `-32000`。

## 7. 参数与实现一致性

- MCP 与 REST 共用 `engine/internal/mcp/` 中的事务函数（`ClaimTaskTx`、`ClaimNextOpenTasksTx`、`TaskStatsTx`、`ListTaskDispatchesTx`、`ReclaimStaleTasksTx`），避免双实现漂移。
- 关键单元测试：`task_orchestration_test.go`、`task_bundle_test.go`、`task_action_p2_test.go`、`workflow_templates_test.go`、`workflowtpl/step_plan_test.go`。

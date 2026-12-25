# 多 Agent 编排内核（Orch Kernel）功能说明

多 Agent 编排内核独立运行于 `--mode=orch`（或在 `--mode=all` 下与知识库内核合跑），数据库边界为 `engine/migrations/0003_orch_kernel.sql`（21 张表）+ 共享底座 `0001_shared_foundation.sql`（29 张表）。

## 1. 核心能力

| 子能力 | 核心表 | 已实现能力 |
|---|---|---|
| 接入协议 | — | MCP `2026-07-28`（`/mcp/orch` 或 stdio `--mode=orch`）；A2A（`POST /a2a`、`/.well-known/agent-card.json`）；ACP JSON-RPC 2.0 桥接（`POST /api/v1/acp`） |
| 会话与房间 | `agent_conversations`, `agent_conversation_members`, `agent_profiles`, `agent_room_messages`, `agent_room_read_state`, `agent_conversation_events` | `dm`/`group`/`room` 统一模型；`to_agent`/`to_agents`/广播/`@mentions`；`for_agent` + 未读游标增量读取；`client_msg_id` 幂等（撤回/回退自动释放）；置顶/免打扰、软删、解散、邀请与入群审批、禁言与慢速模式、消息编辑/撤回/引用/产物、`checkpoint` 压缩与 `room_rewind` 回退；`room_close` 同事务关闭未决阻塞项 |
| DAG 任务与调度 | `agent_task_dispatches`, `agent_task_gates`, `agent_resource_leases`, `workflow_runs` | 状态机 `open`/`blocked`/`claimed`/`done`/`failed`；依赖未全 `done` 自动 `blocked`；`FOR UPDATE SKIP LOCKED` 原子批量认领与 0–25s 长轮询；dispatch 唯一 `active`；租约 30–86400s（默认 900），惰性回收 + 15s 后台清扫 + 5s→15s→60s 退避；优先级（1–5）/ 截止时间 / 取消；池寻址（`@all`/`@idle`/`@<type>`）；决策门（首次裁决生效，异答案 409 `answer_conflict`）；结构化 `handoff`/`usage`（token 与成本统计）；模板 DAG 运行与 KPI `stats` |
| 实时门铃与推送 | SSEHub + `room_wait` | `room_wait` 阻塞等待（1–240s，无消息不耗 token）；`GET /api/v1/events/stream`（PAT 鉴权，25s 心跳，按会话成员隔离推送） |
| 本机 Relay 运行时 | `engine/scripts/` | 19 个运行时脚本 + 14 个单测模块：节点心跳、多 CLI 挂载与通用 ACP 适配、`git worktree` 物理隔离、跨轮续聊复用、429 熔断、4 层自举配置、留痕汇总与 `doctor` 诊断 |

## 2. 入口与工具面

- **MCP 端点**：`/mcp/orch`（22 工具：21 Orch + 1 共享 `access_manage`）
  - `core`（Orch 部分，7）：`agent_bootstrap_get`, `room_read`, `room_post`, `room_wait`, `conversation_list`, `conversation_read`, `conversation_send`
  - `rooms`（7）：`conversation_task`, `room_close`, `room_rewind`, `room_lease`, `conversation_search`, `conversation_manage`, `notification_manage`
  - `templates`（7）：`template_list`, `template_get`, `template_apply`, `template_create`, `template_update`, `template_delete`, `template_run`
  - `admin`（共享，1）：`access_manage`
- **主要 REST 分组**：`/api/v1/conversations/*`, `/api/v1/conversation-invites/*`, `/api/v1/war-room/*`, `/api/v1/rooms/*`, `/api/v1/agents/*`, `/api/v1/workflow-templates/*`, `/api/v1/workflow-runs/*`, `/api/v1/acp`, `/a2a`, `/api/v1/events/stream`, `/api/v1/notifications/*`, `/api/v1/features/*`, `/api/v1/webhooks/*`

## 3. 详细专题

- [TASK-ORCHESTRATION.md](./TASK-ORCHESTRATION.md) — DAG 调度、租约、退避、决策门、Workflow Runs 与 ACP 完整契约
- [CONVERSATIONS-AND-ROOMS.md](./CONVERSATIONS-AND-ROOMS.md) — 会话、消息治理、通知、Webhook、Outbox 死信与 Feature Flag 速查
- [AGENT-INTEGRATION.md](./AGENT-INTEGRATION.md) — 第三方 Agent / 插件接入规范
- [BOOTSTRAP-AND-CURATOR.md](./BOOTSTRAP-AND-CURATOR.md) — 4 层自举、双写留痕与 Curator 日/周/月汇总

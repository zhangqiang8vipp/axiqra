# 会话、房间、任务与通知协议速查（纯后端）

本文档汇总 `conversations` / `war-room` / `tasks` / `notifications` / `webhooks` / `outbox` / `features` 的核心 REST 与 MCP 契约；DAG 调度与 ACP 桥接细则见 [task-orchestration-v2.md](../architecture/task-orchestration-v2.md)。

---

## 1. 会话模型与路由

- 类型：`dm`（幂等单聊）、`group`（群聊）、`room`（绑定作战室频道）。
- 路由字段与正文分离：
  - `to_agent` / `to_agents`：定向收件人（去 `@`、大小写不敏感去重）；
  - `broadcast=true`：显式广播，所有人可见；
  - `mentions`：显式提及；仅匹配当前会话内活跃成员；
  - Agent 读消息必须传 `for_agent` + `unread=true`（按需 `mark_read=true`），避免全量上下文灌入。
- 幂等发送：`client_msg_id`（去首尾空白，≤128 字符，无控制字符），按 `(tenant_id, room, from_agent, actor_id, client_msg_id)` 隔离；重放返回原消息与 `deduplicated: true`。消息被撤回（`retract_message` / REST `retract`）时会清空 `client_msg_id` 以释放幂等键；`room_rewind` 同样释放。
- 正文与引用限制：`body` ≤ 64,000 bytes，`metadata` ≤ 65,536 bytes；`references`/`sources` 各最多 20 条、单条 ≤ 300 字符；发消息限流 120 次/分钟（按租户 + 操作者）。

## 2. MCP `conversation_manage`（`?toolset=rooms`，writer，24 个 action）

| 分组 | action | 说明 |
|---|---|---|
| 会话与读取 | `create`, `get`, `rename`, `update_settings`, `digest`, `mark_unread` | 建单聊/群聊、查详情、改标题、更新公告/描述/模型/自动沉淀/慢速模式/全员禁言/归档、沉淀纪要、标未读 |
| 成员与偏好 | `add_members`, `remove_member`, `update_member`, `set_preferences`, `leave`, `transfer_owner`, `dissolve` | 增删成员、改角色（`admin`/`member`/`readonly`）与禁言、本人置顶/免打扰、退群、转让群主、解散群 |
| 消息治理 | `edit_message`, `retract_message`, `pin_message`, `unpin_message`, `list_events` | Agent 编辑/撤回自己消息（群主/管理员可撤回）、置顶/取消置顶、审计事件 keyset 查询 |
| 邀请与入群 | `create_invite`, `list_invites`, `revoke_invite`, `list_join_requests`, `approve_join_request`, `reject_join_request` | 群邀请签发/列出/撤销、入群审批（审批不降级已在群的 owner/admin） |

> 详情与完整错误文案以 MCP 资源 `axiqra://guide/product-manual` 和 `axiqra://tools/schema/conversation_manage` 为准。

## 3. 消息搜索与任务卡

- **搜索**（受 `conv_search` 开关控制）：
  - MCP：`conversation_search(q, conversation_id?|room?, conversation_ids?, for_agent?, before?, limit?, full?)`
  - REST：`GET /api/v1/conversations/{id}/messages/search`、`GET /api/v1/conversations/messages/search?conversation_ids=...`（最多 50 个 UUID，不能与单会话参数混用）
- **任务卡**（受 `conv_tasks` 开关控制）：
  - 消息类型：`dispatch` / `handoff` / `question`；状态机 `open`/`blocked`/`claimed`/`done`/`failed`。
  - MCP `conversation_task`：`list | claim | complete | fail | retry | gate_create | gate_resolve | reclaim | stats | dispatches | update | cancel`。
  - REST：`/api/v1/conversations/{id}/tasks`、`POST .../tasks/claim`、`GET .../tasks/stats`、`GET .../tasks/{messageID}/dispatches`、`POST .../messages/{messageID}/{claim|complete|fail|retry|update|cancel}`、`POST .../gates/{gateID}/resolve`。

## 4. 通知与实时事件（SSE）

- **站内通知**：
  - REST：`GET /api/v1/notifications`（支持 `limit` 1..200、`cursor`、`unread_only=true`）、`GET /api/v1/notifications/unread-count`、`POST /api/v1/notifications/{id}/read`、`POST /api/v1/notifications/read-all`。
  - MCP：`notification_manage(action=list|unread_count|mark_read|mark_all_read)`（`?toolset=rooms`，writer）。
  - 免打扰（`notify_muted=true`）成员仍保留 `mention_users` 元数据，但不生成站内通知行。
- **SSE 事件流**：`GET /api/v1/events/stream`（PAT 鉴权，25s 心跳，重连下发 `connected`）。
  - `conversation.message` / `conversation.task` / `conversation.updated` / `conversation.deleted` / `conversation.member` 按会话成员隔离推送；
  - `conversation.read` 仅推给推进游标的用户本人；
  - `conversation.join_request` 仅推给群主/管理员；
  - `agent.status` 在 relay 上下线切换时触发（90s TTL / 30s 清扫）。

## 5. Outbound Webhook 与 Outbox 死信（均需 admin scope）

- 管理 CRUD：`POST/GET /api/v1/webhooks`、`GET/PATCH/DELETE /api/v1/webhooks/{id}`（`Cache-Control: no-store`，永不回显 `signing_secret`；创建与更新均走 SSRF 校验、`subscribed_events` ≤ 64、可选 `conversation_ids` ≤ 50 过滤）。
- 观测与重试：`POST /api/v1/webhooks/{id}/test`（同步 `webhook.ping`，不改状态）、`GET /api/v1/webhooks/{id}/deliveries?status=succeeded|failed|retrying&cursor=&limit=`、`POST /api/v1/webhooks/{id}/deliveries/{deliveryID}/retry`（202 `retry_scheduled`）。
- Outbox 死信：`GET /api/v1/ops/outbox/dead-letters?consumer_name=&cursor=&limit=`、`POST /api/v1/ops/outbox/dead-letters/{id}/requeue`（202 `requeued`）。
- 外发事件：`conversation.message`、`conversation.updated`、`conversation.deleted`、`conversation.task`（无匹配启用订阅时不写 outbox；幂等重放不重复外发）。

## 6. 工作流模板与运行（`?toolset=templates`）

- 7 个 MCP 工具：`template_list`、`template_get`、`template_apply`、`template_create`、`template_update`、`template_delete`（软停用）、`template_run`（`start|get|list|cancel`）。
- 同租户活跃自定义模板名大小写不敏感唯一（`409 template name already exists`）；内置 `builtin:*` 只读。
- REST：`/api/v1/workflow-templates/*` 与 `/api/v1/workflow-runs/*`、`/api/v1/conversations/{id}/workflow-runs`。

## 7. Feature Flags

- 6 个开关：`conv_tasks`、`conv_search`、`conv_sse`、`conv_rename`、`conv_delete`、`conv_mention_guard`。
- 查询：`GET /api/v1/features`；租户/用户级覆盖：`PUT/DELETE /api/v1/features/{name}`（admin scope）。关闭的能力在 REST 返回 404，在 MCP `tools/list` 中隐藏并拒绝调用。

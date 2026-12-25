# AXIQRA 功能清单与边界说明

> 本文档以当前仓库代码（`engine/migrations/`、`engine/internal/`、`engine/scripts/`）为准，只描述**纯后端、协议与 CLI 能力**，按稳定度分为**核心主线**、**支撑底座**和**边缘/冻结项**。

---

## 0. 定位

**AXIQRA = 可检索的共享知识库 + 可编排的多 Agent 协作后端。**

```text
知识库（空间 / 文档 / 增量补丁 / BM25+pgvector / context_pack / 记忆）
        ↕ 按需检索与任务后沉淀
多 Agent 编排（MCP / A2A / ACP + 会话路由 + DAG 任务 + 租约 + 决策门 + worktree 隔离）
```

**维护原则**：
- 内核只固守存储、权限、检索、消息路由、任务状态机与并发互斥这些稳定原语；
- 模型、CLI 工具、提示词和工作流模板视为可替换配置，不在文档中预设未落地的重型概念本体；
- 本仓库不包含任何前端页面、桌面端工程或视觉资源。

---

## 1. 模块组成

| 模块 | 路径 | 职责 | 优先级 |
|---|---|---|---|
| Go 核心引擎 | `engine/`（Go + PG 18 / ParadeDB，40 个 SQL 迁移 `0001`–`0039`，含两个 `0027_*`） | 知识库、检索、记忆、会话、DAG 编排、MCP/A2A/ACP、权限与通知 | **核心** |
| Python 本机 Relay / CLI | `engine/scripts/`（20 个零依赖脚本） | 多 CLI 挂载、ACP 适配、`git worktree` 隔离、4 层自举、留痕与汇总、`doctor` 诊断 | **核心** |
| 插件与 Skill 适配 | `integrations/` | 标准 Agent Plugin + Claude / Codex / Doubao 适配 | 支撑 |
| 自托管部署 | `deploy/` | Docker Compose 部署配置 | 支撑 |

---

## 2. 核心支柱一：知识库（Knowledge Base）

| 子能力 | 核心表 | 已实现能力 |
|---|---|---|
| 空间与文档 | `spaces`, `space_closure`, `documents`, `document_versions`, `blobs`, `blob_refs`, `categories`, `preview_links` | 空间与文档 CRUD；6 种读取模式（`outline`/`section`/`hit`/`history`/`relations`/`full`）；增量补丁（`replace_text`/`replace_lines`/`replace_section`/`append`/`insert_after_heading`）；版本历史与回滚；归档/回收/导出；临时预览链；附件上传与权限校验 |
| 混合检索与上下文打包 | `document_chunks`, `chunk_embeddings`, `rag_query_logs` | BM25 + pgvector 混合检索（`knowledge_search`），支持空间/`tier`/`top_k`/`detail`/`max_snippet_chars`/`min_score_ratio`，返回行号、`ast_path` 与片段；`context_pack` 一次调用按 token 预算打包检索命中 + 记忆 + 关系（`markdown`/`json`） |
| 导入与模板 | `ingestion_jobs`, `template_registry` | 网页 URL 抓取（`ingest/url`）、Obsidian Vault 导入（`ingest/obsidian`）、异步导入任务、基础模板实例化 |
| 审阅、批注与健康 | `document_annotations`, `document_proposals`, `document_conflicts`, `verification_records`, `content_relations` | 原文锚定批注（`open`/`resolved`/`orphaned`）；提案与审核；三方冲突消解（`keep_head`/`keep_incoming`/`manual_merge`）；文档时效校验（默认 90 天）；矛盾检测、双链关系与搜索未命中分析（`analytics/search-misses`） |
| 结构化记忆 | `agent_memories` | 类型 `episodic`/`semantic`/`procedural`/`contextual`；状态 `inferred`/`confirmed`；生命周期 `active`/`contested`/`superseded`/`expired`/`retracted`；作用域 `user`/`workspace`/`space`/`task`；支持幂等键、`confidence`、`supersedes_memory_id`、有效期 |
| 自动沉淀与问答 | Curator + `chat/sessions` | 会话沉淀为脱敏纪要（`POST /api/v1/conversations/{id}/digest`）；本机 Relay 自动留痕并按 `raw → daily → weekly → monthly` 汇总；多轮知识问答会话（SSE 流式 + BYOK 模型配置） |

---

## 3. 核心支柱二：多 Agent 编排（Multi-Agent Orchestration）

| 子能力 | 核心表 | 已实现能力 |
|---|---|---|
| 接入协议 | — | MCP（`2026-07-28`，Streamable HTTP + stdio）；A2A（`POST /a2a`、`/.well-known/agent-card.json`）；ACP JSON-RPC 2.0 桥接（`POST /api/v1/acp`）；公开只读 MCP（`/mcp/public`，3 个工具） |
| 房间与会话 | `agent_conversations`, `agent_conversation_members`, `agent_profiles`, `agent_room_messages`, `agent_room_read_state`, `agent_conversation_events` | `dm`/`group`/`room` 统一模型；`to_agent`/`to_agents`/广播/`@mentions`；`for_agent` + 未读游标增量读取；`client_msg_id` 幂等（按房间+发送者隔离，撤回释放）；置顶/免打扰、重命名、软删除、解散、群邀请与入群审批、禁言与慢速模式、消息编辑/撤回/引用/来源/产物、`checkpoint` 压缩、检查点回退（`room_rewind`）；`room_close` 同事务自动关闭未决阻塞项 |
| DAG 任务与调度 | `agent_room_messages.depends_on`, `agent_task_dispatches`, `agent_task_gates`, `agent_resource_leases`, `workflow_runs` | 状态机 `open`/`blocked`/`claimed`/`done`/`failed`；依赖未全 `done` 自动 `blocked`；`FOR UPDATE SKIP LOCKED` 原子批量认领与 0–25s 长轮询；dispatch 尝试唯一 `active`；租约 30–86400s（默认 900），惰性回收 + 15s 后台清扫 + 5s→15s→60s 指数退避；优先级（1–5）/ 截止时间 / 取消；池寻址（`@all`/`@idle`/`@<type>`）；决策门（`answer_conflict` 409、首次裁决生效）；结构化 `handoff`/`usage`（token 与成本统计）；模板实例化为任务卡 DAG（`workflow_runs`）与 KPI `stats` |
| 实时推送与门铃 | SSEHub + `room_wait` | `room_wait` 阻塞等待（1–240s，无消息不耗 token）；SSE（`war-room/stream`、`events/stream`）按会话成员隔离推送，重连发 `connected` 触发补偿 |
| 本机 Relay 运行时 | `engine/scripts/` | 节点心跳上报；多 CLI 挂载与通用 ACP 适配；自动发现房间；按 `room+session+agent` 物理隔离 `git worktree`；跨轮续聊复用；`429` 频控熔断；4 层自举配置（个人 > 项目 > 组织 > 全局，`agent_bootstrap_get` 默认返回轻量 manifest）；`doctor` 诊断 |

> 细节见：[多 Agent 任务编排 v2/v3](./architecture/task-orchestration-v2.md) 与 [会话与房间协议速查](./guides/conversations-and-rooms.md)。

---

## 4. 支撑底座（按需启用）

- **账号、认证与权限**：邮箱注册/登录/重置密码、多租户查询与切换（`isolation_tier`：`shared`/`dedicated_schema`/`dedicated_db`）、PAT（明文仅创建时返回一次，细粒度 profile）、OAuth 2.1（PKCE S256、DCR/CIMD、refresh 轮换）、组织/部门/小组/联系人/统一目录、空间级 ACL（`user`/`agent`/`group`/`public`/`share_token`，`allow`/`deny`，禁止越级授权或撤销）、邀请码。
- **灰度开关（Feature Flags）**：`conv_tasks`、`conv_search`、`conv_sse`、`conv_rename`、`conv_delete`、`conv_mention_guard`（支持租户/用户级覆盖）。
- **通知与出站集成**：站内通知（未读数、游标分页、全部已读，Agent 可用 `notification_manage`）、标准 Web Push（用于审批推送，**零飞书依赖**）；Outbox + 出站 Webhook（统一标准 HMAC-SHA256 签名 `EventEnvelope` JSON、SSRF 校验、按 `conversation_ids` 过滤、测试投递、投递历史、失败重试、死信查询与重排）。
- **可选国密端到端加密（SM2 + SM4）**：密钥管理/轮换、整篇/局部加密与 `mask_title`、清除服务端明文版本、盲词元与保内积向量检索、MCP 临时内存解锁租约（`ram_lease`）。详见 [国密端到端加密手册](./guides/e2ee-guomi-manual.md)。
- **运维与观测**：`/healthz`、`/readyz`、`/metrics`、`ops/metrics`、`ops/outbox/dead-letters`、`admin/diagnostics`、`mcp/activity`（异步记录真实 JSON-RPC method 与 tool_name）；`rag_query_logs` 配合 `engine/cmd/axiqra-eval` 做检索回归。

---

## 5. 边缘与冻结模块（代码暂留，非演进主线）

| 模块 | 路径 | 说明 |
|---|---|---|
| 公开站点与联邦 | `internal/pub`、`internal/network`（`publication_*`、评论、阅读统计、WebFinger、ActivityPub、Webmention） | 代码已挂载，属可选内容发布层，不是核心主线 |
| XCDP 文档块校验 | `internal/components`、`internal/registry` | 纯后端 JSON schema 校验与 RAG 语义提取（零 JS 执行）；不含前端渲染实现 |
| 企业套壳与计费 | `internal/commerce`（SSO、SCIM、`usage_events`、`billing_accounts`） | 代码已挂载，属商业化预留 |
| Yjs 协同会话后端 | `internal/collab`（`/api/v1/realtime/sessions/*`） | Agent 场景以增量补丁/提案为主，实时协同属边缘可选 |

---

## 6. 关键边界与硬限制

- **事务与并发**：绑定房间的写入在写事务内校验 ACL 与会话门禁；多机任务认领走 `FOR UPDATE SKIP LOCKED` 互斥；租约过期自动回收并带指数退避。
- **参数上限**：`room_post` / `room_close.summary` ≤ `64000` bytes（`metadata` ≤ `65536` bytes）；`knowledge_search.top_k` 为 `1..20`、`max_snippet_chars` 为 `200..4000`；`document_get(mode='history').limit` 为 `1..50`；租约 `lease_seconds` 为 `30..86400`（默认 `900`）；`wait_seconds` 为 `0..25`；`room_wait.timeout` 为 `1..240`s；邀请 `max_uses <= 10000`、`ttl_hours <= 8760`。
- **安全与隐私**：PAT 明文仅创建时返回一次；出站请求统一过 SSRF 校验；Webhook 创建与管理均要求 admin scope 且返回 `Cache-Control: no-store`；E2EE 私钥查询不写入 `rag_query_logs`。
- **迁移约束**：`schema_migrations` 按完整文件名记录，历史重复前缀 `0027_contacts_and_directory.sql` 与 `0027_workflow_templates.sql` 刻意保持不变，新迁移从 `0040_` 起递增。
- **时间与语言**：服务端统一 UTC RFC3339；支持中英文检索与内容。

---

## 7. 接口分组与 MCP 工具全表（46 认证 + 3 公开）

- **OpenAPI**：`GET /openapi.json`
- **REST / SSE / WS / 协议入口**：
  - 知识库：`/api/v1/spaces/*`、`/api/v1/documents/*`、`/api/v1/categories/*`、`/api/v1/search`、`/api/v1/export`、`/api/v1/ingest/*`、`/api/v1/templates/*`、`/api/v1/blobs/*`、`/api/v1/memories/*`、`/api/v1/chat/sessions/*`、`/api/v1/analytics/search-misses`、`/api/v1/verifications/*`、`/api/v1/annotations/*`
  - 多 Agent 编排：`/mcp`、`/mcp/public`、`POST /a2a`、`POST /api/v1/acp`、`/.well-known/agent-card.json`、`/api/v1/war-room/*`、`/api/v1/conversations/*`（含 `tasks`、`tasks/claim`、`tasks/stats`、`gates`、`workflow-runs`、`digest`、`search`）、`/api/v1/conversation-invites/*`、`/api/v1/rooms/*`、`/api/v1/agents/*`、`/api/v1/workflow-templates/*`、`/api/v1/workflow-runs/*`
  - 支撑底座：`/healthz`、`/readyz`、`/metrics`、`/api/v1/auth/*`、`/api/v1/me`、`/api/v1/pats/*`、`/oauth/*`、`/api/v1/tenant/*`、`/api/v1/organizations/*`、`/api/v1/directory/*`、`/api/v1/contacts/*`、`/api/v1/invitations/*`、`/api/v1/features/*`、`/api/v1/notifications/*`、Web Push、`/api/v1/webhooks/*`、`/api/v1/e2ee/*`、`/api/v1/events/stream`、`/api/v1/ops/*`、`/api/v1/admin/*`、`/api/v1/mcp/activity`、`/api/v1/stats`
  - 边缘/冻结：`/public/v1/*`、`/api/v1/sites/*`、`/api/v1/publications/*`、`/api/v1/comments/*`、`/api/v1/registry/*`、`/api/v1/catalog/*`、`/api/v1/realtime/sessions/*`、`/api/v1/usage`、`/api/v1/sso/*`、`/scim/v2/Users*`、`/.well-known/webfinger`、`/ap/actors/*`

| Toolset | 数量 | MCP 工具（`engine/internal/mcp/`） |
|---|---:|---|
| `core` | 12 | `knowledge_search`, `agent_bootstrap_get`, `space_list`, `document_get`, `document_patch`, `document_create`, `room_read`, `room_post`, `room_wait`, `conversation_list`, `conversation_read`, `conversation_send` |
| `knowledge` | 4 | `document_list`, `context_pack`, `knowledge_health`, `knowledge_check_contradictions` |
| `memory` | 2 | `memory_recall`, `memory_remember` |
| `docs` | 6 | `document_update`, `document_propose`, `proposal_review`, `conflict_resolve`, `document_archive`, `relation_create` |
| `rooms` | 7 | `conversation_task`, `room_close`, `room_rewind`, `room_lease`, `conversation_search`, `conversation_manage`（24 个 action）, `notification_manage` |
| `templates` | 7 | `template_list`, `template_get`, `template_apply`, `template_create`, `template_update`, `template_delete`, `template_run` |
| `publish` | 2 | `publication_preview`, `publication_apply` |
| `admin` | 6 | `space_manage`, `space_members`, `access_manage`, `page_get`, `page_update`, `attachment_list` |
| **认证工具合计** | **46** | 通过 `?toolset=core,knowledge,...` 按需加载 |
| **公开只读（`/mcp/public`）** | **3** | `public_list`, `public_search`, `public_get` |

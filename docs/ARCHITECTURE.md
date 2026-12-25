# 双内核架构总览

AXIQRA 采用**同仓双内核（Same-Repo Dual-Kernel）**设计：在单一代码仓库中隔离「知识库内核」与「多 Agent 编排内核」，共享一层极薄的平台底座，不引入旧生产数据库兼容包袱。

```text
┌──────────────────────────────────────────────────────────────────────┐
│                         HTTP / MCP / A2A / ACP                       │
│   /mcp (all: 42)     /mcp/kb (kb+shared: 21)   /mcp/orch (22)       │
├─────────────────────────────────┬────────────────────────────────────┤
│     知识库内核 (KB Kernel)       │   多 Agent 编排内核 (Orch Kernel)   │
│  --mode=kb                      │   --mode=orch                      │
│  - spaces / docs / versions     │   - conversations / rooms / relay  │
│  - BM25 + pgvector / RRF        │   - DAG tasks / leases / gates     │
│  - context_pack / memories      │   - workflow templates & runs      │
│  - ingest / E2EE / blobs        │   - ACP bridge / notifications     │
│  - 21 tables (0002_kb_kernel)   │   - 21 tables (0003_orch_kernel)   │
├─────────────────────────────────┴────────────────────────────────────┤
│              薄共享底座 (Shared Foundation, 0001)                     │
│  tenants / principals / PAT / OAuth 2.1 / org_groups / invitations   │
│  ACL + FORCE RLS / feature flags / outbox / webhooks / observability │
│  29 tables (0001_shared_foundation)                                  │
└──────────────────────────────────────────────────────────────────────┘
                                │
                    PostgreSQL 18 / ParadeDB
               (pgcrypto, vector, pg_search, pg_trgm)
```

## 1. 基线 SQL 迁移（共 3 份，71 张表）

迁移由 `engine/internal/db` 按完整文件名记录于 `schema_migrations`，从空库一次建齐：

| 文件 | 归属 | 表数 | 关键索引与设计 |
|---|---|---:|---|
| `engine/migrations/0001_shared_foundation.sql` | 共享底座 | 29 | `axiqra_owner`/`axiqra_app`/`axiqra_worker` 三角色权限模型；租户、身份、PAT、OAuth、组织、ACL、Feature Flags、通知、Webhook、Outbox、审计与 MCP 活动日志 |
| `engine/migrations/0002_kb_kernel.sql` | 知识库内核 | 21 | 空间闭包树、文档与版本、提案与冲突、批注与校验、分块 BM25 索引（`idx_chunks_bm25`）与 `vector(1536)` HNSW（`idx_chunk_embeddings_hnsw_1536`）、下推函数 `search_chunks_bm25(...)`、记忆、问答与导入 |
| `engine/migrations/0003_orch_kernel.sql` | 编排内核 | 21 | Agent 档案与中继节点、会话与成员、消息与 `pg_trgm` GIN 索引、DAG 任务派发与决策门、租约、工作流模板与运行实例；`agent_room_messages.document_id` 对 `documents(id)` 仅保留可空软引用（`ON DELETE SET NULL`） |

## 2. Go 包边界（18 个 `internal/` 包）

- **共享底座**：`config`、`db`、`domain`、`auth`、`security`、`events`、`httpapi`
- **知识库内核**：`space`、`doc`、`merge`、`rag`、`memory`、`ingest`、`storage`、`guomi`
- **多 Agent 编排内核**：`agent`、`workflowtpl`
- **统一协议适配层**：`mcp`（支持按 `Kernel` 过滤 `kb` / `orch` / `shared`）

已彻底移除非核心边缘包与工具（公开站点发布、联邦/ActivityPub、组件商店、实时 Yjs 协同、计费/SSO/SCIM、飞书集成、桌面端 UI 与旧数据迁移器）。

## 3. MCP 工具面（42 个工具）

| Toolset | KB | Orch | Shared | 合计 | 代表工具 |
|---|---:|---:|---:|---:|---|
| `core` | 5 | 7 | 0 | 12 | `knowledge_search`、`document_get`、`document_patch`、`room_read`、`room_post`、`room_wait`、`conversation_send` |
| `knowledge` | 4 | 0 | 0 | 4 | `document_list`、`context_pack`、`knowledge_health`、`knowledge_check_contradictions` |
| `memory` | 2 | 0 | 0 | 2 | `memory_recall`、`memory_remember` |
| `docs` | 6 | 0 | 0 | 6 | `document_update`、`document_propose`、`proposal_review`、`conflict_resolve`、`document_archive`、`relation_create` |
| `rooms` | 0 | 7 | 0 | 7 | `conversation_task`、`conversation_manage`、`conversation_search`、`notification_manage`、`room_close`、`room_rewind`、`room_lease` |
| `templates` | 0 | 7 | 0 | 7 | `template_list`、`template_get`、`template_apply`、`template_create`、`template_update`、`template_delete`、`template_run` |
| `admin` | 3 | 0 | 1 | 4 | `space_manage`、`space_members`、`attachment_list`、`access_manage`（shared） |
| **合计** | **20** | **21** | **1** | **42** | `/mcp` = 42 · `/mcp/kb` = 21 · `/mcp/orch` = 22 |

## 4. 运行模式与后台任务隔离

通过 `axiqra-engine serve --mode=all|kb|orch` 与 `axiqra-engine mcp-stdio --mode=all|kb|orch` 控制挂载：

- `--mode=kb`：只挂载知识库路由、`/mcp/kb` 与知识库后台任务（如索引/向量补齐）。
- `--mode=orch`：只挂载编排路由、`/mcp/orch`、`POST /api/v1/acp` 与编排后台任务（租约清扫器 15s、Relay 在线清扫 30s）。
- `--mode=all`：单进程启用全部双内核能力与 `/mcp`、`/mcp/kb`、`/mcp/orch` 三个端点。
- 跨内核唯一联动点是会话沉淀（`digest`）与可空软引用 `document_id`：在独立拆分部署时，两者通过 HTTP/MCP 契约而非强外键耦合并行演进。

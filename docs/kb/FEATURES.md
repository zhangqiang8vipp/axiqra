# 知识库内核（KB Kernel）功能说明

知识库内核独立运行于 `--mode=kb`（或在 `--mode=all` 下与编排内核合跑），数据库边界为 `engine/migrations/0002_kb_kernel.sql`（21 张表）+ 共享底座 `0001_shared_foundation.sql`（29 张表）。

## 1. 核心能力

| 子能力 | 核心表 | 已实现能力 |
|---|---|---|
| 空间与文档 | `spaces`, `space_closure`, `documents`, `document_versions`, `blobs`, `blob_refs`, `categories`, `preview_links` | 空间树与继承截断（`inherit_parent_acl`）；文档 CRUD；6 种读取模式（`outline`/`section`/`hit`/`history`/`relations`/`full`）；增量补丁（`replace_text`/`replace_lines`/`replace_section`/`append`/`insert_after_heading`）；版本历史与回滚；归档/回收/ZIP 导出；临时预览链；Magic Bytes 校验的私有附件存储 |
| 混合检索与打包 | `document_chunks`, `chunk_embeddings`, `rag_query_logs` | ParadeDB BM25 + pgvector HNSW（1536 维）混合检索与谓词下推函数 `search_chunks_bm25(...)`；支持 `space_id`/`tier`/`top_k`（1..20）/`detail`（`auto`/`brief`/`compact`/`full`）/`max_snippet_chars`（200..4000）/`min_score_ratio`；返回行号、`ast_path` 与片段；`context_pack` 一次调用按 token 预算（400..8000）打包检索命中 + 记忆 + 引用关系 |
| 审阅、批注与健康 | `document_annotations`, `document_proposals`, `document_conflicts`, `verification_records`, `content_relations` | 原文引用锚定批注与重锚（`open`/`resolved`/`orphaned`）；AI/成员修改提案与审阅（`write_policy`：`direct`/`ai_propose_only`/`all_propose`）；三方合并冲突消解；文档保鲜验证（默认 90 天）；矛盾检测、双链关系与搜索盲区分析（`GET /api/v1/analytics/search-misses`） |
| 结构化记忆 | `agent_memories` | 类型 `episodic`/`semantic`/`procedural`/`contextual`；状态 `inferred`/`confirmed`；生命周期 `active`/`contested`/`superseded`/`expired`/`retracted`；作用域 `user`/`workspace`/`space`/`task`；幂等键去重、`confidence`、`supersedes_memory_id` 与有效期 |
| 导入与问答 | `ingestion_jobs`, `chat_sessions`, `chat_messages` | SSRF 安全的网页 URL 抓取（`/api/v1/ingest/url`）、Obsidian ZIP Vault 导入（`/api/v1/ingest/obsidian`）；带引用的多轮知识问答（JSON + SSE 流式） |
| 可选国密 E2EE | `user_encryption_keys` 及密文分片 | SM2 + SM4-CTR-HMAC-SM3 信封加密、盲词元与保内积向量检索、临时内存租约（`ram_lease`），详见 [E2EE.md](./E2EE.md) |

## 2. 入口与工具面

- **MCP 端点**：`/mcp/kb`（21 工具：20 KB + 1 共享 `access_manage`）
  - `core`（KB 部分，5）：`knowledge_search`, `space_list`, `document_get`, `document_patch`, `document_create`
  - `knowledge`（4）：`document_list`, `context_pack`, `knowledge_health`, `knowledge_check_contradictions`
  - `memory`（2）：`memory_recall`, `memory_remember`
  - `docs`（6）：`document_update`, `document_propose`, `proposal_review`, `conflict_resolve`, `document_archive`, `relation_create`
  - `admin`（KB + 共享，4）：`space_manage`, `space_members`, `attachment_list`, `access_manage`（shared）
- **主要 REST 分组**：`/api/v1/spaces/*`, `/api/v1/documents/*`, `/api/v1/categories/*`, `/api/v1/proposals/*`, `/api/v1/conflicts/*`, `/api/v1/annotations`, `/api/v1/verifications*`, `/api/v1/search`, `/api/v1/chat/sessions/*`, `/api/v1/memories/*`, `/api/v1/ingest/*`, `/api/v1/blobs/*`, `/api/v1/e2ee/*`, `/api/v1/analytics/search-misses`, `/api/v1/export`

## 3. 安全与评测边界

- 租户与 ACL 双重隔离：全部租户表启用 `FORCE ROW LEVEL SECURITY`，未授权分支在目录计数与 BM25/向量检索中均零泄露。
- 附件默认为私有资源，未鉴权 `GET /api/v1/blobs/{id}` 严格返回 401。
- 私钥 E2EE 查询不写入 `rag_query_logs`。
- 检索回归评测流程见 [EVAL.md](./EVAL.md)。

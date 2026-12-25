# AXIQRA（Axiqra）完整功能说明（含 Axiqra 工程记忆闭环规范）

> 本文档为**纯功能与业务规则说明**，不包含任何页面、布局、交互原型或视觉设计内容。
> 所有条目均以当前分支代码（`engine/migrations/`、`engine/internal/`、`engine/scripts/`）为准，明确区分 **`[已实现]`** 与 **`[规划扩展 · Axiqra]`**。

---

## 0. 核心主题与定位

- **一句话主题**：**面向人类团队与多个 AI Agent 的共享协作空间 + 可调用、可验证、可反馈的工程方案记忆层。**
- **核心闭环**：

```text
现有记忆与知识（Document / Memory / Case / Solution）
        ↓ 任务前检索与主动供给
多机多 Agent 协作执行（派发 → DAG 依赖 → worktree 隔离 → 复审 → 审批闸门）
        ↓ 过程回传、证据与反馈（Invocation + worked/failed/partial）
自动沉淀与治理（raw → daily → weekly → ADR / Case → Solution L0–L5）
        ↓ 脱敏、授权与可信度校验
反哺下一轮 AI 与人类团队（可检索、可加密、可对外发布）
```

- **是什么 / 不是什么**：
  - **不是**只能 1v1 聊天的单机对话工具（不支持多机并发隔离执行与任务闭环）。
  - **不是**只跑本地 CLI 的调度器（缺少团队知识库、组织权限、加密隐私与长期记忆验证）。
  - **不是**普通静态 Wiki（Agent 是一等参与主体，具备认领、租约、闸门、检查点回退与反馈回传）。
  - **与 Axiqra 的关系**：当前代码已超额实现 Axiqra 主页愿景中的「跨工具、跨设备、带上下文交接的 AI 团队协作空间」及底层隔离/检索/隐私设施；`axiqra-docs` 中定义的 `Case / Solution / Invocation / worked·failed / L0–L5` 在本文第 3 章完整补齐为**规划扩展契约**，并明确与现有数据库表的映射关系。

---

## 1. 系统组成

| 模块 | 目录 | 职责 | 状态 |
|---|---|---|---|
| 核心后端引擎 | `engine/`（Go + PostgreSQL 18 / ParadeDB） | 持久化、RLS 多租户隔离、BM25 + pgvector 混合检索、协作室、DAG 任务、SSE/WS、MCP、A2A、Webhook、Web Push、E2EE | `[已实现]` |
| 本机 Relay 运行时 | `engine/scripts/`（Python） | 多 CLI Agent 挂载、通用 ACP 适配、自动发现房间、`git worktree` 隔离、跨轮续聊、熔断、飞轮自动汇总、`doctor` 诊断 | `[已实现]` |
| 桌面运行壳 | `desktop/src-tauri/`（Tauri v2 / Rust） | 系统托盘与本机常驻运行入口 | `[已实现]` |
| 插件与 Skill 适配 | `integrations/` | Claude / Codex / Doubao 等工具接入适配 | `[已实现]` |
| 自托管部署 | `deploy/` | 容器化部署配置 | `[已实现]` |

---

## 2. 核心业务对象与真实状态机（代码核验）

| 领域 | 核心表 / 对象 | 关键字段与状态枚举 | 状态 |
|---|---|---|---|
| 账号与组织 | `tenants`, `principals`, `principal_credentials`, `auth_sessions`, `oauth_grants`, `workspaces`, `organizations`, `organization_units`, `org_groups`, `workspace_invitations`, `tenant_members` | `isolation_tier`: `shared`/`dedicated_schema`/`dedicated_db`；角色：`owner`/`admin`/`editor`/`commenter`/`viewer`/`publisher`/`member` | `[已实现]` |
| 知识库与版本 | `spaces`, `space_closure`, `documents`, `document_versions`, `document_chunks`, `chunk_embeddings`, `content_relations`, `blobs`, `blob_refs`, `categories`, `preview_links` | 支持 `personal`/`shared`/`org` 归属；普通/私密/SM2+SM4 加密（含 `mask_title`）；版本支持增量存储与回滚 | `[已实现]` |
| 批注与协同 | `document_annotations`, `realtime_sessions` | 批注含 `heading_path`/`quote_exact`/`quote_prefix`/`quote_suffix`/`line_hint`，状态：`open`/`resolved`/`orphaned`；协同协议 `yjs/v1`，状态：`active`/`flushed`/`closed`（最终落回 `document_versions`） | `[已实现]` |
| 审阅与时效 | `document_proposals`, `document_conflicts`, `verification_records` | 冲突策略：`keep_head`/`keep_incoming`/`manual_merge`；文档验证周期 `verify_interval_days`（默认 90 天）、`verified_until` | `[已实现]` |
| 结构化记忆 | `agent_memories` | `memory_type`: `episodic`/`semantic`/`procedural`/`contextual`；`epistemic_status`: `inferred`/`confirmed`；`lifecycle_status`: `active`/`contested`/`superseded`/`expired`/`retracted`；`scope_type`: `user`/`workspace`/`space`/`task`；`confidence`: `0.0..1.0`；`source_type`: `user_explicit`/`agent_inferred`/`document_extract`/`task_event`；支持 `supersedes_memory_id`、`review_after`、`valid_from`/`valid_until` | `[已实现]` |
| 协作与房间 | `agent_conversations`, `agent_room_messages`, `agent_room_read_state`, `agent_relay_nodes`, `agent_resource_leases`, `contacts` | 房间状态：`active`/`closed`/`archived`；消息类型：`chat`/`handoff`/`decision`/`question`/`status`/`review`/`dispatch`/`result`/`checkpoint`/`close`；治理闸门：只读、单人禁言（`mute_until`）、全员禁言、慢速模式 | `[已实现]` |
| DAG 任务与闸门 | `agent_room_messages.depends_on`, `agent_task_dispatches`, `agent_task_gates`, `agent_task_approvals`, `agent_task_steps`, `workflow_runs` | 任务状态：`open`/`blocked`/`claimed`/`done`/`failed`；派发尝试：`mode`=`claim`/`assign`，`status`=`active`/`succeeded`/`failed`/`abandoned`/`released`，`lease_seconds`=`30..86400`；同一任务同时仅允许 1 个 `active` 尝试 | `[已实现]` |
| 发布与联邦 | `publication_sites`, `publications`, `publication_domains`, `publication_redirects`, `publication_comments`, `publication_daily_stats`, `site_pages`, `post_views`, `creator_subscriptions`, `webmention_inbox/outbox`, `activitypub_*` | 支持多站点、自定义域名验证、重定向、评论、阅读统计；数据库已预留 Webmention 与 ActivityPub 联邦表 | `[已实现]` |
| 模板与组件 | `template_registry`, `component_packages`, `component_versions`, `widget_artifacts` | 组件信任分级 `trust_tier`: `core`/`verified`/`untrusted` | `[已实现]` |
| 通知/运维/企业 | `notifications`, `webhooks`, `webhook_deliveries`, `web_push_subscriptions`, `outbox_events`, `outbox_deliveries`, `audit_events`, `rag_query_logs`, `ingestion_jobs`, `usage_events`, `billing_accounts`, `sso_providers`, `scim_tokens`, `mcp_activity_logs` | 标准 Web Push；数据库已预留 SSO/SCIM、用量与计费账户表 | `[已实现]` |
| 工程记忆闭环 | `Engineering Trace Package`, `Case Package`, `Project Case`, `Public Case`, `Solution`, `Solution Version`, `Invocation`, `Feedback`, `Candidate Seed`, `Contribution Ledger`, `Certification Credential` | 详见第 3 章（`L0–L5`、`worked`/`failed`/`partial`/`not_applicable`/`needs_review`） | `[规划扩展 · Axiqra]` |

---

## 3. Axiqra 工程方案记忆闭环规范（`[规划扩展 · Axiqra]`）

> 本章将 `axiqra-docs`（D06 / D08）的工程记忆对象模型、状态机与验证等级完整纳入功能说明书。**在 AI 快速演进的前提下，本章不锁死底层实现，而是定义稳定契约与与现有代码的复用映射。**

### 3.1 工程轨迹与案例对象

1. **`Engineering Trace Package`（工程轨迹包）**：记录一次真实工程活动的完整过程。
   - **必填核心字段**：`trace_id`、`workspace_id`、`project_id`（可选）、`source_tool`、`task_goal`、`forward_path`（正向执行路径）、`reverse_path`（反向排错路径，可选）、`decision_path`（决策与取舍路径）、`evidence_refs`（日志/diff/测试/CI/PR 证据引用）、`rollback_path`（回滚路径，可选）、`evolution_hint`（演化建议，可选）、`user_confirmation_status`（`pending`/`confirmed`/`rejected`）、`authorization_id`（授权边界）、`schema_version`。
   - **状态流转**：`draft → needs_user_input → prechecked → user_confirmed → submitted`（或 `rejected`）。
2. **`Case Package`（案例提交包）**：用于轨迹回传、导入、导出与批量迁移的封装格式；**禁止未确认的私有数据直接公开**。
3. **`Project Case`（项目私有案例）**：经用户确认后落库的原始私有完整案例，默认可见范围为 `private_only` / `project_only` / `team_only` / `enterprise_only`；生命周期：`draft → private → redaction_candidate → archived / deleted`。
4. **`Public Case`（公开学习案例）**：经脱敏与审核后对外公开，供人类学习与方案提炼。
5. **`Candidate Seed`（候选种子）**：当检索无命中或低覆盖时自动沉淀为待补充候选入口。
6. **`Authorization`（授权边界）**：分别控制**可见、公开、评测、训练、商业使用**五类授权；未明确授权的数据严禁进入训练或商业用途。

### 3.2 `Solution`（工程方案记忆对象）与生命周期

`Solution` 不是普通文章或提示词模板，而是**从真实 Case 中提取、可被 AI 调用、可反馈、可融合/分叉/降级/隔离的工程记忆资产**，支持 `Solution Version` 版本演化。

```text
Draft → Candidate → NeedsReview → Reviewed → Verified → Stable → Canonical
  │         │                                   │          │         │
  │         └─→ Rejected                        ├─→ Deprecated ──→ Archived
  │                                             └─→ Quarantined ─→ NeedsReview
```

| 状态 | 定义 | AI 调用策略 |
|---|---|---|
| `Draft` | 草稿，未公开默认调用 | 不推荐 |
| `Candidate` | 候选方案，可作参考 | 低权重 |
| `NeedsReview` | 等待人工/治理审核 | 不默认调用 |
| `Reviewed` | 已通过审核 | 可推荐（需标注等级） |
| `Verified` | 具备客观验证证据 | 可推荐 |
| `Stable` | 多次验证表现稳定 | 高权重推荐 |
| `Canonical` | 多 Case 融合形成的标准方案 | 高权重推荐 |
| `Deprecated` | 已过时或不推荐 | 仅作历史参考 |
| `Quarantined` | 存在污染/高失败率风险，已被隔离 | 仅治理角色可见 |
| `Rejected` / `Archived` | 被拒绝 / 已归档 | 不进入默认推荐 |

### 3.3 `Invocation`（调用记录）与 `Feedback`（反馈闭环）

- **`Invocation`**：记录每一次 AI Agent 或人类调用某个 `Solution`（或文档/记忆）的上下文、环境栈、执行结果与关联任务 ID。
- **`Feedback` 枚举与对可信度/等级的影响**：

| Feedback 值 | 含义 | 对 `Solution` 的影响 |
|---|---|---|
| `worked` | 在真实场景验证生效 | 增加有效样本，推动可信评分与等级晋升 |
| `partial` | 部分生效，存在前提或限制 | 补充适用边界或操作步骤 |
| `failed` | 执行失败 | 累加失败信号，达到阈值触发复核、降级或 `Quarantined` 隔离 |
| `not_applicable` | 环境/约束不匹配 | 更新适用边界描述，**不计为失败** |
| `needs_review` | 疑似过时、冲突或含风险 | 进入人工/治理审核队列 |

- **失败路径（`Failure Path`）**：与正向方案同等重要，记录“在什么前提下试过什么、为什么失败、如何避开与回滚”，防止后续 AI 反复踩同一条死路。

### 3.4 `L0–L5` 验证等级（Verification Level）

| 等级 | 名称 | 准入条件 | AI 调用策略 |
|---|---|---|---|
| **L0** | 草稿 / 未验证 | 无任何真实验证 | 仅作背景参考 |
| **L1** | 用户确认 | 至少一次用户确认或来源 `Project Case` | 低权重参考 |
| **L2** | 客观证据验证 | 附带测试、日志、CI、PR 或命令输出等客观证据 | 可候选推荐 |
| **L3** | 多次验证 | 多个独立 `Case` 或可复现环境验证 | 可推荐 |
| **L4** | 跨上下文验证 | 在不同项目、团队或技术栈环境中多次 `worked` | 高权重推荐 |
| **L5** | 稳定标准方案 | 多轮验证、维护者确认且保持低失败率 | `Canonical` 候选 |

> **升降级机制**：综合 `worked/failed/partial` 反馈、证据质量、样本量与风险等级动态计算可信评分；环境变化或出现连续 `failed` 时自动触发降级、复核或隔离（契合 AI 行业“万物皆可变”的现实）。

### 3.5 与当前Axiqra代码表的精确复用映射

| Axiqra 规范对象 | 当前Axiqra已有表/机制 | 演进差距（待补齐） |
|---|---|---|
| `Workspace` / `Project` | `workspaces` + `spaces` | 已具备分层与 ACL |
| `Engineering Trace` / `Evidence` | `agent_room_messages`（含 `artifacts`、`metadata`、`resolves_id`）+ `agent_task_dispatches` | 需规范化 `forward/reverse/decision/rollback_path` 字段封装 |
| `Project Case` / `Public Case` | `documents` + `publications` + `preview_links` | 需增加脱敏流转状态与五维 `Authorization` 字段 |
| `Solution` / `Solution Version` | `agent_memories`（已有 `confidence`、`lifecycle_status`、`supersedes_memory_id`）+ `verification_records` | 需补齐 `Draft..Canonical` 状态机与 `L0–L5` 等级字段 |
| `Invocation` / `Feedback` | `mcp_activity_logs` + `rag_query_logs` + `agent_task_dispatches.outcome` | 需新增标准 `invocations` 与 `feedback`（`worked/failed/partial/not_applicable`）闭环写入接口 |
| `Candidate Seed` | `rag_query_logs` + `GET /api/v1/analytics/search-misses` | 需将未命中查询转为可认领的候选种子对象 |
| `Audit Log` | `audit_events` | 已具备基础审计 |
| `Contribution Ledger` / `Certification` | 尚未建表 | 后续按社区/企业阶段独立引入 |

---

## 4. 全量功能清单（当前已实现能力）

### 4.1 账号、认证与多租户
- 邮箱注册、登录、登出、忘记密码、重置密码
- 多租户查询与切换（`auth/tenants`、`auth/switch-tenant`）
- 免登录演示数据只读模式
- 个人访问令牌（`PAT`）：创建（明文仅返回一次）、列表、吊销，细粒度 `profile`（`reader`/`writer`/`publisher`/`admin`）
- OAuth 2.1：自动发现、动态客户端注册、授权决策、签发/刷新 Token、客户端列表与吊销

### 4.2 空间、文档、协同编辑与导入
- 空间 CRUD、分类管理、空间成员与 ACL 管理
- 文档 CRUD、6 种读取模式（`outline`/`section`/`hit`/`history`/`relations`/`full`）、增量补丁（`replace_text`/`replace_lines`/`replace_section`/`append`/`insert_after_heading`）、版本历史与一键回滚、归档/删除、导出
- 实时协同编辑（`yjs/v1` WebSocket 会话 + `flush` 提交）
- 文档选区批注（`document_annotations`）：精确锚定原文前后缀与行号，`open`/`resolved`/`orphaned` 状态流转
- AI 原生文档块（结构化组件注册表 `component_packages`、`component_versions`、`trust_tier`）
- 临时预览链接（生成/列表/吊销）
- 媒体附件（上传会话、内容上传、列表、读取与删除）
- 批量导入：网页 URL 抓取入库（`ingest/url`）、Obsidian Vault 导入（`ingest/obsidian`）、异步导入任务（`ingestion_jobs`）
- 模板库：CRUD 与一键实例化

### 4.3 国密端到端加密（SM2 + SM4）
- 密钥管理：列表、登记公钥、更新状态、批量密钥轮转
- 整篇文档加密（`encrypt=true`）、局部选区加密、脱敏标题（`mask_title`）
- 清除服务端明文副本（`purge-plaintext`）
- 密文向量与分片上传及加密检索（`e2ee/embed`、`e2ee/chunks`、`e2ee/search`）
- MCP 临时解锁租约（`GET/POST/DELETE /api/v1/e2ee/mcp-unlock`）

### 4.4 检索、AI 问答、知识飞轮与健康治理
- 混合语义检索（BM25 + pgvector，`knowledge_search`）：支持空间/`tier`/`top_k`/`detail`/`max_snippet_chars`/`min_score_ratio`，返回行号、`ast_path`、片段与耗时
- 上下文打包（`context_pack`）
- 多轮 AI 问答会话（`chat/sessions` + SSE 流式输出）与问答模型配置（`admin/ask-config` + BYOK）
- 结构化记忆（`agent_memories`）：查询、写入、人工确认（`confirm`）、置信度与有效期、替代链（`supersedes_memory_id`）
- 自动知识飞轮（`engine/scripts/`）：按 Agent 隔离 `raw` → 自动汇总 `daily` → `weekly` → `monthly` → `promote` 升级为正式规范；自动过滤冒烟/测试噪声
- 知识健康：过期校验（`verification_records`）、孤岛与提案/冲突总览（`knowledge_health`）、矛盾检测（`knowledge_check_contradictions`）、搜索未命中分析（`analytics/search-misses`）、双链关系（`content_relations`）

### 4.5 审阅、提案、冲突与发布
- 文档提案（`document_proposals`）与审核（`proposal_review`）
- 并发/内容冲突（`document_conflicts`）与消解（`keep_head`/`keep_incoming`/`manual_merge`）
- 公共站点与发布（`publication_sites`、`publications`、`site_pages`）：预览、发布、撤回
- 公开访问（免登录）：已发布内容、临时预览链、媒体、阅读统计、公开评论、读者端站点 AI 提问（`public/v1/sites/{handle}/ask`）
- 联邦预留表：订阅（`creator_subscriptions`）、Webmention、ActivityPub

### 4.6 跨机多 Agent 协作与作战室
- 节点与目录：Relay 心跳上报、Agent Profile CRUD/停用、统一目录（人类 + 名下 Agent + 组织树）、联系人/好友申请流转
- 房间与治理：群聊/私聊/绑定空间房间、邀请链接、入房审批、只读/禁言/全员禁言/慢速模式
- 房间生命周期：`active`/`closed`/`archived`；关闭或归档时**同一事务内自动把仍为 `open`/`claimed` 且未压缩/未撤回的 `dispatch`/`handoff`/`question`/`review` 阻塞项置为 `done`**，并返回 `closed_blockers_count`
- 房间名规范化：剥离前导 `#`，防止重复创建幽灵房间
- 消息与实时流：SSE（`war-room/stream`、`events/stream`）、幂等键（`client_msg_id`）、未读游标（`unread_ids`）、置顶、引用（`reply_to_id`）、闭环（`resolves_id`）、撤回/编辑、结构化产物（`artifacts`）、按 `session` 分片压缩（`checkpoint`）、阻塞唤醒（`room_wait`）
- DAG 任务与调度：`depends_on` 依赖解锁、PG `FOR UPDATE SKIP LOCKED` 原子认领、租约过期回收、`claim`/`complete`/`fail`/`retry`、`relay_poll`（支持 `dispatch`/`handoff`/`question`）、资源租约锁（`room_lease`）、检查点回退（`room_rewind`）
- 决策闸门与工作流：`agent_task_gates` 人工审批门禁、多选方案与唤醒、`workflow_runs` 多步编排
- Relay 本机能力：通用 ACP 适配器、按 `room+session+agent` 物理隔离 `git worktree`、端口/env 隔离与可选 push/PR/CI 收尾、跨轮续聊复用、`429` 频控熔断、`qa_only` 只读保护、禁止跨 Agent 覆盖对方默认模型/effort、`daily`/`weekly` 自动飞轮汇总、`doctor` 诊断（Windows 自动清除 `SSLKEYLOGFILE`）

### 4.7 组织权限、通知、Webhook 与运维
- 组织 / 部门（`units`）/ 小组（`teams`）/ 成员 CRUD
- 租户角色与成员覆盖、空间级 ACL（`user`/`agent`/`group`/`public`/`share_token`，`allow`/`deny`）、授权人不得越级授权/撤销
- 邀请码：限定 `resource_type`、`role`、`max_uses`（≤10000）、`ttl_hours`（≤8760）
- 站内通知：列表、未读数、单条/全部已读
- 标准 Web Push：浏览器原生推送订阅与离桌审批直达（**不使用飞书等第三方办公 IM**）
- 出站 Webhook：CRUD、测试、投递记录、失败重试
- 运维与开放协议：`/healthz`、`/readyz`、`/metrics`、`ops/metrics`、`ops/outbox/dead-letters`、`admin/diagnostics`、`mcp/activity`、`/mcp`、`/mcp/public`、`POST /a2a`、`/.well-known/agent-card.json`

---

## 5. 7 条核心端到端业务流程

1. **新用户/团队接入**：注册或 OAuth 登录 → 创建/切换租户 → 建组织与工作空间 → 生成 PAT / 授权 MCP → 本机运行 Relay 完成心跳上线。
2. **创作与加密沉淀**：选空间/模板或导入 URL/Obsidian → 协同编辑或打补丁 → 可选 SM2 整篇/选区加密与 `mask_title` → 产生版本历史与批注。
3. **检索与上下文供给**：发起 `knowledge_search`（或密文检索 / `context_pack`）→ 返回命中片段与行号 → 供人类问答或 Agent 执行前参考 → 未命中记录进入分析（规划升级为 `Candidate Seed`）。
4. **跨机多 Agent 协作**：建/绑房间 → 邀请人类同事与对应节点 Agent → 发布带 `depends_on` 的任务 → 多机原子认领并在独立 `worktree` 执行 → 产物与 diff 回传 → 独立 Agent 复审。
5. **审批与方案裁决**：高风险操作或分歧触发 `agent_task_gates` / 方案选择 → 站内通知 + 标准 Web Push 推送 → 人工批准/拒绝/选方案并唤醒目标节点继续执行。
6. **闭环与飞轮沉淀**：`room_close` 自动闭环未决阻塞项 → `raw → daily → weekly → monthly` 自动汇总 → 人工 `confirm` 或 `promote` 为正式规范（规划对接 `Case → Solution → Invocation → worked/failed → L0–L5`）。
7. **对外发布与反馈**：`publication_preview` → `publish` → 读者免登录阅读、评论、调用站点 AI 提问 → 必要时 `retract` 撤回。

---

## 6. 角色与权限矩阵（摘要）

| 动作 | `owner` | `admin` | `editor` | `publisher` | `commenter` | `viewer` | `member` |
|---|:---:|:---:|:---:|:---:|:---:|:---:|:---:|
| 读取空间文档 / 检索 | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ | 按 ACL |
| 创建/编辑/补丁文档、提交提案 | ✓ | ✓ | ✓ | 按 ACL | — | — | 按 ACL |
| 发表批注/评论 | ✓ | ✓ | ✓ | ✓ | ✓ | — | 按 ACL |
| 发布/撤回公开站点 | ✓ | ✓ | — | ✓ | — | — | — |
| 管理空间成员/ACL/邀请（不越级） | ✓ | ✓ | — | — | — | — | — |
| 读写绑定作战室 / 审批门禁 | ✓ | ✓ | 按 ACL | 按 ACL | 只读 | 只读 | 按 ACL |
| 租户/SSO/SCIM/运维诊断 | ✓ | ✓ | — | — | — | — | — |

---

## 7. 异常、边界与硬参数限制

- **事务回滚保证**：绑定房间的写入（含 `room_close` 汇总消息）均在写事务内校验 ACL 与会话闸门，拒绝则整笔回滚。
- **参数硬上限**：`room_post` / `room_close.summary` ≤ `64000` bytes；`knowledge_search.top_k` 为 `1..20`、`max_snippet_chars` 为 `200..4000`；`document_get(mode='history').limit` 为 `1..50`；租约 `lease_seconds` 为 `30..86400`（默认 `900`）；邀请 `max_uses <= 10000`、`ttl_hours <= 8760`。
- **并发与离线处理**：多机认领通过 `FOR UPDATE SKIP LOCKED` 互斥；节点失联导致租约过期后自动懒回收回 `open`/`failed`；Relay 遇 `429` 频控或连续失败自动熔断。
- **幂等与防噪声**：`client_msg_id` 幂等去重；房间名自动去前导 `#`；飞轮自动过滤冒烟/测试噪声。
- **隐私红线**：PAT 仅创建时返回明文一次；严禁泄露私钥、Token 或未授权密文；未使用授权不得用于训练或商业用途；**零飞书依赖**。
- **时间与多语言**：服务端统一 UTC RFC3339；支持中英文检索与内容。

---

## 8. 全部后端接口分组与 36 个 MCP 工具速查

- **OpenAPI**：`GET /openapi.json`
- **REST/SSE/WS/协议入口**：`/healthz`、`/readyz`、`/metrics`、`/api/v1/auth/*`、`/api/v1/me`、`/api/v1/pats/*`、`/oauth/*`、`/api/v1/spaces/*`、`/api/v1/documents/*`、`/api/v1/categories/*`、`/api/v1/search`、`/api/v1/export`、`/api/v1/ingest/*`、`/api/v1/templates/*`、`/api/v1/registry/*`、`/api/v1/catalog/*`、`/api/v1/blobs/*`、`/api/v1/artifacts`、`/api/v1/e2ee/*`、`/api/v1/realtime/sessions/*`、`/api/v1/memories/*`、`/api/v1/chat/sessions/*`、`/api/v1/admin/*`、`/api/v1/war-room/*`、`/api/v1/conversations/*`、`/api/v1/conversation-invites/*`、`/api/v1/rooms/*`、`/api/v1/agents/*`、`/api/v1/directory/*`、`/api/v1/contacts/*`、`/api/v1/organizations/*`、`/api/v1/tenant/*`、`/api/v1/invitations/*`、`/api/v1/notifications/*`、Web Push、`/api/v1/webhooks/*`、`/public/v1/*`、`/api/v1/ops/*`、`/api/v1/stats`、`/api/v1/analytics/search-misses`、`/api/v1/mcp/activity`、`/mcp`、`/mcp/public`、`POST /a2a`、`/.well-known/agent-card.json`

| Toolset | 36 个 MCP 工具（`engine/internal/mcp/tools_registry.go`） |
|---|---|
| `core` (12) | `knowledge_search`, `agent_bootstrap_get`, `space_list`, `document_get`, `document_patch`, `document_create`, `room_read`, `room_post`, `room_wait`, `conversation_list`, `conversation_read`, `conversation_send` |
| `knowledge` (4) | `document_list`, `context_pack`, `knowledge_health`, `knowledge_check_contradictions` |
| `memory` (2) | `memory_recall`, `memory_remember` |
| `docs` (6) | `document_update`, `document_propose`, `proposal_review`, `conflict_resolve`, `document_archive`, `relation_create` |
| `rooms` (4) | `conversation_task`, `room_close`, `room_rewind`, `room_lease` |
| `publish` (2) | `publication_preview`, `publication_apply` |
| `admin` (6) | `space_manage`, `space_members`, `access_manage`, `page_get`, `page_update`, `attachment_list` |

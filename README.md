# Axiqra

> **定位：纯后端的「知识库 + 多 Agent 编排」引擎。**
> 本仓库不包含任何前端页面、桌面客户端或视觉设计资源，只沉淀相对稳定的基础设施原语：
> 1. **共享知识库**：空间、文档、版本、增量补丁、BM25 + pgvector 混合检索、`context_pack`、`agent_memories` 与纪要汇总。
> 2. **多 Agent 编排**：通过 MCP / A2A / ACP 让多个模型与 CLI Agent 共享会话、DAG 任务、租约锁、决策门和 `git worktree` 隔离。

## 文档入口

- **文档总索引与维护规范**：[`docs/README.md`](./docs/README.md)
- **功能清单与能力边界**：[`docs/FEATURES.md`](./docs/FEATURES.md)
- **多 Agent 任务编排契约（v2 / v3）**：[`docs/architecture/task-orchestration-v2.md`](./docs/architecture/task-orchestration-v2.md)
- **外部 Agent 接入规范（MCP）**：[`docs/guides/agent-integration-v1.md`](./docs/guides/agent-integration-v1.md)

## 能力分层

| 层级 | 包含内容 | 策略 |
|---|---|---|
| **核心主线** | 知识库（文档 / 检索 / 记忆 / 沉淀）+ 多 Agent 编排（会话 / DAG 任务 / 租约 / 决策门 / `workflow_runs` / Relay） | 持续维护，保持契约稳定 |
| **支撑底座** | 账号 / PAT / OAuth 2.1、多租户 RLS / ACL、Feature Flag、SSE / Webhook / Web Push、可选国密 E2EE、观测与评测 | 按需启用，控制复杂度 |
| **边缘 / 冻结** | 公开站点与联邦（Webmention / ActivityPub）、XCDP 协议校验、SSO / SCIM / 计费账套、Yjs 协同后端 | 代码暂留，文档降权，不作演进主线 |

## 目录说明

| 目录 | 说明 |
|---|---|
| `engine/` | Go 核心引擎（PostgreSQL 18 / ParadeDB，40 个 SQL 迁移，46 个认证 MCP 工具 + 3 个公开只读工具，REST / SSE / WS / A2A / ACP） |
| `engine/scripts/` | Python 零依赖本机 Relay 与 CLI（20 个脚本：多 CLI 挂载、ACP 适配、`git worktree` 隔离、4 层自举、留痕汇总） |
| `integrations/` | Agent 插件与 Skill 适配（标准 Agent Plugin + Claude / Codex / Doubao 适配） |
| `deploy/` | 自托管 Docker Compose 部署配置 |
| `docs/` | 统一整理后的纯后端文档、运维手册、性能基线与检索评测 |

## 本地验证命令

```bash
# Go 后端单测
cd engine && go test ./...

# Python Relay / CLI 单测
cd engine/scripts && uv run --no-project python -m unittest discover -p "test_*.py"
```

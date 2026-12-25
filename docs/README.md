# AXIQRA 文档中心

> 完整产品功能与接口清单见 **[FEATURES.md](./FEATURES.md)**。

## 目录结构

### 核心说明
- **[FEATURES.md](./FEATURES.md)** — 全量功能、业务对象、状态机、API/MCP/SSE/WS/A2A 入口与业务约束（纯功能说明）

### `architecture/` — 现行架构与协议设计
- [agent-workspace-master-plan.md](./architecture/agent-workspace-master-plan.md) — 多端 Agent 协作架构规划
- [ai-native-document-blocks-v1.md](./architecture/ai-native-document-blocks-v1.md) — AI 原生文档块规范
- [task-orchestration-v2.md](./architecture/task-orchestration-v2.md) — 任务编排 v2 契约
- [axiqra-ultimate-goal.md](./architecture/axiqra-ultimate-goal.md) — 产品目标

### `guides/` — 开发、协议与安全手册
- [agent-integration-v1.md](./guides/agent-integration-v1.md) — 外部 Agent 接入协议（MCP / A2A / Relay）
- [2026-12-23-agent-desk-guide.md](./guides/2026-12-23-agent-desk-guide.md) — 协作会话协议说明
- [2026-12-23-agent-project-bootstrap-and-curator.md](./guides/2026-12-23-agent-project-bootstrap-and-curator.md) — Agent 项目自举与飞轮 Curator 机制
- [ai-document-blocks-mcp.md](./guides/ai-document-blocks-mcp.md) — 文档块 MCP 工具说明
- [ai-document-blocks-plus.md](./guides/ai-document-blocks-plus.md) — 文档块扩展规范
- [e2ee-guomi-manual.md](./guides/e2ee-guomi-manual.md) — 国密 SM2/SM4 端到端加密手册

### `ops/` — 运维、部署、基准与评测
- `ops/runbooks/` — 生产部署、回滚、权限、OAuth/PAT、Web Push 与冒烟手册
- `ops/performance/` — 后端/MCP Token 节省与并发基线报告
- `ops/eval/` — 检索评测集（`retrieval-eval.json`）

### `archive/` — 历史归档
- `archive/plans/` — 早期研发计划
- `archive/reviews/` — 早期后端与安全审查记录
- `archive/releases/v1-rc-20261010/` — v1 RC 历史发布文档
- `archive/agent-tasks/` & `archive/agent-reports/` — 历史协作任务归档
- `archive/TEAM_STATE.md` — 历史团队状态快照

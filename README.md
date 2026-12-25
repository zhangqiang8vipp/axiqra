# Axiqra

> **定位：同仓双内核的纯后端引擎——「知识库内核（KB）+ 多 Agent 编排内核（Orch）」。**
> 仓库不包含任何前端页面、桌面客户端或视觉设计资源，共享一层极薄的基础底座（租户、身份、ACL、事件总线、存储与观测），无旧生产迁移包袱。

## 双内核边界与运行模式

同一个二进制 `axiqra-engine` 支持单进程合跑或按内核独立扩缩容：

| 模式 / 入口 | 包含能力 | MCP 端点 |
|---|---|---|
| `--mode=all`（默认） | 共享底座 + 知识库内核 + 多 Agent 编排内核 | `/mcp`（42 工具）、`/mcp/kb`（21 工具）、`/mcp/orch`（22 工具） |
| `--mode=kb` | 共享底座 + 知识库内核（空间、文档、检索、记忆、导入、E2EE） | `/mcp/kb`（21 工具：20 KB + 1 共享 `access_manage`） |
| `--mode=orch` | 共享底座 + 多 Agent 编排内核（会话、路由、DAG 任务、租约、决策门、工作流、ACP） | `/mcp/orch`（22 工具：21 Orch + 1 共享 `access_manage`） |

## 文档入口

- **文档总索引**：[`docs/README.md`](./docs/README.md)
- **双内核架构总览**：[`docs/ARCHITECTURE.md`](./docs/ARCHITECTURE.md)
- **知识库内核（KB）**：[`docs/kb/FEATURES.md`](./docs/kb/FEATURES.md) · [`docs/kb/E2EE.md`](./docs/kb/E2EE.md) · [`docs/kb/EVAL.md`](./docs/kb/EVAL.md)
- **多 Agent 编排内核（Orch）**：[`docs/orch/FEATURES.md`](./docs/orch/FEATURES.md) · [`docs/orch/TASK-ORCHESTRATION.md`](./docs/orch/TASK-ORCHESTRATION.md) · [`docs/orch/AGENT-INTEGRATION.md`](./docs/orch/AGENT-INTEGRATION.md)
- **部署与基线**：[`deploy/README.md`](./deploy/README.md) · [`docs/ops/DEPLOYMENT.md`](./docs/ops/DEPLOYMENT.md) · [`docs/ops/BENCHMARKS.md`](./docs/ops/BENCHMARKS.md)

## 目录结构

| 目录 | 说明 |
|---|---|
| `engine/` | Go 核心引擎（18 个 `internal` 包、3 个新基线 SQL 迁移、42 个 MCP 工具、REST / SSE / A2A / ACP） |
| `engine/scripts/` | Python 本机 Relay 与 CLI（19 个运行时脚本 + 14 个单测模块：多 CLI 挂载、ACP 适配、`git worktree` 隔离、4 层自举、留痕汇总） |
| `integrations/` | Agent 插件与 Skill 适配（标准 Agent Plugin + Claude / Codex / Doubao 适配） |
| `deploy/` | 唯一部署目录（`Dockerfile`、`docker-compose.yml`、`.env.example`、`Caddyfile.example`、可选 `embedding/` sidecar） |
| `docs/` | 按共享架构、`kb/`、`orch/`、`ops/` 分区的纯后端文档与检索评测集 |

## 本地验证命令

```bash
# Go 构建与单测
cd engine && go build ./... && go test ./... -count=1

# Python Relay / CLI 单测（Windows 若全局设置了 SSLKEYLOGFILE，请先在当前会话取消该变量）
cd engine/scripts && uv run --no-project python -m unittest discover -p "test_*.py"
```

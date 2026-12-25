# 文档总索引

> 所有文档面向**同仓双内核纯后端基线**（共享底座 + KB 内核 + Orch 内核），不含任何 UI/UX、旧发布系统、旧联邦或旧生产兼容迁移说明。

## 共享与架构

- [ARCHITECTURE.md](./ARCHITECTURE.md) — 双内核边界、进程拆分、3 份基线 SQL schema 与依赖方向

## 知识库内核（KB）

- [kb/FEATURES.md](./kb/FEATURES.md) — 空间、文档、混合检索、`context_pack`、记忆、导入与审阅健康
- [kb/E2EE.md](./kb/E2EE.md) — 可选国密 SM2 + SM4 端到端加密与盲索引/内存租约手册
- [kb/EVAL.md](./kb/EVAL.md) — `axiqra-eval` 回归评测说明与 `kb/retrieval-eval.json` 维护指南

## 多 Agent 编排内核（Orch）

- [orch/FEATURES.md](./orch/FEATURES.md) — 会话路由、DAG 任务、租约、决策门、工作流、ACP 与本机 Relay
- [orch/TASK-ORCHESTRATION.md](./orch/TASK-ORCHESTRATION.md) — DAG / 批量认领 / 退避 / 优先级 / 取消 / 决策门 / Workflow Runs / ACP 契约
- [orch/AGENT-INTEGRATION.md](./orch/AGENT-INTEGRATION.md) — 外部 Agent / 插件接入规范（`/mcp/orch`、`/mcp/kb`、`/mcp`）
- [orch/CONVERSATIONS-AND-ROOMS.md](./orch/CONVERSATIONS-AND-ROOMS.md) — 会话、房间、通知、Webhook、Outbox 死信与 Feature Flag 速查
- [orch/BOOTSTRAP-AND-CURATOR.md](./orch/BOOTSTRAP-AND-CURATOR.md) — 4 层项目自举配置、本地+云端留痕双写与 Curator 日/周/月汇总

## 运维与基准

- [ops/DEPLOYMENT.md](./ops/DEPLOYMENT.md) — 单进程/独立双内核部署、基线建表、校验清单与回滚指南
- [ops/BENCHMARKS.md](./ops/BENCHMARKS.md) — 实测基准汇总（Token 节省、10k 会话基线、并发与 SSE 压测、工具面瘦身）

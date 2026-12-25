# AXIQRA 文档总索引

> **定位与维护原则**：本仓库只维护纯后端的「**知识库 + 多 Agent 编排**」。
> - 不记录任何前端页面、桌面客户端、交互原型、视觉或组件样式规范；
> - 不写未落地的宏大远期概念本体；
> - 协议指南只保留现行契约，不把逐日变更流水追加进手册正文。

## 目录规划

```text
docs/
  README.md                                 # 唯一入口与文档规范
  FEATURES.md                               # 功能清单、边界分层、46+3 MCP 工具与接口总表
  architecture/
    task-orchestration-v2.md                # 多 Agent 编排 v2/v3、P2 与 ACP 桥接契约
  guides/
    agent-integration-v1.md                 # 外部 Agent / Plugin 接入规范
    conversations-and-rooms.md              # 会话、房间、任务、通知、Webhook 与灰度协议速查
    agent-bootstrap-and-curator.md          # 4 层自举配置、自动留痕与日/周/月汇总
    e2ee-guomi-manual.md                    # 国密 SM2/SM4 加密与 MCP/CLI 使用手册
  ops/
    eval/
      README.md                             # 检索回归评测说明
      retrieval-eval.json                   # 回归评测用例集
    performance/
      2026-12-23-agent-token-savings.md     # 定向读取 Token 节省实测
      2026-12-23-conversation-baseline.md   # 万级消息会话分页基线
      2026-12-23-conversation-stress.md     # 并发写入/读取/SSE 本地压测
      2026-12-23-ops-metrics-dashboard.md   # 运行时耗时聚合快照
      2026-12-24-mcp-token-surface-slimming.md # MCP 描述瘦身与自举按需加载
    runbooks/
      engine-deploy-and-verify.md           # Go 引擎编译、迁移、健康检查与回滚
      2026-12-23-migration-rollback-drill.md # PG18 迁移备份与回滚演练记录
      2026-12-23-production-e2e-smoke.md    # Feature Flag 覆盖与 Agent 档案冒烟记录
```

## 快速导航

| 你想做什么 | 看哪份文档 |
|---|---|
| 了解项目到底有什么、什么已冻结 | [FEATURES.md](./FEATURES.md) |
| 接入一个新 Agent / CLI / 插件 | [guides/agent-integration-v1.md](./guides/agent-integration-v1.md) |
| 查 DAG 任务、租约、决策门、`workflow_runs`、ACP | [architecture/task-orchestration-v2.md](./architecture/task-orchestration-v2.md) |
| 查会话/房间 REST、MCP `conversation_manage`、Webhook、Outbox | [guides/conversations-and-rooms.md](./guides/conversations-and-rooms.md) |
| 配置项目级自举规则/技能与自动汇总 | [guides/agent-bootstrap-and-curator.md](./guides/agent-bootstrap-and-curator.md) |
| 启用国密端到端加密（MCP / CLI） | [guides/e2ee-guomi-manual.md](./guides/e2ee-guomi-manual.md) |
| 部署、校验、回滚后端引擎 | [ops/runbooks/engine-deploy-and-verify.md](./ops/runbooks/engine-deploy-and-verify.md) |
| 跑检索评测或查看性能基线 | [ops/eval/README.md](./ops/eval/README.md)、[ops/performance/](./ops/performance/) |

## 已知历史遗留（刻意保留以免破坏兼容性）

- **`engine/migrations/` 下存在两个 `0027_` 前缀文件**：`0027_contacts_and_directory.sql` 与 `0027_workflow_templates.sql`。`engine/internal/db/db.go` 的 `schema_migrations` 以**完整文件名**作为 `version` 主键，重命名会导致已迁移生产库把老 SQL 当成新迁移重跑，因此保持原名；新增迁移从 `0040_` 起继续递增即可。
- **旧前端/D1/R2 归档与图片已清理**：历史上混杂前端设计、文档块草案、桌面客户端壳与旧 D1/R2 发布记录的文件已从工作树移除，如需追溯可在 Git 初始提交中查阅。

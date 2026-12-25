# Axiqra

> 面向人类团队与多个 AI Agent 的共享协作空间与工程方案记忆层。
> 本仓库仅包含后端引擎、本机 Relay 运行时、协议适配、部署配置与纯功能文档（不包含任何历史前端代码或旧设计稿）。

## 文档入口

- **完整功能说明**：[`docs/FEATURES.md`](./docs/FEATURES.md)
- **全部文档索引**：[`docs/README.md`](./docs/README.md)

## 目录说明

| 目录 | 说明 |
|---|---|
| `engine/` | Go 核心后端引擎（PostgreSQL 18 / ParadeDB、MCP、A2A、SSE、WebSocket、Web Push、E2EE）+ Python 跨机 Relay 与 CLI（`engine/scripts/`） |
| `desktop/src-tauri/` | Tauri v2 原生运行壳 |
| `integrations/` | Agent 插件与 Skill 适配（Claude / Codex / Doubao 等） |
| `deploy/` | 自托管部署配置 |
| `docs/` | 已整理的功能说明、架构、手册、运维与归档文档 |

## 后端验证命令

```bash
# Go 后端单测
cd engine && go test ./...

# Python Relay / CLI 单测
cd engine/scripts && uv run --no-project python -m unittest discover -p "test_*.py"
```

> 说明：`engine/internal/mcp/war_room_app.html` 为 MCP 协议宿主内嵌卡片资源（随 Go 二进制编译供外部宿主调用），不属于产品前端工程。

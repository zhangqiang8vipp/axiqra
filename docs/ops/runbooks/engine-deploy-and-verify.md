# Go 引擎生产部署与验证 Runbook（纯后端）

适用范围：`axiqra-engine`（Linux arm64 / x86_64 Docker Compose 部署）与 PostgreSQL 18 / ParadeDB 迁移。

## 1. 服务组件与入口

| 组件 | 说明 |
| --- | --- |
| 容器 | `axiqra-engine`、`axiqra-paradedb`、`axiqra-embedding`、`axiqra-migrator`、`axiqra-caddy`（按实际 compose 文件） |
| 健康检查 | `GET /healthz`、`GET /readyz`、`GET /metrics` |
| REST API | `/api/v1/*` |
| MCP | `/mcp`（认证，46 工具）与 `/mcp/public`（只读免登录，3 工具） |
| 协议桥接 | `POST /a2a`、`/.well-known/agent-card.json`、`POST /api/v1/acp` |
| SSE | `GET /api/v1/events/stream`（PAT 鉴权，支持 `?room=` / `?for_agent=`） |

## 2. 构建与部署步骤

1. 在 `engine/` 交叉编译（示例目标 `linux/arm64`）：
   ```powershell
   $env:GOOS='linux'; $env:GOARCH='arm64'; $env:CGO_ENABLED='0'
   go build -o $env:TEMP\axiqra-engine ./cmd/axiqra-engine
   ```
2. 发布前备份数据库与旧二进制：
   - `pg_dump` 导出当前库至备份目录；
   - 保留 `/opt/axiqra/axiqra-engine.bak-<tag>`。
3. 替换二进制并重建启动（如有新迁移，先独立跑 `migrator` 再重建 `engine`）：
   ```bash
   docker compose --env-file .env.prod -f docker-compose.oracle.yml build engine migrator
   docker compose --env-file .env.prod -f docker-compose.oracle.yml run --rm migrator
   docker compose --env-file .env.prod -f docker-compose.oracle.yml up -d --force-recreate engine
   ```
4. 迁移规范：
   - 新表迁移必须配置 RLS 策略与 `GRANT ... TO axiqra_app, axiqra_worker`；
   - `schema_migrations` 按**完整文件名**记账，历史重复前缀 `0027_contacts_and_directory.sql` / `0027_workflow_templates.sql` 禁止改名；新迁移从 `0040_` 起递增。

## 3. 发布后校验清单

- [ ] `go test ./...` 与 `engine/scripts` 的 Python `unittest` 全绿；涉及会话/附件/任务改动时补跑 live DB 测试（`AXIQRA_LIVE_DB_TEST=1`）。
- [ ] `GET /healthz` 与 `GET /readyz` 返回 200，`docker ps` 显示 `axiqra-engine` 为 `healthy`。
- [ ] `GET /api/v1/features`（admin PAT）返回 6 项开关预期值。
- [ ] `POST /mcp?toolset=all` 的 `tools/list` 返回 46 个工具；`POST /mcp/public` 返回 3 个公开工具。
- [ ] `GET /api/v1/events/stream` 建立连接并收到 `connected` 事件。
- [ ] 未鉴权请求 `GET /api/v1/blobs/<随机uuid>` 返回 401。
- [ ] 如配置了 `AXIQRA_EVAL_PAT`，手动触发 `.github/workflows/retrieval-eval.yml` 或本地执行 `go run ./cmd/axiqra-eval -cases ../docs/ops/eval/retrieval-eval.json`。

## 4. 回滚

- 优先用 Feature Flag（`PUT /api/v1/features/{name}`）关闭异常能力，避免直接回滚 schema。
- 二进制回滚：恢复 `axiqra-engine.bak-<tag>`，重新执行 `build engine` 与 `up -d --force-recreate engine`。
- Schema 回滚流程参见 [2026-12-23-migration-rollback-drill.md](./2026-12-23-migration-rollback-drill.md)。

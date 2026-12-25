# 部署、基线迁移与验证手册

本仓库为面向新基线数据库的同仓双内核架构，**唯一部署目录为根目录 [`deploy/`](../../deploy/README.md)**。

## 1. 服务组件与入口

| 组件 | 默认端口 | 说明 |
| --- | --- | --- |
| `paradedb` | 仅内网 `5432` | PostgreSQL 18 + ParadeDB（固定 digest），预装 `pgcrypto`、`vector`、`pg_search`、`pg_trgm` |
| `migrator` | 一次性任务 | 执行 `engine/migrations/0001..0003` 三份基线 SQL（`schema_migrations` 按文件名记账） |
| `engine` | `127.0.0.1:8080` | 默认 `--mode=all`（暴露 `/mcp`、`/mcp/kb`、`/mcp/orch`） |
| `engine-kb`（`split` profile） | `127.0.0.1:8081` | 独立知识库内核 `--mode=kb` |
| `engine-orch`（`split` profile） | `127.0.0.1:8082` | 独立编排内核 `--mode=orch` |
| `embedding`（`embedding` profile） | 仅内网 `8080` | 可选本地 CPU ONNX 向量 sidecar（`fastembed`） |

探针与观测：`GET /healthz`、`GET /readyz`、`GET /metrics`、`GET /openapi.json`。

## 2. 启动与初始化

```bash
cp deploy/.env.example deploy/.env
# 编辑 deploy/.env，设置 3 个强随机数据库密码
docker compose -f deploy/docker-compose.yml --env-file deploy/.env up -d --build
```

初始化首个租户与管理员（一次性锁，重复执行 fail closed）：

```bash
docker compose -f deploy/docker-compose.yml --env-file deploy/.env exec engine \
  axiqra-engine bootstrap-admin --email admin@example.com --tenant-slug default --tenant-name Default --password '<strong-password>'
```

拆分双内核运行命令参见 [deploy/README.md](../../deploy/README.md)。

## 3. 迁移与回滚原则

1. 本仓库只维护三份基线 SQL：`0001_shared_foundation.sql`、`0002_kb_kernel.sql`、`0003_orch_kernel.sql`；后续增量变更从 `0004_*.sql` 起顺序编号。
2. 新表迁移必须启用 `FORCE ROW LEVEL SECURITY` 并赋予 `axiqra_app` / `axiqra_worker` 最小权限。
3. 回滚优先级：先通过 Feature Flag（`PUT /api/v1/features/{name}`）关闭异常入口；再回退容器镜像；必要时使用 `pg_dump` / `pg_restore` 恢复库快照。

## 4. 发布后校验清单

- [ ] `cd engine && go build ./... && go test ./... -count=1` 全部通过。
- [ ] `cd engine/scripts && uv run --no-project python -m unittest discover -p "test_*.py"` 全部通过。
- [ ] 实库集成测试（`AXIQRA_LIVE_DB_TEST=1`）在具备 ParadeDB PG18 环境时通过。
- [ ] `GET /healthz` 与 `GET /readyz` 返回 `200`（`rls_forced >= 68`、`healthy: true`）。
- [ ] `POST /mcp?toolset=all` 返回 42 工具、`POST /mcp/kb` 返回 21 工具、`POST /mcp/orch` 返回 22 工具。
- [ ] 未鉴权请求 `GET /api/v1/blobs/<随机uuid>` 返回 `401`。
- [ ] `GET /api/v1/events/stream` 建立连接并收到 `connected` 事件。
- [ ] 若配置 `AXIQRA_EVAL_PAT`，运行 `go run ./cmd/axiqra-eval -cases ../docs/kb/retrieval-eval.json`。

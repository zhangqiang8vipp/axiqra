# 部署说明

根目录 `deploy/` 是 AXIQRA 双内核引擎的唯一部署目录（无旧生产迁移兼容逻辑，仅面向新基线数据库）。

## 文件清单

- [Dockerfile](./Dockerfile)：基于 `golang:1.27-alpine` 构建 `axiqra-engine` 与 `axiqra-eval`。
- [docker-compose.yml](./docker-compose.yml)：编排 ParadeDB PG18、`migrator`（执行 `0001..0003` 基线建表）、`engine`（默认 `--mode=all`），以及可选的 `split` / `embedding` profile。
- [.env.example](./.env.example)：环境变量模板。
- [Caddyfile.example](./Caddyfile.example)：反向代理与 SSE 流式转发模板（`flush_interval -1`）。
- [embedding/](./embedding/)：可选本地 CPU 向量推理 sidecar（`fastembed`）。

## 快速启动

### 1. 准备环境变量

```bash
cp deploy/.env.example deploy/.env
# 编辑 deploy/.env，将 3 个数据库密码替换为强随机值
```

### 2. 单进程双内核（默认）

```bash
docker compose -f deploy/docker-compose.yml --env-file deploy/.env up -d --build
```

启动后验证：

```bash
curl -fsS http://127.0.0.1:8080/healthz
curl -fsS http://127.0.0.1:8080/readyz
```

初始化首个管理员（一次性锁，重复执行会 fail closed）：

```bash
docker compose -f deploy/docker-compose.yml --env-file deploy/.env exec engine \
  axiqra-engine bootstrap-admin --email admin@example.com --tenant-slug default --tenant-name Default --password '<strong-password>'
```

### 3. 独立双内核部署（可选）

停止默认 `engine` 服务，改为并行运行 `--mode=kb` 与 `--mode=orch`：

```bash
docker compose -f deploy/docker-compose.yml --env-file deploy/.env stop engine
docker compose -f deploy/docker-compose.yml --env-file deploy/.env --profile split up -d --build engine-kb engine-orch
```

- 知识库内核：`127.0.0.1:8081`（`/mcp/kb`、文档、RAG、记忆、附件）
- 多 Agent 编排内核：`127.0.0.1:8082`（`/mcp/orch`、会话、消息、任务 DAG、工作流模板、ACP）

### 4. 启用本地 CPU Embedding sidecar（可选）

```bash
docker compose -f deploy/docker-compose.yml --env-file deploy/.env --profile embedding up -d --build
```

同时在 `deploy/.env` 中设置 `EMBEDDING_BASE_URL=http://embedding:8080/v1`、`EMBEDDING_MODEL=BAAI/bge-small-zh-v1.5`、`EMBEDDING_DIM=512`。

更多验证与运维步骤见 [docs/ops/DEPLOYMENT.md](../docs/ops/DEPLOYMENT.md)。

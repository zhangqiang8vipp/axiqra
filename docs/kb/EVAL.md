# 检索评测集（`axiqra-eval`）

[retrieval-eval.json](./retrieval-eval.json) 是 MCP `knowledge_search` 的回归评测集：每个用例验证 Top-1 `document_id` 命中预期集合且 `ast_path` 包含指定锚点。

## 运行评测

```powershell
$env:AXIQRA_TOKEN = "<只读 PAT>"
cd engine
go run ./cmd/axiqra-eval -cases ..\docs\kb\retrieval-eval.json -url https://your-kb-host/mcp/kb -json-out eval-report.json
```

也可通过 `-header-file` 读取请求头文件里的 `Authorization`（避免 PAT 出现在命令行）。定时门禁由 `.github/workflows/retrieval-eval.yml` 每周一 02:00 UTC 执行（需在仓库 Secrets 配置 `AXIQRA_EVAL_PAT`）。

离线校验评测集结构：

```bash
cd engine && go test ./cmd/axiqra-eval -count=1 -v
```

## 当前用例与校准记录

- 8 条历史检索基线（运维告警、证书续期、录像回放、报警推送、数据库 502、逆向说明、部署端口等）+ 2 条来自 `rag_query_logs` 的真实问题。
- 同分文档用例允许多个可接受文档 ID，避免分页顺序造成误报。
- 2026-12-24 校准 `alarm_push_config` 的目标文档与章节锚点后，线上复跑 **10/10** 通过（服务端检索耗时 44–92ms）。

## 日志查询 SQL

`knowledge_search` 异步记录 `rag_query_logs`（E2EE 私钥查询不落库），`mcp_activity_logs` 异步记录真实 JSON-RPC `method` 与 `tool_name`：

```sql
SELECT query_text, strategy_used, hit_count, round(top_score::numeric, 4), latency_ms, is_miss, created_at
FROM rag_query_logs ORDER BY created_at DESC LIMIT 50;

SELECT method, tool_name, status_code, count(*) AS calls,
       round(avg(duration_ms)::numeric, 1) AS avg_ms,
       percentile_disc(0.95) WITHIN GROUP (ORDER BY duration_ms) AS p95_ms
FROM mcp_activity_logs
WHERE created_at > now() - interval '7 days'
GROUP BY 1, 2, 3 ORDER BY calls DESC;
```

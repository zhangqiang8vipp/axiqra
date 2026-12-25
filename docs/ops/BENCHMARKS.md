# 性能与 Token 实测基线汇总

本页汇总已执行的本地 ParadeDB PG18 实库基准与工具面瘦身实测数据（均为单机合成场景或采样窗口记录，仅用于回归对比，不等同于公网生产流量）。

## 1. 定向收件箱读取 Token 节省（2026-12-23）

测试：`TestConversationReadTokenSavingsLive`（`engine/internal/mcp/conversations_token_live_test.go`），10 个 Agent 群聊、112 条中文消息（100 条给其他 Agent、8 条给 `agy`、4 条广播），`limit=50`。

| 读取方式 | 消息数 | 正文字符 | 估算 Token |
|---|---:|---:|---:|
| 全量房间读取（`limit=50`） | 50 | 8,538 | ~7,610 |
| `conversation_read(for_agent=agy)` | 12 | 2,040 | ~1,644 |
| 节省幅度 | **-76%** | **-76%** | **~-78%** |

## 2. 10k 消息会话读写基线（2026-12-23）

测试：`TestConversationPerfLive`（`engine/internal/httpapi/conversations_perf_live_test.go`），单会话 10,000 条消息，`n=40`。

| 场景 | P50 | P95 | P99 |
|---|---:|---:|---:|
| 会话列表（含未读统计） | 12.6ms | 14.3ms | 14.4ms |
| 最新消息 80 条 | 13.6ms | 15.5ms | 16.1ms |
| 深页消息 80 条（`before` keyset 中位） | 13.2ms | 14.3ms | 14.5ms |
| 标记已读后会话列表 | 13.1ms | 13.8ms | 14.2ms |

## 3. 并发写入 / 读取 / SSE 广播压测（2026-12-23）

测试：`TestConversationStressLive`（`engine/internal/httpapi/conversations_stress_live_test.go`），10 并发写协程 × 10 条（共 100 条），写入期间 4 读协程并发读最新 50 条，SSE 实时订阅（每订阅者缓冲 128）。

| 场景 | P50 | P95 | P99 | 结果 |
|---|---:|---:|---:|---|
| 并发消息写入（10×10） | 35.8ms | 101.0ms | 114.3ms | 100/100 成功 |
| 写负载下并发读取最新 50 条 | 22.6ms | 90.1ms | 132.0ms | 54 次全 200 |
| SSE 广播送达 | — | — | — | 100/100 在 512ms 窗口内送达 |

## 4. MCP 工具面描述瘦身与轻自举（2026-12-24）

- 默认 `core` 工具描述总字节：**12,207 → 4,748 bytes（-61.1%）**，由单测 `TestCoreToolDescriptionsStayWithinTokenBudget` 硬性守卫（≤ 6,000 bytes）。
- `conversation_manage` 描述：**10,776 → 546 bytes（-94.9%）**（单测守卫 ≤ 1,200 bytes）。
- `agent_bootstrap_get` 默认返回轻量 manifest（不含规则/技能正文与 MCP config），按需传 `include_content=true` 或读 `content_uri`。

## 5. 复现命令（需本地 ParadeDB PG18）

```powershell
cd engine
$env:AXIQRA_LIVE_DB_TEST='1'
$env:DATABASE_MIGRATOR_URL='postgres://axiqra_migrator:axiqra_dev_pass@127.0.0.1:5432/axiqra?sslmode=disable'
$env:DATABASE_APP_URL='postgres://axiqra_app:axiqra_app_dev@127.0.0.1:5432/axiqra?sslmode=disable'
$env:DATABASE_WORKER_URL='postgres://axiqra_worker:axiqra_worker_dev@127.0.0.1:5432/axiqra?sslmode=disable'
go test ./internal/mcp -run TestConversationReadTokenSavingsLive -v -count=1
go test ./internal/httpapi -run "TestConversation(Perf|Stress)Live" -v -count=1 -timeout 180s
```

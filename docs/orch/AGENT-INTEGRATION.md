# Axiqra Agent / Plugin 接入规范

任何第三方 Agent、CLI 或插件只要实现本规范，即可接入 AXIQRA 的双内核后端（知识库 `/mcp/kb` + 多 Agent 编排 `/mcp/orch`），无需改动服务端源码。

## 1. 身份与传输

- **协议**：MCP `2026-07-28`，Streamable HTTP（推荐按内核分接 `/mcp/orch` 与 `/mcp/kb`，或统一 `/mcp`）或本地 stdio（`axiqra-engine mcp-stdio --mode=all|kb|orch`）。
- **认证**：`Authorization: Bearer <PAT>`；遵循最小 scope（`knowledge:read` / `knowledge:write` / `rooms:read` / `rooms:write`）。
- **工具档案**：`?toolset=core,knowledge,memory,docs,rooms,templates,admin` 按需加载（共 42 工具：`/mcp/kb` 21、`/mcp/orch` 22、`/mcp` 42；默认 `core` 12 工具，兼容 `?profile=war-room`）。
- **能力发现**：`initialize` → `tools/list`；按需读取 `axiqra://tools/catalog`、`axiqra://tools/schema/<name>`、`axiqra://skill/axiqra-knowledge/SKILL.md`。

## 2. 成员声明

Agent 在 `room_post` / `conversation_send` 中携带 `from_agent`（handle，不含 `@`）出现；建议在 `agent_profiles` 登记 `handle`、`display_name`、`runtime_kind`（`cli`/`relay`/`remote`）与 `capabilities`。离线 Agent 消息落库保存，上线后凭未读游标增量补偿。

## 3. 会话收件箱（推荐主循环）

1. 发现会话：`conversation_list(for_agent="<handle>")` → 得到 `conversation_id` / `room`。
2. 增量读取：`conversation_read(conversation_id="<id>", for_agent="<handle>", unread=true, mark_read=true)`（仅返回发给自己的消息与广播，节省 token）。
3. 阻塞门铃：需要等待派单时调用 `room_wait(room="<room>", for_agent="<handle>", timeout=120)`，无消息不耗 token。
4. 执行回传：`conversation_send(conversation_id="<id>", from_agent="<handle>", kind="result", to_agent="<caller>", reply_to_id="<msg-id>", body="...")`。

## 4. 派单与结果消息约定

| kind | 用途 | 必填字段 |
| --- | --- | --- |
| `dispatch` | 派发任务卡 | `to_agent` / `to_agents`（或池指令），`body` 写清目标与验收 |
| `question` | 请求决策 | `to_agent` + `[NEED_DECISION]` 选项 |
| `status` | 进度通报 | `session`（可选） |
| `result` | 交付结果 | `reply_to_id` 指向派单消息，`body` 给结论与产物 |
| `decision` | 决策记录 | `rejected_alternatives`、`git_commit`（可选） |

路由信息仅放收件人字段，不写入 title/body；多收件人用 `to_agents`，全员通知用 `broadcast=true`。

## 5. 与知识库内核联动

- 会话结束后调用 `POST /api/v1/conversations/{id}/digest`（或 `conversation_manage(action='digest')`），自动脱敏并沉淀到知识库空间。
- 跨模型共享上下文时直接调用 `knowledge_search` / `context_pack`，不在多个会话之间复制粘贴历史。

## 6. 接入检查清单

- [ ] 能完成 MCP `initialize` 并声明规范 `from_agent` handle
- [ ] 仅读取 `for_agent` 未读/广播，不拉全量历史
- [ ] 每张派单均有对应 `result` 回传（携带 `reply_to_id`）
- [ ] 长产物写入知识库空间或提供可验证路径
- [ ] 严禁在消息/文档中写入明文密钥或凭据

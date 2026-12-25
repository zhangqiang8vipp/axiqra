# Agent 项目自举、自动留痕与 Curator 总结

本篇说明本地 Agent 的零起步接入流程：四层规则/技能/MCP 自举、本地 `.ai` 与云端 Tier-2 双写留痕、以及由 Curator 统一生成的日/周/月总结。

## 1. 云端四层配置入口

云端配置直接以保留 slug 的知识库文档存储（内容为 JSON，支持 ```` ```json ```` 围栏）：

- **全局基线（最低）**：`axiqra-bootstrap-global`（scope `axiqra` / `global`）
- **组织内部**：`axiqra-bootstrap-org`（scope `org`）
- **项目级**：项目空间中的 `axiqra-bootstrap-project`（scope `project`）
- **个人级（最高）**：`axiqra-bootstrap-personal`，或按 Agent 私有 `axiqra-bootstrap-agent-<agent>`（scope `personal`）

优先级固定为：**个人 > 项目 > 组织内部 > AXIQRA 全局**。

发布命令示例：

```powershell
axiqra bootstrap-publish --scope axiqra --file .\axiqra-global.json
axiqra bootstrap-publish --scope org --file .\axiqra-org.json
axiqra bootstrap-publish --scope project --room my-project --file .\axiqra-project.json
axiqra bootstrap-publish --scope personal --file .\axiqra-personal.json
```

### MCP 按需加载接口

- `agent_bootstrap_get(room, agent, project_space_id?, include_layers?, include_content?)`：默认返回轻量 manifest（`key/version/description/source/hash` 与 `content_uri`），安装时传 `include_content=true` 拉取正文与 MCP config。
- `axiqra://bootstrap/current?room=&agent=&project_space_id=`：同上，附加 `layers`。
- `axiqra://skill/<key>/SKILL.md?room=&agent=`：按需读取单条生效技能正文。

安装目录映射（`claude* → .claude`、`codex → .codex`、`cursor → .cursor`、其他 → `.<agent>`）：
- 技能：`<agent_dir>/skills/<key>/SKILL.md`
- 规则：`<agent_dir>/rules/<key>.md`
- MCP：`<agent_dir>/axiqra/mcp.json`（Claude 系列同时合并到 `.mcp.json`）

## 2. 自动留痕（本地 + 云端同内容双写）

Relay 任务完成后自动调用 `axiqra_agent_journal.record_agent_work()`：

- 本地：`.ai/daily/<日期>-<时间>-<agent>-<主题>-<hash>.md`
- 云端：Tier-2 空间下的 `raw-YYYY-MM-DD-<agent>`
- 自动脱敏 `Bearer` / `sk-*` / `ghp_*` / `xox*` / `AKIA*` / `token=...` 等凭据。

## 3. Curator 日 / 周 / 月总结

触发方式：
- 带 `batch_id` 与期望成员列表的派工完成后自动触发；
- `axiqra curator-watch --dir . --room <room> --once`；
- `axiqra curator-summary daily|weekly|monthly --dir . --room <room>`。

分层汇总规则：
1. `daily` 只读当日各 Agent 原始记录；`weekly` 只读 `daily`；`monthly` 只读 `weekly`。
2. 镜像写入本地 `.ai/{daily,weekly,monthly}/` 与云端 Tier-2 文档。
3. 基于 `.ai/.curator-state.json` 的输入 hash 去重缓存，未变化不重复调用模型/CLI。

## 4. 单元测试

```bash
cd engine/scripts
uv run --no-project python -m unittest test_axiqra_agent_flow -v
uv run --no-project python -m unittest discover -p "test_*.py"
```

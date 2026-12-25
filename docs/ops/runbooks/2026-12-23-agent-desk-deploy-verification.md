# Agent 台生产部署与验证 Runbook

适用范围：`axiqra-engine`（arm64 生产）、Web 站点 Worker `axiqra-blog`、本机桌面端 `axiqra-node`。

## 1. 生产环境速查

| 组件 | 位置 / 地址 |
| --- | --- |
| 生产主机 | `opc@161.153.118.138`（`/opt/axiqra`，无 git，部署靠上传二进制/镜像重建） |
| 容器 | `axiqra-engine`、`axiqra-paradedb`、`axiqra-embedding`、`axiqra-migrator`、`axiqra-caddy`、`axiqra-cloudflared` |
| 引擎 API | `https://mcp.axiqra.com/api/v1` |
| 站点代理 | `https://axiqra.com/api/engine/api/v1` |
| MCP | `https://mcp.axiqra.com/mcp?toolset=rooms` |
| SSE | `GET https://mcp.axiqra.com/api/v1/events/stream?access_token=<PAT>` |

## 2. 引擎发布步骤（无新迁移）

1. 在 `E:\ProjectMyNew\axiqra\engine` 交叉编译：
   `$env:GOOS='linux'; $env:GOARCH='arm64'; $env:CGO_ENABLED='0'; go build -o $env:TEMP\axiqra-engine ./cmd/axiqra-engine`
2. 上传到生产：`scp $env:TEMP\axiqra-engine opc@161.153.118.138:/opt/axiqra/axiqra-engine.new`
3. 远端（PowerShell 用 base64 包装 bash 脚本）：
   - `cp axiqra-engine axiqra-engine.bak-<tag>`
   - `mv axiqra-engine.new axiqra-engine && chmod +x axiqra-engine`
   - `docker compose --env-file .env.prod -f docker-compose.oracle.yml build engine migrator`
   - `docker compose --env-file .env.prod -f docker-compose.oracle.yml up -d --force-recreate engine`
4. 健康检查：`docker ps --filter name=axiqra-engine` 显示 `healthy`；`GET /api/v1/features`（带 admin PAT）返回六项 flag。

> 如带新迁移：先单独执行 `docker compose --env-file .env.prod -f docker-compose.oracle.yml run --rm migrator`，确认成功后**另起一次调用**执行 `up -d --force-recreate engine`（同一脚本里 run 后有时不会继续 up）。
> 所有新表迁移必须包含 RLS 策略与 `GRANT ... TO axiqra_app, axiqra_worker`，否则运行时 500。

## 3. 站点发布步骤

```powershell
cd E:\ProjectMyNew\axiqra\site
npm run typecheck
npm run build
npx wrangler deploy --config wrangler.production.jsonc
```

确认输出 `Current Version ID`，并访问 `https://axiqra.com/` 与 `https://axiqra.com/studio?view=chat&demo=1` 验证首页与 Agent 台可用。

## 4. 桌面端发布步骤

```powershell
node --check E:\ProjectMyNew\axiqra\desktop\ui\app.js
cd E:\ProjectMyNew\axiqra\desktop\src-tauri
cargo build --release --offline
Get-Process axiqra-node -ErrorAction SilentlyContinue | Stop-Process -Force
Start-Process E:\ProjectMyNew\axiqra\desktop\src-tauri\target\release\axiqra-node.exe
```

桌面端配置位于 `C:\Users\zhang\.axiqra\config.json`（MCP 地址、PAT、节点名、项目映射）。UI 资源通过 `frontendDist: "../ui"` 嵌入二进制，改动 `ui/` 或 `main.rs` 均需重新构建。

## 5. 发布后验证清单

- [ ] `go test ./...` 全绿；涉及会话/附件改动运行对应 live 测试（需 `AXIQRA_LIVE_DB_TEST=1` 与本地 `DATABASE_*_URL`）。
- [ ] `GET /api/v1/features` 返回六项 flag 符合预期。
- [ ] 生产 MCP `POST /mcp?toolset=rooms` `tools/list` 返回 `conversation_task`（`conv_tasks` 开启时）。
- [ ] SSE 连接建立并收到 `connected` 事件。
- [ ] 生产 `GET /api/v1/blobs/<随机uuid>` 未鉴权返回 401；已发布文章内图片仍可访问。
- [ ] Web 首页、Agent 台（`/studio?view=chat`，桌面与 ≤640px 窄屏）加载正常。
- [ ] 桌面端 `axiqra-node` 进程存活，窗口可打开并正常拉取会话。

## 6. 回滚

- 引擎/迁移回滚详见 `docs/runbooks/2026-12-23-migration-rollback-drill.md`。
- 引擎二进制回滚：远端 `cp axiqra-engine.bak-<tag> axiqra-engine && chmod +x axiqra-engine`，重新 `build engine migrator` 与 `up -d --force-recreate engine`。
- 站点回滚：`npx wrangler deployments list --config wrangler.production.jsonc` 查看历史版本后回滚到上一版本。
- 桌面端回滚：重新构建上一提交的 `ui/` 并重启 `axiqra-node`。
## 7. 双端真实登录态走查（WebView2 CDP）

- Web：headless Chrome 通过 CDP `Network.setCookie` 写入 `axiqra_session=<PAT>`（域 `axiqra.com`，HttpOnly/Secure/Lax），访问 `https://axiqra.com/studio?view=chat` 即真实登录态；不要用 `demo=1` 冒充。
- 桌面端：Tauri release 未开 devtools，但 WebView2 读取 `WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS`。结束现有 `axiqra-node.exe` 后带 `--remote-debugging-port=9311 --remote-allow-origins=*` 启动（仅该次启动生效），`http://127.0.0.1:9311/json/list` 可取到 `http://tauri.localhost/` 页面，用 CDP `Runtime.evaluate` + `Page.captureScreenshot` 驱动与截图；走查完务必去掉该环境变量正常重启并确认 9311 关闭。
- 走查数据：用用户 PAT 调生产 API 建临时群聊/单聊（`room` 为会话 UUID，不会被 relay 轮询），结束后按会话 ID 物理删除 `agent_room_messages`、`agent_room_read_state`、`agent_conversations`（成员/事件/邀请级联），不要把临时会话留在生产。
- 示例报告与脚本思路见 `docs/reviews/2026-12-23-agent-desk-real-login-walkthrough.md`。

# 迁移回滚演练与发布检查（2026-12-23）

## 范围

以会话功能最近的迁移 `0021_conversation_soft_delete.sql` 为样本，在本地临时库 `axiqra_drill` 演练「备份 → 恢复 → 回滚 → 再迁移」，不触碰生产数据。

## 演练步骤（已在本地执行）

1. 备份本地 `axiqra` 库：
   `docker exec axiqra-paradedb pg_dump -U axiqra_migrator -d axiqra -Fc -f /tmp/axiqra-drill.dump`
2. 建临时库并恢复：`CREATE DATABASE axiqra_drill OWNER axiqra_migrator`，`pg_restore -U axiqra_migrator -d axiqra_drill --no-owner /tmp/axiqra-drill.dump`。
   恢复后 `schema_migrations` 共 21 条（截至 `0021`）。
3. 按 `0021` 头部注释回滚：
   ```sql
   DROP INDEX IF EXISTS idx_agent_conversations_active;
   ALTER TABLE agent_conversations DROP COLUMN IF EXISTS deleted_at;
   DELETE FROM schema_migrations WHERE version = '0021_conversation_soft_delete.sql';
   ```
   校验：`schema_migrations` 中 `0021` 为 0 条，`deleted_at` 列不存在。
4. 再迁移（`DATABASE_*_URL` 指向 `axiqra_drill`）：
   `go run ./cmd/axiqra-engine migrate`
   输出 `applied migration 0021_conversation_soft_delete.sql` 与 `migrations completed successfully`。
5. 校验：`schema_migrations` 中 `0021` 恢复为 1 条，`deleted_at` 列与 `idx_agent_conversations_active` 索引均存在。
6. 清理：删除临时库 `axiqra_drill` 与容器内 `/tmp/axiqra-drill.dump`。

## 生产发布前检查清单

- 生产 `schema_migrations` 最新三条：`0021_conversation_soft_delete.sql`、`0020_conversation_message_search.sql`、`0019_conversation_messages.sql`（已核对）。
- 发布引擎前先 `pg_dump` 备份到 `/opt/axiqra/backups/`；迁移由 `axiqra-migrator` 执行，日志确认 `applied migration` 与 `migrations completed successfully`。
- 回滚顺序：先回退引擎镜像/二进制（保留 `.bak-*` 备份），再按迁移文件头部的 Rollback 注释处理 schema，并删除对应 `schema_migrations` 记录，最后重启容器并核对 `docker ps` 为 healthy。
- 涉及删除列的回滚会丢失该列数据（如 `0021.deleted_at`），仅在确认不需要软删除审计状态时执行；优先用 feature flag 关闭入口，而不是回滚 schema。
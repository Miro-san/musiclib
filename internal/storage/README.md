# internal/storage

MusicLib 的持久化层：SQLite 作为未来唯一收藏账本。

- 只通过这里读写收藏状态，外部系统不持有"真相"。
- 驱动：`modernc.org/sqlite` v1.64.0（纯 Go，无 CGo；Owner 已批准）。
- DEV-004 最小切片：`Open`（建库/连接 PRAGMA）、`Migrate`
  （embed.FS 前向迁移、SHA-256 校验、单事务回滚、版本兼容检查）与
  `migrations/001_initial.sql`（DEV-003 §3 已批准 P0 DDL）。
- DEV-005（A 部分）新增：
  - `Backup` / `BackupFileName`：`VACUUM INTO` 在线一致性备份，目标必须为
    调用方显式传入且不存在的新路径；快照先写入同目录随机临时路径，完成
    只读验证（integrity_check、schema 定义、schema_version、逐表行数/全量
    内容）后以 `os.Link` 原子发布到目标（已存在则 `EEXIST` →
    `ErrBackupTargetExists`，并发抢占仅一个成功）；任一失败清理临时文件及
    伴随文件，最终路径不出现未验证内容；返回路径、版本、SHA-256、大小。
  - `MigrateWithBackup`：显式备份路径的 fail-closed 迁移入口；有待迁移时
    先备份并验证成功才迁移，备份失败不执行任何迁移；无待迁移为 no-op。
  - `Migrate` / `MigrateWithBackup` 的待迁移批次在单个 `BEGIN IMMEDIATE`
    事务中原子提交（锁内重读已应用版本），任一步失败整体回滚，库严格回到
    迁移前版本（不会出现 002 成功、003 失败的 v2 中间态）。
  - `Restore`：从一致性备份恢复到**新路径**（绝不覆盖已存在目标），只读
    全面验证（打开、integrity_check、版本区间、schema 与逐表数据一致），
    任一步失败返回明确错误且不宣称目标可用。
  - `RunIdempotent`：§4.7 幂等事务助手（scope/key/request_hash＋写入回调，
    初查重放/CONFLICT、`BEGIN IMMEDIATE` 锁内复查、业务行与幂等行同事务）。
- 未实现（待 Owner 批准 D1–D4）：默认备份目录、保留/清理/自动删除、原地
  覆盖恢复、SHA-256 sidecar 落盘。业务服务、CLI、adapters 不在本层当前
  实现范围内。

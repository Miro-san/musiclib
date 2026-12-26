# internal/storage

MusicLib 的持久化层：SQLite 作为未来唯一收藏账本。

- 只通过这里读写收藏状态，外部系统不持有"真相"。
- 驱动：`modernc.org/sqlite` v1.64.0（纯 Go，无 CGo；Owner 已批准）。
- DEV-004 最小切片：`Open`（建库/连接 PRAGMA）、`Migrate`
  （embed.FS 前向迁移、SHA-256 校验、单事务回滚、版本兼容检查）与
  `migrations/001_initial.sql`（DEV-003 §3 已批准 P0 DDL）。
- DEV-005（A 部分）新增：
  - `Backup` / `BackupFileName`：`VACUUM INTO` 在线一致性备份，目标必须为
    调用方显式传入且不存在的新路径；快照写入 `os.MkdirTemp` 在目标父目录
    创建的私有 0700 临时目录（`mkdir` 原子保证归属），完成只读验证
    （integrity_check、schema 定义、schema_version、逐表行数/全量内容）后
    以 `os.Link` 原子发布到目标（已存在则 `EEXIST` → `ErrBackupTargetExists`，
    并发抢占仅一个成功；其他 link 错误直接失败，不降级覆盖）；失败清理
    私有临时目录并把清理错误并入返回错误，发布成功后清理失败通过
    `BackupInfo.CleanupError` 报告（备份本身有效）；返回路径、版本、SHA-256、
    大小。部署要求目标文件系统支持硬链接。
  - `MigrateWithBackup`：显式备份路径的 fail-closed 迁移入口；有待迁移时
    先备份并验证成功才迁移，备份失败不执行任何迁移；无待迁移为 no-op。
  - `Migrate` / `MigrateWithBackup` 的待迁移批次在单个 `BEGIN IMMEDIATE`
    事务中原子提交（锁内重读已应用版本）：COMMIT 前任一步失败整体回滚，
    库严格回到迁移前版本；ROLLBACK 自身失败时丢弃该连接并在错误中说明；
    COMMIT 返回错误时不假设结果——丢弃连接、重新读取已应用集合核实
    （到目标→成功，迁移前→注明已核实的错误，无法判定→
    `ErrMigrationOutcomeUnknown`）。
  - `Restore`：从一致性备份恢复到**新路径**（绝不覆盖已存在目标），只读
    全面验证（打开、integrity_check、版本区间、schema 与逐表数据一致），
    任一步失败返回明确错误且不宣称目标可用。
  - `RunIdempotent`：§4.7 幂等事务助手（scope/key/request_hash＋写入回调，
    初查重放/CONFLICT、`BEGIN IMMEDIATE` 锁内复查、业务行与幂等行同事务）。
- DEV-005a（默认目录接线）新增：
  - `OpenWithBackup(ctx, dbPath)`：有 pending 时先在 `<db目录>/backups/`
    生成 `BackupFileName(迁移前版本, UTC 时间)` 快照并验证成功后才迁移
    （复用 `MigrateWithBackup`）；无 pending 为 no-op 不建备份。
  - `DefaultBackupDir(dbPath)`：默认备份目录 `<db目录>/backups`；**不自动
    创建**（缺失/非目录 fail-closed 报错），部署前需预先创建。同秒文件名
    冲突等待下一秒重试（最多 3 次、尊重 ctx 取消），已有备份永不覆盖。
  - 保留 `Open` 原有语义不变；不新增 CLI 恢复命令（恢复验证见 `Restore` 测试）。
- R-002 新增只读目录查询：`NewCatalog(db)`（`internal/storage/catalog_read.go`）只发 SELECT，
  供提案阶段只读查找已有 artists（canonical_name / 别名 + display_preferences.display_name）
  与 releases（标题 + release_artists.artist_id）；不写任何表。`identity_decisions`
  故意不查询：P0 中它只记录 external_identities（provider+external_id）的
  link/supersede/conflict_resolve 审计；第一阶段不联网、无外部身份，因此无内容可读。
- R-003a 新增只读打开：`OpenReadOnly(ctx, path)`（`mode=ro&immutable=1`；只接受无 `-wal`/`-shm` 伴随文件的干净目录库，不创建/不迁移/不修改任何文件；缺失或存在 WAL 伴随文件时报错并提示正常关闭写入程序）。
- 未实现（待 Owner 批准）：备份保留/清理/自动删除、原地覆盖恢复、
  SHA-256 sidecar 落盘。业务服务、CLI、adapters 不在本层当前实现范围内。

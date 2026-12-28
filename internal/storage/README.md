# internal/storage

MusicLib 的持久化层：SQLite 是唯一权威收藏账本。

- 驱动：`modernc.org/sqlite` v1.64.0（纯 Go，无 CGo）。
- 分层边界见 [docs/ARCHITECTURE.md](../../docs/ARCHITECTURE.md)；内核实体与不变量见 [docs/CORE.md](../../docs/CORE.md)。
- 只通过本层读写账本；业务规则裁决留在 `internal/core`。

## 当前能力

- **打开与关闭**：
  - `Open`：建库并设置连接 PRAGMA（WAL、外键、`busy_timeout` 等）。
  - `OpenWithBackup(ctx, dbPath)`：有待执行迁移时，先在 `<db目录>/backups/`（`DefaultBackupDir`，**不自动创建**，缺失 fail-closed）生成并验证快照，再执行迁移；无待迁移为 no-op。同秒命名冲突等待下一秒重试（最多 3 次，尊重 ctx 取消），不覆盖已有备份。
  - `OpenNoMigrate(ctx, path)`：校验 checksum 与 schema 兼容性但不执行任何待迁移；发现待迁移时返回 `ErrSchemaUpgradeRequired`。普通 CLI 命令统一通过此入口打开账本，只有 `init` 可以执行迁移。
  - `OpenForBackup(ctx, path)`：供 `musiclib backup` 使用（P3-20）。校验 checksum，拒绝空库（`schema_version < 1`）与比程序更新的 schema，允许旧版本已识别账本直接备份且不升级原库。
  - `OpenReadOnly(ctx, path)`：以 `mode=ro&immutable=1` 只读打开；仅接受无 `-wal`/`-shm` 伴随文件的干净库，不创建、不迁移、不修改。
- **迁移（forward-only）**：
  - `Migrate` / `MigrateWithBackup`：基于 `embed.FS` 加载 `migrations/NNN_*.sql`，按序应用、SHA-256 checksum 校验、单 `BEGIN IMMEDIATE` 事务原子提交；未知提交结果 fail-closed（丢弃连接后重读核实，无法判定则返回 `ErrMigrationOutcomeUnknown`）。
  - 当前 schema：`migrations/001_initial.sql` + `002_ledger_decisions.sql` + `003_core_k6.sql` + `004_asset_tables.sql`（**v4**：18 表、23 显式索引、25 触发器；`LatestSchemaVersion = 4`）。
- **内核账本读写**：
  - `NewLedgerStore(db)`（`ledger.go`）：基于 `RunIdempotent` 的事务读写（音乐人及修订、别名、显示偏好+历史、发行版本+署名及修订审计、版次确认、收藏认领、非身份字段更新、软撤销审计、来源证据、外部身份映射），以及带关键词检索和 cursor 分页的只读查询。
- **备份与恢复**：
  - `Backup` / `BackupFileName`：`VACUUM INTO` 生成在线一致性快照到私有临时目录，只读全量验证（integrity_check、schema 定义、版本、逐表行数与内容）后通过 `os.Link` 原子发布到不存在的新路径（绝不覆盖；目标文件系统需支持硬链接）。
  - `Restore`：从一致性备份恢复到不存在的新路径并做全面只读校验，任一步失败报错且不宣称可用。
- **幂等事务**：
  - `RunIdempotent`：按 scope/key/`request_hash` 去重，重放返回原结果、冲突报 `CONFLICT`，锁内复查，业务写入与幂等记录同事务。
- **B2 资产分支存储**：
  - `NewAssetStore(db)`（`asset.go`）：`asset_storage_locations`、`asset_digital_copies`、`asset_file_sets`、`asset_files`、`asset_verify_logs` 的幂等事务读写与快照加载；绝不写入内核表。
- **只读目录查询**：
  - `NewCatalog(db)`：仅发 `SELECT`，供识别阶段查询已有 `artists`（含别名与 `display_preferences`）与 `releases`；`identity_decisions` 仅记录外部身份裁决，当前不查询。

## 尚未实现

- 备份保留/清理策略、原地覆盖恢复、SHA-256 sidecar 落盘。

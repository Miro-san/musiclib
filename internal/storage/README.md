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
  - 当前 schema：`migrations/001_initial.sql` + `002_ledger_decisions.sql` + `003_core_k6.sql` + `004_asset_tables.sql` + `005_gallery_tables.sql` + `006_gallery_lyric_translations.sql` + `007_classical_gallery.sql` + `008_gallery_search_fts.sql`（**v8**：28 业务表 + 6 FTS5 表 = 34 表、34 显式索引、25 触发器；`LatestSchemaVersion = 8`）。
  - 迁移历史严格连续前缀校验：`planMigrations` 要求 `schema_migrations` 为内嵌迁移的严格连续前缀且名称与 SHA-256 checksum 完全一致，缺号断档（如缺 `004` 却有 `005`）一律返回 `ErrMigrationHistoryCorrupt`，不会被误判为普通待升级。
- **内核账本读写**：
  - `NewLedgerStore(db)`（`ledger.go`）：基于 `RunIdempotent` 的事务读写（音乐人及修订、别名、显示偏好+历史、发行版本+署名及修订审计、版次确认、收藏认领、非身份字段更新、软撤销审计、来源证据、外部身份映射），以及带关键词检索和 cursor 分页的只读查询。
- **备份与恢复**：
  - `Backup` / `BackupFileName`：`VACUUM INTO` 生成在线一致性快照到私有临时目录，只读全量验证（`integrity_check`、`foreign_key_check`、schema 定义、版本、逐表行数与内容，以及 v1～v7 连续迁移前缀/checksum/必要表校验）后通过 `os.Link` 原子发布到不存在的新路径（绝不覆盖；目标文件系统需支持硬链接）。
  - `Restore`：采用**暂存后发布**（在目标目录创建私有 `.musiclib-restore-*` 临时目录 → 复制并只读完成全套校验 → 校验通过后 `os.Link` 无覆盖发布到目标路径）；任一步失败只清理本次临时目录，绝不占用目标文件名，也绝不覆盖/删除目标路径已有文件。除 `integrity_check`、版本范围及源/目标全量比对外，必检：`PRAGMA foreign_key_check`、严格连续 `schema_migrations` 前缀与 SHA-256 checksum、按声明 `schema_version` 核对所有必要表存在。合法 v4/v5/v6/v7 备份可正常恢复并经 `OpenWithBackup` 显式升级至 v8。
  - **备份边界（SQLite 快照 vs 外部封面/音频目录）**：`Backup` 与 `Restore` 仅快照单个 SQLite 数据库文件（含内核账本、`asset_*` 元数据、`gallery_*` 目录/用户状态/歌词文本缓存），**不包含**外部音频文件目录及外部封面/艺人头图目录（`CoverDir`），外部媒体与图片资产需单独备份或重建。
- **幂等事务**：
  - `RunIdempotent`：按 scope/key/`request_hash` 去重，重放返回原结果、冲突报 `CONFLICT`，锁内复查，业务写入与幂等记录同事务。
- **B2 资产分支存储**：
  - `NewAssetStore(db)`（`asset.go`）：`asset_storage_locations`、`asset_digital_copies`、`asset_file_sets`、`asset_files`、`asset_verify_logs` 的幂等事务读写与快照加载；绝不写入内核表。
- **B3 / Gallery 分支存储**：
  - `NewGalleryStore(db)`（`gallery.go` / `gallery_search.go`）：管理 `gallery_*` 分支表与 `gallery_search_fts` FTS5 全库搜索索引（`RebuildSearchIndex` / `SearchGalleryFTS`，仅索引活跃收藏项；支持 `trigram` 与 1–2 字中文短词 `LIKE` 兜底；`ApplyClassicalSeed` 同事务原子重建）。持久目录/用户状态与可重建缓存分离：`UpsertTrackLyrics` 保护 `source = 'manual'` 手工歌词不被非手工源覆写，`ClearCachedTrackLyrics` 排除手工歌词；`UpsertTrackLyricTranslation` 保护 `provider = 'manual'` 译文不被自动翻译源覆写，`ClearCachedTrackLyricTranslations` 排除手工译文；`gallery_release_profiles` 解耦为 `SetReleaseRepertoire`（仅改馆别）与 `UpsertReleaseArchiveCache` / `ClearReleaseArchiveCache`（可选指针 patch，不覆写已有 `repertoire`，清缓存仅置空外源列不删行）；`UpsertReleaseClassicalProfileWithNotes` 维护古典扩展列（`edition_note` / `review_badges_json`）；`EnsureAlbumDefaultRecording` 在单 `BEGIN IMMEDIATE` 写事务内检查/创建且录音年份保持 `NULL`。绝不写入内核表。
- **只读目录查询**：
  - `NewCatalog(db)`：仅发 `SELECT`，供识别阶段查询已有 `artists`（含别名与 `display_preferences`）与 `releases`；`identity_decisions` 仅记录外部身份裁决，当前不查询。

## 尚未实现

- 备份保留/清理策略、原地覆盖恢复、SHA-256 sidecar 落盘。

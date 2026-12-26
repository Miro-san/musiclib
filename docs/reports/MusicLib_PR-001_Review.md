# MusicLib PR #1（DEV-005）复审修复交接材料

- **任务**：MusicLib DEV-005 PR #1，复审修复（P1-1 备份原子发布 / P1-2 迁移整批原子提交）
- **日期**：2026-12-26
- **依据**：Miro Yang 11:43 邮件《MusicLib PR #1｜DEV-005 代码评审修改意见与后续交付格式》（Changes Requested）与 12:02 邮件《MusicLib PR #1｜DEV-005 修复批准及 Markdown 交接要求》（批准两项修复方案）
- **仓库 / 分支**：`github.com/Miro-san/musiclib`（private），分支 `dev/DEV-005`
- **PR**：#1 — https://github.com/Miro-san/musiclib/pull/1 （OPEN，未合并，不自动合并）
- **提交**：
  - 评审基线（`main`）：`c96f5ef19d48e541372f518322eae6b109df12d8`
  - 修复前 `dev/DEV-005` 头：`03e078a628018b377af5fc390ca30c29e6d5cc3a`
  - **本次修复 commit**：`6286a3d72c609efa3c479d35acb938d07e5a65e6`
  - **交接文档 commit / 分支新头**：本文件所在提交（见回复邮件与 PR 最新提交）
- **Diff 范围**：
  - 本次修复增量（代码+测试）：`git diff 03e078a628018b377af5fc390ca30c29e6d5cc3a..6286a3d72c609efa3c479d35acb938d07e5a65e6`（6 files，+662/−73）
  - 完整 PR 范围（自评审基线）：`git diff c96f5ef..dev/DEV-005`
- **状态**：DEV-005 保持 Awaiting Owner/Copilot Review；DEV-005a、DEV-006 未启动；PR #1 未合并

## 1. 修改说明

### 1.1 P1-1 备份目标覆盖竞态（`internal/storage/backup.go`）

**问题**：原实现先 `os.Lstat` 检查目标、再直接 `VACUUM INTO destPath`，存在 TOCTOU 窗口；SQLite 自身的"目标必须不存在"检查不能作为竞态保护（0 字节文件、符号链接、并发抢占均不可靠）。

**修复（已批准的"先验证临时文件，再通过 os.Link 原子发布"）**：

1. **写入临时路径**：`VACUUM INTO ?` 只写同目录随机临时路径 `destPath + ".tmp-" + hex(crypto/rand 8 bytes)`，不触碰最终路径；生成后先确认该名字不存在（清理时不会误删非本次创建的文件）。
2. **完整验证**：临时快照做与原先完全相同的只读全量验证——`openReadOnly`（`mode=ro`）真实打开 → `PRAGMA integrity_check` → `schema_version` → `sqlite_master` 非内部对象逐项比对 → 逐表全行规范化编码排序 SHA-256 与行数比对；并计算文件 SHA-256 与大小。
3. **原子发布**：`os.Link(tempPath, destPath)`。`link(2)` 在目标已存在时必定 `EEXIST`：覆盖普通文件、0 字节空文件、悬空符号链接、指向已有文件的符号链接、目录；并发抢占时内核只允许一个调用者成功。`EEXIST` → `ErrBackupTargetExists`；其他错误（例如文件系统不支持硬链接）原样包装返回，不退化为覆盖。
4. **清理**：发布成功后删除临时名；验证失败、发布失败、链接冲突统一调用 `removeBackupArtifacts` 清理临时文件及其 `-journal/-wal/-shm` 伴随文件。因此最终路径永远不会出现未验证内容，失败也不会留下会被误认为有效的备份。
5. **预检降级**：`os.Lstat` 预检保留为快速失败（不改变 `ErrBackupTargetExists` 外部表现），不再承担保护职责。`VACUUM INTO` 失败时直接返回 VACUUM 错误（不再因目标路径出现而掩盖真实错误）。

**SQLite 写入路径与独占机制如何配合**：SQLite 只负责把快照写入临时路径；最终路径的独占性完全由 `link(2)` 的原子 `EEXIST` 语义提供，不再依赖 SQLite 的已存在检查。

**边界**：`os.Link` 需要与临时文件同一文件系统（临时文件位于 destPath 同目录，满足）；不支持硬链接的文件系统会明确报错，不会退化为覆盖。

**测试缝（仅测试用，生产代码保持 nil）**：`backupPublishHook`（验证后、发布前注入失败）、`verifyBackupAgainstSourceFunc`（注入验证失败）。

### 1.2 P1-2 多阶段迁移失败语义（`internal/storage/migrate.go`、`migrate_backup.go`）

**问题**：原 `applyPending` 逐迁移提交；待迁移 002、003 时，002 成功、003 失败会让库停在 v2，而非迁移前 v1（`migrate_backup.go` 原注释"失败即回到迁移前状态"对多迁移不成立）。

**修复（已批准方案 A：整批原子提交）**：

- `applyPending(ctx, db, fsys)`：先做一次只读 `planMigrations` 校验并判断是否无待迁移——无待迁移直接返回（`Open`/`Migrate` 的常规 no-op 路径不获取写锁）；有待迁移时在专用 `*sql.Conn` 上 `BEGIN IMMEDIATE`，**锁内重新 `planMigrations`**（`planMigrations`/`readApplied`/`schemaMigrationsExists` 改接受 `DBTX` 接口），避免两个并发迁移者基于过期计划重复应用。
- 所有待迁移按版本升序在同一事务中执行 SQL 并插入各自 `schema_migrations` 行，全部成功后一次 `COMMIT`；任一步失败整体 `ROLLBACK`（包含 DDL），`COMMIT` 失败也走回滚并合并错误。
- **不变量**：`Migrate` / `MigrateWithBackup` 返回错误时，库版本、`schema_migrations` 行与数据严格等于本次迁移前状态——不再存在"002 已提交、003 失败停在 v2"的中间态。备份仍在迁移前完成并验证，备份失败不执行任何迁移的 fail-closed 行为不变；无待迁移 no-op 不创建备份的行为不变。
- `Migrate` 与 `MigrateWithBackup` 共用同一 `applyPending`；旧单迁移事务函数 `applyMigration` 删除。迁移文件内容与校验规则未改。
- 细微语义变化：整批迁移共用一个 `applied_at` 时间戳（原为每个迁移各自时间）。

## 2. 评审后自审修复（独立只读审查发现，无 Blocker）

- `backupTempPath` 在生成随机名后先确认不存在，避免 VACUUM 失败清理时误删非本次创建的同名文件。
- 移除"VACUUM 失败且目标路径存在即映射 `ErrBackupTargetExists`"的旧逻辑，避免掩盖磁盘满等真实错误。
- `applyPending` 增加无待迁移的只读快路径（不取写锁），避免 up-to-date `Open` 在写者持锁时从只读成功退化为 `SQLITE_BUSY`。
- 无待迁移竞态分支改为 `rollback(nil)`，保证 `inTx` 状态与回滚错误处理一致。
- 新增 `TestBackupVerificationFailureCleansUp`（验证失败清理路径）；`TestB4` 增加"回滚后同一 `*sql.DB` 用修正批次成功迁移"断言（证明连接池未被污染）。

## 3. 测试：新增 / 修改，命令与结果

### 3.1 测试清单

- `internal/storage/backup_restore_test.go`
  - `TestBackupRefusesExistingTarget`（扩展）：普通文件、目录、**0 字节文件**（保持 0 字节）、**悬空符号链接**（链接与其指向均不变）、**指向已有文件的符号链接**（受害文件字节不变）；任何目标旁均无 `.tmp-` 残留。
  - `TestBackupConcurrentSameTarget`（新增）：8 个 goroutine barrier 同时起跑备份同一目标 → 恰好 1 成功、7 个 `ErrBackupTargetExists`、0 其他错误；最终文件 SHA/大小等于成功者返回信息；只读打开逐表行数一致；目录仅剩最终备份一个文件。
  - `TestBackupPublishFailureCleansUp`（新增）：在验证后、发布前注入失败 → 错误含注入原因；最终路径不存在；目录无任何残留；源库 integrity ok；清除注入后同目标备份成功。
  - `TestBackupVerificationFailureCleansUp`（新增）：注入验证失败 → `ErrBackupVerificationFailed`；最终路径不存在；无临时残留；源库可用；恢复验证步骤后备份成功。
- `internal/storage/migrate_test.go`
  - `TestMigrationLifecycle` / `failing later migration rolls back the whole pending batch`（按方案 A 改写）：001+002(失败) 在 raw 库上整批回滚 → 无任何表（含 `schema_migrations`）、integrity ok。
  - `TestMigrationLifecycle` / `multiple pending migrations roll back as one batch on later failure`（新增）：v1 库上 002 成功、003 失败 → 仍为 v1，无 002 对象，`assertV1DataUnchanged`。
  - `TestMigrateConcurrentAppliesOnce`（新增）：4 并发 `Migrate` 全成功且 001 只应用一次、12 表原样、integrity ok。
- `internal/storage/migrate_backup_test.go`
  - `TestB4MultiMigrationBatchAtomic`（新增，2 子测试）
    - `002 succeeds then 003 fails: database stays at v1`：错误含备份路径；库仍 v1（`schema_migrations` 仅 1 行、无 version 2/3 行、无 `migration_probe`/`third_step` 表、12 表原样、数据未变、integrity ok）；备份为 v1 快照且可独立 `Restore`；同备份路径重跑 → `ErrBackupTargetExists` 且备份 SHA 不变；修正批次在同一 `*sql.DB` 可成功迁移到 v3。
    - `positive: pending 002 and 003 commit together`：一次提交到 v3，002/003 表与行都在；备份仍为 v1；无待迁移时 no-op 不创建备份。

### 3.2 门禁命令与结果（Leader 本机复跑，2026-12-26）

```
gofmt -l .                                      → 无输出
go vet ./...                                    → 通过
go test ./... -count=1 -v                       → 140 PASS / 0 FAIL（修复前 132，新增 8）
go test ./internal/storage -count=5 -run 'TestBackupConcurrentSameTarget|TestBackupVerificationFailureCleansUp|TestBackupPublishFailureCleansUp|TestB4|TestMigrateConcurrentAppliesOnce'  → ok
go test ./internal/storage -count=10 -run 'TestBackupConcurrentSameTarget|TestMigrateConcurrentAppliesOnce|TestB4' → ok
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build ./... → 成功
CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build ./... → 成功
仓库 .db/.db-wal/.db-shm 检查                    → 0 个
```

- **环境限制（如实说明）**：本机 `CGO_ENABLED=0` 且无 C 编译器（gcc/cc/clang 均无），`go test -race` **无法运行**；并发性质通过 barrier 同时起跑 + `-count=5/-count=10` 多轮重复验证，未使用 race detector。

### 3.3 关键场景原始输出（focused 运行，34 PASS / 0 FAIL）

```
=== RUN   TestBackupCreatesVerifiedSnapshot
--- PASS: TestBackupCreatesVerifiedSnapshot (0.05s)
=== RUN   TestBackupRefusesExistingTarget
--- PASS: TestBackupRefusesExistingTarget (0.02s)
=== RUN   TestBackupConcurrentSameTarget
--- PASS: TestBackupConcurrentSameTarget (0.05s)
=== RUN   TestBackupPublishFailureCleansUp
--- PASS: TestBackupPublishFailureCleansUp (0.03s)
=== RUN   TestBackupVerificationFailureCleansUp
--- PASS: TestBackupVerificationFailureCleansUp (0.03s)
=== RUN   TestRestoreVerifiedCopy
--- PASS: TestRestoreVerifiedCopy (0.03s)
=== RUN   TestT1CrashBeforeCommit
--- PASS: TestT1CrashBeforeCommit (0.03s)
=== RUN   TestT1CrashHelperProcess
--- PASS: TestT1CrashHelperProcess (0.00s)
=== RUN   TestT2ConstraintFailureRollsBack
=== RUN   TestT2ConstraintFailureRollsBack/foreign_key_failure
=== RUN   TestT2ConstraintFailureRollsBack/check_constraint_failure
--- PASS: TestT2ConstraintFailureRollsBack (0.03s)
    --- PASS: TestT2ConstraintFailureRollsBack/foreign_key_failure (0.02s)
    --- PASS: TestT2ConstraintFailureRollsBack/check_constraint_failure (0.02s)
=== RUN   TestT3ConcurrentSameKeySameHash
--- PASS: TestT3ConcurrentSameKeySameHash (0.18s)
=== RUN   TestT4SameKeyDifferentHashConflict
=== RUN   TestT4SameKeyDifferentHashConflict/sequential
=== RUN   TestT4SameKeyDifferentHashConflict/concurrent_different_hashes
--- PASS: TestT4SameKeyDifferentHashConflict (0.16s)
    --- PASS: TestT4SameKeyDifferentHashConflict/sequential (0.02s)
    --- PASS: TestT4SameKeyDifferentHashConflict/concurrent_different_hashes (0.14s)
=== RUN   TestT5CrossRestartReplay
--- PASS: TestT5CrossRestartReplay (0.02s)
=== RUN   TestB1BackupFailureBlocksMigration
=== RUN   TestB1BackupFailureBlocksMigration/existing_backup_target_blocks_all_migrations
=== RUN   TestB1BackupFailureBlocksMigration/missing_backup_directory_blocks_all_migrations
=== RUN   TestB1BackupFailureBlocksMigration/positive:_verified_backup_then_migration_applies
=== RUN   TestB1BackupFailureBlocksMigration/positive:_fresh_database_backs_up_version_0_then_applies_001
--- PASS: TestB1BackupFailureBlocksMigration (0.10s)
    --- PASS: TestB1BackupFailureBlocksMigration/existing_backup_target_blocks_all_migrations (0.02s)
    --- PASS: TestB1BackupFailureBlocksMigration/missing_backup_directory_blocks_all_migrations (0.02s)
    --- PASS: TestB1BackupFailureBlocksMigration/positive:_verified_backup_then_migration_applies (0.04s)
    --- PASS: TestB1BackupFailureBlocksMigration/positive:_fresh_database_backs_up_version_0_then_applies_001 (0.02s)
=== RUN   TestB2MigrationFailureAfterBackup
--- PASS: TestB2MigrationFailureAfterBackup (0.02s)
=== RUN   TestB4MultiMigrationBatchAtomic
=== RUN   TestB4MultiMigrationBatchAtomic/002_succeeds_then_003_fails:_database_stays_at_v1
=== RUN   TestB4MultiMigrationBatchAtomic/positive:_pending_002_and_003_commit_together
--- PASS: TestB4MultiMigrationBatchAtomic (0.07s)
    --- PASS: TestB4MultiMigrationBatchAtomic/002_succeeds_then_003_fails:_database_stays_at_v1 (0.04s)
    --- PASS: TestB4MultiMigrationBatchAtomic/positive:_pending_002_and_003_commit_together (0.03s)
=== RUN   TestMigrationLifecycle
=== RUN   TestMigrationLifecycle/fresh_database_applies_001_with_12_tables_and_checksum_row
=== RUN   TestMigrationLifecycle/reopen_is_idempotent_and_does_not_reapply
=== RUN   TestMigrationLifecycle/tampered_checksum_refuses_to_start
=== RUN   TestMigrationLifecycle/failing_first_migration_rolls_back_completely_with_no_schema_migrations_table
=== RUN   TestMigrationLifecycle/failing_later_migration_rolls_back_the_whole_pending_batch
=== RUN   TestMigrationLifecycle/multiple_pending_migrations_roll_back_as_one_batch_on_later_failure
=== RUN   TestMigrationLifecycle/database_newer_than_application_refuses_to_start
--- PASS: TestMigrationLifecycle (0.10s)
    --- PASS: TestMigrationLifecycle/fresh_database_applies_001_with_12_tables_and_checksum_row (0.02s)
    --- PASS: TestMigrationLifecycle/reopen_is_idempotent_and_does_not_reapply (0.01s)
    --- PASS: TestMigrationLifecycle/tampered_checksum_refuses_to_start (0.02s)
    --- PASS: TestMigrationLifecycle/failing_first_migration_rolls_back_completely_with_no_schema_migrations_table (0.01s)
    --- PASS: TestMigrationLifecycle/failing_later_migration_rolls_back_the_whole_pending_batch (0.01s)
    --- PASS: TestMigrationLifecycle/multiple_pending_migrations_roll_back_as_one_batch_on_later_failure (0.02s)
    --- PASS: TestMigrationLifecycle/database_newer_than_application_refuses_to_start (0.02s)
=== RUN   TestMigrateConcurrentAppliesOnce
--- PASS: TestMigrateConcurrentAppliesOnce (0.04s)
PASS
ok  	example.com/musiclib/internal/storage	0.965s
```

## 4. 未改动与范围

- `internal/storage/migrations/001_initial.sql`、`go.mod`、`go.sum`、`cmd/`、`internal/core/`、`internal/adapters/`：`git diff` 0 行。
- 未新增第三方依赖、未引入 CGo。
- 未改迁移文件内容与校验/版本规则；未实现 D1 默认目录接线（DEV-005a）、D3 原地覆盖恢复、D4 sidecar。
- 未 merge PR、未向 `main` 推送新内容（`main` 仍停在 `c96f5ef`）；DEV-005a / DEV-006 未启动；Q2/Q4/Q5/Q7 未冻结。
- 不含任何 token、凭据、真实数据库或真实音乐数据；测试库均在 `t.TempDir()`。

## 5. 剩余风险与已知限制

- **进程被强杀时的临时文件**：备份进程在 `VACUUM INTO` 与发布之间被 `kill -9` 时，`destPath.tmp-<hex>` 可能残留（不会被误认为备份，也不阻止后续备份）；D2 不自动清理策略下需人工处置。
- **硬链接要求**：`os.Link` 需要同文件系统支持硬链接；exFAT/FAT 或部分 FUSE/SMB/NFS 上备份会明确失败（错误含 "publish backup"），不会退化为覆盖。NAS 部署前需确认文件系统支持硬链接。
- **并发写者下的备份验证**（沿用的原限制）：`VACUUM INTO` 后与源库比对期间若有并发写者修改源库，可能因内容不一致 fail-closed 报错（安全方向）。
- **D4 残余风险不变**：无 sidecar 时无法检测"语义仍合法"的外部篡改，不宣称防篡改已解决。
- **回滚失败时的连接状态**：若 `ROLLBACK` 本身失败（磁盘/IO 故障），连接上的事务状态可能异常并回到连接池；已合并返回回滚错误，但 database/sql 无公开丢弃连接 API。
- **`MigrateWithBackup` 锁外备份**：备份在写锁外执行；若期间另一迁移者已应用迁移，本调用会生成快照后以 no-op 返回（良性，但不严格是"迁移前"快照）。
- **`-race` 未运行**（见 §3.2 环境限制）。
- 未在真实 NAS/SMB/NFS 文件系统实测。

## 6. 需要 Miro / Owner 确认的事项

1. 请复审两项修复与本交接材料；PR #1 是否合并、是否启动 DEV-005a，由你明确给出决定（当前保持 OPEN、未合并）。
2. 确认 P1-1 范围内的唯一删除行为（仅清理 `Backup` 本次创建的临时文件及伴随文件，不删已发布备份/恢复产物/调用方文件）符合要求。
3. §5 的剩余风险（临时残留、硬链接文件系统要求、`-race` 不可用）是否可接受为已知限制。
4. 后续交付是否继续采用"单份 Markdown 交接材料 + 邮件正文纯文本 Diff 分段"方式。

## 7. 交付

- 本文件：`docs/reports/MusicLib_PR-001_Review.md`（Markdown 交接主材料）
- PR #1 已更新到 `dev/DEV-005` 新头；`docs/reports/DEV-005.md` §13、`docs/tasks/DEV-005-BACKUP-FAULT.md`、`internal/storage/README.md` 同步更新
- 发送方式：回复 Miro 12:02 邮件，正文给出摘要与风险/待确认事项，本文件全文随附（纯文本/Markdown）；如需完整增量 Diff 可再按分段提供

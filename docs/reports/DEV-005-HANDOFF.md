# DEV-005 外部评审交接报告（Owner/Copilot）

- **日期**：2026-12-26
- **编制**：Leader（Qwen4-Max），依据 Owner 邮件《MusicLib DEV-005｜外部评审材料与 GitHub 远程仓库配置》（2026-12-26 11:08）
- **状态**：DEV-005 A 部分 Leader 评审通过；Kanban 保持 **Awaiting Owner/Copilot Review**，不标 Done；DEV-005a 暂缓，等待 Copilot 外部评审；未开始 DEV-006
- **本报告不含任何凭据、token 或真实收藏数据**

## 1. 实际 commit（完整 SHA，分支 main，本地仓库 /home/superbrick/musiclib）

| 内容 | commit |
| --- | --- |
| DEV-005 A1–A6 实现 | `925c2f3adc60e6a949769b340df832767bffb230` |
| DEV-005 报告＋任务卡状态 | `4d9f09e1a4dcda7076556bd6976c6062bab79fd2` |
| Leader 关键评审记录 | `faf7fa6a631a22ce15fd0baea7694741a5a3652b` |
| 评审基线（D1/D2 批准记录，diff 起点） | `c96f5ef19d48e541372f518322eae6b109df12d8` |

## 2. Diff 与文件位置

- **完整 Diff**：`git diff c96f5ef..faf7fa6`（11 files，2850 insertions(+)，27 deletions(-)；含实现、报告、评审记录）。随交接邮件附带 `dev005-full.diff`（3005 行）。
- **仅实现 Diff**：`git diff c96f5ef..925c2f3`。
- 新增实现（均 `internal/storage/`）：`backup.go`(468 行)、`restore.go`(187)、`idempotency.go`(206)、`migrate_backup.go`(44)；修改 `migrate.go`(+68/−，抽取 planMigrations/applyPending，语义不变)。
- 新增测试：`backup_restore_test.go`(683)、`idempotency_test.go`(623)、`migrate_backup_test.go`(316)。
- 文档：`docs/reports/DEV-005.md`（234 行，含 T1–T5 映射表、逐条证据、失败场景清单、D1–D4 现状、风险）；`docs/tasks/DEV-005-BACKUP-FAULT.md`（任务卡＋Worker 执行记录＋Leader 评审记录）；`internal/storage/README.md`。
- **零改动**：`001_initial.sql`、`go.mod`、`go.sum`、`cmd/`、`internal/core/`、`internal/adapters/`（git diff 0 行）。

## 3. 验证证据（Leader 独立复跑，非仅 Worker 自述）

### 3.1 门禁命令与结果

```
gofmt -l .                 → 无输出
go vet ./...               → 通过
go test ./... -count=1 -v  → 132 个测试/子测试全 PASS、0 FAIL
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build ./... → 成功
CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build ./... → 成功
仓库 .db/.wal/.shm 检查    → 0 个（测试库全在 t.TempDir()）
```

### 3.2 关键场景专项测试（命令＋实际输出）

命令：`go test ./internal/storage -count=1 -v -run 'TestBackup|TestRestore|TestB1|TestB2|TestT1|TestT2|TestT3|TestT4|TestT5|TestIdempotency|TestMigrateWithBackup|TestDatabaseStateComparison'`
结果：**47 PASS / 0 FAIL**，`ok example.com/musiclib/internal/storage 0.882s`。实际输出（节选全部顶层与子测试名）：

```
--- PASS: TestBackupCreatesVerifiedSnapshot        ← VACUUM INTO 一致性（WAL 中数据入备份、逐表行数+内容一致、源库不变）
--- PASS: TestBackupRefusesExistingTarget          ← 备份拒绝覆盖（文件/目录目标均拒绝，重复稳定，原字节不变）
--- PASS: TestBackupMissingParentDirectory         ← 不自动创建目录
--- PASS: TestBackupEmptyDatabase                  ← 空库 v0 备份
--- PASS: TestBackupFileName                       ← 命名含版本+UTC 时间戳（approved_example_timestamp 等 3 子测试）
--- PASS: TestRestoreVerifiedCopy                  ← 恢复正例：新路径+版本区间+integrity+schema+逐表数据全验证
--- PASS: TestRestoreRefusesExistingTarget         ← 恢复拒绝覆盖（O_EXCL，原目标字节不变）
--- PASS: TestRestoreMissingBackupFile
--- PASS: TestRestoreInvalidSupportedRange
--- PASS: TestRestoreFailsOnCorruptedBackup/truncated_backup            ← B3 反例：截断
--- PASS: TestRestoreFailsOnCorruptedBackup/tampered_backup_page_header ← B3 反例：篡改页头
--- PASS: TestRestoreRejectsIncompatibleSchemaVersion/too_new           ← 版本 999 拒绝
--- PASS: TestRestoreRejectsIncompatibleSchemaVersion/too_old           ← 区间 [2,2] 拒绝 v1
--- PASS: TestDatabaseStateComparisonDetectsContentAndSchemaMismatch    ← 证明不只比行数（3 子测试：同行数不同内容/不同行数/不同索引定义均检出）
--- PASS: TestT1CrashBeforeCommit                  ← T1 真实子进程崩溃（见 3.3）
--- PASS: TestT1CrashHelperProcess
--- PASS: TestT2ConstraintFailureRollsBack/foreign_key_failure          ← T2 FK 反例＋修正重试正例
--- PASS: TestT2ConstraintFailureRollsBack/check_constraint_failure     ← T2 CHECK 反例＋修正重试正例
--- PASS: TestT3ConcurrentSameKeySameHash          ← T3 并发正例（见 3.3）
--- PASS: TestT4SameKeyDifferentHashConflict/sequential                 ← T4 顺序 CONFLICT
--- PASS: TestT4SameKeyDifferentHashConflict/concurrent_different_hashes← T4 并发 1 成功+1 CONFLICT
--- PASS: TestT5CrossRestartReplay                 ← T5 跨重启重放（Close→Open×2，缓存响应，回调 0 次）
--- PASS: TestIdempotencyValidationAndErrorReporting                    ← 参数非法/回调错误回滚保留 cause/NULL entity_id 往返（5 子测试）
--- PASS: TestB1BackupFailureBlocksMigration/existing_backup_target_blocks_all_migrations ← B1 fail-closed 反例
--- PASS: TestB1BackupFailureBlocksMigration/missing_backup_directory_blocks_all_migrations
--- PASS: TestB1BackupFailureBlocksMigration/positive:_verified_backup_then_migration_applies ← B1 正例
--- PASS: TestB1BackupFailureBlocksMigration/positive:_fresh_database_backs_up_version_0_then_applies_001
--- PASS: TestB2MigrationFailureAfterBackup        ← B2 迁移失败：原库 v1 原状+备份完好可独立恢复+重跑不覆盖
--- PASS: TestMigrateWithBackupValidationBeforeBackup/checksum_mismatch_fails_before_creating_a_backup
--- PASS: TestMigrateWithBackupValidationBeforeBackup/schema_too_new_fails_before_creating_a_backup
```

### 3.3 正反例断言要点（详见 docs/reports/DEV-005.md §4–§6）

- **T1（提交前崩溃）**：子进程在业务 INSERT 后、COMMIT 前直接 `os.Exit(42)`（无 ROLLBACK/Close，真实进程死亡）；父进程重开库断言 `artists=0`、`idempotency_keys=0`；同键重试恰好 1 件（Replayed=false、回调 1 次），再重试 Replayed=true、回调 0 次、行数仍各 1。
- **T3（并发同键同摘要）**：barrier 同时启动两 goroutine，回调内 sleep 120ms 制造真实重叠；断言恰好 1 件、恰好 1 次 Replayed=true、两者 response/entity_id 完全一致、回调总执行 1 次。
- **B1（备份失败 fail-closed）**：反例——目标已存在/目录缺失 → 错误含 "no migrations were applied"，库保持 v1 原数据、无迁移残留、已有备份字节不变；正例——备份验证通过后迁移执行，备份保存 v1 快照并可独立 Restore。
- **B2（迁移 SQL 失败）**：坏 002 → 原库回滚 v1、无残留表/行、integrity ok；备份独立验证（integrity/版本/12 表/数据）＋实际 Restore 成功；重跑同路径 → ErrBackupTargetExists，备份 SHA-256 前后一致。
- **B3（恢复校验失败）**：截断/篡改页头/版本过新 999/过旧 → 明确哨兵错误＋零值 RestoreInfo，目标独立只读检查确认不可用；正例恢复后 Open 正常、数据完整、备份哈希不变。
- **备份验证不是只比行数**：`TestDatabaseStateComparisonDetectsContentAndSchemaMismatch` 三个子测试证明同行数不同内容、不同行数、不同索引定义均被检出（逐表全行规范化编码排序 SHA-256）。

### 3.4 红线核查

- 生产代码 grep `os.Remove/RemoveAll/os.Rename/Truncate/O_TRUNC` **零命中**：无自动删除、无覆盖路径；恢复复制 `O_CREATE|O_EXCL` 独占创建。
- 无默认备份路径硬编码；`SchemaVersionRange` 由调用方传入；未建业务服务；未触碰 Q2/Q4/Q5/Q7 未决事项。
- 已知小瑕疵（非阻塞）：backup.go L52 注释过时（D1 已批准），留待 DEV-005a 修正。

## 4. GitHub 远程仓库配置结果

- **remote**：`origin = https://github.com/Miro-san/musiclib.git`（此前无任何 remote，本次新增，未覆盖任何已有配置）。
- **访问验证**：gh CLI 已登录账号 `Miro-san`（scopes 含 repo）；`git ls-remote origin` exit 0 → 认证正常。
- **远程状态**：仓库存在、**PRIVATE**、**isEmpty=true**（无任何分支/独立提交）；branches API 返回 `[]` → 无保护规则。无冲突、无需 force push。
- **推送前敏感信息扫描（已完成）**：对全部历史 15 个 commit 的 **116 个唯一 blob** 逐一扫描——路径规则（.db/.wal/.shm/音乐扩展名/凭据文件名）0 命中；内容规则（ghp_/gho_/github_pat_/sk-/AKIA/PRIVATE KEY/JWT/refresh_token/client_secret/api_key/password 赋值）0 命中；二进制 blob 0 个。工作树 clean，无被忽略的敏感文件。**.gitignore 已排除 *.db/*.db-wal/*.db-shm/data/ 等**。
- **尚未 push**：按 Owner 指令，未经明确授权只配置和验证 remote，不执行首次 push。等待 Owner 授权后按"开发分支 + PR"方式交付（main 不直接用于日常开发，PR 不自动合并）。

## 5. 待审问题（请 Owner/Copilot 裁决）

1. D3：原地覆盖恢复维持"逐次 Owner 批准、本卡不实现"——是否需要专门的恢复演练/切换流程卡？
2. D4：暂不落盘 SHA-256 sidecar——无 sidecar 时无法检测"语义仍合法"的外部篡改（结构性损坏/截断可检出，已测）；是否需要 sidecar/清单方案？
3. Q2/Q4/Q5/Q7 仍未决（UUID 生成、N:1 关系、驱动备选、merge/split），本卡未触碰、未自行冻结。
4. DEV-005a（D1 已批准的 backups/ 默认目录自动快照接线＋同秒命名冲突处理＋过时注释修正）：按 Owner 指令等 Copilot 评审后再派 Worker。
5. 未在真实 NAS/SMB/NFS 文件系统实测 WAL 与备份恢复（沿用 DEV-004 声明，不预设结论）。
6. 并发写者下备份验证可能 fail-closed 偶发报错（安全方向，报告 §10 已披露）。

## 6. 门禁声明

未访问真实曲库/音乐文件；未 push、未自动合并；无新依赖/CGo；DDL 零改动；未改 Hermes/系统配置；本报告与交接邮件不含凭据或真实收藏数据。

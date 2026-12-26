# DEV-005a 变更报告：默认 `backups/` 目录与迁移前自动快照接线

- **任务**：DEV-005a（依据 `docs/tasks/DEV-005a-BACKUP-WIRING.md`；Miro 13:32 已批准 Q1–Q4）
- **日期**：2026-12-26
- **前置**：DEV-005 已合并（PR #1，merge commit `ecbcfc6f00e6e23bf04a5bde2ba623d5e78429e0`）；本任务在分支 `feat/DEV-005a-backup-wiring` 上开发，独立 PR（不合并）
- **实现 commit**：`a80e879c4dce24133424697b9476c7bf61234409`（`feat(storage): DEV-005a OpenWithBackup default backups/ wiring, fail-closed dir check, same-second retry`）
- **文档 commit**：`f94db2735a5f8faf326cfe3edc0996b1eaf7ab2b`（报告/任务卡/README/真实闭环设计草案）
- **merge commit / 状态**：`4a5d475e71b9e527484596b6bf5fcc05132fb66d`（2026-12-26 PR #3 合并，base `50ba367`）；DEV-005a **Done**

## 1. 变更文件

- 新增 `internal/storage/open_backup.go`
  - `DefaultBackupDirName = "backups"`（D1 目录名）、`DefaultBackupDir(dbPath)` → `<db 所在目录>/backups`
  - `OpenWithBackup(ctx, dbPath) (*sql.DB, error)`：显式接线入口（Q2）；保留现有 `Open` 语义不动
  - 内部 `openWithBackupFS(ctx, dbPath, fsys)`（测试可注入迁移文件系统）
  - 测试缝 `defaultBackupNow`（默认 `time.Now`；仅测试替换，要求串行）
- 新增 `internal/storage/open_backup_test.go`（8 个测试）
- 文档：本报告、`internal/storage/README.md`、`docs/tasks/DEV-005a-BACKUP-WIRING.md`

## 2. 行为（已实现）

1. **无待迁移**：直接返回已打开连接池，不检查/创建备份目录、不写任何备份（no-op）。
2. **有待迁移**：先检查默认备份目录存在且是目录；缺失或非目录 → **fail-closed 报错、不自动创建、不迁移**（Q1）。
3. 读取迁移前 schema 版本 `preVersion`（0 或已应用最大版本），备份文件名 = `BackupFileName(preVersion, now)`（`musiclib-v<preVersion>-<UTC>YYYYMMDDTHHMMSSZ.db`）写入默认目录。
4. 调用 `MigrateWithBackup`：先把快照写入私有临时目录→全量只读验证→`os.Link` 原子发布到备份名（不覆盖）→才应用待迁移批次（整批单事务，失败整体回滚）；备份/验证/清理失败（`CleanupError`）不迁移。
5. **同秒冲突**（Q3）：若生成的备份名已存在（并发 `OpenWithBackup` 或已有同名文件），等待到下一个 UTC 秒边界后重新生成名称重试；最多 `maxDefaultBackupNameAttempts=3` 次；等待与重试尊重 `ctx` 取消；全部冲突 → 报错包装 `ErrBackupTargetExists`（"could not allocate a free backup name"），不覆盖、不迁移。
6. **不新增 CLI 恢复命令**（Q4）：可恢复性由自动快照可被 `Restore` 到新路径并全量校验证明（测试覆盖）。

## 3. 使用说明（部署前置）

- 使用 `OpenWithBackup` 前，需预先在数据库所在目录创建 `backups/` 子目录（例如 `mkdir -p /path/to/dbdir/backups`）。**程序不会自动创建该目录**；缺失时报错并停止，不执行任何迁移。
- 现有测试夹具与 `Open` 调用方行为不变；`OpenWithBackup` 为显式入口。
- 备份命名时间戳为 UTC 秒级；同秒并发由等待下一秒处理，不改命名格式；已有备份永不覆盖；不自动删除（D2）。

## 4. 测试清单（11 个）

| 测试 | 覆盖 |
| --- | --- |
| `TestOpenWithBackupFreshDatabaseBacksUpVersion0ThenMigrates` | 新库：生成 `musiclib-v0-<ts>.db` 快照（v0 可读校验）后迁移到 12 表 v1 |
| `TestOpenWithBackupPendingMigrationBacksUpPreVersion` | v1 库 + 待迁 002：生成 `musiclib-v1-<ts>.db` 快照（v1 内容、无 002 表），库迁到 v2；自动快照可 `Restore` 到新路径 |
| `TestOpenWithBackupNoPendingIsNoOp` | 无待迁移：不建备份、不检查/创建 `backups/`、不重放迁移 |
| `TestOpenWithBackupMissingBackupDirFailsClosed` | 缺 `backups/`：报错含 "does not exist"/"never created automatically"；目录未被创建；数据库未迁移 |
| `TestOpenWithBackupBackupPathNotDirectory` | `backups` 被文件占用：报错 "is not a directory" |
| `TestOpenWithBackupSameSecondCollisionRetriesNextSecond` | 同秒名被占：等下一秒重试成功；占用文件未被改；新备份存在；迁移成功 |
| `TestOpenWithBackupRetryBoundFailsClosed` | 冻结时钟+名字全被占：3 次后报错包装 `ErrBackupTargetExists`；不覆盖；不迁移 |
| `TestOpenWithBackupContextCancellationStopsRetryWait` | 等待（远未来冻结时钟）期间 ctx 取消：迅速返回 `context.Canceled`（<300ms）；`-count=100` 稳定 |
| `TestOpenWithBackupMultiStepPendingBacksUpPreVersion` | 多步 pending（002+003）：生成一份 v1 快照后整批原子迁到 v3；快照无 002/003 表 |
| `TestOpenWithBackupBackupFailureNotRetriedAndFailsClosed` | 非冲突失败（注入验证失败）：只尝试 1 次（不重试）、报 `ErrBackupVerificationFailed`、库未迁移 |
| `TestOpenWithBackupCleanupResidueFailsClosed` | 备份已验证但清理失败（`CleanupError`）：fail-closed 不迁移、报错含 "no migrations were applied"；已验证 v0 备份保留 |

### 4.1 独立审查与自审修正

独立只读审查子代理（无 Blocker）提出并已修正：
- 取消用例 flake（原依赖当前秒剩余时间，`-count=150` 偶发失败）→ 改为远未来冻结时钟 + 严格耗时断言，`-count=100` 通过；
- 硬编码日期在时钟早于该日期时会真睡 → 改为明显过去时间（2000 年）；
- 补齐多步 pending、非冲突失败不重试、CleanupError fail-closed 三条路径测试；
- `preVersion` 改为每轮重试前重读（防另一进程在等待期间迁移导致备份名版本与实际快照不一致）；
- `DefaultBackupDirName` 未导出化；移除无意义测试包装。

## 5. 门禁结果（Leader 复跑，2026-12-26）

```
gofmt -l .                                            → 无输出
go vet ./...                                          → 通过
go test ./... -count=1 -v                             → 161 PASS / 0 FAIL（DEV-005 合并后 150，新增 11）
go test ./internal/storage -count=1 -v -run 'TestOpenWithBackup' → 11 PASS / 0 FAIL
go test ./internal/storage -count=100 -run 'TestOpenWithBackupContextCancellationStopsRetryWait|TestOpenWithBackupSameSecondCollisionRetriesNextSecond|TestOpenWithBackupRetryBoundFailsClosed' → 通过（稳定性）
CGO_ENABLED=1 go test ./... -count=1 -race            → 通过
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build ./...  → 成功
CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build ./...  → 成功
仓库 .db/.db-wal/.db-shm                              → 0 个
```

- 未改 `001_initial.sql`、`go.mod`、`go.sum`、`cmd/`、`internal/core/`、`internal/adapters/`；无新增依赖、无 CGo。
- 测试库全部 `t.TempDir()`。

## 6. 剩余风险与限制

- 默认目录不存在时 fail-closed：调用方需在部署前创建 `backups/`（已写入使用说明）。
- 同秒冲突最多等 2 个秒边界（3 次尝试）；极端持续冲突（3 秒内多次并发同一库打开）会失败并报 `ErrBackupTargetExists`，需重试。
- 沿用 DEV-005 已接受限制：硬链接部署前提；`kill -9` 临时目录残留；无断电持久性保证；`CleanupError` 时 `MigrateWithBackup` fail-closed。
- `OpenWithBackup` 的备份在新建/迁移场景下由多连接并发打开时可能有一方等待下一秒再尝试，不保证零等待。

## 7. 待复审事项

- （已关闭）Miro 13:50 邮件确认收到完整增量 Diff 并完成独立静态复审：核心接线、fail-closed、同秒冲突与测试设计未发现合并阻塞项；Owner 批准合并（要求合并前核对 head = `f94db27`、工作区干净、无新未审代码、无冲突）。合并前核对通过；PR #3 于 2026-12-26 合并，merge commit `4a5d475e71b9e527484596b6bf5fcc05132fb66d`。

## 8. 独立复审结论、安全边界答复与合并记录（2026-12-26）

- **复审结论**：Miro 13:50 邮件——独立静态复审未发现合并阻塞项（范围 `50ba367..f94db27`，13 files；Diff 以纯文本 3 段补交）；要求合并前核对 PR head=`f94db27`、工作区干净、无新未审代码、无冲突并保留测试证据。Leader 合并前核对：`MERGEABLE`/`CLEAN`、head `f94db27`、base `50ba367`、worktree 干净；`gofmt` 空、`go vet` 过、`go test ./... -count=1` 通过；全部满足后合并。
- **合并**：PR #3 → merge commit `4a5d475e71b9e527484596b6bf5fcc05132fb66d`（main）；`feat/DEV-005a-backup-wiring` 分支保留。

### 8.1 安全边界 1：`backups/` 的 `os.Stat` 跟随符号链接

- **现状**：`open_backup.go:85` 使用 `os.Stat(backupDir)`（跟随符号链接）判断存在且为目录；`backups` 可以是指向其他目录的符号链接（目标非目录则 fail-closed）。这是**有意的部署灵活性**（允许把备份目录放到另一挂载点），非缺陷。
- **受控单用户部署前提**：数据库目录、`backups` 及符号链接目标由服务用户独占（无组/其他写权限，建议 0700/0750）；不向不可信进程暴露该目录；`backups` 与 DB 目录在同一文件系统（硬链接要求，否则发布阶段 `os.Link` 返回 EXDEV 明确失败）。
- **覆盖/越界风险评估**：备份名由 `BackupFileName` 生成、目标存在必 `EEXIST`（`backup.go:163` `os.Link`）拒绝，不存在借符号链接覆盖已有文件的路径；私有临时目录固定在 DB 目录内创建，跨文件系统时 `os.Link` 直接失败（不降级复制/覆盖）；除私有临时目录外不写任何其他路径。能替换 `backups` 符号链接者需先有 DB 目录写权限，属部署完整性威胁，非本接口新增。
- **严重程度与建议**：低（可接受的部署前置条件，不阻塞合并）。最小处理建议：维持现状 + 文档写明前提（本节 + README）；若后续需加固（可选、非本轮）：`os.Lstat(backupDir)` 要求 `ModeDir`（拒绝符号链接），或提供显式配置项允许外部备份目录。本轮不改代码以保持已审范围。

### 8.2 安全边界 2：同秒重试期间另一进程完成迁移

- **代码依据**：`open_backup.go:100` 每轮重试前重读 `readSchemaVersion`；`migrate_backup.go:41` `MigrateWithBackup` 先 `planMigrations`，无待迁移直接返回 nil（不建备份不迁移）；`migrate.go:347/370` `applyPending` 在 `BEGIN IMMEDIATE` 后**锁内重新 `planMigrations`**，锁内 pending 为空 → 回滚返回 nil（no-op）；整批迁移单事务原子提交。
- **推演**：
  1. 另一进程在等待窗口完成整批迁移 → 本轮 `readSchemaVersion` 读新版本、`MigrateWithBackup` 计划为空 → 不建备份、不重复迁移，返回成功（库确已处于目标版本，非误报）；`TestMigrateConcurrentAppliesOnce` 证明并发 Migrate 只应用一次。
  2. 另一进程在 A 的 VACUUM/验证期间迁移 → 快照与源不一致 → `ErrBackupVerificationFailed`（保守失败，fail-closed，不发布未验证备份、不迁移）。
  3. 另一进程在 A 的备份验证通过后、A 的 `applyPending` 前迁移 → A 的快照是迁移前状态的有效快照（保留，D2 不自动删），A 锁内发现无待迁移 no-op 成功；结果为多一份有效旧快照。
  4. 不可能出现"迁移一半"：整批单事务原子（`TestB4MultiMigrationBatchAtomic` 证明 002 成功 003 失败整体回滚）。
- **结论**：不会重复迁移、不会误报成功、不会产生错误命名或覆盖的备份；最坏结果为保守失败或额外保留一份真实快照。记录为已知并发限制，不阻塞合并；本轮不改代码。
- **测试依据**：`TestMigrateConcurrentAppliesOnce`、`TestB4MultiMigrationBatchAtomic`、`TestOpenWithBackupSameSecondCollisionRetriesNextSecond`、`TestOpenWithBackupMultiStepPendingBacksUpPreVersion`、`TestOpenWithBackupBackupFailureNotRetriedAndFailsClosed`。

# DEV-005a 变更报告：默认 `backups/` 目录与迁移前自动快照接线

- **任务**：DEV-005a（依据 `docs/tasks/DEV-005a-BACKUP-WIRING.md`；Miro 13:32 已批准 Q1–Q4）
- **日期**：2026-12-26
- **前置**：DEV-005 已合并（PR #1，merge commit `ecbcfc6f00e6e23bf04a5bde2ba623d5e78429e0`）；本任务在分支 `feat/DEV-005a-backup-wiring` 上开发，独立 PR（不合并）
- **实现 commit**：`a80e879c4dce24133424697b9476c7bf61234409`（`feat(storage): DEV-005a OpenWithBackup default backups/ wiring, fail-closed dir check, same-second retry`）
- **状态**：实施完成；Leader 复核通过；PR #3 保持 OPEN 等 Miro 复审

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

- 请 Miro 确认可合并；合并前 PR 保持 OPEN 不合并。
